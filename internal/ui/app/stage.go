package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/diffview"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

var errFileChanged = git.ErrFileChanged

const fileChangedText = "The file changed. Try again."

func diffMark(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

const maxListedFiles = 5

type stageKind int

const (
	doStage stageKind = iota
	doUnstage
	doDiscard
)

func (k stageKind) label() string {
	return [...]string{"Stage", "Unstage", "Discard"}[k]
}

func (k stageKind) past() string {
	return [...]string{"Staged", "Unstaged", "Discarded"}[k]
}

func stageKindOf(act keys.Action) stageKind {
	switch act {
	case keys.Unstage, keys.UnstageBack:
		return doUnstage
	case keys.Discard:
		return doDiscard
	}
	return doStage
}

func isBackKey(act keys.Action) bool { return act == keys.StageBack || act == keys.UnstageBack }

// stageTarget is what an action changes: files of the tree, or a patch.
type stageTarget struct {
	paths   []string
	object  string
	patch   string
	preview []string
	check   func(ctx context.Context) error
	after   *changeGoal
	// back is true for S and U: the files that stay go before the acted files, and the cursor goes backward.
	back bool
	// done is the success message, when it is not the verb and the object.
	done string
	// revert is set for a discard of staged lines: they leave the index and the working tree.
	revert *diff.Revert
}

// discardPrep is the data of a discard confirmation. A load command reads it.
type discardPrep struct {
	target stageTarget
	info   git.DiscardInfo
}

// inStagedView tells that the screen shows HEAD against the index, the one pair outside the changes screen where C works.
func (s *diffScreen) inStagedView() bool {
	p := s.pair
	return p.Kind == git.PairSides && p.Base.Kind == git.SideRef && p.Base.Ref == "HEAD" && p.Compare.Kind == git.SideIndex
}

func stageRefusal(k stageKind) string {
	return k.label() + " works in the changes view (:diff)"
}

func (s *diffScreen) stageKey(a *Model, act keys.Action) tea.Cmd {
	k := stageKindOf(act)
	if !s.inChanges() {
		return a.warn(stageRefusal(k))
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	return s.changesKey(a, k, isBackKey(act))
}

func (s *diffScreen) conflictOrNested(k stageKind, t stageTarget) string {
	if k != doDiscard {
		return ""
	}
	for _, p := range t.preview {
		c, _ := s.changeFor(p)
		switch {
		case c.Status == 'U':
			return "No discard of a file with a merge conflict"
		case strings.HasSuffix(c.Path, "/"):
			return "No discard of a nested repository"
		}
	}
	return ""
}

// cursorHunk returns the hunk whose changed lines or context lines hold the cursor line.
func (s *diffScreen) cursorHunk(a *Model) (int, bool) {
	idx, ok := s.dv.CursorLine()
	if !ok {
		return 0, false
	}
	return hunkAt(s.dv.File(), idx, a.cfg.Diff.Context)
}

// hunkAt gives the hunk with the line at idx in its changed lines or in the ctx lines around them. A gap line ends the context.
func hunkAt(f diff.File, idx, ctx int) (int, bool) {
	if idx < 0 || idx >= len(f.Lines) || f.Lines[idx].Kind == diff.Gap {
		return 0, false
	}
	if h, ok := diff.HunkAt(f, idx); ok {
		return h, true
	}
	best, bestDist := -1, ctx+1
	for i, h := range f.Hunks {
		d := 0
		lo, hi := idx, idx
		switch {
		case idx < h.Start:
			d, hi = h.Start-idx, h.Start
		case idx >= h.End:
			d, lo = idx-h.End+1, h.End-1
		}
		if d > ctx || d >= bestDist {
			continue
		}
		if slices.ContainsFunc(f.Lines[lo:hi+1], func(l diff.Line) bool { return l.Kind == diff.Gap }) {
			continue
		}
		best, bestDist = i, d
	}
	return best, best >= 0
}

// shownLines gives the line numbers that the user sees: the compare side, or the base side when the range only removes lines.
func shownLines(f diff.File, r diff.Range) (start, end int, ok bool) {
	for _, l := range f.Lines[r.Start:r.End] {
		if l.New > 0 {
			return diff.CompareRange(f, r)
		}
	}
	for _, l := range f.Lines[r.Start:r.End] {
		if l.Old == 0 {
			continue
		}
		if start == 0 {
			start = l.Old
		}
		end = l.Old
	}
	return start, end, start > 0
}

func (s *diffScreen) firstLine(f diff.File, r diff.Range) int {
	start, _, _ := shownLines(f, r)
	return start
}

func (s *diffScreen) linesText(f diff.File, r diff.Range) string {
	start, end, ok := shownLines(f, r)
	switch {
	case !ok:
		return "the selected lines"
	case start == end:
		return "line " + strconv.Itoa(start)
	}
	return "lines " + strconv.Itoa(start) + "-" + strconv.Itoa(end)
}

func (s *diffScreen) stageRun(a *Model, k stageKind, t stageTarget) tea.Cmd {
	if w := s.conflictOrNested(k, t); w != "" {
		return a.warn(w)
	}
	if k == doDiscard {
		return s.discardPrepare(a, t)
	}
	return s.changesBegin(a, k, t, git.DiscardInfo{})
}

func (s *diffScreen) launch(a *Model, o op, pin diffview.Side) tea.Cmd {
	s.after = nil
	s.endSelection()
	s.settling = true
	s.pin = pin
	return a.startOp(o)
}

// anchor returns the target of the last stage, but only for the refresh that this stage started.
func (s *diffScreen) anchor() *changeGoal {
	if n := s.after; n != nil && s.chain >= n.seq {
		return n
	}
	return nil
}

// dropAnchor ends the cursor move of the last stage. A key or a mouse input of the user wins over it.
func (a *Model) dropAnchor() {
	if s, ok := a.top().(*diffScreen); ok && a.input == nil {
		a.userSeq++
		s.after = nil
	}
}

func (s *diffScreen) endSelection() {
	s.tr.ClearSelection()
	s.dv.ClearSelection()
}

// stagedStopText tells the state of a discard that the user stopped between its two writes.
func stagedStopText(err error) string {
	if errors.Is(err, git.ErrWorktreeOnly) {
		return err.Error()
	}
	return "stopped"
}

func (s *diffScreen) stageOp(a *Model, k stageKind, t stageTarget, info git.DiscardInfo) op {
	repo := a.repo
	seen := a.userSeq
	o := op{
		label:    k.label(),
		refresh:  refreshStatus,
		queue:    true,
		stopText: stagedStopText,
		success: func(a *Model, _ string) tea.Cmd {
			if a.userSeq == seen {
				s.after = t.after
			}
			if s.after != nil {
				s.after.seq = a.opSeq
			}
			if t.done != "" {
				return a.info(t.done)
			}
			return a.info(k.past() + " " + t.object)
		},
	}
	var write func(ctx context.Context) (string, error)
	switch {
	case t.revert != nil:
		write = func(ctx context.Context) (string, error) { return repo.DiscardStaged(ctx, *t.revert) }
	case t.patch != "":
		cached, reverse := k != doDiscard, k != doStage
		write = func(ctx context.Context) (string, error) { return repo.ApplyPatch(ctx, t.patch, cached, reverse) }
	case k == doStage:
		write = func(ctx context.Context) (string, error) { return repo.Stage(ctx, t.paths) }
	case k == doUnstage:
		write = func(ctx context.Context) (string, error) { return repo.Unstage(ctx, t.paths) }
	default:
		write = func(ctx context.Context) (string, error) { return repo.DiscardFiles(ctx, info) }
	}
	o.run = func(ctx context.Context) (string, error) {
		if t.check != nil {
			if err := t.check(ctx); err != nil {
				return "", err
			}
		}
		return write(ctx)
	}
	return o
}

func (s *diffScreen) keyDiscard() string { return s.key("discard") }

func (s *diffScreen) discardPrepare(a *Model, t stageTarget) tea.Cmd {
	if t.patch != "" {
		a.confirmDiscard(s, t, git.DiscardInfo{})
		return nil
	}
	repo := a.repo
	return load(a, s.keyDiscard(), func(ctx context.Context) (discardPrep, error) {
		info, err := repo.DiscardInfo(ctx, t.paths)
		return discardPrep{target: t, info: info}, err
	})
}

func (s *diffScreen) onDiscardPrep(a *Model, m loaded[discardPrep]) tea.Cmd {
	if m.err != nil {
		return a.warn(plainError(m.err))
	}
	if a.top() != screen(s) {
		return nil
	}
	if a.input != nil {
		return a.cancelledByInput("Discard")
	}
	if a.opBusy() {
		return nil
	}
	a.confirmDiscard(s, m.value.target, m.value.info)
	return nil
}

func (a *Model) confirmDiscard(s *diffScreen, t stageTarget, info git.DiscardInfo) {
	yes := func() tea.Cmd { return s.changesBegin(a, doDiscard, t, info) }
	switch {
	case t.revert != nil:
		lines := append(patchConfirmLines(s, t), "These lines leave the index and the working tree.")
		a.askConfirm("Discard staged lines?", lines, "Discard", yes)
		return
	case t.patch != "":
		a.askConfirm("Discard?", patchConfirmLines(s, t), "Discard", yes)
		return
	}
	head, files := discardLines(t.object, info)
	a.askBox(overlay.NewConfirmList(a.th, "Discard?", head, files, nil, maxListedFiles).WithLabels("Discard", cancelLabel), yes)
}

func patchConfirmLines(s *diffScreen, t stageTarget) []string {
	added, removed := patchCounts(t.patch)
	return []string{
		s.path,
		t.object,
		countOf(added, "added line") + ", " + countOf(removed, "removed line"),
	}
}

func patchCounts(patch string) (added, removed int) {
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "+++ "), strings.HasPrefix(l, "--- "):
		case strings.HasPrefix(l, "+"):
			added++
		case strings.HasPrefix(l, "-"):
			removed++
		}
	}
	return added, removed
}

// discardLines gives the fixed lines of the discard confirmation and the names of the untracked files.
func discardLines(object string, info git.DiscardInfo) (head, files []string) {
	head = []string{object}
	switch {
	case info.ChangedLines > 0 && len(info.Tracked) > 1:
		head = append(head, countOf(info.ChangedLines, "changed line")+" in "+strconv.Itoa(len(info.Tracked))+" files")
	case info.ChangedLines > 0:
		head = append(head, countOf(info.ChangedLines, "changed line"))
	case len(info.Tracked) > 1:
		head = append(head, countOf(len(info.Tracked), "file"))
	}
	if n := len(info.Untracked); n > 0 {
		head = append(head, countOf(n, "untracked file")+" will be deleted")
		for _, f := range info.Untracked {
			files = append(files, "  "+f)
		}
	}
	return head, files
}

func countOf(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// rememberNeighbors keeps the files that the tree can show next when the acted files leave the view: first the ones after them, then the ones before.
// For S and U the order is the other way, and the cursor lands on the last hunk of a file before them.
func (s *diffScreen) rememberNeighbors(t stageTarget) {
	files := s.tr.Files()
	pivot := -1
	for i, f := range files {
		if slices.Contains(t.preview, f) {
			pivot = i
			break
		}
	}
	s.neighbors, s.neighborsBefore = nil, nil
	if pivot < 0 {
		return
	}
	var after, before []string
	for _, f := range files[pivot+1:] {
		if !slices.Contains(t.preview, f) {
			after = append(after, f)
		}
	}
	for i := pivot - 1; i >= 0; i-- {
		if !slices.Contains(t.preview, files[i]) {
			before = append(before, files[i])
		}
	}
	if t.back {
		s.neighbors, s.neighborsBefore = append(before, after...), before
		return
	}
	s.neighbors = append(after, before...)
}

// takeNeighbors returns the remembered files once the action has ended and no newer refresh waits. In a tree it also moves the cursor to the first listed one.
func (s *diffScreen) takeNeighbors(a *Model) []string {
	if len(s.neighbors) == 0 || a.op != nil || s.dirty {
		return nil
	}
	list, acted := s.neighbors, s.acted
	s.neighbors, s.acted = nil, nil
	if !s.bodyFocused && !slices.ContainsFunc(acted, s.hasChange) {
		if p := s.firstListed(list); p != "" {
			s.tr.MoveTo(p)
		}
	}
	return list
}

// firstListed returns the first file of the list that the view still lists, else the first changed file.
func (s *diffScreen) firstListed(list []string) string {
	for _, p := range list {
		if s.hasChange(p) {
			return p
		}
	}
	return s.firstChanged()
}
