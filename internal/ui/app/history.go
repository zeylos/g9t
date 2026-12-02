package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

const (
	noExecutableText = "g9t cannot find its own program file"
	rewordManyText   = "Reword works on one commit"
	emptyTextText    = "The commit text is empty"
)

// rewriteState keeps the text of the last failed reword. The next reword of the same commit offers it once.
type rewriteState struct {
	draftHash string
	draftText string
}

type rewriteRequest struct {
	kind   git.RebaseKind
	hashes []string
	labels []string
	branch string
	short  string
	index  int
}

// historyCheck is the result of the check command that precedes a reset of authors or a reword.
type historyCheck struct {
	req   rewriteRequest
	info  git.RebaseInfo
	body  string
	ident string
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
	case kind == git.RebaseReword && len(rows) > 1:
		return a.warn(rewordManyText)
	}
	req := rewriteRequest{kind: kind, short: cur.name, index: s.index[cur.id], branch: s.data.head.Branch}
	for _, r := range rows {
		req.hashes = append(req.hashes, r.hash)
		req.labels = append(req.labels, commitLabel(r.commit))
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
			res.body, err = repo.CommitBody(ctx, info.Oldest)
			return res, err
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
	case errors.Is(err, git.ErrRewordMany):
		return rewordManyText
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
			return repo.RebaseRun(ctx, info, "", editor)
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

func (s *tableScreen) openReword(a *Model, c historyCheck) tea.Cmd {
	info, req := c.info, c.req
	original := c.body
	initial := original
	st := &a.rewrites
	restored := st.draftHash == info.Oldest
	if restored {
		initial = st.draftText
	}
	opened := a.openTextBox("Reword "+req.short, initial, func(text string) tea.Cmd {
		switch {
		case strings.TrimSpace(text) == "":
			return a.boxRefuse(emptyTextText)
		case strings.TrimSpace(text) == strings.TrimSpace(original):
			return a.info("No change")
		}
		return s.confirmReword(a, c, text)
	})
	if opened && restored {
		*st = rewriteState{}
	}
	return nil
}

// confirmReword puts the confirmation over the text box. An answer of no shows the box again with its text.
func (s *tableScreen) confirmReword(a *Model, c historyCheck, text string) tea.Cmd {
	info, req := c.info, c.req
	tb := a.textBox()
	tb.refused = true
	tail := []string{rewrittenLine(info.Rewritten)}
	if info.OnUpstream {
		tail = append(tail, upstreamWarning)
	}
	editor := sequenceEditor(a.executable)
	repo := a.repo
	o := op{
		label:   "Reword",
		refresh: refreshFull,
		summary: rebaseSummary,
		note:    rebaseAbortNote,
		run: func(ctx context.Context) (string, error) {
			return repo.RebaseRun(ctx, info, text, editor)
		},
		success: func(a *Model, _ string) tea.Cmd {
			s.placeAt = req.index + 1
			a.rewrites = rewriteState{}
			return a.info("Reworded " + req.short)
		},
	}
	box := overlay.NewConfirmList(a.th, "Reword?", rewriteHead(req, info), rewriteItems(req), tail, maxListedCommits).WithLabels("Reword", cancelLabel)
	if !box.FitsAll(a.dialogW(), a.geo.bodyH) {
		return a.warn(tooSmallDialog)
	}
	a.input = &confirmState{
		c: box,
		yes: func() tea.Cmd {
			a.rewrites = rewriteState{draftHash: info.Oldest, draftText: text}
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
