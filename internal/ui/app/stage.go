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

var errFileChanged = errors.New("The file changed. Try again.")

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
	file    string
	preview []string
	check   func(ctx context.Context) error
	after   *nextHunk
	// back is true for S and U: the files that stay go before the acted files, and the cursor goes backward.
	back bool
}

// The stage does not change the worktree, so compare-side line numbers stay valid.
// The unstage changes the index, which is the compare side, so the anchor of u uses the numbers that the index has after the unstage.
type nextHunk struct {
	path string
	// line is the compare-side line that locates the target. 0 means the end of the file.
	line int
	seq  uint64
	// back is the number of lines from the line at line up to the target. It is not 0 for a removed line.
	back int
	// remaining is true when the target is a changed line that the stage left in the hunk.
	remaining  bool
	lastInFile bool
	// before is true for S and U. Then line and down give the place of the acted lines, and pick the last changed line that stays before them.
	// A position survives the reload. A hunk index does not, because git can realign repeated lines.
	before bool
	// down is the number of lines from the line at line down to the target. With line at 0, it is the index of the target.
	down int
	pick *position
	// place is set for s and u on a selection: the row after the line before the selection. A landing that fails falls back to the changed line nearest to it.
	place *position
	// at is the position of the target when it lies before the selection. Lines before the acted lines keep their numbers.
	at *position
	// nearUp is true when the target lies before the selection. Then the net takes the line above the place on a tie.
	nearUp bool
}

type position struct{ line, down int }

func stageAnchorBefore(f diff.File, path string, r diff.Range) *nextHunk {
	at := positionOf(f, r.Start)
	// Git can move removed lines across the line at line, so the place is the row just after that line, not a count of rows.
	at.down = min(at.down, 1)
	if at.line == 0 {
		at.down = 0
	}
	return &nextHunk{path: path, before: true, line: at.line, down: at.down, pick: remainingBefore(f, r)}
}

// placeBefore is the place just after the last numbered line before the row idx. The row idx itself can leave the view.
func placeBefore(f diff.File, idx int) position {
	for i := idx - 1; i >= 0; i-- {
		if l := f.Lines[i]; l.New > 0 && l.Kind != diff.Gap {
			return position{line: l.New, down: idx - i}
		}
	}
	return position{down: idx}
}

func positionOf(f diff.File, idx int) position {
	anchor := idx
	for anchor >= 0 && (f.Lines[anchor].New == 0 || f.Lines[anchor].Kind == diff.Gap) {
		anchor--
	}
	if anchor < 0 {
		return position{down: idx}
	}
	return position{line: f.Lines[anchor].New, down: idx - anchor}
}

// remainingBefore locates the last changed line that a stage leaves in the hunks of the range before its start.
func remainingBefore(f diff.File, r diff.Range) *position {
	pick := -1
	for _, h := range f.Hunks {
		if h.End <= r.Start || h.Start >= r.End {
			continue
		}
		for i := h.Start; i < min(h.End, r.Start); i++ {
			if l := f.Lines[i]; l.Kind == diff.Added || l.Kind == diff.Removed {
				pick = i
			}
		}
	}
	if pick < 0 {
		return nil
	}
	p := positionOf(f, pick)
	return &p
}

// effect says how an action changes the compare-side rows of its range. A stage leaves them alone.
// An unstage changes the index: an added line leaves it, and a removed line comes back as a context row.
type effect struct {
	f       diff.File
	r       diff.Range
	unstage bool
}

// shift gives how much the action changes the compare-side number of the line at idx.
func (e effect) shift(idx int) int {
	if !e.unstage {
		return 0
	}
	n := 0
	for i := e.r.Start; i < min(idx, e.r.End); i++ {
		switch e.f.Lines[i].Kind {
		case diff.Removed:
			n++
		case diff.Added:
			n--
		}
	}
	return n
}

// shown tells whether the line at idx stays a row of the view after the action.
func (e effect) shown(idx int) bool {
	if idx < e.r.Start || idx >= e.r.End {
		return true
	}
	return e.unstage && e.f.Lines[idx].Kind == diff.Removed
}

func stageAnchor(f diff.File, path string, r diff.Range, k stageKind) *nextHunk {
	e := effect{f: f, r: r, unstage: k == doUnstage}
	if n := remainingAfter(f, path, e); n != nil {
		return n
	}
	return nextHunkAfter(f, path, e)
}

// lineAfter returns the first compare-side line number from index from on, and its index. At the end of the file it returns 0 and the number of lines.
// The index lets the caller count the Gap lines and the removed lines that lie before the line.
// It skips the added lines that the action removes from the compare side.
func (e effect) lineAfter(from int) (line, at int) {
	for i := from; i < len(e.f.Lines); i++ {
		l := e.f.Lines[i]
		if l.New > 0 && !(e.unstage && l.Kind == diff.Added && i >= e.r.Start && i < e.r.End) {
			return l.New, i
		}
	}
	return 0, len(e.f.Lines)
}

func (e effect) number(line, at int) int {
	if line == 0 {
		return 0
	}
	return line + e.shift(at)
}

func nextHunkAfter(f diff.File, path string, e effect) *nextHunk {
	r := e.r
	start, ok := diff.NextHunk(f, r.End-1)
	if !ok {
		return &nextHunk{path: path, lastInFile: true}
	}
	h, _ := diff.HunkAt(f, start)
	hk := f.Hunks[h]
	line, at := e.lineAfter(hk.End)
	line = e.number(line, at)
	if at > hk.End {
		// A Gap or a deletion-only hunk lies between the target and the line, so a hunk search by line would stop one hunk too far.
		return &nextHunk{path: path, line: line, back: at - hk.Start, remaining: true}
	}
	return &nextHunk{path: path, line: line}
}

// remainingAfter locates the first changed line that a partial stage leaves in the hunks of the range. It prefers a line after the range.
func remainingAfter(f diff.File, path string, e effect) *nextHunk {
	r := e.r
	pick := -1
	for _, h := range f.Hunks {
		if h.End <= r.Start || h.Start >= r.End {
			continue
		}
		for i := h.Start; i < h.End; i++ {
			l := f.Lines[i]
			if (l.Kind != diff.Added && l.Kind != diff.Removed) || (i >= r.Start && i < r.End) {
				continue
			}
			if pick < 0 || (pick < r.End && i >= r.End) {
				pick = i
			}
		}
	}
	if pick < 0 {
		return nil
	}
	if pick < r.Start {
		p := positionOf(f, pick)
		return &nextHunk{path: path, remaining: true, at: &p, nearUp: true}
	}
	if f.Lines[pick].Kind == diff.Added {
		return &nextHunk{path: path, line: f.Lines[pick].New + e.shift(pick), remaining: true}
	}
	end := pick
	for end < len(f.Lines) && f.Lines[end].Kind == diff.Removed {
		end++
	}
	line, at := e.lineAfter(end)
	line = e.number(line, at)
	back := 0
	for i := pick; i < at; i++ {
		// With no line after, GoToChangeBefore counts from the end of the last hunk, and the rows that become context rows lie below it.
		if e.shown(i) && (line > 0 || i < r.Start || i >= r.End) {
			back++
		}
	}
	return &nextHunk{path: path, line: line, back: back, remaining: true}
}

func (t stageTarget) where() string {
	if t.file == "" {
		return ""
	}
	return " of " + t.file
}

// discardPrep is the data of a discard confirmation. A load command reads it.
type discardPrep struct {
	target stageTarget
	info   git.DiscardInfo
}

func (s *diffScreen) inUnstagedView() bool {
	p := s.pair
	return p.Kind == git.PairSides && p.Base.Kind == git.SideIndex && p.Compare.Kind == git.SideWorktree
}

func (s *diffScreen) inStagedView() bool {
	p := s.pair
	return p.Kind == git.PairSides && p.Base.Kind == git.SideRef && p.Base.Ref == "HEAD" && p.Compare.Kind == git.SideIndex
}

func (s *diffScreen) stageWorks(k stageKind) bool {
	if k == doUnstage {
		return s.inStagedView()
	}
	return s.inUnstagedView()
}

func stageWarning(k stageKind) string {
	if k == doUnstage {
		return "Unstage works in the view of the staged changes (:diff HEAD INDEX)"
	}
	return k.label() + " works in the view of the unstaged changes (:diff)"
}

func (s *diffScreen) stageKey(a *Model, act keys.Action) tea.Cmd {
	k := stageKindOf(act)
	back := isBackKey(act)
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	if !s.stageWorks(k) {
		return a.warn(stageWarning(k))
	}
	if !s.bodyFocused {
		if back {
			return nil
		}
		return s.stageTree(a, k)
	}
	if s.onCard() {
		return a.warn("Not available on a comment card")
	}
	return s.stageBody(a, k, back)
}

func (s *diffScreen) stageTree(a *Model, k stageKind) tea.Cmd {
	cursor, isDir, ok := s.tr.CursorPath()
	if !ok {
		return a.warn(noChanges)
	}
	selected := s.tr.HasSelection()
	paths := s.tr.Selected()
	t, warning := s.treeTarget(paths)
	if warning != "" {
		return a.warn(warning)
	}
	if isDir && !selected && len(t.paths) > 1 {
		t.object = cursor + "/"
	}
	return s.stageRun(a, k, t)
}

// treeTarget keeps the files that have a change. A rename needs both of its paths.
func (s *diffScreen) treeTarget(files []string) (stageTarget, string) {
	var t stageTarget
	for _, p := range files {
		c, ok := s.changeFor(p)
		if !ok || c.Status == 0 {
			continue
		}
		t.preview = append(t.preview, p)
		t.paths = append(t.paths, strings.TrimSuffix(c.Path, "/"))
		if c.Status == 'R' && c.OldPath != "" {
			t.paths = append(t.paths, c.OldPath)
		}
	}
	if len(t.preview) == 0 {
		return t, "No change to act on"
	}
	t.object = t.preview[0]
	if len(t.preview) > 1 {
		t.object = strconv.Itoa(len(t.preview)) + " files"
	}
	return t, ""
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

func (s *diffScreen) stageBody(a *Model, k stageKind, back bool) tea.Cmd {
	f := s.dv.File()
	if !s.hasFile {
		return a.warn(noChanges)
	}
	if f.Binary || len(f.Lines) == 0 || f.Status == 'U' {
		return s.stageFiles(a, k, []string{s.path}, back)
	}
	dir := diff.Reverse
	if k == doStage {
		dir = diff.Forward
	}
	rng, hasRange := s.dv.Selection()
	var patch, object string
	var err error
	selected := s.dv.HasSelection() && hasRange
	switch {
	case selected:
		if !changedIn(f, rng) {
			return a.warn("No changed line in the selection")
		}
		patch, err = diff.Patch(f, rng, dir)
		object = s.linesText(f, rng)
	default:
		hunk, ok := s.cursorHunk(a)
		if !ok {
			return a.warn("No hunk under the cursor")
		}
		h := f.Hunks[hunk]
		rng = diff.Range{Start: h.Start, End: h.End}
		patch, err = diff.HunkPatch(f, hunk, dir)
		object = "the hunk at line " + strconv.Itoa(s.firstLine(f, rng))
	}
	if err != nil {
		if f.Status == 'T' || (strings.ContainsRune("AD?", rune(f.Status)) && !f.Partial && coversFile(f, rng)) {
			return s.stageFiles(a, k, []string{s.path}, back)
		}
		return a.warn("No patch for these lines: " + plainError(err))
	}
	if f.Status == '?' && k == doDiscard && !f.Partial && coversFile(f, rng) {
		return s.stageFiles(a, k, []string{s.path}, back)
	}
	t := stageTarget{patch: patch, file: s.path, object: object, preview: []string{s.path}, paths: []string{s.path}, check: s.fileCheck(a)}
	t.back = back
	switch {
	case back:
		t.after = stageAnchorBefore(f, s.path, rng)
	case k != doDiscard:
		t.after = stageAnchor(f, s.path, rng, k)
		if selected {
			p := placeBefore(f, rng.Start)
			t.after.place = &p
		}
	}
	return s.stageRun(a, k, t)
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

// fileCheck returns the check that the file still has the diff that the view shows. It runs before the patch applies.
func (s *diffScreen) fileCheck(a *Model) func(ctx context.Context) error {
	if s.mark == "" {
		return nil
	}
	repo, rp, change, ctxArg, mark := a.repo, s.rp, s.markChange, s.markCtx, s.mark
	return func(ctx context.Context) error {
		raw, err := repo.FileDiff(ctx, rp, change, ctxArg)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || diffMark(raw) != mark {
			return errFileChanged
		}
		return nil
	}
}

func (s *diffScreen) stageFiles(a *Model, k stageKind, files []string, back bool) tea.Cmd {
	t, warning := s.treeTarget(files)
	if warning != "" {
		return a.warn(warning)
	}
	t.back = back
	return s.stageRun(a, k, t)
}

func changedIn(f diff.File, r diff.Range) bool {
	for _, l := range f.Lines[r.Start:r.End] {
		if l.Kind == diff.Added || l.Kind == diff.Removed {
			return true
		}
	}
	return false
}

func coversFile(f diff.File, r diff.Range) bool {
	for i, l := range f.Lines {
		if (l.Kind == diff.Added || l.Kind == diff.Removed) && (i < r.Start || i >= r.End) {
			return false
		}
	}
	return true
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
	return s.startStage(a, k, t)
}

func (s *diffScreen) startStage(a *Model, k stageKind, t stageTarget) tea.Cmd {
	return s.begin(a, k, t, git.DiscardInfo{})
}

// begin starts the action. The keys of the view wait until the refresh that follows it shows the new state.
func (s *diffScreen) begin(a *Model, k stageKind, t stageTarget, info git.DiscardInfo) tea.Cmd {
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	o := s.stageOp(a, k, t, info)
	s.rememberNeighbors(t)
	s.after = nil
	s.endSelection()
	s.settling = true
	s.pin = diffview.SideCompare
	if k != doStage {
		s.pin = diffview.SideBase
	}
	return a.startOp(o)
}

// anchor returns the target of the last stage, but only for the refresh that this stage started.
func (s *diffScreen) anchor() *nextHunk {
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

func (s *diffScreen) stageOp(a *Model, k stageKind, t stageTarget, info git.DiscardInfo) op {
	repo := a.repo
	seen := a.userSeq
	o := op{
		label:   k.label(),
		refresh: refreshStatus,
		queue:   true,
		success: func(a *Model, _ string) tea.Cmd {
			if a.userSeq == seen {
				s.after = t.after
			}
			if s.after != nil {
				s.after.seq = a.opSeq
			}
			return a.info(k.past() + " " + t.object + t.where())
		},
	}
	switch {
	case t.patch != "":
		cached, reverse := k != doDiscard, k != doStage
		o.run = func(ctx context.Context) (string, error) {
			if t.check != nil {
				if err := t.check(ctx); err != nil {
					return "", err
				}
			}
			return repo.ApplyPatch(ctx, t.patch, cached, reverse)
		}
	case k == doStage:
		o.run = func(ctx context.Context) (string, error) { return repo.Stage(ctx, t.paths) }
	case k == doUnstage:
		o.run = func(ctx context.Context) (string, error) { return repo.Unstage(ctx, t.paths) }
	default:
		o.run = func(ctx context.Context) (string, error) { return repo.DiscardFiles(ctx, info) }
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
	yes := func() tea.Cmd { return s.begin(a, doDiscard, t, info) }
	if t.patch != "" {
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
	list := s.neighbors
	s.neighbors = nil
	if !s.bodyFocused {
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
