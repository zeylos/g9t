package app

import (
	"context"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
)

const (
	tagReadStoppedText = "The read of the remote tags stopped. Press <C-c> again to quit."
	tagReadEndedText   = "The read of the remote tags already ended."
	tagReadingTitle    = " · reading the remote tags..."
)

// tagReadEndGrace is the time after the end of the automatic read during which <C-c> does not quit: the user aimed at the read.
const tagReadEndGrace = time.Second

// tagEntryTimeout is the time limit of the read of one remote in the automatic read. It is a variable for the tests.
var tagEntryTimeout = 30 * time.Second

// tagEntryRead is the automatic read of the remote tags. The model owns it, so leaving the tags view does not cancel it.
// A step runs in a command and only reads: the update loop stores the result.
type tagEntryRead struct {
	repo   *git.Repo
	root   string
	ctx    context.Context
	cancel context.CancelFunc
	todo   []string
	// asked counts the remotes that the read started.
	asked int

	mu      sync.Mutex
	running chan struct{}
}

// tagEntryNames is the result of the list of the remotes.
type tagEntryNames struct {
	run   *tagEntryRead
	names []string
	err   error
}

// tagEntryRemote is the result of the read of one remote. gen is the generation of its set when the read started.
type tagEntryRemote struct {
	run    *tagEntryRead
	remote string
	url    string
	tags   []git.RemoteTag
	err    error
	at     time.Time
	gen    uint64
}

func (r *tagEntryRead) begin() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return false
	}
	r.running = make(chan struct{})
	return true
}

func (r *tagEntryRead) end() { close(r.running) }

// drain waits for the step that runs, so that no git process outlives the read.
func (r *tagEntryRead) drain() {
	r.mu.Lock()
	ch := r.running
	r.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case <-ch:
	case <-time.After(opStopWait):
	}
}

func (r *tagEntryRead) listCmd() tea.Cmd {
	return func() tea.Msg {
		if !r.begin() {
			return tagEntryNames{run: r, err: context.Canceled}
		}
		defer r.end()
		names, err := r.repo.RemoteNames(r.ctx)
		return tagEntryNames{run: r, names: names, err: err}
	}
}

func (r *tagEntryRead) readCmd(remote string, at time.Time, gen uint64) tea.Cmd {
	return func() tea.Msg {
		res := tagEntryRemote{run: r, remote: remote, at: at, gen: gen}
		if !r.begin() {
			res.err = context.Canceled
			return res
		}
		defer r.end()
		ctx, cancel := context.WithTimeout(git.WithoutPrompts(r.ctx), tagEntryTimeout)
		defer cancel()
		if res.url, res.err = r.repo.FetchURL(ctx, remote); res.err == nil {
			res.tags, _, res.err = r.repo.RemoteTags(ctx, remote)
		}
		return res
	}
}

func (a *Model) spawnRead(c tea.Cmd) tea.Cmd {
	if a.tagReadSpawn != nil {
		return a.tagReadSpawn(c)
	}
	return c
}

// startEntryRead reads the tags of each remote the first time in the session that the tags view opens for the repository.
func (a *Model) startEntryRead() tea.Cmd {
	if a.entryReadOff || !a.tagStore().firstEntry(a.repo.Root()) {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.tagReadEnded = time.Time{}
	a.tagRead = &tagEntryRead{repo: a.repo, root: a.repo.Root(), ctx: ctx, cancel: cancel}
	return a.spawnRead(a.tagRead.listCmd())
}

func (a *Model) onTagEntryNames(m tagEntryNames) tea.Cmd {
	if a.tagRead != m.run {
		return nil
	}
	if m.err != nil {
		a.endEntryRead()
		return nil
	}
	m.run.todo = m.names
	return a.nextEntryRead()
}

func (a *Model) nextEntryRead() tea.Cmd {
	r := a.tagRead
	if len(r.todo) == 0 {
		a.finishEntryRead()
		return nil
	}
	remote := r.todo[0]
	r.todo = r.todo[1:]
	r.asked++
	return a.spawnRead(r.readCmd(remote, a.now(), a.tagStore().setGen(r.root, remote)))
}

func (a *Model) onTagEntryRemote(m tagEntryRemote) tea.Cmd {
	if a.tagRead != m.run || m.run.ctx.Err() != nil {
		return nil
	}
	store, root := a.tagStore(), m.run.root
	store.forgetAbsent(root)
	var refresh tea.Cmd
	if m.err == nil {
		tags, _ := capRemoteTags(m.tags)
		if store.putRead(root, m.remote, m.gen, tags, m.at, m.url) {
			refresh = a.refreshTagTables()
		}
	}
	return tea.Batch(refresh, a.nextEntryRead())
}

func (a *Model) refreshTagTables() tea.Cmd {
	var cmds []tea.Cmd
	for _, f := range a.stack {
		if s, ok := f.scr.(*tableScreen); ok && s.kind == kindTags {
			cmds = append(cmds, s.refresh(a, refreshRefs))
		}
	}
	return tea.Batch(cmds...)
}

func (a *Model) endEntryRead() {
	if r := a.tagRead; r != nil {
		r.cancel()
		a.tagRead = nil
	}
}

// finishEntryRead ends the read that ran to its end. When it read a remote, it notes the time, so that a <C-c> aimed at the read does not quit.
func (a *Model) finishEntryRead() {
	asked := a.tagRead.asked
	a.endEntryRead()
	if asked > 0 {
		a.tagReadEnded = a.now()
	}
}

// entryReadKey is the stop key while no action runs. It stops the automatic read, or it refuses to quit just after the read ended.
func (a *Model) entryReadKey() (tea.Cmd, bool) {
	switch {
	case a.op != nil:
		return nil, false
	case a.tagRead != nil:
		a.endEntryRead()
		return a.warn(tagReadStoppedText), true
	case !a.tagReadEnded.IsZero() && a.now().Sub(a.tagReadEnded) < tagReadEndGrace && a.topIsTags():
		return a.warn(tagReadEndedText), true
	}
	return nil, false
}

// drainEntryRead cancels the automatic read and waits for its git process.
func (a *Model) drainEntryRead() {
	if r := a.tagRead; r != nil {
		a.endEntryRead()
		r.drain()
	}
}

func (a *Model) topIsTags() bool {
	s, ok := a.top().(*tableScreen)
	return ok && s.kind == kindTags
}
