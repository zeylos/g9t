package app

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/text"
)

const remoteTagStopRows = "The rows that were read stay."

// remoteTagSet is what g9t knows of the tags of one remote. readAt is zero when only a push gave the tags.
// url is the fetch URL that the tags came from: a set with another URL is not the set of this remote any more.
type remoteTagSet struct {
	tags   []git.RemoteTag
	readAt time.Time
	url    string
	// gen changes at each store of the set, so that a load drops only the set that it compared.
	gen uint64
	// pushed holds the store generation of each push result that merge added since the last write of the whole set.
	pushed map[string]uint64
}

// remoteTagStore keeps the tags of the remotes in memory, for each repository. A load reads it in another goroutine.
// The commit data is cached by hash: a commit object never changes. A hash that was absent is asked again only after a fetch or a read.
type remoteTagStore struct {
	mu      sync.Mutex
	sets    map[string]map[string]remoteTagSet
	gen     uint64
	commits map[string]map[string]git.Commit
	absent  map[string]map[string]bool
	entered map[string]bool
}

func (a *Model) tagStore() *remoteTagStore {
	if a.remoteTags == nil {
		a.remoteTags = &remoteTagStore{sets: map[string]map[string]remoteTagSet{}}
	}
	return a.remoteTags
}

func (st *remoteTagStore) snapshot(root string) map[string]remoteTagSet {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make(map[string]remoteTagSet, len(st.sets[root]))
	for k, v := range st.sets[root] {
		out[k] = v
	}
	return out
}

func (st *remoteTagStore) put(root, remote string, tags []git.RemoteTag, at time.Time, url string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.putLocked(root, remote, tags, at, url)
}

// putRead stores the result of a background read of a remote. at is the start of the read and gen the generation of the set at that time.
// A set with a read time from at on is newer, whatever its URL: it stays. Else the push results that came after gen stay over the read result.
// It returns whether the store changed.
func (st *remoteTagStore) putRead(root, remote string, gen uint64, tags []git.RemoteTag, at time.Time, url string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	cur := st.sets[root][remote]
	changed := cur.gen != gen
	if changed && !cur.readAt.IsZero() && !cur.readAt.Before(at) {
		return false
	}
	merged := slices.Clone(tags)
	if changed && cur.url == url {
		for _, t := range cur.tags {
			if cur.pushed[t.Name] <= gen {
				continue
			}
			if i := slices.IndexFunc(merged, func(o git.RemoteTag) bool { return o.Name == t.Name }); i >= 0 {
				merged[i] = t
			} else {
				merged = append(merged, t)
			}
		}
	}
	st.putLocked(root, remote, merged, at, url)
	return true
}

// setGen returns the generation of the set of the remote, or 0 when it has none.
func (st *remoteTagStore) setGen(root, remote string) uint64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.sets[root][remote].gen
}

// firstEntry is true only the first time for the repository: one automatic read for each repository in a session.
func (st *remoteTagStore) firstEntry(root string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.entered[root] {
		return false
	}
	if st.entered == nil {
		st.entered = map[string]bool{}
	}
	st.entered[root] = true
	return true
}

func (st *remoteTagStore) wasEntered(root string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.entered[root]
}

func (st *remoteTagStore) putLocked(root, remote string, tags []git.RemoteTag, at time.Time, url string) {
	if st.sets[root] == nil {
		st.sets[root] = map[string]remoteTagSet{}
	}
	st.gen++
	st.sets[root][remote] = remoteTagSet{tags: slices.Clone(tags), readAt: at, url: url, gen: st.gen}
}

// merge adds tags to the set of a remote, or replaces the tags that have the same name. It keeps the read time and records the generation of each added tag.
// A set that has another URL is dropped first.
func (st *remoteTagStore) merge(root, remote string, add []git.RemoteTag, url string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.sets[root] == nil {
		st.sets[root] = map[string]remoteTagSet{}
	}
	set := st.sets[root][remote]
	if set.url != url {
		set = remoteTagSet{}
	}
	tags := slices.Clone(set.tags)
	for _, t := range add {
		if i := slices.IndexFunc(tags, func(o git.RemoteTag) bool { return o.Name == t.Name }); i >= 0 {
			tags[i] = t
		} else {
			tags = append(tags, t)
		}
	}
	st.gen++
	pushed := maps.Clone(set.pushed)
	if pushed == nil {
		pushed = map[string]uint64{}
	}
	for _, t := range add {
		pushed[t.Name] = st.gen
	}
	st.sets[root][remote] = remoteTagSet{tags: tags, readAt: set.readAt, url: url, gen: st.gen, pushed: pushed}
}

// dropIf deletes the set only when it is still the one with this generation.
func (st *remoteTagStore) dropIf(root, remote string, gen uint64) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.sets[root][remote].gen != gen {
		return false
	}
	delete(st.sets[root], remote)
	return true
}

// forgetCommits drops the whole commit cache of the repository.
func (st *remoteTagStore) forgetCommits(root string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.commits, root)
	delete(st.absent, root)
}

// noteCommit records what git said of one commit. The next load reads the data of a commit that is there.
func (st *remoteTagStore) noteCommit(root, hash string, present bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.commits == nil {
		st.commits, st.absent = map[string]map[string]git.Commit{}, map[string]map[string]bool{}
	}
	if st.absent[root] == nil {
		st.absent[root] = map[string]bool{}
	}
	if present {
		delete(st.absent[root], hash)
		return
	}
	delete(st.commits[root], hash)
	st.absent[root][hash] = true
}

// forgetAbsent makes the next load ask again for the commits that were absent: a fetch can bring them.
func (st *remoteTagStore) forgetAbsent(root string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.absent, root)
}

// commitsFor returns the cached commits and the hashes that nothing is known about.
func (st *remoteTagStore) commitsFor(root string, hashes []string) (found map[string]git.Commit, unknown []string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	found = map[string]git.Commit{}
	seen := map[string]bool{}
	for _, h := range hashes {
		if seen[h] {
			continue
		}
		seen[h] = true
		if c, ok := st.commits[root][h]; ok {
			found[h] = c
		} else if !st.absent[root][h] {
			unknown = append(unknown, h)
		}
	}
	return found, unknown
}

func (st *remoteTagStore) rememberCommits(root string, asked []string, got map[string]git.Commit) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.commits == nil {
		st.commits, st.absent = map[string]map[string]git.Commit{}, map[string]map[string]bool{}
	}
	if st.commits[root] == nil {
		st.commits[root], st.absent[root] = map[string]git.Commit{}, map[string]bool{}
	}
	if st.absent[root] == nil {
		st.absent[root] = map[string]bool{}
	}
	for _, h := range asked {
		if c, ok := got[h]; ok {
			st.commits[root][h] = c
		} else {
			st.absent[root][h] = true
		}
	}
}

// capRemoteTags keeps the first remoteTagRowsLimit tags and says whether it cut the list.
func capRemoteTags(tags []git.RemoteTag) ([]git.RemoteTag, bool) {
	if len(tags) <= remoteTagRowsLimit {
		return tags, false
	}
	return tags[:remoteTagRowsLimit], true
}

func ignoredNote(n int) string { return "The read ignored " + plural(n, "tag name", "tag names") + "." }

func capNote(remote string) string {
	n := strconv.Itoa(remoteTagRowsLimit)
	return text.Clean(remote) + ": more than " + n + " tags, the table shows " + n + "."
}

// remoteTagItem is a tag of a remote with the commit data that the repository has. local is false when the commit is missing.
type remoteTagItem struct {
	remote string
	tag    git.RemoteTag
	commit git.Commit
	local  bool
}

// remoteTagID carries the kind, so that a local tag named like a remote row never shares its ID.
func remoteTagID(remote, name string) string { return "remotetag:" + remote + "\x1f" + name }

// readRemoteTagData adds the rows of the remote tags to the data of the tags table. It runs no git process when no remote tag is known.
// It drops a set only when a successful list of the remotes lacks it, or when a successful read of its fetch URL differs. A failed or cancelled check drops nothing.
func readRemoteTagData(ctx context.Context, repo *git.Repo, store *remoteTagStore, d *tableData) error {
	root := repo.Root()
	sets := store.snapshot(root)
	if len(sets) == 0 && !store.wasEntered(root) {
		return nil
	}
	names, err := repo.RemoteNames(ctx)
	listed := err == nil
	if !listed {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// The list only serves the remote rows: use the known sets and drop none.
		names = slices.Sorted(maps.Keys(sets))
	}
	for name, set := range sets {
		if !listed {
			break
		}
		stale := !slices.Contains(names, name)
		if !stale {
			url, err := fetchURLFor(ctx, repo, name)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			stale = err == nil && url != set.url
		}
		if stale {
			if store.dropIf(root, name, set.gen) {
				delete(sets, name)
			} else if now, ok := store.snapshot(root)[name]; ok {
				sets[name] = now
			}
		}
	}
	var hashes []string
	for _, name := range names {
		set, ok := sets[name]
		if !ok || set.readAt.IsZero() {
			d.remoteUnread = append(d.remoteUnread, name)
		}
		if !ok {
			continue
		}
		for _, t := range set.tags {
			d.remoteTags = append(d.remoteTags, remoteTagItem{remote: name, tag: t})
			hashes = append(hashes, t.Commit)
		}
		if !set.readAt.IsZero() && (d.remoteRead.IsZero() || set.readAt.Before(d.remoteRead)) {
			d.remoteRead = set.readAt
		}
	}
	commits, unknown := store.commitsFor(root, hashes)
	if len(unknown) > 0 {
		got, err := repo.CommitsByHash(ctx, unknown)
		if err != nil {
			return err
		}
		store.rememberCommits(root, unknown, got)
		maps.Copy(commits, got)
	}
	for i := range d.remoteTags {
		d.remoteTags[i].commit, d.remoteTags[i].local = commits[d.remoteTags[i].tag.Commit]
	}
	slices.SortStableFunc(d.remoteTags, func(x, y remoteTagItem) int {
		switch {
		case x.local && y.local:
			return y.commit.Time.Compare(x.commit.Time)
		case x.local:
			return -1
		case y.local:
			return 1
		}
		return 0
	})
	return nil
}

func remoteTagRow(it remoteTagItem, now time.Time) rowInfo {
	name := text.Clean(it.remote + "/" + it.tag.Name)
	short := it.tag.Commit[:min(7, len(it.tag.Commit))]
	var when, subject string
	if it.local {
		short, when, subject = it.commit.Short, age(now, it.commit.Time), text.Clean(it.commit.Subject)
	}
	return rowInfo{
		kind: rowRemoteTag, id: remoteTagID(it.remote, it.tag.Name), ref: it.tag.Commit, name: name, hash: it.tag.Commit, subject: subject,
		missing: !it.local, cells: []string{name, text.Clean(short), when, subject},
	}
}

// missingText is the warning for an action that needs the commit of a remote row. It is empty when the action can go on.
func (r *rowInfo) missingText() string {
	if r.kind == rowRemoteTag && r.missing {
		return missingCommitText(r.name)
	}
	return ""
}

func missingCommitText(name string) string {
	return "The commit of " + titleName(name) + " is not in the repository. Fetch the tag with git first."
}

// remoteCommitCheck is the answer of git for the commits that an action needs.
type remoteCommitCheck struct{ absent map[string]bool }

// remoteHashes lists the commits of remote rows that an action on the row r reads: the row itself and the mark, which the diff uses as base.
func (s *tableScreen) remoteHashes(r *rowInfo) []string {
	var out []string
	if r.kind == rowRemoteTag {
		out = append(out, r.hash)
	}
	if m := s.app.tables.mark; m.set() && strings.HasPrefix(m.id, "remotetag:") && !slices.Contains(out, m.ref) {
		out = append(out, m.ref)
	}
	return out
}

// afterCommitCheck runs act when git has the commits that the action needs. The cache of the table is not trusted: a commit can come or go outside g9t.
func (s *tableScreen) afterCommitCheck(a *Model, r *rowInfo, act func(a *Model) tea.Cmd) tea.Cmd {
	hashes := s.remoteHashes(r)
	if len(hashes) == 0 {
		return act(a)
	}
	s.afterCheck, s.checkRow, s.checkMark = act, *r, a.tables.mark
	repo, store := a.repo, a.tagStore()
	return load(a, s.key("commit"), func(ctx context.Context) (remoteCommitCheck, error) {
		res := remoteCommitCheck{absent: map[string]bool{}}
		for _, h := range hashes {
			ok, err := repo.CommitExists(ctx, h)
			if err != nil {
				return res, err
			}
			store.noteCommit(repo.Root(), h, ok)
			res.absent[h] = !ok
		}
		return res, nil
	})
}

func (s *tableScreen) onCommitCheck(a *Model, m loaded[remoteCommitCheck]) tea.Cmd {
	act, row, mark := s.afterCheck, s.checkRow, s.checkMark
	s.afterCheck = nil
	if m.err != nil {
		return a.warn("Commit: " + firstLine(m.err))
	}
	var refresh tea.Cmd
	if row.kind == rowRemoteTag && row.missing != m.value.absent[row.hash] {
		refresh = s.refresh(a, refreshRefs)
	}
	switch {
	case m.value.absent[row.hash] && row.kind == rowRemoteTag:
		return tea.Batch(a.warn(missingCommitText(row.name)), refresh)
	case m.value.absent[mark.ref]:
		return tea.Batch(a.warn(missingCommitText(mark.label)), refresh)
	case act == nil:
		return refresh
	}
	return tea.Batch(act(a), refresh)
}

func remoteTagRefusal(r *rowInfo) string {
	return titleName(r.name) + " is a tag of a remote. g9t does not change it."
}

func hasRemoteRow(rows []*rowInfo) bool {
	return slices.ContainsFunc(rows, func(r *rowInfo) bool { return r.kind == rowRemoteTag })
}

// tagReadFlow reads the tags of each remote after the fetch, one remote after the other, each in its own action that the user can stop.
type tagReadFlow struct {
	repo     *git.Repo
	store    *remoteTagStore
	todo     []string
	namesErr error
	fetched  string
	done     []string
	failed   []tagReadFailure
	skipped  int
	capped   []string
}

type tagReadFailure struct {
	remote, reason, full string
	refusal              bool
}

func newTagReadFailure(remote string, err error) tagReadFailure {
	f := tagReadFailure{remote: text.Clean(remote), full: text.CleanKeepNewlines(errorText(err))}
	if t := refusalOf(err); t != "" {
		f.reason, f.refusal = firstTextLine(t), true
	} else {
		f.reason = firstTextLine(firstLine(err))
	}
	return f
}

func errorText(err error) string {
	if ge, ok := err.(*git.Error); ok {
		if s := strings.TrimSpace(ge.Stderr); s != "" {
			return s
		}
	}
	return err.Error()
}

func (f *tagReadFlow) next(a *Model) tea.Cmd {
	if f.namesErr != nil {
		return a.warn("Fetched, but the remotes did not load: " + firstTextLine(f.namesErr.Error()))
	}
	if len(f.todo) == 0 {
		return f.finish(a)
	}
	remote := f.todo[0]
	f.todo = f.todo[1:]
	root, at := f.repo.Root(), a.now()
	return a.startOp(op{
		label:   "Reading the tags of " + text.Clean(remote),
		refresh: refreshRefs,
		run: func(ctx context.Context) (string, error) {
			url, err := f.repo.FetchURL(ctx, remote)
			var tags []git.RemoteTag
			var skipped int
			if err == nil {
				tags, skipped, err = f.repo.RemoteTags(ctx, remote)
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			f.store.forgetAbsent(root)
			switch {
			case err != nil:
				f.failed = append(f.failed, newTagReadFailure(remote, err))
			default:
				tags, cut := capRemoteTags(tags)
				if cut {
					f.capped = append(f.capped, remote)
				}
				f.store.put(root, remote, tags, at, url)
				f.done = append(f.done, text.Clean(remote))
				f.skipped += skipped
			}
			return "", nil
		},
		success:   func(a *Model, _ string) tea.Cmd { return f.next(a) },
		endOnStop: len(f.todo) > 0,
		stopText: func(error) string {
			text := "stopped"
			if len(f.failed) > 0 {
				names := make([]string, len(f.failed))
				for i, x := range f.failed {
					names[i] = x.remote
				}
				text = joinNote(text, strings.Join(names, ", ")+" failed.")
			}
			if len(f.done) > 0 {
				text = joinNote(text, remoteTagStopRows)
			}
			for _, c := range f.capped {
				text = joinNote(text, capNote(c))
			}
			if f.skipped > 0 {
				text = joinNote(text, ignoredNote(f.skipped))
			}
			return text
		},
	})
}

// withFetch puts the fetch summary before the result when the message row has the width. Else the result alone shows.
func (f *tagReadFlow) withFetch(a *Model, result string) string {
	if f.fetched == "" || f.fetched == fetchDoneText {
		return result
	}
	if joined := joinNote(f.fetched, result); ansi.StringWidth(joined) <= a.width {
		return joined
	}
	return result
}

func (f *tagReadFlow) finish(a *Model) tea.Cmd {
	if len(f.done)+len(f.failed) == 0 {
		return a.info(f.fetched)
	}
	var notes []string
	for _, r := range f.capped {
		notes = append(notes, capNote(r))
	}
	if f.skipped > 0 {
		notes = append(notes, ignoredNote(f.skipped))
	}
	note := strings.Join(notes, " ")
	if len(f.failed) == 0 {
		return a.info(f.withFetch(a, joinNote("Read the tags of "+strings.Join(f.done, ", "), note)))
	}
	var lines, view []string
	allRefused := true
	for _, x := range f.failed {
		lines = append(lines, x.remote+" failed: "+x.reason)
		view = append(view, x.remote+":", x.full)
		allRefused = allRefused && x.refusal
	}
	summary := lines[0]
	for _, l := range lines[1:] {
		summary = joinNote(summary, l)
	}
	if len(f.done) > 0 {
		return a.warn(f.withFetch(a, joinNote(joinNote("Read the tags of "+strings.Join(f.done, ", "), summary), note)))
	}
	summary = joinNote(summary, note)
	if allRefused {
		return a.warn("Read the tags: " + summary)
	}
	return a.opFailed("Read the tags", &opFailure{summary: summary, view: strings.Join(view, "\n")})
}

// remoteTagRowsLimit is the most rows that g9t keeps for one remote. It is a variable for the tests.
var remoteTagRowsLimit = 10000

// fetchURLFor is a variable for the tests.
var fetchURLFor = func(ctx context.Context, repo *git.Repo, name string) (string, error) {
	return repo.FetchURL(ctx, name)
}
