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

func TestUnstageMovesToNextHunkInMiddle(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l12")
	h.doOp("u")
	h.wantExactMessage("Unstaged the hunk at line 12 of a.txt")
	h.wantCursorOn("a.txt", diff.Removed, "l25")
}

func TestUnstageFirstHunkMovesToSecondHunk(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.doOp("u")
	h.wantCursorOn("a.txt", diff.Removed, "l12")
}

func TestUnstageRepeatedWalksHunkByHunk(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := stagedView(t, r)
	h.openBody("a.txt")
	h.doOp("u")
	h.doOp("u")
	h.wantCursorOn("a.txt", diff.Removed, "l25")
	h.doOp("u")
	h.wantCursorOn("b.txt", diff.Removed, "l05")
	wantGit(t, r, "a.txt", "diff", "--name-only")
	wantGit(t, r, "b.txt\nc.txt", "diff", "--cached", "--name-only")
}

func TestUnstageLastHunkMovesToNextFile(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l25")
	h.doOp("u")
	h.wantCursorOn("b.txt", diff.Removed, "l05")
}

func TestUnstageOnlyHunkOfFileMovesToNextFile(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("b.txt")
	h.doOp("u")
	h.wantCursorOn("c.txt", diff.Removed, "l03")
}

func TestUnstageLastHunkOfLastFileStaysAsStageDoes(t *testing.T) {
	t.Parallel()
	var got [2]string
	for i, key := range []string{"s", "u"} {
		r := nextHunkRepo(t)
		var h *harness
		if key == "u" {
			h = stagedView(t, r)
		} else {
			h = newHarness(t, r, 120, 36)
		}
		h.openBody("c.txt")
		h.goLine(diff.Removed, "l25")
		h.doOp(key)
		d := h.diff()
		if d.path != "c.txt" || !d.bodyFocused {
			t.Errorf("after %s the body shows %q:\n%s", key, d.path, h.screen())
		}
		idx, _ := d.dv.CursorLine()
		got[i] = fmt.Sprintf("%s:%d:%v", d.path, idx, d.dv.File().Lines[idx].Kind)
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
			h = stagedView(t, r)
		} else {
			h = newHarness(t, r, 120, 36)
		}
		h.openBody("a.txt")
		h.doOp(key)
		got[i] = h.diff().path
		if h.diff().hasFile {
			t.Errorf("after %s the view still shows a file:\n%s", key, h.screen())
		}
	}
	if got[0] != got[1] {
		t.Errorf("after s %q, after u %q", got[0], got[1])
	}
}

func TestUnstageSelectionOfFirstLinesGoesToFirstRemainingLine(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("v.txt")
	h.goLine(diff.Added, "N01")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursorOn("v.txt", diff.Added, "N03")
}

func TestUnstageSelectionInMiddleGoesToFirstRemainingLineAfterIt(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("v.txt")
	h.goLine(diff.Added, "N04")
	h.keys("V", "j", "j")
	h.doOp("u")
	h.wantCursorLine("v.txt", diff.Added, "N07")
}

func TestUnstageSelectionOfLastLinesGoesToFirstRemainingLineBeforeIt(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("v.txt")
	h.goLine(diff.Added, "N09")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursorLine("v.txt", diff.Added, "N01")
}

func TestUnstageSelectionOfWholeHunkMovesToNextHunk(t *testing.T) {
	t.Parallel()
	h := stagedView(t, nextHunkRepo(t))
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l03")
	h.keys("V", "j", "j", "j")
	h.doOp("u")
	h.wantCursorOn("a.txt", diff.Removed, "l12")
}

func TestUnstageSelectionOfRemovedLinesGoesToFirstRemainingRemovedLine(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l11")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursorOn("d.txt", diff.Removed, "l13")
}

func TestUnstageSelectionInMiddleOfRemovedLines(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l14")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursorLine("d.txt", diff.Removed, "l16")
}

func TestUnstageSelectionOfLastRemovedLinesGoesBeforeIt(t *testing.T) {
	t.Parallel()
	h := stagedView(t, valueRepo(t))
	h.openBody("d.txt")
	h.goLine(diff.Removed, "l19")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursorOn("d.txt", diff.Removed, "l11")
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
	h := stagedView(t, r)
	h.openBody("add.txt")
	h.goLine(diff.Added, "N05")
	h.doOp("u")
	h.wantCursorOn("add.txt", diff.Removed, "l35")
	wantGit(t, r, "add.txt\ndel.txt", "diff", "--cached", "--name-only")
}

func TestUnstageOfRemovedLinesHunkFindsNextHunkAfterTheNumbersShift(t *testing.T) {
	t.Parallel()
	h := stagedView(t, shiftRepo(t))
	h.openBody("del.txt")
	h.goLine(diff.Removed, "l15")
	h.doOp("u")
	h.wantCursorOn("del.txt", diff.Removed, "l35")
}

func TestUnstageRefusalsDoNotMoveTheCursor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(t *testing.T) *harness
		keys  []string
		msg   string
	}{
		{"unstaged view", func(t *testing.T) *harness { return newHarness(t, nextHunkRepo(t), 120, 36) }, nil, "Unstage works in the view of the staged changes (:diff HEAD INDEX)"},
		{"commit range", func(t *testing.T) *harness {
			r := nextHunkRepo(t)
			r.Commit("second")
			h := newHarness(t, r, 120, 36)
			h.command("diff HEAD~1 HEAD")
			return h
		}, nil, "Unstage works in the view of the staged changes (:diff HEAD INDEX)"},
		{"no hunk under the cursor", func(t *testing.T) *harness { return stagedView(t, nextHunkRepo(t)) }, []string{"G"}, "No hunk under the cursor"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := c.setup(t)
			h.openBody("a.txt")
			h.goLine(diff.Removed, "l12")
			h.keys(c.keys...)
			before := cursorLine(h)
			h.keys("u")
			h.noOp()
			h.wantExactMessage(c.msg)
			if after := cursorLine(h); after != before {
				t.Errorf("the cursor moved from %q to %q", before, after)
			}
		})
	}
}

func TestUnstageFailureKeepsCursor(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := stagedView(t, r)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l12")
	before := cursorLine(h)
	r.Write("a.txt", stageLines(30, map[int]string{3: "A3", 4: "A4", 12: "A12", 25: "A25", 30: "tail"}))
	r.Git("add", "a.txt")
	h.doOp("u")
	h.wantExactMessage(fileChangedText)
	if after := cursorLine(h); after != before {
		t.Errorf("the cursor moved from %q to %q", before, after)
	}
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
			h = stagedView(t, r)
		} else {
			h = newHarness(t, r, 120, 36)
		}
		h.openBody("a.bin")
		h.doOp(key)
		cursor[i] = cursorLine(h)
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
			h = stagedView(t, r)
		} else {
			if err := os.Remove(filepath.Join(r.Dir, "a.txt")); err != nil {
				t.Fatal(err)
			}
			h = newHarness(t, r, 120, 36)
		}
		h.openBody("a.txt")
		h.doOp(key)
		cursor[i] = cursorLine(h)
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
	h := stagedView(t, r)
	h.openTree("a.txt")
	h.doOp("u")
	d := h.diff()
	if d.bodyFocused {
		t.Errorf("the focus moved to the body:\n%s", h.screen())
	}
	if d.tr.Current() != "b.txt" {
		t.Errorf("the tree shows %q, want b.txt", d.tr.Current())
	}
	wantGit(t, r, "a.txt", "diff", "--name-only")
}

func TestUnstageQueuedKeyStopsAtFileBoundary(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := stagedView(t, r)
	h.openBody("b.txt")
	h.keys("u", "u")
	h.finishAllOps()
	if d := h.diff(); d.path != "c.txt" {
		t.Fatalf("the body shows %q:\n%s", d.path, h.screen())
	}
	wantNote(t, h, "Unstaged the hunk at line 5 of b.txt")
	if got := r.Git("diff", "--name-only"); got != "b.txt" {
		t.Errorf("unstaged files %q, want b.txt", got)
	}
	h.wantCursorOn("c.txt", diff.Removed, "l03")
}

func TestUnstageQueuedKeyStopsAtFileBoundaryWhenTheFileStays(t *testing.T) {
	t.Parallel()
	r := nextHunkRepo(t)
	h := stagedView(t, r)
	h.openBody("a.txt")
	h.goLine(diff.Removed, "l25")
	h.keys("u", "u")
	if len(h.a.kq) == 0 {
		t.Fatal("no key waits")
	}
	h.finishAllOps()
	if d := h.diff(); d.path != "b.txt" {
		t.Fatalf("the body shows %q:\n%s", d.path, h.screen())
	}
	wantNote(t, h, "Unstaged the hunk at line 25 of a.txt")
	if got := r.Git("diff", "--name-only"); got != "a.txt" {
		t.Errorf("unstaged files %q, want a.txt", got)
	}
	if got := r.Git("diff", "--cached", "--name-only"); got != "a.txt\nb.txt\nc.txt" {
		t.Errorf("staged files %q, the file a.txt must stay staged", got)
	}
	h.wantCursorOn("b.txt", diff.Removed, "l05")
}

func TestUnstageSelectionOfTrailingRemovedLinesGoesToRemainingLineBefore(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("f.txt", "k1\nk2\nk3\np\nx\ny\n")
	r.Commit("first")
	r.Write("f.txt", "k1\nk2\nk3\n")
	h := stagedView(t, r)
	h.openBody("f.txt")
	h.goLine(diff.Removed, "x")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursorOn("f.txt", diff.Removed, "p")
}

func TestUnstageSelectionOfTrailingRemovedAndAddedLinesGoesToRemainingLineBefore(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("f.txt", "k1\nk2\nk3\np\nx\n")
	r.Commit("first")
	r.Write("f.txt", "k1\nk2\nk3\nA\n")
	h := stagedView(t, r)
	h.openBody("f.txt")
	h.goLine(diff.Removed, "x")
	h.keys("V", "j")
	h.doOp("u")
	h.wantCursorOn("f.txt", diff.Removed, "p")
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
	h := stagedView(t, r)
	h.openBody("f.txt")
	if !h.diff().dv.File().Partial {
		t.Fatal("the file is not partial")
	}
	h.goLine(diff.Removed, "L00101")
	h.keys("V", "j", "j", "j", "j")
	h.doOp("u")
	h.wantCursorOn("f.txt", diff.Removed, "L00100")
}

func TestStageSelectionInPartialFileGoesToRemainingLine(t *testing.T) {
	t.Parallel()
	base, work := bigFileTexts()
	r := testutil.NewRepo(t)
	r.Write("f.txt", base)
	r.Commit("first")
	r.Write("f.txt", work)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.goLine(diff.Removed, "L00101")
	h.keys("V", "j", "j", "j", "j")
	h.doOp("s")
	h.wantCursorOn("f.txt", diff.Removed, "L00100")
}
