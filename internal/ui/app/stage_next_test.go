package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

// nextHunkRepo has a.txt with three hunks (the first one has two lines), b.txt with one hunk and c.txt with two hunks.
func nextHunkRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", stageLines(30, nil))
	r.Write("b.txt", stageLines(10, nil))
	r.Write("c.txt", stageLines(30, nil))
	r.Commit("first")
	r.Write("a.txt", stageLines(30, map[int]string{3: "A3", 4: "A4", 12: "A12", 25: "A25"}))
	r.Write("b.txt", stageLines(10, map[int]string{5: "B5"}))
	r.Write("c.txt", stageLines(30, map[int]string{3: "C3", 25: "C25"}))
	return r
}

func (h *harness) wantCursorLine(path string, kind diff.Kind, text string) {
	h.t.Helper()
	d := h.diff()
	if d.path != path || !d.bodyFocused {
		h.t.Fatalf("the body shows %q (focus %v), want %q:\n%s", d.path, d.bodyFocused, path, h.screen())
	}
	idx, ok := d.dv.CursorLine()
	if !ok {
		h.t.Fatalf("the cursor is not on a code line:\n%s", h.screen())
	}
	if l := d.dv.File().Lines[idx]; l.Kind != kind || l.Text != text {
		h.t.Errorf("the cursor is on %s %q, want %s %q:\n%s", kindName(l.Kind), l.Text, kindName(kind), text, h.screen())
	}
	if _, shown := d.dv.ScreenRow(idx); !shown {
		h.t.Errorf("the cursor line is not in view:\n%s", h.screen())
	}
}

func (h *harness) wantCursorOn(path string, kind diff.Kind, text string) {
	h.t.Helper()
	h.wantCursorLine(path, kind, text)
	d := h.diff()
	idx, _ := d.dv.CursorLine()
	f := d.dv.File()
	if hunk, in := diff.HunkAt(f, idx); !in || f.Hunks[hunk].Start != idx {
		h.t.Errorf("the cursor is not at the start of a hunk")
	}
}

// landLater delivers the end of the pending actions and returns the commands of the refresh that follows, not run yet.
func (h *harness) landLater() tea.Cmd {
	h.t.Helper()
	var cmds []tea.Cmd
	for _, c := range h.ops {
		_, cmd := h.a.Update(c())
		cmds = append(cmds, cmd)
	}
	h.ops = nil
	return tea.Batch(cmds...)
}

func TestStageMovesToNextHunkInMiddle(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l12")
	h.doOp("s")
	h.wantExactMessage("Staged hunk (2 lines)")
	h.wantCursorOn("a.txt", diff.Removed, "l25")
	if got := h.rows(); !slices.Contains(got, "-Sl12") || !slices.Contains(got, "+SA12") {
		t.Errorf("rows %q", got)
	}
	wantState(t, r, "a.txt", trio{index: stageLines(30, map[int]string{12: "A12"})})
}

func TestStageFirstHunkMovesToSecondHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.doOp("s")
	h.wantCursorOn("a.txt", diff.Removed, "l12")
}

func TestStageRepeatedWalksHunkByHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.doOp("s")
	h.doOp("s")
	h.wantCursorOn("a.txt", diff.Removed, "l25")
	h.doOp("s")
	h.wantCursorOn("b.txt", diff.Removed, "l05")
	wantGit(t, r, "a.txt", "diff", "--cached", "--name-only")
	if rest := r.Git("diff", "--name-only"); rest != "b.txt\nc.txt" {
		t.Errorf("unstaged files %q", rest)
	}
}

func TestStageQueuedKeysWalkHunkByHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.keys("s", "s")
	h.finishOps()
	h.finishOps()
	h.wantCursorOn("a.txt", diff.Removed, "l25")
}

func TestStageLastHunkMovesToNextFile(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l25")
	h.doOp("s")
	h.wantCursorOn("b.txt", diff.Removed, "l05")
}

func TestStageLastHunkOfLastFileStays(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("c.txt")
	h.goLine(diff.Removed, "l25")
	h.doOp("s")
	h.wantExactMessage("Staged hunk (2 lines)")
	d := h.diff()
	if d.path != "c.txt" || !d.bodyFocused {
		t.Errorf("the body shows %q:\n%s", d.path, h.screen())
	}
	h.wantCursor("c.txt -Sl25")
}

func TestStageOnlyHunkOfFileMovesToNextFile(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("b.txt")
	h.doOp("s")
	h.wantCursorOn("c.txt", diff.Removed, "l03")
}

func TestStageSelectionStaysInHunkWithRemainingLines(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l03")
	h.keys("V")
	h.doOp("s")
	h.wantExactMessage("Staged 1 line")
	h.wantCursor("a.txt -Ul04")
}

func TestStageSelectionInMiddleOfHunkGoesToLineAfterIt(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Added, "A3")
	h.keys("V")
	h.doOp("s")
	h.wantCursorLine("a.txt", diff.Added, "A4")
}

func TestStageSelectionOfWholeHunkMovesToNextHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l03")
	h.keys("V", "j", "j", "j")
	h.doOp("s")
	h.wantCursorOn("a.txt", diff.Removed, "l12")
}

// valueRepo has v.txt with a hunk of 10 added lines and a second hunk, and d.txt with a hunk of 10 removed lines.
func valueRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("d.txt", stageLines(30, nil))
	r.Write("v.txt", stageLines(30, nil))
	r.Commit("first")
	del := map[int]string{}
	for i := 11; i <= 20; i++ {
		del[i] = ""
	}
	r.Write("d.txt", stageLines(30, del))
	r.Write("v.txt", stageLines(30, map[int]string{
		10: "l10\nN01\nN02\nN03\nN04\nN05\nN06\nN07\nN08\nN09\nN10", 28: "V28",
	}))
	return r
}

func TestStageSelectionOfFirstLinesGoesToFirstRemainingLine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("v.txt")
	h.goLine(diff.Added, "N01")
	h.keys("V", "j")
	h.doOp("s")
	h.wantCursor("v.txt +UN03")
}

func TestStageSelectionInMiddleGoesToFirstRemainingLineAfterIt(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("v.txt")
	h.goLine(diff.Added, "N04")
	h.keys("V", "j", "j")
	h.doOp("s")
	h.wantCursorLine("v.txt", diff.Added, "N07")
}

// The old rule went to the first remaining row before the selection. D11 goes to the next hunk with work.
func TestStageSelectionOfLastLinesGoesToFirstRemainingLineBeforeIt(t *testing.T) {
	t.Parallel()
	r := valueRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("v.txt")
	h.goLine(diff.Added, "N09")
	h.keys("V", "j")
	h.doOp("s")
	h.wantCursor("v.txt -Ul28")
	wantState(t, r, "v.txt", trio{index: stageLines(30, map[int]string{10: "l10\nN09\nN10"})})
}

func TestStageSelectionOfRemovedLinesGoesToFirstRemainingRemovedLine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l11")
	h.keys("V", "j")
	h.doOp("s")
	h.wantCursor("d.txt -Ul13")
}

func TestStageSelectionInMiddleOfRemovedLines(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l14")
	h.keys("V", "j")
	h.doOp("s")
	h.wantCursorLine("d.txt", diff.Removed, "l16")
}

// The old rule went to the first remaining row before the selection. D11 goes to the next hunk with work, in the next file.
func TestStageSelectionOfLastRemovedLinesGoesBeforeIt(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l19")
	h.keys("V", "j")
	h.doOp("s")
	h.wantCursor("v.txt +UN01")
}

func TestStageSelectionOfUntrackedFileStaysInFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("z.txt", stageLines(5, nil))
	r.Commit("first")
	r.Write("u.txt", stageLines(10, nil))
	r.Write("z.txt", stageLines(5, map[int]string{3: "Z3"}))
	h := newHarness(t, r, 120, 36)
	h.openBody("u.txt")
	h.keys("V", "j")
	h.doOp("s")
	h.wantCursorLine("u.txt", diff.Added, "l03")
}

func TestStageOfDeletionOnlyHunkInMiddleGoesToIt(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("f.txt", stageLines(40, nil))
	r.Commit("first")
	r.Write("f.txt", stageLines(40, map[int]string{3: "X3", 14: "", 15: "", 38: "", 39: "", 40: ""}))
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.doOp("s")
	h.wantCursorOn("f.txt", diff.Removed, "l14")
	h.doOp("s")
	h.wantCursorOn("f.txt", diff.Removed, "l38")
}

func TestStageFallsBackToSameCompareLineWhenAnchorIsLost(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goTo("+UA12")
	h.keys("s")
	cmd := h.landLater()
	if h.diff().after == nil || h.diff().after.row == nil {
		t.Fatalf("no goal row after the stage: %+v", h.diff().after)
	}
	h.diff().after.row = &diff.RowRef{Num: 9999}
	h.run(cmd)
	h.wantCursor("a.txt +SA12")
}

func TestStageQueuedKeyStopsAtFileBoundary(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("b.txt")
	h.keys("s", "s")
	h.finishAllOps()
	if d := h.diff(); d.path != "c.txt" {
		t.Fatalf("the body shows %q:\n%s", d.path, h.screen())
	}
	wantNote(t, h, "Staged hunk (2 lines)")
	if got := cachedText(r); strings.Contains(got, "C3") || strings.Contains(got, "C25") {
		t.Errorf("c.txt is staged:\n%s", got)
	}
	h.wantCursor("c.txt -Ul03")
}

func TestStageBeginClearsTheOldTarget(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	d := h.diff()
	d.after = &changeGoal{path: "a.txt"}
	h.run(d.stageRun(h.a, doStage, stageTarget{paths: []string{"b.txt"}, object: "b.txt", preview: []string{"b.txt"}}))
	if d.after != nil {
		t.Error("the old target stays")
	}
	h.finishOps()
}

func TestOnFileErrorsClearTheTarget(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	d := h.diff()
	key := d.key("file")
	d.after = &changeGoal{path: "a.txt"}
	h.send(loaded[fileResult]{key: key, seq: h.a.seqs[key], err: errors.New("boom")})
	if d.after != nil {
		t.Error("the target stays after a failed load")
	}
	d.after = &changeGoal{path: "a.txt"}
	h.send(loaded[fileResult]{key: key, seq: h.a.seqs[key], value: fileResult{
		change: git.FileChange{Path: "a.txt", Status: 'M'}, err: errors.New("read failed"),
	}})
	if d.after != nil {
		t.Error("the target stays after a file that cannot be read")
	}
}

func TestListAndResolveErrorsClearTheTarget(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	d := h.diff()
	for _, key := range []string{d.key("files"), d.key("resolve")} {
		d.after = &changeGoal{path: "a.txt"}
		switch key {
		case d.key("files"):
			h.send(loaded[[]git.FileChange]{key: key, seq: h.a.seqs[key], err: errors.New("boom")})
		default:
			h.send(loaded[diffResolved]{key: key, seq: h.a.seqs[key], err: errors.New("boom")})
		}
		if d.after != nil {
			t.Errorf("the target stays after a failed load of %s", key)
		}
	}
}

func TestEmptyListClearsTheTarget(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	d := h.diff()
	key := d.key("files")
	d.after = &changeGoal{path: "a.txt"}
	h.send(loaded[[]git.FileChange]{key: key, seq: h.a.seqs[key]})
	if d.after != nil {
		t.Error("the target stays after an empty list")
	}
}

func TestStageFailedListThenLaterRefreshDoesNotJump(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l03")
	h.keys("s")
	_ = h.landLater()
	d := h.diff()
	key := d.key("files")
	h.send(loaded[[]git.FileChange]{key: key, seq: h.a.seqs[key], err: errors.New("boom")})
	h.poll()
	d = h.diff()
	idx, _ := d.dv.CursorLine()
	if l := d.dv.File().Lines[idx]; l.Text == "l12" {
		t.Errorf("the cursor jumped to %q:\n%s", l.Text, h.screen())
	}
}

func TestStageClickInBodyBeforeRefreshWins(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	h.keys("s")
	cmd := h.landLater()
	d := h.diff()
	row := -1
	for i, l := range d.dv.File().Lines {
		if l.Text == "l20" {
			row, _ = d.dv.ScreenRow(i)
		}
	}
	if row < 0 {
		t.Fatalf("no row for l20:\n%s", h.screen())
	}
	b := h.a.rects.body
	h.click(b.X+10, b.Y+row)
	h.run(cmd)
	h.wantCursorLine("a.txt", diff.Context, "l20")
}

func TestStageClickOnTreeFileBeforeRefreshWins(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l25")
	h.keys("s")
	cmd := h.landLater()
	tr := h.a.rects.tree
	h.click(tr.X+2, tr.Y+2)
	if got := h.cursorPath(); got != "b.txt" {
		t.Fatalf("the click put the tree cursor on %q", got)
	}
	h.run(cmd)
	if got := h.cursorPath(); got != "b.txt" {
		t.Errorf("the tree cursor is on %q, want b.txt", got)
	}
	if got := h.diff().path; got != "a.txt" {
		t.Errorf("the body shows %q, want a.txt", got)
	}
}

func TestStageKeyBeforeRefreshWins(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l03")
	h.keys("s")
	cmd := h.landLater()
	h.keys("t")
	h.run(cmd)
	d := h.diff()
	idx, _ := d.dv.CursorLine()
	if l := d.dv.File().Lines[idx]; l.Text == "l12" {
		t.Errorf("the cursor jumped to %q", l.Text)
	}
}

func TestStageTargetIsForTheChainOfTheAction(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	d := h.diff()
	d.after = &changeGoal{path: "a.txt", seq: 5}
	h.a.opSeq = 5
	d.chain = 4
	if d.anchor() != nil {
		t.Error("a chain that started before the action uses the target")
	}
	d.stampChain(h.a)
	if d.anchor() == nil {
		t.Error("a chain that started after the action does not use the target")
	}
	h.a.opSeq = 6
	h.a.op = &opRun{seq: 6}
	d.stampChain(h.a)
	h.a.op = nil
	if d.chain != 5 {
		t.Errorf("chain %d for a chain that starts during action 6, want 5", d.chain)
	}
}

// The view refuses a write while it loads, so the refresh starts after the key and before the end of the action.
func TestStageRefreshInFlightDoesNotTakeTheTarget(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	d := h.diff()
	h.keys("s")
	old := d.refresh(h.a, refreshFull)
	cmd := h.landLater()
	if d.after == nil {
		t.Fatal("no target after the stage")
	}
	var pending []tea.Cmd
	pending = append(pending, old)
	for steps := 0; len(pending) > 0 && steps < 50; steps++ {
		c := pending[0]
		pending = pending[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case nil:
		case tea.BatchMsg:
			pending = append(pending, m...)
		default:
			_, next := h.a.Update(m)
			if _, ok := m.(loaded[fileResult]); ok {
				if d.after == nil {
					t.Fatal("the refresh that was in flight took the target")
				}
				h.run(next)
				pending = nil
				continue
			}
			pending = append(pending, next)
		}
	}
	h.run(cmd)
	h.wantCursorOn("a.txt", diff.Removed, "l12")
}

func TestStageFailureKeepsCursor(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l12")
	r.Write("a.txt", stageLines(30, map[int]string{3: "A3", 4: "A4", 12: "A12", 25: "A25", 30: "tail"}))
	h.doOp("s")
	h.wantExactMessage(fileChangedText)
	wantGit(t, r, "", "diff", "--cached", "--name-only")
	d := h.diff()
	idx, _ := d.dv.CursorLine()
	if hunk, _ := diff.HunkAt(d.dv.File(), idx); hunk != 1 {
		t.Errorf("the cursor is in hunk %d, want 1:\n%s", hunk, h.screen())
	}
}

func TestStageNoHunkUnderCursorKeepsCursor(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l12")
	h.keys("G", "s")
	h.wantExactMessage("No hunk under the cursor")
	h.noOp()
}

// With the tree focus, the staged file stays open and the tree keeps the cursor.
func TestStageTreeFocusMovesToNextFile(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openTree("b.txt")
	h.doOp("s")
	d := h.diff()
	if d.path != "b.txt" || d.bodyFocused {
		t.Errorf("the body shows %q, focus %v", d.path, d.bodyFocused)
	}
	h.wantCursor("tree b.txt")
	if got := h.rows(); !slices.Contains(got, "-Sl05") || !slices.Contains(got, "+SB5") {
		t.Errorf("rows %q", got)
	}
	wantState(t, r, "b.txt", trio{index: stageLines(10, map[int]string{5: "B5"})})
}

func TestStageClickDuringOperationWins(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	h.keys("s")
	d := h.diff()
	row := -1
	for i, l := range d.dv.File().Lines {
		if l.Text == "l20" {
			row, _ = d.dv.ScreenRow(i)
		}
	}
	if row < 0 {
		t.Fatalf("no row for l20:\n%s", h.screen())
	}
	b := h.a.rects.body
	h.click(b.X+10, b.Y+row)
	h.finishOps()
	h.finishOps()
	h.wantCursorLine("a.txt", diff.Context, "l20")
}

func TestStageWheelDuringOperationKeepsScroll(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, nextHunkRepo(t), 120, 12)
	h.openBody("a.txt")
	h.keys("s")
	b := h.a.rects.body
	h.wheel(b.X+10, b.Y+2, true)
	h.wheel(b.X+10, b.Y+2, true)
	text, top := h.lastContextShown()
	if top < 0 {
		t.Fatalf("no context line in view:\n%s", h.screen())
	}
	h.finishOps()
	h.finishOps()
	d := h.diff()
	for i, l := range d.dv.File().Lines {
		if l.Text == text && l.Kind == diff.Context {
			if y, ok := d.dv.ScreenRow(i); !ok || y != top {
				t.Errorf("the scroll moved: %q was on row %d, now on %d (%v):\n%s", text, top, y, ok, h.screen())
			}
		}
	}
}

func (h *harness) lastContextShown() (string, int) {
	d := h.diff()
	text, row := "", -1
	for i, l := range d.dv.File().Lines {
		if y, ok := d.dv.ScreenRow(i); ok && l.Kind == diff.Context {
			text, row = l.Text, y
		}
	}
	return text, row
}

func TestStageRepeatedKeysWalkThreeHunks(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.keys("s", "s", "s")
	h.finishOps()
	h.finishOps()
	h.finishOps()
	if got := strings.TrimSpace(r.Git("diff", "--cached", "--name-only")); got != "a.txt" {
		t.Errorf("staged files %q", got)
	}
	h.wantCursorOn("b.txt", diff.Removed, "l05")
}

func TestStageKeepsTheMoveOnHorizontalWheel(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		b    tea.MouseButton
		mod  tea.KeyMod
	}{
		{"wheel right", tea.MouseWheelRight, 0},
		{"wheel left", tea.MouseWheelLeft, 0},
		{"shift wheel down", tea.MouseWheelDown, tea.ModShift},
		{"shift wheel up", tea.MouseWheelUp, tea.ModShift},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := nextHunkRepo(t)
			h := newHarness(t, r, 120, 36)
			h.openBody("a.txt")
			h.keys("s")
			x, y := center(h.a.rects.body)
			h.wheelAt(x, y, c.b, c.mod)
			h.finishOps()
			h.wantCursorOn("a.txt", diff.Removed, "l12")
		})
	}
}

func TestStageDropsTheMoveOnVerticalWheel(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.keys("s")
	x, y := center(h.a.rects.body)
	h.wheelAt(x, y, tea.MouseWheelDown, 0)
	h.finishOps()
	if idx, ok := h.diff().dv.CursorLine(); ok {
		if l := h.diff().dv.File().Lines[idx]; l.Text == "l12" {
			t.Errorf("the cursor moved to the next hunk after a vertical wheel")
		}
	}
}
