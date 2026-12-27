package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/diffview"
)

const cardRefusal = "Not available on a comment card"

// goalEdge tells which hunk of the goal file the cursor takes when the goal has no row.
type goalEdge uint8

const (
	edgeNone goalEdge = iota
	edgeFirst
	edgeLast
)

// changeGoal is where the cursor goes after an action of the changes screen.
type changeGoal struct {
	path string
	// seq is the number of the action that set the goal. Only the refresh that this action started uses the goal.
	seq uint64
	// row names the row in the file. A row that is not a changed row is not a landing, unless exact is true.
	row   *diff.RowRef
	exact bool
	// edge is used when row is nil: the first or the last hunk that has a useful row for takes.
	edge  goalEdge
	takes func(diff.Stage) bool
	// kind and back name the key. They are set with repair, which tells that row was a useful row when the goal was chosen.
	kind   stageKind
	back   bool
	repair bool
}

func takesOf(k stageKind) func(diff.Stage) bool {
	if k == doUnstage {
		return func(s diff.Stage) bool { return s == diff.Staged || s == diff.IndexOnly }
	}
	return func(s diff.Stage) bool { return s == diff.Unstaged || s == diff.IndexOnly }
}

func nothingText(k stageKind, what string) string {
	return "Nothing to " + strings.ToLower(k.label()) + " in " + what
}

// changesKey runs s, S, u, U and <C-x> in the changes screen. The caller has checked that no action runs.
func (s *diffScreen) changesKey(a *Model, k stageKind, back bool) tea.Cmd {
	if !s.bodyFocused {
		return s.changesTree(a, k)
	}
	if s.fileBusy || s.refreshing {
		return a.warn(viewLoadingText)
	}
	if s.onCard() {
		return a.warn(cardRefusal)
	}
	if !s.hasFile {
		return a.warn(noChanges)
	}
	if s.merged != nil && len(s.dv.File().Lines) > 0 {
		return s.changesLines(a, k, back)
	}
	return s.changesFile(a, k, back)
}

func (s *diffScreen) changesRange(a *Model, f diff.File) (r diff.Range, selected, ok bool) {
	if rng, has := s.dv.Selection(); s.dv.HasSelection() && has {
		return rng, true, true
	}
	h, found := s.cursorHunk(a)
	if !found {
		return diff.Range{}, false, false
	}
	return diff.Range{Start: f.Hunks[h].Start, End: f.Hunks[h].End}, false, true
}

const noWorktreeFileText = "No patch for these lines: the file is not in the working tree"

func changesPatch(m *diff.Merged, k stageKind, r diff.Range) (string, int, error) {
	switch k {
	case doUnstage:
		return m.UnstagePatch(r)
	case doDiscard:
		return m.DiscardPatch(r)
	}
	return m.StagePatch(r)
}

// stagedOnly tells that r has at least one staged row and no unstaged or index only row. A discard of such a range is the level 2 discard.
func stagedOnly(f diff.File, r diff.Range) bool {
	r.Start, r.End = max(r.Start, 0), min(r.End, len(f.Lines))
	found := false
	for i := r.Start; i < r.End; i++ {
		switch f.Lines[i].Stage {
		case diff.Unstaged, diff.IndexOnly:
			return false
		case diff.Staged:
			found = true
		}
	}
	return found
}

func (s *diffScreen) changesLines(a *Model, k stageKind, back bool) tea.Cmd {
	m, f := s.merged, s.dv.File()
	if len(m.File.Lines) != len(f.Lines) || m.File.Path != f.Path || s.stamp == nil || s.stamp.kind != stampDiffs {
		return a.warn(fileChangedText)
	}
	rng, selected, ok := s.changesRange(a, f)
	if !ok {
		return a.warn("No hunk under the cursor")
	}
	if k == doDiscard && s.deletesUntracked(f, m, rng) {
		return s.changesFile(a, k, back)
	}
	staged := k == doDiscard && stagedOnly(m.File, rng)
	var rv diff.Revert
	var patch string
	var n int
	var err error
	if staged {
		rv, err = m.RevertPatch(rng)
		patch, n = rv.Index, rv.N
	} else {
		patch, n, err = changesPatch(m, k, rng)
	}
	if err != nil {
		if e, ok := changeEntry(s.chg, s.path); ok && !staged && wholeFileEquals(e, m, k, rng) {
			return s.changesFile(a, k, back)
		}
		if errors.Is(err, diff.ErrNoWorktreeFile) {
			return a.warn(noWorktreeFileText)
		}
		return a.warn("No patch for these lines: " + plainError(err))
	}
	if n == 0 {
		what := "this hunk"
		if selected {
			what = "the selection"
		}
		return a.warn(nothingText(k, what))
	}
	check := s.changesCheck(a)
	if check == nil {
		return a.warn(fileChangedText)
	}
	t := stageTarget{patch: patch, preview: []string{s.path}, paths: []string{s.path}, check: check, done: doneText(k, selected, n), back: back}
	if staged {
		t.revert = &rv
	}
	if selected {
		t.object = s.linesText(f, rng)
	} else {
		t.object = "the hunk at line " + strconv.Itoa(s.firstLine(f, rng))
	}
	if g := s.linesGoal(k, back, f, rng, staged); g != nil {
		t.after = g
	}
	return s.stageRun(a, k, t)
}

func doneText(k stageKind, selected bool, n int) string {
	if selected {
		return k.past() + " " + countOf(n, "line")
	}
	return k.past() + " hunk (" + countOf(n, "line") + ")"
}

// deletesUntracked tells that a discard of r deletes an untracked file. The action then takes the whole file.
func (s *diffScreen) deletesUntracked(f diff.File, m *diff.Merged, r diff.Range) bool {
	e, ok := changeEntry(s.chg, s.path)
	return ok && !f.Partial && e.Unstaged != nil && e.Unstaged.Status == '?' && wholeFileEquals(e, m, doDiscard, r)
}

// wholeFileEquals tells that the action on the whole file gives the same result for its side as the action on the rows of r.
// The file must have no row that the action can take outside r. The statuses are the ones of the list: an untracked file and a deleted file
// (for s and <C-x>), and a file that the index adds or deletes (for u), have no row that is not a changed row.
func wholeFileEquals(e git.ChangeEntry, m *diff.Merged, k stageKind, r diff.Range) bool {
	takes := takesOf(k)
	for i, l := range m.File.Lines {
		if takes(l.Stage) && (i < r.Start || i >= r.End) {
			return false
		}
	}
	if k == doUnstage {
		return e.Staged != nil && (e.Staged.Status == 'A' || e.Staged.Status == 'D')
	}
	return e.Unstaged != nil && !e.Conflict && (e.Unstaged.Status == '?' || e.Unstaged.Status == 'D')
}

// changesFile runs the action on the complete open file. The list of the screen decides what the action does.
func (s *diffScreen) changesFile(a *Model, k stageKind, back bool) tea.Cmd {
	e, ok := changeEntry(s.chg, s.path)
	if !ok || s.stamp == nil || !s.stamp.entry.Equal(e) {
		return a.warn(fileChangedText)
	}
	check := s.changesCheck(a)
	if check == nil {
		return a.warn(fileChangedText)
	}
	t, used := changeTarget(k, []git.ChangeEntry{e})
	if len(used) == 0 {
		return a.warn(nothingText(k, "this file"))
	}
	t.check, t.back = check, back
	if g := s.fileGoal(k, back); g != nil {
		t.after = g
	}
	return s.stageRun(a, k, t)
}

// changeTarget keeps the entries that the action can take: the unstaged change for s and <C-x>, the staged change for u.
// A conflict has an unstaged change only. The paths of a rename are both of its names.
func changeTarget(k stageKind, entries []git.ChangeEntry) (stageTarget, []git.ChangeEntry) {
	var t stageTarget
	var used []git.ChangeEntry
	for _, e := range entries {
		c := e.Unstaged
		if k == doUnstage {
			c = e.Staged
		}
		if c == nil {
			continue
		}
		used = append(used, e)
		t.preview = append(t.preview, treePath(git.FileChange{Path: e.Path}))
		for _, p := range []string{c.Path, c.OldPath} {
			if p = strings.TrimSuffix(p, "/"); p != "" && !slices.Contains(t.paths, p) {
				t.paths = append(t.paths, p)
			}
		}
	}
	if len(t.preview) > 0 {
		t.object = t.preview[0]
	}
	if len(t.preview) > 1 {
		t.object = strconv.Itoa(len(t.preview)) + " files"
	}
	return t, used
}

func (s *diffScreen) changesTree(a *Model, k stageKind) tea.Cmd {
	if s.refreshing || !s.listed {
		return a.warn(viewLoadingText)
	}
	cursor, isDir, ok := s.tr.CursorPath()
	if !ok {
		return a.warn(noChanges)
	}
	selected := s.tr.HasSelection()
	var entries []git.ChangeEntry
	for _, p := range s.tr.Selected() {
		if e, found := changeEntry(s.chg, p); found {
			entries = append(entries, e)
		}
	}
	t, used := changeTarget(k, entries)
	if len(used) == 0 {
		what := "this file"
		switch {
		case selected:
			what = "the selection"
		case isDir:
			what = "this directory"
		}
		return a.warn(nothingText(k, what))
	}
	if isDir && !selected && len(used) > 1 {
		t.object = cursor + "/"
	}
	t.check = s.treeCheck(a, used)
	return s.stageRun(a, k, t)
}

// treeCheck returns the check that runs before a write on files of the tree. It reads the list again and refuses when HEAD moved,
// or when an entry or its identity is not as the screen read it. The identity sees an edit that keeps the status of the file.
func (s *diffScreen) treeCheck(a *Model, entries []git.ChangeEntry) func(ctx context.Context) error {
	read, shown := a.changeReads().changes, s.chg
	return func(ctx context.Context) error {
		c, err := read(ctx)
		if err != nil {
			return readFailed(ctx)
		}
		if c.Head() != shown.Head() {
			return errFileChanged
		}
		for _, e := range entries {
			if got, ok := c.Entry(e.Path); !ok || !e.Equal(got) || c.Identity(e.Path) != shown.Identity(e.Path) {
				return errFileChanged
			}
		}
		return nil
	}
}

// hasWork tells that the action has something to take in the entry. A conflict does not count for s: the cursor never goes to a file that s would resolve.
func hasWork(k stageKind, e git.ChangeEntry) bool {
	if k == doUnstage {
		return e.Staged != nil
	}
	return e.Unstaged != nil && !e.Conflict
}

// workFile returns the first file after the open file in the tree order (before it, when back is true) that has work for the key.
func (s *diffScreen) workFile(k stageKind, back bool) string {
	files := s.tr.Files()
	i := slices.Index(files, s.path)
	if i < 0 {
		return ""
	}
	rest := files[i+1:]
	if back {
		rest = slices.Clone(files[:i])
		slices.Reverse(rest)
	}
	for _, p := range rest {
		if e, ok := changeEntry(s.chg, p); ok && hasWork(k, e) {
			return p
		}
	}
	return ""
}

func (s *diffScreen) fileGoal(k stageKind, back bool) *changeGoal {
	if k == doDiscard {
		return nil
	}
	p := s.workFile(k, back)
	if p == "" {
		return nil
	}
	edge := edgeFirst
	if back {
		edge = edgeLast
	}
	return &changeGoal{path: p, edge: edge, takes: takesOf(k)}
}

// linesGoal chooses the cursor target before the action starts, on the rows that the user sees.
func (s *diffScreen) linesGoal(k stageKind, back bool, f diff.File, r diff.Range, staged bool) *changeGoal {
	if k == doDiscard {
		return s.discardGoal(f, r, staged)
	}
	takes := takesOf(k)
	vanishes := func(i int) bool { return i >= r.Start && i < r.End && f.Lines[i].Stage == diff.IndexOnly }
	rowGoal := func(idx int) *changeGoal {
		ref, ok := diff.RefOf(f, idx, vanishes)
		if !ok {
			return nil
		}
		useful := f.Lines[idx].Changed() && takes(f.Lines[idx].Stage)
		return &changeGoal{path: s.path, row: &ref, takes: takes, kind: k, back: back, repair: useful}
	}
	if idx, ok := diff.GoalRow(f, r, takes, back); ok {
		if g := rowGoal(idx); g != nil {
			return g
		}
	}
	if g := s.fileGoal(k, back); g != nil {
		return g
	}
	if idx, ok := diff.OtherSideRow(f, r, takes, back); ok {
		if g := rowGoal(idx); g != nil {
			return g
		}
	}
	return s.stayGoal(f, vanishes)
}

// stayGoal keeps the cursor in place. It only has to act when the cursor row leaves the file: then the cursor goes to the nearest row that stays.
func (s *diffScreen) stayGoal(f diff.File, vanishes func(int) bool) *changeGoal {
	c, ok := s.dv.CursorLine()
	if !ok || !vanishes(c) {
		return nil
	}
	for _, step := range []int{1, -1} {
		for i := c + step; i >= 0 && i < len(f.Lines); i += step {
			if f.Lines[i].Kind == diff.Gap || vanishes(i) {
				continue
			}
			if ref, ok := diff.RefOf(f, i, vanishes); ok {
				return &changeGoal{path: s.path, row: &ref, exact: true}
			}
		}
	}
	return nil
}

// discardGoal keeps the cursor on the nearest row that stays in the file after the discard. On a tie, the row below wins.
func (s *diffScreen) discardGoal(f diff.File, r diff.Range, staged bool) *changeGoal {
	c, ok := s.dv.CursorLine()
	if !ok {
		return nil
	}
	for d := 0; d < len(f.Lines); d++ {
		for _, i := range []int{c + d, c - d} {
			if i < 0 || i >= len(f.Lines) || f.Lines[i].Kind == diff.Gap || discardTakesRow(f, r, i, staged) {
				continue
			}
			if ref, ok := rowAfterDiscard(f, r, i, staged); ok {
				return &changeGoal{path: s.path, row: &ref, exact: true}
			}
		}
	}
	return nil
}

// discardTakesRow tells that the discard of r removes row i from the file: the added rows of the working tree go.
// The other rows of the range stay: a removed row comes back, and an index only row becomes a staged row.
// A staged discard takes the staged added rows instead, and its staged removed rows come back.
func discardTakesRow(f diff.File, r diff.Range, i int, staged bool) bool {
	l := f.Lines[i]
	if !staged {
		return i >= r.Start && i < r.End && l.Stage == diff.Unstaged && l.Kind == diff.Added
	}
	return i >= r.Start && i < r.End && l.Stage == diff.Staged && l.Kind == diff.Added
}

// rowAfterDiscard names row i in the file as it is after the discard of r. A HEAD number does not change.
// A working tree number moves by the rows of r that leave before the row, and by the rows that come back.
func rowAfterDiscard(f diff.File, r diff.Range, i int, staged bool) (diff.RowRef, bool) {
	l := f.Lines[i]
	if l.Old > 0 {
		return diff.RowRef{Base: true, Num: l.Old}, true
	}
	shift := discardShift(f, r, i, staged)
	if l.New > 0 {
		return diff.RowRef{Num: l.New + shift}, true
	}
	if l.Stage != diff.IndexOnly {
		return diff.RowRef{}, false
	}
	if i < r.Start || i >= r.End {
		return indexOnlyRowRef(f, r, i, staged)
	}
	// An index only row of r comes back as a staged row, after the numbered row before it.
	base := 0
	for j := i - 1; j >= 0; j-- {
		if f.Lines[j].Kind == diff.Gap {
			return diff.RowRef{}, false
		}
		if f.Lines[j].New > 0 {
			base = f.Lines[j].New
			break
		}
	}
	return diff.RowRef{Num: base + shift + 1}, true
}

// indexOnlyRowRef names an index only row that the discard does not touch. The row has no number, so the ref counts the rows that stay
// from the nearest numbered row that stays: the one before the row, or the one after it when no such row comes before.
func indexOnlyRowRef(f diff.File, r diff.Range, i int, staged bool) (diff.RowRef, bool) {
	stays := func(j int) bool { return !discardTakesRow(f, r, j, staged) }
	numbered := func(j int) (diff.RowRef, bool) {
		return diff.RowRef{Num: f.Lines[j].New + discardShift(f, r, j, staged)}, f.Lines[j].New > 0 && stays(j)
	}
	off := 0
	for j := i; j >= 0 && f.Lines[j].Kind != diff.Gap; j-- {
		if ref, ok := numbered(j); ok {
			ref.Off = off
			return ref, true
		}
		if stays(j) {
			off++
		}
	}
	off = 0
	for j := i; j < len(f.Lines) && f.Lines[j].Kind != diff.Gap; j++ {
		if ref, ok := numbered(j); ok {
			ref.Off = -off
			return ref, true
		}
		if stays(j) {
			off++
		}
	}
	return diff.RowRef{}, false
}

// discardShift counts how far the discard of r moves the working tree number of row i: the rows that leave before it, and the rows that come back.
func discardShift(f diff.File, r diff.Range, i int, staged bool) int {
	shift := 0
	for j := r.Start; j < min(i, r.End); j++ {
		l := f.Lines[j]
		switch {
		case discardTakesRow(f, r, j, staged):
			shift--
		case staged && l.Stage == diff.Staged && l.Kind == diff.Removed:
			shift++
		case !staged && (l.Stage == diff.IndexOnly || l.Stage == diff.Unstaged && l.Kind == diff.Removed):
			shift++
		}
	}
	return shift
}

// landGoal puts the cursor on the goal. It does nothing when the open file is not the goal file.
// It returns the file to open next when git moved the goal to a row that the key cannot take: the goal then moves to that file.
func (s *diffScreen) landGoal(g *changeGoal, path string) string {
	if g.path != path {
		return ""
	}
	f := s.dv.File()
	if g.row != nil {
		idx, ok := diff.FindRow(f, *g.row)
		switch {
		case !ok:
		case g.repair && !(f.Lines[idx].Changed() && g.takes(f.Lines[idx].Stage)):
			return s.repairGoal(g, idx)
		case g.exact || f.Lines[idx].Changed():
			s.dv.GoToRow(idx)
		default:
			s.dv.GoToChangeNear(0, idx, false)
		}
		return ""
	}
	if g.edge == edgeNone || len(f.Hunks) == 0 {
		return ""
	}
	if idx, ok := diff.UsefulHunk(f, g.takes, g.edge == edgeLast); ok {
		s.dv.GoToRow(idx)
		return ""
	}
	if g.edge == edgeLast {
		s.dv.GoToLastHunk()
		return ""
	}
	s.dv.GoToFirstHunk()
	return ""
}

// repairGoal handles a goal row that git moved onto a row that the key cannot take (equal lines). The cursor goes to the nearest useful row
// in the direction of the key, else to the next file that has work, else it stays on the goal row. A goal row that is not a changed row gives the nearest changed row.
func (s *diffScreen) repairGoal(g *changeGoal, idx int) string {
	if to, ok := diff.RepairRow(s.dv.File(), idx, g.takes, g.back); ok {
		s.dv.GoToRow(to)
		return ""
	}
	if p := s.workFile(g.kind, g.back); p != "" {
		s.after = s.fileGoal(g.kind, g.back)
		s.after.seq = g.seq
		return p
	}
	if s.dv.File().Lines[idx].Changed() {
		s.dv.GoToRow(idx)
	} else {
		s.dv.GoToChangeNear(0, idx, false)
	}
	return ""
}

// changesBegin starts an action of the changes screen. A key in the body can remove the file from the list, so the neighbours are known before it starts.
// The cursor of s and u moves by the goal, and needs no pin. A discard changes the working tree, so its pin is the base side.
func (s *diffScreen) changesBegin(a *Model, k stageKind, t stageTarget, info git.DiscardInfo) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	o := s.stageOp(a, k, t, info)
	s.rememberNeighbors(t)
	s.acted = t.preview
	var pin diffview.Side
	if k == doDiscard {
		pin = diffview.SideBase
	}
	return s.launch(a, o, pin)
}
