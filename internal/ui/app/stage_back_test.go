package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// stagedView stages every change, then opens the changes view.
func stagedView(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	r.Git("add", "-A")
	h := newHarness(t, r, 120, 36)
	h.openChanges()
	return h
}

func TestStageBackMovesToPreviousHunkInMiddle(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l12")
	h.doOp("S")
	h.wantExactMessage("Staged hunk (2 lines)")
	h.wantCursor("a.txt -Ul03")
	if got := h.rows(); !slices.Contains(got, "-Sl12") || !slices.Contains(got, "+SA12") {
		t.Errorf("rows %q", got)
	}
}

func TestStageBackWalksBackHunkByHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l25")
	h.doOp("S")
	h.wantCursorOn("a.txt", diff.Removed, "l12")
	h.doOp("S")
	h.wantCursorOn("a.txt", diff.Removed, "l03")
	wantGit(t, r, "a.txt", "diff", "--cached", "--name-only")
}

func TestStageBackFirstHunkMovesToLastHunkOfPreviousFile(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("c.txt")
	h.doOp("S")
	h.wantExactMessage("Staged hunk (2 lines)")
	h.wantCursor("b.txt -Ul05")
}

func TestStageBackOnlyHunkOfFileMovesToLastHunkOfPreviousFile(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 120, 36)
	h.openBody("b.txt")
	h.doOp("S")
	h.wantCursorOn("a.txt", diff.Removed, "l25")
}

// D11: with no useful hunk before it, the cursor stays on the hunk. The old view went to the nearest hunk.
func TestStageBackFirstHunkOfFirstFileGoesToTheNearestHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.doOp("S")
	h.wantExactMessage("Staged hunk (4 lines)")
	d := h.diff()
	if d.path != "a.txt" || !d.bodyFocused {
		t.Errorf("the body shows %q:\n%s", d.path, h.screen())
	}
	h.wantCursor("a.txt -Sl03")
	wantGit(t, r, "a.txt", "diff", "--cached", "--name-only")
}

// D11: S looks backward only. The only hunk of the first file stays under the cursor.
func TestStageBackOnlyHunkOfFirstFileMovesToNextFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", stageLines(10, nil))
	r.Write("b.txt", stageLines(10, nil))
	r.Commit("first")
	r.Write("a.txt", stageLines(10, map[int]string{5: "A5"}))
	r.Write("b.txt", stageLines(10, map[int]string{5: "B5"}))
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.doOp("S")
	h.wantCursor("a.txt -Sl05")
}

// The staged file stays on the screen with its rows staged.
func TestStageBackOnlyHunkOfOnlyFileShowsNoChanges(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", stageLines(10, nil))
	r.Commit("first")
	r.Write("a.txt", stageLines(10, map[int]string{5: "A5"}))
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.doOp("S")
	if got := h.rows(); !slices.Contains(got, "-Sl05") || !slices.Contains(got, "+SA5") || len(got) != 11 {
		t.Errorf("rows %q", got)
	}
	wantGit(t, r, "a.txt", "diff", "--cached", "--name-only")
	wantState(t, r, "a.txt", trio{index: stageLines(10, map[int]string{5: "A5"})})
}

func TestStageBackSelectionGoesToLastChangedLineBefore(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("v.txt")
	h.goLine(diff.Added, "N05")
	h.keys("V", "j")
	h.doOp("S")
	h.wantExactMessage("Staged 2 lines")
	h.wantCursor("v.txt +UN04")
}

func TestStageBackSelectionOfRemovedLinesGoesToLastRemovedLineBefore(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l14")
	h.keys("V", "j")
	h.doOp("S")
	h.wantCursor("d.txt -Ul13")
}

func TestStageBackSelectionAtHunkStartGoesToPreviousHunk(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("v.txt")
	h.goLine(diff.Removed, "l28")
	h.keys("V", "j")
	h.doOp("S")
	h.wantCursor("v.txt +UN01")
}

func TestStageBackSelectionAtFirstHunkGoesToPreviousFile(t *testing.T) {
	t.Parallel()
	h := newHarness(t, valueRepo(t), 120, 36)
	h.openBody("v.txt")
	h.goLine(diff.Added, "N01")
	h.keys("V", "j")
	h.doOp("S")
	h.wantCursor("d.txt -Ul11")
}

func TestStageBackSelectionKeepsTheStageOfS(t *testing.T) {
	t.Parallel()
	rs, rb := valueRepo(t), valueRepo(t)
	hs, hb := newHarness(t, rs, 120, 36), newHarness(t, rb, 120, 36)
	for h, key := range map[*harness]string{hs: "s", hb: "S"} {
		h.openBody("v.txt")
		h.goLine(diff.Added, "N05")
		h.keys("V", "j")
		h.doOp(key)
	}
	if a, b := cachedText(rs), cachedText(rb); a != b || a == "" {
		t.Errorf("index after s:\n%s\nindex after S:\n%s", a, b)
	}
}

func TestUnstageBackMovesToPreviousHunkInMiddle(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l12")
	h.doOp("U")
	h.wantExactMessage("Unstaged hunk (2 lines)")
	h.wantCursor("a.txt -Sl03")
	if got := h.rows(); !slices.Contains(got, "-Ul12") || !slices.Contains(got, "+UA12") {
		t.Errorf("rows %q", got)
	}
}

func TestUnstageBackFirstHunkMovesToLastHunkOfPreviousFile(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := stagedView(t, r)
	h.openBody("c.txt")
	h.doOp("U")
	h.wantCursor("b.txt -Sl05")
	wantGit(t, r, "c.txt", "diff", "--name-only")
}

func TestUnstageBackOnlyHunkOfFileMovesToLastHunkOfPreviousFile(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("b.txt")
	h.doOp("U")
	h.wantCursor("a.txt -Sl25")
}

// D11: with no useful hunk before it, the cursor stays on the hunk. The old view went to the nearest hunk.
func TestUnstageBackFirstHunkOfFirstFileGoesToTheNearestHunk(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.doOp("U")
	d := h.diff()
	if d.path != "a.txt" || !d.bodyFocused {
		t.Errorf("the body shows %q:\n%s", d.path, h.screen())
	}
	h.wantCursor("a.txt -Ul03")
}

func TestUnstageBackSelectionGoesToLastChangedLineBefore(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("v.txt")
	h.goLine(diff.Added, "N05")
	h.keys("V", "j")
	h.doOp("U")
	h.wantCursor("v.txt +SN04")
}

func TestUnstageBackSelectionOfRemovedLinesGoesToLastRemovedLineBefore(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l14")
	h.keys("V", "j")
	h.doOp("U")
	h.wantCursor("d.txt -Sl13")
}

func TestUnstageBackSelectionAtHunkStartGoesToPreviousHunk(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("v.txt")
	h.goLine(diff.Removed, "l28")
	h.keys("V", "j")
	h.doOp("U")
	h.wantCursor("v.txt +SN01")
}

func TestUnstageBackSelectionAtFirstHunkGoesToPreviousFile(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("v.txt")
	h.goLine(diff.Added, "N01")
	h.keys("V", "j")
	h.doOp("U")
	h.wantCursor("d.txt -Sl11")
}

func TestStageBackKeysDoNothingInFileTree(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openTree("b.txt")
	before := h.screen()
	for _, k := range []string{"S", "U"} {
		h.keys(k)
		h.noOp()
		if got := h.screen(); got != before {
			t.Errorf("%s changed the screen:\n%s", k, got)
		}
	}
	wantGit(t, r, "", "diff", "--cached", "--name-only")

	sh := stagedView(t, nextHunkRepo(t))
	sh.openTree("b.txt")
	for _, k := range []string{"S", "U"} {
		sh.keys(k)
		sh.noOp()
	}
	if got := sh.diff().tr.Current(); got != "b.txt" {
		t.Errorf("the tree shows %q", got)
	}
}

func TestStageBackRefusesAsStageDoes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		setup       func(t *testing.T) *harness
		stage, back string
	}{
		{"s in the staged pair", func(t *testing.T) *harness {
			r := nextHunkRepo(t)
			r.Git("add", "-A")
			h := newHarness(t, r, 120, 36)
			h.command("diff HEAD INDEX")
			return h
		}, "s", "S"},
		{"u in the unstaged pair", func(t *testing.T) *harness {
			h := newHarness(t, nextHunkRepo(t), 120, 36)
			h.command("diff INDEX WORKTREE")
			return h
		}, "u", "U"},
		{"s in a commit range", func(t *testing.T) *harness {
			r := nextHunkRepo(t)
			r.Commit("second")
			h := newHarness(t, r, 120, 36)
			h.command("diff HEAD~1 HEAD")
			return h
		}, "s", "S"},
		{"u in a commit range", func(t *testing.T) *harness {
			r := nextHunkRepo(t)
			r.Commit("second")
			h := newHarness(t, r, 120, 36)
			h.command("diff HEAD~1 HEAD")
			return h
		}, "u", "U"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got [2]string
			for i, key := range []string{c.stage, c.back} {
				h := c.setup(t)
				h.openBody("a.txt")
				h.goLine(diff.Removed, "l12")
				cursor := cursorLine(h)
				h.keys(key)
				h.noOp()
				got[i] = h.message()
				if after := cursorLine(h); after != cursor {
					t.Errorf("%s moved the cursor from %q to %q", key, cursor, after)
				}
			}
			if got[0] != got[1] || got[0] == "" {
				t.Errorf("message of %s %q, of %s %q", c.stage, got[0], c.back, got[1])
			}
		})
	}
}

func cursorLine(h *harness) string {
	h.t.Helper()
	d := h.diff()
	idx, ok := d.dv.CursorLine()
	if !ok {
		return d.path + ":none"
	}
	l := d.dv.File().Lines[idx]
	return fmt.Sprintf("%s:%v:%s", d.path, l.Kind, l.Text)
}

func TestStageBackOnCommentCardRefusesAsStageDoes(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("g.txt")
	h.comment(diff.Added, "G3", "check")
	h.keys("]")
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on the card")
	}
	h.keys("S")
	h.wantExactMessage("Not available on a comment card")
	h.keys("U")
	h.wantExactMessage("Not available on a comment card")
	h.noOp()

	sh := stagedView(t, stageRepo(t))
	sh.openBody("g.txt")
	sh.comment(diff.Added, "G3", "check")
	sh.keys("]")
	if !sh.diff().onCard() {
		t.Fatal("the cursor is not on the card in the staged view")
	}
	sh.keys("U")
	sh.wantExactMessage("Not available on a comment card")
	sh.noOp()
}

func TestStageBackOnBinaryFileStagesTheFileLikeS(t *testing.T) {
	t.Parallel()
	var msgs, cached [2]string
	for i, key := range []string{"s", "S"} {
		r := testutil.NewRepo(t)
		r.Write("a.bin", "a\x00b\n")
		r.Write("z.txt", stageLines(5, nil))
		r.Commit("first")
		r.Write("a.bin", "a\x00c\n")
		r.Write("z.txt", stageLines(5, map[int]string{2: "Z2"}))
		h := newHarness(t, r, 120, 36)
		h.openBody("a.bin")
		h.doOp(key)
		msgs[i], cached[i] = h.message(), r.Git("diff", "--cached", "--name-only")
	}
	if msgs[0] != msgs[1] || cached[0] != cached[1] || cached[0] != "a.bin" {
		t.Errorf("messages %q, index %q", msgs, cached)
	}
}

func TestKeysViewShowsStageBackRows(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	rows := allKeys(keysView(t, h))
	if !hasRow(rows, "S", "stage, previous hunk", ":changes") || !hasRow(rows, "U", "unstage, previous hunk", ":changes") {
		t.Errorf("rows lack S or U:\n%s", linesOf(rows))
	}
	if hasRow(rows, "S", "", ":branches") || hasRow(rows, "U", "", ":commits") {
		t.Errorf("S or U shows in a table view:\n%s", linesOf(rows))
	}
}

func TestStageBackHasNoLegendHint(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nextHunkRepo(t), 140, 36)
	h.openBody("a.txt")
	if strings.Contains(h.legend(), "previous hunk") || strings.Contains(h.legend(), "<S>") || strings.Contains(h.legend(), "<U>") {
		t.Errorf("the legend shows the new keys:\n%s", h.legend())
	}
}

func TestStageBackKeysFastAndSlowAgree(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		staged bool
		start  string
		keys   []string
	}{
		{"S S", false, "l25", []string{"S", "S"}},
		{"S S S", false, "l25", []string{"S", "S", "S"}},
		{"S S U", false, "l25", []string{"S", "S", "U"}},
		{"s S", false, "l03", []string{"s", "S"}},
		{"s s S", false, "l03", []string{"s", "s", "S"}},
		{"S K s", false, "l25", []string{"S", "K", "s"}},
		{"S J S", false, "l12", []string{"S", "J", "S"}},
		{"S S s", false, "l25", []string{"S", "S", "s"}},
		{"U U", true, "l25", []string{"U", "U"}},
		{"U U u", true, "l25", []string{"U", "U", "u"}},
		{"u U", true, "l03", []string{"u", "U"}},
		{"U K u", true, "l25", []string{"U", "K", "u"}},
		{"U U S", true, "l25", []string{"U", "U", "S"}},
		{"u u", true, "l03", []string{"u", "u"}},
		{"u u u", true, "l03", []string{"u", "u", "u"}},
		{"U u", true, "l25", []string{"U", "u"}},
		{"u U", true, "l12", []string{"u", "U"}},
		{"u K u", true, "l12", []string{"u", "K", "u"}},
		{"u J u", true, "l03", []string{"u", "J", "u"}},
		{"u s", true, "l03", []string{"u", "s"}},
		{"s u", false, "l03", []string{"s", "u"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var cursor, cached, work, msg [2]string
			for i, fast := range []bool{true, false} {
				r := nextHunkRepo(t)
				var h *harness
				if c.staged {
					h = stagedView(t, r)
				} else {
					h = newHarness(t, r, 120, 36)
				}
				h.openBody("a.txt")
				h.goLine(diff.Removed, c.start)
				if fast {
					h.keys(c.keys...)
					if len(h.a.kq) == 0 {
						t.Fatal("no key waits: the keys are not typed fast")
					}
					h.finishAllOps()
				} else {
					for _, k := range c.keys {
						h.keys(k)
						h.finishAllOps()
					}
				}
				cursor[i], msg[i] = cursorLine(h), h.message()
				cached[i], work[i] = r.Git("diff", "--cached"), r.Git("diff")
			}
			if cursor[0] != cursor[1] || cached[0] != cached[1] || work[0] != work[1] || msg[0] != msg[1] {
				t.Errorf("fast and slow differ\ncursor %q / %q\nmessage %q / %q\nindex:\n%s\n---\n%s\nworktree:\n%s\n---\n%s",
					cursor[0], cursor[1], msg[0], msg[1], cached[0], cached[1], work[0], work[1])
			}
		})
	}
}

func repBlocks(n int, tail string) string {
	return strings.Repeat("x\n\n", n) + tail
}

func (h *harness) goNumbered(kind diff.Kind, n int) {
	h.t.Helper()
	h.keys("gg")
	for i := 0; i < 400; i++ {
		d := h.diff()
		if idx, ok := d.dv.CursorLine(); ok {
			l := d.dv.File().Lines[idx]
			if l.Kind == kind && (kind == diff.Added && l.New == n || kind == diff.Removed && l.Old == n) {
				return
			}
		}
		h.keys("j")
	}
	h.t.Fatalf("no %v line number %d", kind, n)
}

func (h *harness) wantChangedCursor(path string, kind diff.Kind, text string) {
	h.t.Helper()
	d := h.diff()
	idx, ok := d.dv.CursorLine()
	if !ok {
		h.t.Fatalf("the cursor is not on a code line:\n%s", h.screen())
	}
	if l := d.dv.File().Lines[idx]; d.path != path || l.Kind != kind || l.Text != text {
		h.t.Errorf("the cursor is on %s %s %q, want %s %s %q:\n%s", d.path, kindName(l.Kind), l.Text, path, kindName(kind), text, h.screen())
	}
}

func kindName(k diff.Kind) string {
	switch k {
	case diff.Added:
		return "added"
	case diff.Removed:
		return "removed"
	case diff.Gap:
		return "gap"
	}
	return "context"
}

// placePos is the compare-side position of the line i: its number, plus 0.5 when the line has none.
func placePos(f diff.File, i int) float64 {
	for j := i; j >= 0; j-- {
		if l := f.Lines[j]; l.New > 0 && l.Kind != diff.Gap {
			if j == i {
				return float64(l.New)
			}
			return float64(l.New) + 0.5
		}
	}
	return 0
}

func isChanged(l diff.Line) bool { return l.Kind == diff.Added || l.Kind == diff.Removed }

// hunkStartAbove returns the index of the start of the last hunk that starts above the position p.
func hunkStartAbove(f diff.File, p float64) (int, bool) {
	start, ok := 0, false
	for _, h := range f.Hunks {
		if placePos(f, h.Start) < p {
			start, ok = h.Start, true
		}
	}
	return start, ok
}

// changedAbove lists the changed lines that lie at positions above p.
func changedAbove(f diff.File, p float64) string {
	var b strings.Builder
	for i, l := range f.Lines {
		if isChanged(l) && placePos(f, i) < p {
			fmt.Fprintf(&b, "%s %q at %v\n", kindName(l.Kind), l.Text, placePos(f, i))
		}
	}
	return b.String()
}

// beforeSelection holds the file and the place of the lines that S or U will act on.
type beforeSelection struct {
	path  string
	file  diff.File
	rng   diff.Range
	place float64
}

func (h *harness) takeSelection() beforeSelection {
	h.t.Helper()
	d := h.diff()
	rng, ok := d.dv.Selection()
	if !ok || !d.dv.HasSelection() {
		h.t.Fatal("no selection")
	}
	f := d.dv.File()
	return beforeSelection{path: d.path, file: f, rng: rng, place: placePos(f, rng.Start)}
}

// wantRealigned fails unless git changed the stage of a changed row that the selection does not hold, or did not change one that it holds.
// The marks show it. The test opens the file again, so it must run after the checks of the cursor. A selection of rows of one stage is the only valid input.
func (h *harness) wantRealigned(b beforeSelection) {
	h.t.Helper()
	h.openFile(b.path)
	nf := h.diff().dv.File()
	if len(nf.Lines) != len(b.file.Lines) {
		h.t.Fatalf("the file has %d rows after the action and had %d before", len(nf.Lines), len(b.file.Lines))
	}
	for i, l := range nf.Lines {
		held := i >= b.rng.Start && i < b.rng.End && l.Changed()
		if (l.Stage != b.file.Lines[i].Stage) != held {
			return
		}
	}
	h.t.Fatalf("the test setup is wrong: git changed the stage of the selected rows only, so it did not realign the repeated lines")
}

// wantUsefulCursor checks that the cursor is on a changed row that the key can take.
func (h *harness) wantUsefulCursor(k stageKind) {
	h.t.Helper()
	d := h.diff()
	idx, ok := d.dv.CursorLine()
	if !ok {
		h.t.Fatalf("the cursor is not on a code line:\n%s", h.screen())
	}
	if l := d.dv.File().Lines[idx]; !l.Changed() || !takesOf(k)(l.Stage) {
		h.t.Errorf("the cursor is on row %d (%s) with stage %v, which the key cannot take:\n%s", idx, kindName(l.Kind), l.Stage, h.screen())
	}
}

// wantChangedAtOrAbove checks that the cursor is on a visible changed line of the file, at or above the position p.
func (h *harness) wantChangedAtOrAbove(path string, p float64) {
	h.t.Helper()
	d := h.diff()
	idx, ok := d.dv.CursorLine()
	if d.path != path || !ok {
		h.t.Fatalf("the body shows %q, want %q, with the cursor on a code line:\n%s", d.path, path, h.screen())
	}
	f := d.dv.File()
	if l := f.Lines[idx]; !isChanged(l) || placePos(f, idx) > p {
		h.t.Errorf("the cursor is on a %s line %q at position %v, want a changed line at or above %v:\n%s", kindName(l.Kind), l.Text, placePos(f, idx), p, h.screen())
	}
	if _, shown := d.dv.ScreenRow(idx); !shown {
		h.t.Errorf("the cursor line is not in view:\n%s", h.screen())
	}
}

// Git stages another equal row than the selected one. No useful row remains in the hunk, so the cursor goes to the last hunk of the previous file.
func TestStageBackSelectionRealignedLinesGoToPreviousFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", stageLines(10, nil))
	r.Write("rep.txt", repBlocks(12, ""))
	r.Commit("first")
	r.Write("a.txt", stageLines(10, map[int]string{5: "A5"}))
	r.Write("rep.txt", repBlocks(15, ""))
	h := newHarness(t, r, 120, 36)
	h.openBody("rep.txt")
	h.goNumbered(diff.Added, 27)
	h.keys("V", "j")
	b := h.takeSelection()
	h.doOp("S")
	h.wantCursor("a.txt -Ul05")
	wantState(t, r, "rep.txt", trio{index: repBlocks(13, "")})
	wantState(t, r, "a.txt", trio{index: stageLines(10, nil)})
	h.wantRealigned(b)
}

// Git stages another equal row than the selected one. No useful row remains in the hunk, so the cursor goes to the start of the previous hunk of the file.
func TestStageBackSelectionRealignedLinesGoToChangeAbove(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("rep.txt", "top\n"+stageLines(10, nil)+repBlocks(12, ""))
	r.Commit("first")
	r.Write("rep.txt", "TOP\n"+stageLines(10, nil)+repBlocks(15, ""))
	h := newHarness(t, r, 120, 36)
	h.openBody("rep.txt")
	h.goNumbered(diff.Added, 38)
	h.keys("V", "j")
	b := h.takeSelection()
	h.doOp("S")
	h.wantCursor("rep.txt -Utop")
	wantState(t, r, "rep.txt", trio{index: "top\n" + stageLines(10, nil) + repBlocks(13, "")})
	h.wantRealigned(b)
}

// Git unstages another equal row than the selected one. No useful row remains in the hunk, so the cursor goes to the last hunk of the previous file.
func TestUnstageBackSelectionRealignedLinesGoToPreviousFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", stageLines(10, nil))
	r.Write("rep.txt", repBlocks(15, ""))
	r.Commit("first")
	r.Write("a.txt", stageLines(10, map[int]string{5: "A5"}))
	r.Write("rep.txt", repBlocks(12, ""))
	h := stagedView(t, r)
	h.openBody("rep.txt")
	h.goNumbered(diff.Removed, 27)
	h.keys("V", "j")
	b := h.takeSelection()
	h.doOp("U")
	h.wantCursor("a.txt -Sl05")
	wantState(t, r, "rep.txt", trio{index: repBlocks(13, "")})
	wantState(t, r, "a.txt", trio{index: stageLines(10, map[int]string{5: "A5"})})
	h.wantRealigned(b)
}

func TestStageBackMixedHunkSelectionLandsOnChangedLine(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("rep.txt", repBlocks(12, ""))
	r.Commit("first")
	r.Write("rep.txt", repBlocks(5, "x\nM\n\n"))
	h := newHarness(t, r, 120, 36)
	h.openBody("rep.txt")
	h.goNumbered(diff.Added, 12)
	h.keys("V")
	b := h.takeSelection()
	h.doOp("S")
	h.wantChangedAtOrAbove("rep.txt", b.place)
	h.wantUsefulCursor(doStage)
}

func TestStageSelectionRealignedLinesAfterGoToChangedLine(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("rep.txt", repBlocks(12, ""))
	r.Commit("first")
	r.Write("rep.txt", "w\n\n"+repBlocks(14, ""))
	h := newHarness(t, r, 120, 36)
	h.openBody("rep.txt")
	h.goNumbered(diff.Added, 3)
	h.keys("V", "j")
	b := h.takeSelection()
	h.doOp("s")
	d := h.diff()
	idx, _ := d.dv.CursorLine()
	if k := d.dv.File().Lines[idx].Kind; k != diff.Added && k != diff.Removed {
		t.Errorf("the cursor is on a %s line:\n%s", kindName(k), h.screen())
	}
	h.wantUsefulCursor(doStage)
	h.wantRealigned(b)
}

func TestStageBackFirstFileSelectionWithNothingAboveGoesToNearestHunk(t *testing.T) {
	t.Parallel()
	for _, staged := range []bool{false, true} {
		r := nextHunkRepo(t)
		key, mark := "S", "S"
		h := newHarness(t, r, 120, 36)
		if staged {
			h, key, mark = stagedView(t, r), "U", "U"
		}
		h.openBody("a.txt")
		h.goLine(diff.Removed, "l03")
		h.keys("V", "j", "j", "j")
		h.doOp(key)
		h.wantCursor("a.txt +" + mark + "A4")
	}
}

const staleTail, staleTailNew = "q1\nq2\nq3\nq4\nq5\nq6\nEND\n", "q1\nq2\nq3\nq4\nq5\nq6\nEND2\n"

func staleRepo(t *testing.T) *testutil.Repo {
	r := testutil.NewRepo(t)
	base := []string{"x", "", "x", "x", "x", "y", "x", "", "x", "x", "", "", "x", "x", "", "", "x", "y", "x", "y", "", "", "", "", "x", "", "x", "", ""}
	work := []string{"x", "x", "y", "x", "", "x", "x", "x", "", "", "x", "", "", "x", "x", "", "", "x", "", "x", "y", "x", "y", "", "", "", "", "A3_0", "x", "", ""}
	r.Write("a.txt", strings.Join(base, "\n")+"\n"+staleTail)
	r.Commit("first")
	r.Write("a.txt", strings.Join(work, "\n")+"\n"+staleTailNew)
	return r
}

func TestStageBackRealignedHunksLandByPosition(t *testing.T) {
	t.Parallel()
	for _, selection := range []bool{true, false} {
		name := "plain"
		if selection {
			name = "selection"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, staleRepo(t), 120, 60)
			h.openBody("a.txt")
			h.goNumbered(diff.Removed, 25)
			if selection {
				h.keys("V", "j")
			}
			before := h.diff().dv.File()
			var place float64
			if selection {
				place = h.takeSelection().place
			} else {
				idx, _ := h.diff().dv.CursorLine()
				hk, _ := diff.HunkAt(before, idx)
				place = placePos(before, before.Hunks[hk].Start)
			}
			h.doOp("S")
			d := h.diff()
			after := d.dv.File()
			if changedAbove(before, place) == changedAbove(after, place) {
				t.Fatalf("the test setup is wrong: the repeated lines did not move (hunks %v before, %v after)", before.Hunks, after.Hunks)
			}
			want, ok := hunkStartAbove(after, place)
			if !ok {
				t.Fatalf("no hunk above the position %v in the new file", place)
			}
			idx, onLine := d.dv.CursorLine()
			if !onLine || idx != want {
				t.Errorf("the cursor is on line index %d, want the hunk start %d (hunks %v, position %v):\n%s", idx, want, after.Hunks, place, h.screen())
			}
			h.wantUsefulCursor(doStage)
		})
	}
}
