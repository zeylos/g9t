package app

import (
	"slices"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func edits(n int, m map[int]string) string { return stageLines(n, m) }

// cursorRepo has a.txt (unstaged hunks at 3, 12 and 25), b.txt (all staged), c.txt (unstaged hunks at 4 and 20),
// d.txt (a staged hunk at 2 and an unstaged hunk at 15) and e.txt (staged hunks at 4 and 20).
func cursorRepo(t testing.TB) *testutil.Repo {
	t.Helper()
	base := stageLines(30, nil)
	return trioRepo(t, map[string]trio{
		"a.txt": {head: base, index: base, work: edits(30, map[int]string{3: "A3", 12: "A12", 25: "A25"})},
		"b.txt": {head: base, index: edits(30, map[int]string{5: "B5"}), work: edits(30, map[int]string{5: "B5"})},
		"c.txt": {head: base, index: base, work: edits(30, map[int]string{4: "C4", 20: "C20"})},
		"d.txt": {head: base, index: edits(30, map[int]string{2: "D2"}), work: edits(30, map[int]string{2: "D2", 15: "D15"})},
		"e.txt": {head: base, index: edits(30, map[int]string{4: "E4", 20: "E20"}), work: edits(30, map[int]string{4: "E4", 20: "E20"})},
	})
}

func TestChangesCursorAfterS(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		path string
		row  string
		keys []string
		want string
	}{
		{"the next hunk of the file", "a.txt", "-Ul03", []string{"s"}, "a.txt -Ul12"},
		{"from inside the hunk", "a.txt", "+UA3", []string{"s"}, "a.txt -Ul12"},
		{"the second hunk goes to the third", "a.txt", "-Ul12", []string{"s"}, "a.txt -Ul25"},
		{"the last hunk of a file goes to the next file with work, over a staged file", "a.txt", "-Ul25", []string{"s"}, "c.txt -Ul04"},
		{"the last hunk of a file goes to the first useful hunk of the next file", "c.txt", "-Ul20", []string{"s"}, "d.txt -Ul15"},
		{"the last useful hunk of the last file stays", "d.txt", "-Ul15", []string{"s"}, "d.txt -Sl15"},
		{"the first hunk of d skips its staged hunk", "d.txt", "-Sl02", []string{"s"}, "d.txt -Sl02"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, cursorRepo(t))
			h.openBody(c.path)
			h.goTo(c.row)
			h.pressAndFinish(c.keys...)
			h.wantCursor(c.want)
		})
	}
}

func TestChangesCursorAfterBackS(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		path string
		row  string
		want string
	}{
		{"the previous hunk of the file", "a.txt", "-Ul12", "a.txt -Ul03"},
		{"the last hunk goes to the one before", "a.txt", "-Ul25", "a.txt -Ul12"},
		{"the first hunk of a file goes to the last useful hunk of the previous file with work", "c.txt", "-Ul04", "a.txt -Ul25"},
		{"the first hunk of the first file stays", "a.txt", "-Ul03", "a.txt -Sl03"},
		{"d goes back over nothing in its file to c", "d.txt", "-Ul15", "c.txt -Ul20"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, cursorRepo(t))
			h.openBody(c.path)
			h.goTo(c.row)
			h.pressAndFinish("S")
			h.wantCursor(c.want)
		})
	}
}

func TestChangesCursorAfterU(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		path string
		row  string
		keys []string
		want string
	}{
		{"the first staged hunk goes to the next staged file", "d.txt", "-Sl02", []string{"u"}, "e.txt -Sl04"},
		{"the first hunk of e goes to the next one", "e.txt", "-Sl04", []string{"u"}, "e.txt -Sl20"},
		{"the last hunk of the last file stays", "e.txt", "-Sl20", []string{"u"}, "e.txt -Ul20"},
		{"the single hunk of b goes over the next unstaged files", "b.txt", "-Sl05", []string{"u"}, "d.txt -Sl02"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, cursorRepo(t))
			h.openBody(c.path)
			h.goTo(c.row)
			h.pressAndFinish(c.keys...)
			h.wantCursor(c.want)
		})
	}
}

func TestChangesCursorAfterBackU(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		path string
		row  string
		want string
	}{
		{"the last hunk goes to the first", "e.txt", "-Sl20", "e.txt -Sl04"},
		{"the first hunk of e goes to the last staged hunk of d", "e.txt", "-Sl04", "d.txt -Sl02"},
		{"the first staged hunk of d goes to b", "d.txt", "-Sl02", "b.txt -Sl05"},
		{"the first staged file stays", "b.txt", "-Sl05", "b.txt -Ul05"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, cursorRepo(t))
			h.openBody(c.path)
			h.goTo(c.row)
			h.pressAndFinish("U")
			h.wantCursor(c.want)
		})
	}
}

// selRepo has m.txt (see mixedFile) and a second file with an unstaged hunk after it.
func selRepo(t testing.TB) *testutil.Repo {
	t.Helper()
	return trioRepo(t, map[string]trio{
		"m.txt": mixedFile(),
		"z.txt": {head: stageLines(10, nil), index: stageLines(10, nil), work: stageLines(10, map[int]string{5: "Z5"})},
	})
}

func TestChangesCursorAfterASelection(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		from, to string
		key      string
		want     string
	}{
		{"s on the index only row goes to the row that remains in the hunk", "-IS10", "-IS10", "s", "m.txt +UW10"},
		{"s on the first rows of a hunk goes to the first useful row after", "-Ul15", "-Ul15", "s", "m.txt +UW15"},
		{"s on a whole hunk goes to the next useful hunk", "-Ul15", "+UW15", "s", "m.txt -Ul18"},
		{"u on the last staged row of a hunk goes to the next useful hunk", "+SS3", "+SS3", "u", "m.txt -Sl10"},
		{"u on the index only row goes to the staged row before it in the hunk", "-IS10", "-IS10", "u", "m.txt -Sl10"},
		{"S on the added row goes to the index only row before it", "+UW10", "+UW10", "S", "m.txt -IS10"},
		{"S on the last row of a hunk goes to the last useful row before", "+UW15", "+UW15", "S", "m.txt -Ul15"},
		{"U on the second row goes to the staged row before it", "+SS3", "+SS3", "U", "m.txt -Sl03"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, selRepo(t))
			h.openBody("m.txt")
			h.selectRows(c.from, c.to)
			h.pressAndFinish(c.key)
			h.wantCursor(c.want)
			if h.diff().dv.HasSelection() {
				t.Error("the selection stays")
			}
		})
	}
}

func TestChangesCursorToAnIndexOnlyRowAtTheStartOfAHunk(t *testing.T) {
	t.Parallel()
	base := stageLines(20, nil)
	r := trioRepo(t, map[string]trio{
		"i.txt": {head: base, index: edits(20, map[int]string{9: "l09\nIX"}), work: edits(20, map[int]string{3: "W3", 10: "W10"})},
	})
	h := changesView(t, r)
	h.openBody("i.txt")
	if got := h.rows(); !slices.Contains(got, "-IIX") {
		t.Fatalf("no index only row in %v", got)
	}
	h.goTo("-Ul03")
	h.pressAndFinish("s")
	h.wantCursor("i.txt -IIX")
	h = changesView(t, r)
	h.openBody("i.txt")
	h.selectRows("-IIX", "-IIX")
	h.pressAndFinish("s")
	h.wantCursor("i.txt -Ul10")
}

func TestChangesCursorToAFileWithNoMergedLines(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{
		"a.txt": {head: stageLines(10, nil), index: stageLines(10, nil), work: stageLines(10, map[int]string{4: "A4"})},
		"z.bin": {head: "a\x00b\n", index: "a\x00b\n", work: "a\x00c\n"},
	})
	h := changesView(t, r)
	h.openBody("a.txt")
	h.pressAndFinish("s")
	if d := h.diff(); d.path != "z.bin" || len(d.dv.File().Lines) != 0 {
		t.Fatalf("the screen shows %q with %d rows", d.path, len(d.dv.File().Lines))
	}
	h.pressAndFinish("s")
	h.wantExactMessage("Staged z.bin")
	wantState(t, r, "z.bin", trio{index: "a\x00c\n"})
}

func TestChangesCursorSkipsAConflictFile(t *testing.T) {
	t.Parallel()
	r, _ := mergeConflictRepo(t)
	r.Write("a.txt", "x\ny\n")
	h := changesView(t, r)
	h.openBody("a.txt")
	h.pressAndFinish("s")
	if d := h.diff(); d.path != "a.txt" {
		t.Errorf("the screen shows %q, want a.txt", d.path)
	}
	if got := r.Git("ls-files", "-u"); got == "" {
		t.Error("the conflict is gone")
	}
}

func TestChangesCursorAfterDiscardKeepsItsPlace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		row  string
		sel  string
		want string
	}{
		{"on the hunk start", "-Ul12", "", "a.txt  l12"},
		{"on an added row goes to the row below on a tie", "+UA12", "", "a.txt  l13"},
		{"the first hunk", "-Ul03", "", "a.txt  l03"},
		{"a selection of one row", "+UA25", "+UA25", "a.txt  l26"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, cursorRepo(t))
			h.openBody("a.txt")
			if c.sel != "" {
				h.selectRows(c.row, c.sel)
			} else {
				h.goTo(c.row)
			}
			h.keys("<C-x>")
			h.wantDialog("Discard?")
			h.keys("y")
			h.finishAllOps()
			h.wantCursor(c.want)
		})
	}
}

func TestChangesCursorAfterDiscardOfAnIndexOnlyRow(t *testing.T) {
	t.Parallel()
	h := changesView(t, selRepo(t))
	h.openBody("m.txt")
	h.goTo("-IS10")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.keys("y")
	h.finishAllOps()
	if got := h.cursor(); got != "m.txt +SS10" {
		t.Errorf("cursor %q, want the row that came back as a staged row", got)
	}
}

func TestChangesCursorIsLeftAloneAfterAUserInput(t *testing.T) {
	t.Parallel()
	h := changesView(t, cursorRepo(t))
	h.openBody("a.txt")
	h.goTo("-Ul03")
	h.keys("s")
	h.keys("<Esc>")
	h.finishAllOps()
	h.wantCursor("a.txt -Sl03")
}

func TestChangesLandGoalFallbacks(t *testing.T) {
	t.Parallel()
	h := changesView(t, cursorRepo(t))
	h.openBody("a.txt")
	d := h.diff()
	h.goTo("-Ul12")
	d.landGoal(&changeGoal{path: "a.txt", row: &diff.RowRef{Num: 999}}, "a.txt")
	h.wantCursor("a.txt -Ul12")
	d.landGoal(&changeGoal{path: "other.txt", row: &diff.RowRef{Num: 25}}, "a.txt")
	h.wantCursor("a.txt -Ul12")
	// A context row is not a landing. The nearest changed row is.
	d.landGoal(&changeGoal{path: "a.txt", row: &diff.RowRef{Num: 20}}, "a.txt")
	if got := h.cursor(); got != "a.txt -Ul25" {
		t.Errorf("cursor %q, want the nearest changed row", got)
	}
	d.landGoal(&changeGoal{path: "a.txt", row: &diff.RowRef{Num: 14}, exact: true}, "a.txt")
	h.wantCursor("a.txt  l14")
	d.landGoal(&changeGoal{path: "a.txt", edge: edgeLast, takes: takesOf(doStage)}, "a.txt")
	h.wantCursor("a.txt -Ul25")
	d.landGoal(&changeGoal{path: "a.txt", edge: edgeFirst, takes: takesOf(doUnstage)}, "a.txt")
	h.wantCursor("a.txt -Ul03")
}
