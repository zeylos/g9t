package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

const (
	noExecutableText = "g9t cannot find its own program file"
	emptyTextText    = "The commit text is empty"
)

// rewriteState keeps the texts of the last failed reword, by commit hash. The next reword of a commit offers its text once.
type rewriteState struct {
	drafts map[string]string
}

type rewriteRequest struct {
	kind   git.RebaseKind
	hashes []string
	labels []string
	shorts []string
	branch string
	short  string
	index  int
}

// historyCheck is the result of the check command that precedes a reset of authors or a reword.
type historyCheck struct {
	req    rewriteRequest
	info   git.RebaseInfo
	bodies []string // the text of each commit of info.Selected
	ident  string
}

// showsHead reports whether a commit table of ref shows the history of HEAD.
func showsHead(ref string, h git.Head) bool {
	if ref == "" || ref == "HEAD" {
		return true
	}
	return !h.Detached && h.Branch != "" && (ref == h.Branch || ref == "refs/heads/"+h.Branch)
}

// pushState tells which commits of the table the upstream has. A zero value means that nothing is known.
type pushState struct {
	upstream bool
	unpushed map[string]bool
}

func (p pushState) pushed(hash string) bool { return p.upstream && !p.unpushed[hash] }

// rowsRef is the ref that the rows of a commit table are read for. The table of HEAD reads the hash that the push state also uses, so that a new commit cannot make the two reads differ.
func rowsRef(ref, exclude string, h git.Head) string {
	if exclude == "" && h.Hash != "" && showsHead(ref, h) {
		return h.Hash
	}
	return ref
}

// readPushState ignores a failure: the colour is only a hint, and no hash is green when the read fails.
func readPushState(ctx context.Context, repo *git.Repo, signs bool, head string, rows int) pushState {
	if !signs || rows <= 0 {
		return pushState{}
	}
	set, upstream, err := repo.PushState(ctx, head, rows)
	if err != nil || !upstream {
		return pushState{}
	}
	return pushState{upstream: true, unpushed: set}
}

func quoteShell(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func sequenceEditor(exe string) func(prepared string) string {
	return func(prepared string) string {
		return quoteShell(exe) + " sequence-editor " + quoteShell(prepared)
	}
}

// authorIdent returns the name and the email that git sets for a new author, or "" when git has none.
func authorIdent(ctx context.Context, repo *git.Repo) string {
	name, email, err := repo.AuthorIdent(ctx)
	if err != nil {
		return ""
	}
	return name + " <" + email + ">"
}

func (s *tableScreen) startRewrite(a *Model, kind git.RebaseKind) tea.Cmd {
	if s.kind != kindCommits {
		return nil
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	if !s.data.signs {
		return a.warn(rewriteScope(kind))
	}
	cur, ok := s.cursorInfo()
	if !ok {
		return nil
	}
	rows := s.selectedInfos()
	if len(rows) == 0 {
		return nil
	}
	switch {
	case a.executable == "":
		return a.warn(noExecutableText)
	}
	req := rewriteRequest{kind: kind, short: cur.name, index: s.index[cur.id], branch: s.data.head.Branch}
	for _, r := range rows {
		req.hashes = append(req.hashes, r.hash)
		req.labels = append(req.labels, commitLabel(r.commit))
		req.shorts = append(req.shorts, r.commit.Short)
	}
	repo := a.repo
	return load(a, s.key("history"), func(ctx context.Context) (historyCheck, error) {
		res := historyCheck{req: req}
		info, err := repo.RebaseCheck(ctx, kind, req.hashes)
		if err != nil {
			return res, err
		}
		res.info = info
		if kind == git.RebaseReword {
			for _, h := range info.Selected {
				body, err := repo.CommitBody(ctx, h)
				if err != nil {
					return res, err
				}
				res.bodies = append(res.bodies, body)
			}
			return res, nil
		}
		res.ident = authorIdent(ctx, repo)
		return res, nil
	})
}

func rewriteScope(kind git.RebaseKind) string {
	name := "Reset authors"
	if kind == git.RebaseReword {
		name = "Reword"
	}
	return name + " works in the commit table of the current branch (:commits)"
}

// rewriteHead names the branch. The confirmation shows it before the commits.
func rewriteHead(req rewriteRequest, info git.RebaseInfo) []string {
	branch := req.branch
	if b := strings.TrimPrefix(info.Branch, "refs/heads/"); b != "" {
		branch = b
	}
	if branch == "" {
		branch = "HEAD"
	}
	return []string{"Branch: " + branch}
}

// rewriteItems gives one line for each selected commit.
func rewriteItems(req rewriteRequest) []string {
	items := make([]string, len(req.labels))
	for i, l := range req.labels {
		items[i] = "  " + l
	}
	return items
}

func refusalText(err error) string {
	if t := refusalOf(err); t != "" {
		return t
	}
	switch {
	case errors.Is(err, git.ErrNoCommitSelected):
		return "No commit is selected"
	case errors.Is(err, git.ErrMergeInRange):
		return "The range has a merge commit"
	case errors.Is(err, git.ErrUnknownCommit):
		return "The commit is unknown"
	}
	return "History: " + firstLine(err)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

const maxListedCommits = 5

const upstreamWarning = "Some of these commits are on the upstream. A normal push will fail."

func (s *tableScreen) onHistoryCheck(a *Model, m loaded[historyCheck]) tea.Cmd {
	if a.top() != screen(s) {
		return nil
	}
	flow := "Reset authors"
	if m.value.req.kind == git.RebaseReword {
		flow = "Reword"
	}
	if a.input != nil {
		return a.cancelledByInput(flow)
	}
	if m.err != nil {
		return a.warn(refusalText(m.err))
	}
	if m.value.req.kind == git.RebaseReword {
		return s.openReword(a, m.value)
	}
	return s.confirmReset(a, m.value)
}

func (s *tableScreen) confirmReset(a *Model, c historyCheck) tea.Cmd {
	info, req := c.info, c.req
	tail := []string{
		plural(len(info.Selected), "selected commit", "selected commits"),
		rewrittenLine(info.Rewritten),
	}
	if c.ident != "" {
		tail = append(tail, "The author becomes "+c.ident)
	}
	if info.OnUpstream {
		tail = append(tail, upstreamWarning)
	}
	box := overlay.NewConfirmList(a.th, "Reset authors?", rewriteHead(req, info), rewriteItems(req), tail, maxListedCommits).WithLabels("Reset authors", cancelLabel)
	editor := sequenceEditor(a.executable)
	repo := a.repo
	a.confirmOpBox(box, op{
		label:   "Reset authors",
		refresh: refreshFull,
		summary: rebaseSummary,
		note:    rebaseAbortNote,
		run: func(ctx context.Context) (string, error) {
			return repo.RebaseRun(ctx, info, nil, editor)
		},
		success: func(a *Model, _ string) tea.Cmd {
			s.placeAt = req.index + 1
			return a.info("Reset the authors of " + plural(len(info.Selected), "commit", "commits"))
		},
	})
	return nil
}

const rebaseAbortNote = "g9t aborted the rebase. The repository is as before."

// rebaseSummary gives the cause of a failed rebase. The git layer puts the cause in the error text.
func rebaseSummary(_ string, err error) string {
	var ge *git.Error
	if errors.As(err, &ge) {
		return ge.FirstLine()
	}
	return firstLineOf(err.Error())
}

func rewrittenLine(n int) string {
	if n == 1 {
		return "1 commit gets a new hash"
	}
	return fmt.Sprintf("%d commits get a new hash", n)
}

func (r rewriteRequest) indexOf(hash string) int {
	for i, h := range r.hashes {
		if h == hash {
			return i
		}
	}
	return -1
}

func (s *tableScreen) openReword(a *Model, c historyCheck) tea.Cmd {
	return s.openRewordAt(a, c, 0, nil)
}

// openRewordAt opens the box of the commit at position pos of info.Selected. texts has the changed texts of the earlier boxes.
func (s *tableScreen) openRewordAt(a *Model, c historyCheck, pos int, texts map[string]string) tea.Cmd {
	info, req := c.info, c.req
	hash, original := info.Selected[pos], c.bodies[pos]
	short := req.shorts[req.indexOf(hash)]
	title := "Reword " + short
	if n := len(info.Selected); n > 1 {
		title += fmt.Sprintf(" (%d of %d)", pos+1, n)
	}
	initial := original
	draft, restored := a.rewrites.drafts[hash]
	if restored {
		initial = draft
	}
	opened := a.openTextBox(title, initial, func(text string) tea.Cmd {
		if strings.TrimSpace(text) == "" {
			return a.boxRefuse(emptyTextText)
		}
		next := maps.Clone(texts)
		if next == nil {
			next = map[string]string{}
		}
		if strings.TrimSpace(text) == strings.TrimSpace(original) {
			delete(next, hash)
		} else {
			next[hash] = text
		}
		switch {
		case pos+1 < len(info.Selected):
			a.textBox().refused = true
			a.closeInput()
			return s.openRewordAt(a, c, pos+1, next)
		case len(next) == 0:
			return a.info("No change")
		}
		return s.confirmReword(a, c, next)
	})
	if opened {
		a.textBox().askClose = len(texts) > 0
		if restored {
			delete(a.rewrites.drafts, hash)
		}
	}
	return nil
}

// rewordedFrom counts the commits from the oldest one with a new text to HEAD.
func rewordedFrom(info git.RebaseInfo, texts map[string]string) int {
	for i, h := range info.Range {
		if _, ok := texts[h]; ok {
			return len(info.Range) - i
		}
	}
	return 0
}

// confirmReword puts the confirmation over the text box. An answer of no shows the box again with its text.
func (s *tableScreen) confirmReword(a *Model, c historyCheck, texts map[string]string) tea.Cmd {
	info, req := c.info, c.req
	tb := a.textBox()
	tb.refused = true
	var changed, items []string
	for _, h := range info.Selected {
		if _, ok := texts[h]; ok {
			changed = append(changed, h)
			items = append(items, "  "+req.labels[req.indexOf(h)])
		}
	}
	from := rewordedFrom(info, texts)
	tail := []string{rewrittenLine(from)}
	if info.OnUpstream && from > info.NotOnUpstream {
		tail = append(tail, upstreamWarning)
	}
	title := "Reword?"
	if len(changed) > 1 {
		title = fmt.Sprintf("Reword %d commits?", len(changed))
	}
	editor := sequenceEditor(a.executable)
	repo := a.repo
	o := op{
		label:   "Reword",
		refresh: refreshFull,
		summary: rebaseSummary,
		note:    rebaseAbortNote,
		run: func(ctx context.Context) (string, error) {
			return repo.RebaseRun(ctx, info, texts, editor)
		},
		success: func(a *Model, _ string) tea.Cmd {
			s.placeAt = req.index + 1
			a.rewrites = rewriteState{}
			if len(changed) == 1 {
				return a.info("Reworded " + req.shorts[req.indexOf(changed[0])])
			}
			return a.info("Reworded " + plural(len(changed), "commit", "commits"))
		},
	}
	box := overlay.NewConfirmList(a.th, title, rewriteHead(req, info), items, tail, maxListedCommits).WithLabels("Reword", cancelLabel)
	if !box.FitsAll(a.dialogW(), a.geo.bodyH) {
		return a.warn(tooSmallDialog)
	}
	a.input = &confirmState{
		c: box,
		yes: func() tea.Cmd {
			a.rewrites = rewriteState{drafts: texts}
			return a.startOp(o)
		},
		prev:   tb,
		opened: a.now(),
	}
	return nil
}

func (s *tableScreen) placeCursor() {
	s.tb.ClearSelection()
	i := min(s.placeAt-1, len(s.rows)-1)
	s.placeAt = 0
	if i >= 0 {
		s.tb.SelectID(s.rows[i].id)
	}
}
