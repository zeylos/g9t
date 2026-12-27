package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// allStagedChanges opens the changes view on a repository where each change is staged.
func allStagedChanges(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	r.Git("add", "-A")
	return changesView(t, r)
}

// plainCursor describes the cursor with no stage mark, so that the views of s and of u can be compared.
func plainCursor(h *harness) string {
	h.t.Helper()
	d := h.diff()
	idx, ok := d.dv.CursorLine()
	if !ok {
		return d.path + ":none"
	}
	l := d.dv.File().Lines[idx]
	return fmt.Sprintf("%s:%v:%s", d.path, l.Kind, l.Text)
}

// wantCursorInView checks the cursor row and that the row shows on the screen.
func wantCursorInView(h *harness, want string) {
	h.t.Helper()
	h.wantCursor(want)
	d := h.diff()
	if idx, ok := d.dv.CursorLine(); !ok {
		h.t.Errorf("the cursor is not on a code line:\n%s", h.screen())
	} else if _, shown := d.dv.ScreenRow(idx); !shown {
		h.t.Errorf("the cursor line is not in view:\n%s", h.screen())
	}
}

// wantCursorAtHunkStart checks the cursor row and that the cursor is on the first changed row of a hunk.
func wantCursorAtHunkStart(h *harness, want string) {
	h.t.Helper()
	wantCursorInView(h, want)
	d := h.diff()
	idx, _ := d.dv.CursorLine()
	f := d.dv.File()
	if hunk, in := diff.HunkAt(f, idx); !in || f.Hunks[hunk].Start != idx {
		h.t.Errorf("the cursor is not at the start of a hunk")
	}
}

func wantScreenRows(h *harness, rows ...string) {
	h.t.Helper()
	if got := h.rows(); !slices.Equal(got, rows) {
		h.t.Errorf("rows %q, want %q", got, rows)
	}
}

func TestUnstageMovesToNextHunkInMiddle(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("a.txt")
	h.goTo("-Sl12")
	h.doOp("u")
	h.wantExactMessage("Unstaged hunk (2 lines)")
	wantCursorAtHunkStart(h, "a.txt -Sl25")
	wantState(t, r, "a.txt", trio{index: stageLines(30, map[int]string{3: "A3", 4: "A4", 25: "A25"})})
}

func TestUnstageFirstHunkMovesToSecondHunk(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.doOp("u")
	wantCursorAtHunkStart(h, "a.txt -Sl12")
	if got := h.rows()[0:5]; !slices.Equal(got, []string{" l01", " l02", "-Ul03", "-Ul04", "+UA3"}) {
		t.Errorf("rows %q: the first hunk must be unstaged", got)
	}
}

func TestUnstageRepeatedWalksHunkByHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("a.txt")
	h.doOp("u")
	h.doOp("u")
	wantCursorAtHunkStart(h, "a.txt -Sl25")
	h.doOp("u")
	wantCursorAtHunkStart(h, "b.txt -Sl05")
	wantGit(t, r, "a.txt", "diff", "--name-only")
	wantGit(t, r, "b.txt\nc.txt", "diff", "--cached", "--name-only")
}

func TestUnstageLastHunkMovesToNextFile(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.goTo("-Sl25")
	h.doOp("u")
	wantCursorAtHunkStart(h, "b.txt -Sl05")
}

func TestUnstageOnlyHunkOfFileMovesToNextFile(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, nextHunkRepo(t))
	h.openBody("b.txt")
	h.doOp("u")
	wantCursorAtHunkStart(h, "c.txt -Sl03")
}

func TestUnstageLastHunkOfLastFileStaysAsStageDoes(t *testing.T) {
	t.Parallel()
	var got [2]string
	for i, key := range []string{"s", "u"} {
		r := nextHunkRepo(t)
		var h *harness
		if key == "u" {
			h = allStagedChanges(t, r)
		} else {
			h = changesView(t, r)
		}
		h.openBody("c.txt")
		h.goTo(map[string]string{"s": "-Ul25", "u": "-Sl25"}[key])
		h.doOp(key)
		d := h.diff()
		if d.path != "c.txt" || !d.bodyFocused {
			t.Errorf("after %s the body shows %q:\n%s", key, d.path, h.screen())
		}
		got[i] = plainCursor(h)
	}
	if got[0] != got[1] {
		t.Errorf("cursor after s %q, after u %q", got[0], got[1])
	}
}

func TestUnstageOnlyHunkOfOnlyFileShowsNoChangesAsStageDoes(t *testing.T) {
	t.Parallel()
	var got [2]string
	for i, key := range []string{"s", "u"} {
		r := testutil.NewRepo(t)
		r.Write("a.txt", stageLines(10, nil))
		r.Commit("first")
		r.Write("a.txt", stageLines(10, map[int]string{5: "A5"}))
		var h *harness
		if key == "u" {
			h = allStagedChanges(t, r)
		} else {
			h = changesView(t, r)
		}
		h.openBody("a.txt")
		h.doOp(key)
		got[i] = plainCursor(h)
		if !h.diff().hasFile {
			t.Errorf("after %s the view shows no file:\n%s", key, h.screen())
		}
		mark := map[string]string{"s": "S", "u": "U"}[key]
		wantScreenRows(h, " l01", " l02", " l03", " l04", "-"+mark+"l05", "+"+mark+"A5", " l06", " l07", " l08", " l09", " l10")
	}
	if got[0] != got[1] {
		t.Errorf("after s %q, after u %q", got[0], got[1])
	}
}

func TestUnstageSelectionOfFirstLinesGoesToFirstRemainingLine(t *testing.T) {
	t.Parallel()
	r := valueRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("v.txt")
	h.goTo("+SN01")
	h.keys("V", "j")
	h.doOp("u")
	h.wantExactMessage("Unstaged 2 lines")
	h.wantCursor("v.txt +SN03")
	wantState(t, r, "v.txt", trio{index: stageLines(30, map[int]string{
		10: "l10\nN03\nN04\nN05\nN06\nN07\nN08\nN09\nN10", 28: "V28",
	})})
}

func TestUnstageSelectionInMiddleGoesToFirstRemainingLineAfterIt(t *testing.T) {
	t.Parallel()
	r := valueRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("v.txt")
	h.goTo("+SN04")
	h.keys("V", "j", "j")
	h.doOp("u")
	h.wantCursor("v.txt +SN07")
	wantState(t, r, "v.txt", trio{index: stageLines(30, map[int]string{
		10: "l10\nN01\nN02\nN03\nN07\nN08\nN09\nN10", 28: "V28",
	})})
}

func TestUnstageSelectionOfLastLinesGoesToFirstRemainingLineBeforeIt(t *testing.T) {
	t.Parallel()
	r := valueRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("v.txt")
	h.goTo("+SN09")
	h.keys("V", "j")
	h.doOp("u")
	// D11: nothing remains after the selection in the hunk, so the cursor goes to the next hunk that has a staged row.
	h.wantCursor("v.txt -Sl28")
	wantState(t, r, "v.txt", trio{index: stageLines(30, map[int]string{
		10: "l10\nN01\nN02\nN03\nN04\nN05\nN06\nN07\nN08", 28: "V28",
	})})
}

func TestUnstageSelectionOfWholeHunkMovesToNextHunk(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.goTo("-Sl03")
	h.keys("V", "j", "j", "j")
	h.doOp("u")
	wantCursorAtHunkStart(h, "a.txt -Sl12")
}

func TestUnstageSelectionOfRemovedLinesGoesToFirstRemainingRemovedLine(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, valueRepo(t))
	h.openBody("d.txt")
	h.goTo("-Sl11")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursor("d.txt -Sl13")
}

func TestUnstageSelectionInMiddleOfRemovedLines(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, valueRepo(t))
	h.openBody("d.txt")
	h.goTo("-Sl14")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursor("d.txt -Sl16")
}

func TestUnstageSelectionOfLastRemovedLinesGoesBeforeIt(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, valueRepo(t))
	h.openBody("d.txt")
	h.goTo("-Sl19")
	h.keys("V", "j")
	h.doOp("u")
	// D11: nothing remains after the selection in the hunk, so the cursor goes to the next file with a staged row.
	h.wantCursor("v.txt +SN01")
}

// shiftRepo has a hunk of 10 added lines and a hunk of 10 removed lines, each followed by a one-line hunk.
func shiftRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("add.txt", stageLines(40, nil))
	r.Write("del.txt", stageLines(40, nil))
	r.Commit("first")
	del := map[int]string{35: "X35"}
	for i := 11; i <= 20; i++ {
		del[i] = ""
	}
	r.Write("del.txt", stageLines(40, del))
	r.Write("add.txt", stageLines(40, map[int]string{
		10: "l10\nN01\nN02\nN03\nN04\nN05\nN06\nN07\nN08\nN09\nN10", 35: "X35",
	}))
	return r
}

func TestUnstageOfAddedLinesHunkFindsNextHunkAfterTheNumbersShift(t *testing.T) {
	t.Parallel()
	r := shiftRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("add.txt")
	h.goTo("+SN05")
	h.doOp("u")
	wantCursorAtHunkStart(h, "add.txt -Sl35")
	wantGit(t, r, "add.txt\ndel.txt", "diff", "--cached", "--name-only")
	wantState(t, r, "add.txt", trio{index: stageLines(40, map[int]string{35: "X35"})})
}

func TestUnstageOfRemovedLinesHunkFindsNextHunkAfterTheNumbersShift(t *testing.T) {
	t.Parallel()
	h := allStagedChanges(t, shiftRepo(t))
	h.openBody("del.txt")
	h.goTo("-Sl15")
	h.doOp("u")
	wantCursorAtHunkStart(h, "del.txt -Sl35")
}

func TestUnstageRefusalsDoNotMoveTheCursor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(t *testing.T) *harness
		row   string
		keys  []string
		msg   string
	}{
		{"nothing is staged", func(t *testing.T) *harness { return changesView(t, nextHunkRepo(t)) }, "-Ul12", nil, "Nothing to unstage in this hunk"},
		{"commit range", func(t *testing.T) *harness {
			r := nextHunkRepo(t)
			r.Commit("second")
			h := newHarness(t, r, 120, 36)
			h.command("diff HEAD~1 HEAD")
			return h
		}, "", nil, "Unstage works in the changes view (:diff)"},
		{"no hunk under the cursor", func(t *testing.T) *harness { return allStagedChanges(t, nextHunkRepo(t)) }, "-Sl12", []string{"G"}, "No hunk under the cursor"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.setup(t)
			h.openBody("a.txt")
			if c.row == "" {
				h.goLine(diff.Removed, "l12")
			} else {
				h.goTo(c.row)
			}
			h.keys(c.keys...)
			before := plainCursor(h)
			h.keys("u")
			h.noOp()
			h.wantExactMessage(c.msg)
			if after := plainCursor(h); after != before {
				t.Errorf("the cursor moved from %q to %q", before, after)
			}
		})
	}
}

func TestUnstageFailureKeepsCursor(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("a.txt")
	h.goTo("-Sl12")
	before := h.cursor()
	r.Write("a.txt", stageLines(30, map[int]string{3: "A3", 4: "A4", 12: "A12", 25: "A25", 30: "tail"}))
	r.Git("add", "a.txt")
	h.doOp("u")
	h.wantExactMessage(fileChangedText)
	if after := h.cursor(); after != before {
		t.Errorf("the cursor moved from %q to %q", before, after)
	}
	wantState(t, r, "a.txt", trio{index: stageLines(30, map[int]string{3: "A3", 4: "A4", 12: "A12", 25: "A25", 30: "tail"})})
}

func TestUnstageOnBinaryFileMovesAsStageDoes(t *testing.T) {
	t.Parallel()
	var cursor, cached [2]string
	for i, key := range []string{"s", "u"} {
		r := testutil.NewRepo(t)
		r.Write("a.bin", "a\x00b\n")
		r.Write("z.txt", stageLines(5, nil))
		r.Commit("first")
		r.Write("a.bin", "a\x00c\n")
		r.Write("z.txt", stageLines(5, map[int]string{2: "Z2"}))
		var h *harness
		if key == "u" {
			h = allStagedChanges(t, r)
		} else {
			h = changesView(t, r)
		}
		h.openBody("a.bin")
		h.doOp(key)
		cursor[i] = plainCursor(h)
		cached[i] = r.Git("diff", "--cached", "--name-only")
	}
	if cursor[0] != cursor[1] {
		t.Errorf("cursor after s %q, after u %q", cursor[0], cursor[1])
	}
	if cached[0] != "a.bin" || cached[1] != "z.txt" {
		t.Errorf("index after s %q, after u %q", cached[0], cached[1])
	}
}

func TestUnstageDeletedFileMovesAsStageDoes(t *testing.T) {
	t.Parallel()
	var cursor, cached [2]string
	for i, key := range []string{"s", "u"} {
		r := testutil.NewRepo(t)
		r.Write("a.txt", stageLines(5, nil))
		r.Write("z.txt", stageLines(5, nil))
		r.Commit("first")
		r.Write("z.txt", stageLines(5, map[int]string{2: "Z2"}))
		var h *harness
		if key == "u" {
			r.Git("rm", "-q", "a.txt")
			h = allStagedChanges(t, r)
		} else {
			if err := os.Remove(filepath.Join(r.Dir, "a.txt")); err != nil {
				t.Fatal(err)
			}
			h = changesView(t, r)
		}
		h.openBody("a.txt")
		h.doOp(key)
		cursor[i] = plainCursor(h)
		cached[i] = r.Git("diff", "--cached", "--name-only")
	}
	if cursor[0] != cursor[1] {
		t.Errorf("cursor after s %q, after u %q", cursor[0], cursor[1])
	}
	if cached[0] != "a.txt" || cached[1] != "z.txt" {
		t.Errorf("index after s %q, after u %q", cached[0], cached[1])
	}
}

func TestUnstageInFileTreeHasNoCursorRule(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := allStagedChanges(t, r)
	h.openTree("a.txt")
	h.doOp("u")
	d := h.diff()
	if d.bodyFocused {
		t.Errorf("the focus moved to the body:\n%s", h.screen())
	}
	// The file stays in the view with its rows unstaged, so the tree cursor stays on it.
	if d.tr.Current() != "a.txt" {
		t.Errorf("the tree shows %q, want a.txt", d.tr.Current())
	}
	wantGit(t, r, "a.txt", "diff", "--name-only")
	wantGit(t, r, "b.txt\nc.txt", "diff", "--cached", "--name-only")
}

func TestUnstageQueuedKeyStopsAtFileBoundary(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("b.txt")
	h.keys("u", "u")
	h.finishAllOps()
	if d := h.diff(); d.path != "c.txt" {
		t.Fatalf("the body shows %q:\n%s", d.path, h.screen())
	}
	wantNote(t, h, "Unstaged hunk (2 lines)")
	if got := r.Git("diff", "--name-only"); got != "b.txt" {
		t.Errorf("unstaged files %q, want b.txt", got)
	}
	wantCursorAtHunkStart(h, "c.txt -Sl03")
}

func TestUnstageQueuedKeyStopsAtFileBoundaryWhenTheFileStays(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := allStagedChanges(t, r)
	h.openBody("a.txt")
	h.goTo("-Sl25")
	h.keys("u", "u")
	if len(h.a.kq) == 0 {
		t.Fatal("no key waits")
	}
	h.finishAllOps()
	if d := h.diff(); d.path != "b.txt" {
		t.Fatalf("the body shows %q:\n%s", d.path, h.screen())
	}
	wantNote(t, h, "Unstaged hunk (2 lines)")
	if got := r.Git("diff", "--name-only"); got != "a.txt" {
		t.Errorf("unstaged files %q, want a.txt", got)
	}
	if got := r.Git("diff", "--cached", "--name-only"); got != "a.txt\nb.txt\nc.txt" {
		t.Errorf("staged files %q, the file a.txt must stay staged", got)
	}
	wantCursorAtHunkStart(h, "b.txt -Sl05")
}

func TestUnstageSelectionOfTrailingRemovedLinesGoesToRemainingLineBefore(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("f.txt", "k1\nk2\nk3\np\nx\ny\n")
	r.Commit("first")
	r.Write("f.txt", "k1\nk2\nk3\n")
	h := allStagedChanges(t, r)
	h.openBody("f.txt")
	h.goTo("-Sx")
	h.keys("V", "j")
	h.doOp("u")
	// No staged row remains after the selection and no hunk follows: the cursor goes to the staged row before it.
	h.wantCursor("f.txt -Sp")
	wantState(t, r, "f.txt", trio{index: "k1\nk2\nk3\nx\ny\n"})
}

func TestUnstageSelectionOfTrailingRemovedAndAddedLinesGoesToRemainingLineBefore(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("f.txt", "k1\nk2\nk3\np\nx\n")
	r.Commit("first")
	r.Write("f.txt", "k1\nk2\nk3\nA\n")
	h := allStagedChanges(t, r)
	h.openBody("f.txt")
	h.goTo("-Sx")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursor("f.txt -Sp")
	wantState(t, r, "f.txt", trio{index: "k1\nk2\nk3\nx\n"})
}

var bigFile struct {
	once       sync.Once
	base, work string
}

// bigFileTexts returns a file of 21000 lines, which git shows as a partial diff, and the same file with the lines 100 to 105 deleted.
func bigFileTexts() (string, string) {
	bigFile.once.Do(func() {
		lines := make([]string, 21000)
		for i := range lines {
			lines[i] = fmt.Sprintf("L%05d", i)
		}
		bigFile.base = propText(lines)
		bigFile.work = propText(slices.Delete(lines, 100, 106))
	})
	return bigFile.base, bigFile.work
}

func TestUnstageSelectionInPartialFileGoesToRemainingLine(t *testing.T) {
	t.Parallel()
	base, work := bigFileTexts()
	r := testutil.NewRepo(t)
	r.Write("f.txt", base)
	r.Commit("first")
	r.Write("f.txt", work)
	h := allStagedChanges(t, r)
	h.openBody("f.txt")
	if !h.diff().dv.File().Partial {
		t.Fatal("the file is not partial")
	}
	h.goTo("-SL00101")
	h.keys("V", "j", "j", "j", "j")
	h.doOp("u")
	// No staged row remains after the selection and no hunk follows: the cursor goes to the staged row before it.
	h.wantCursor("f.txt -SL00100")
	if got := rowsAroundHunk(h, "L00100"); !slices.Equal(got, []string{" L00099", "-SL00100", "-UL00101", "-UL00102", "-UL00103", "-UL00104", "-UL00105", " L00106"}) {
		t.Errorf("rows %q", got)
	}
}

func TestStageSelectionInPartialFileGoesToRemainingLine(t *testing.T) {
	t.Parallel()
	base, work := bigFileTexts()
	r := testutil.NewRepo(t)
	r.Write("f.txt", base)
	r.Commit("first")
	r.Write("f.txt", work)
	h := changesView(t, r)
	h.openBody("f.txt")
	h.goTo("-UL00101")
	h.keys("V", "j", "j", "j", "j")
	h.doOp("s")
	// No unstaged row remains after the selection and no hunk follows: the cursor goes to the unstaged row before it.
	h.wantCursor("f.txt -UL00100")
	if got := rowsAroundHunk(h, "L00100"); !slices.Equal(got, []string{" L00099", "-UL00100", "-SL00101", "-SL00102", "-SL00103", "-SL00104", "-SL00105", " L00106"}) {
		t.Errorf("rows %q", got)
	}
}

// rowsAroundHunk returns the eight rows from the row before the first removed row of the hunk.
func rowsAroundHunk(h *harness, first string) []string {
	h.t.Helper()
	rows := h.rows()
	for i, r := range rows {
		if len(r) > 2 && r[0] == '-' && r[2:] == first {
			return rows[i-1 : i+7]
		}
	}
	h.t.Fatalf("no removed row %q in %v", first, rows)
	return nil
}
