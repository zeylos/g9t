package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func TestChangesDiscardOfTheLastChangeOfAFileGoesToANeighbour(t *testing.T) {
	t.Parallel()
	base := stageLines(20, nil)
	files := map[string]trio{
		"a.txt": {head: base, index: base, work: edits(20, map[int]string{4: "A4"})},
		"b.txt": {head: base, index: base, work: edits(20, map[int]string{8: "B8"})},
		"c.txt": {head: base, index: base, work: edits(20, map[int]string{12: "C12"})},
	}
	for _, c := range []struct{ name, open, row, want string }{
		{"a middle file goes to the next file", "b.txt", "+UB8", "c.txt -Ul12"},
		{"the first file goes to the next file", "a.txt", "+UA4", "b.txt -Ul08"},
		{"the last file goes to the previous file", "c.txt", "+UC12", "b.txt -Ul08"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, trioRepo(t, files))
			h.openBody(c.open)
			h.goTo(c.row)
			h.keys("<C-x>")
			h.wantDialog("Discard?")
			h.keys("y")
			h.finishAllOps()
			h.wantCursor(c.want)
		})
	}
}

// The files before and after m.txt that have no work for the key are the neighbours of m.txt: the cursor must skip them.
func TestChangesWriteThatCleansTheOpenFileFollowsTheGoal(t *testing.T) {
	t.Parallel()
	base := stageLines(20, nil)
	unstaged := func(e map[int]string) trio { return trio{head: base, index: base, work: edits(20, e)} }
	staged := func(e map[int]string) trio { return trio{head: base, index: edits(20, e), work: edits(20, e)} }
	around := func(m trio, forStage bool) map[string]trio {
		work, other := unstaged, staged
		if !forStage {
			work, other = staged, unstaged
		}
		return map[string]trio{
			"a.txt": work(map[int]string{4: "A4", 15: "A15"}), "b.txt": other(map[int]string{5: "B5"}),
			"m.txt": m,
			"y.txt": other(map[int]string{6: "Y6"}), "z.txt": work(map[int]string{6: "Z6"}),
		}
	}
	indexLacks := trio{head: base, index: edits(20, map[int]string{10: ""}), work: base}
	indexHas := trio{head: base, index: edits(20, map[int]string{10: "X"}), work: base}
	ad := trio{head: absent, index: "p1\np2\n", work: absent}
	for _, c := range []struct {
		name     string
		m        trio
		forStage bool
		key      string
		want     string
	}{
		{"s, the index lacks a line", indexLacks, true, "s", "z.txt -Ul06"},
		{"S, the index lacks a line", indexLacks, true, "S", "a.txt -Ul15"},
		{"u, the index has a line", indexHas, false, "u", "z.txt -Sl06"},
		{"U, the index has a line", indexHas, false, "U", "a.txt -Sl15"},
		{"s on a file that the index adds and the working tree deletes", ad, true, "s", "z.txt -Ul06"},
		{"u on a file that the index adds and the working tree deletes", ad, false, "u", "z.txt -Sl06"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, trioRepo(t, around(c.m, c.forStage)))
			h.openBody("m.txt")
			for _, row := range h.rows() {
				if strings.HasPrefix(row, "+") || strings.HasPrefix(row, "-") {
					h.goTo(row)
					break
				}
			}
			h.pressAndFinish(c.key)
			if _, listed := changeEntry(h.diff().chg, "m.txt"); listed {
				t.Fatal("m.txt stays in the list")
			}
			h.wantCursor(c.want)
		})
	}
}

func TestChangesSelectionInAFileWithNoLineNumberKeepsItsPlace(t *testing.T) {
	t.Parallel()
	files := map[string]trio{
		"ad.txt": {head: absent, index: "p1\np2\np3\n", work: absent},
		"z.txt":  {head: stageLines(10, nil), index: stageLines(10, nil), work: edits(10, map[int]string{5: "Z5"})},
	}
	for _, key := range []string{"s", "u"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, trioRepo(t, files))
			h.openBody("ad.txt")
			h.selectRows("-Ip1", "-Ip1")
			h.pressAndFinish(key)
			h.wantCursor("ad.txt -Ip2")
		})
	}
}

func TestChangesDiscardInAPartialFileKeepsItsPlace(t *testing.T) {
	t.Parallel()
	head := stageLines(20100, nil)
	work := stageLines(20100, map[int]string{10: "W10", 10000: "W10000", 20050: "W50"})
	h := changesView(t, trioRepo(t, map[string]trio{"long.txt": {head: head, index: head, work: work}}))
	h.openBody("long.txt")
	if !h.diff().dv.File().Partial {
		t.Fatal("the file is not partial")
	}
	h.goTo("+UW10000")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.keys("y")
	h.finishAllOps()
	h.wantCursor("long.txt  l20047")
}

func TestChangesDiscardKeepsTheCursorInAHunkOfStagedRows(t *testing.T) {
	t.Parallel()
	head := stageLines(10, nil)
	index := stageLines(10, map[int]string{5: "l05\nS1\nS2\nS3"})
	work := stageLines(10, map[int]string{5: "l05\nS1\nS2\nW\nS3"})
	for _, c := range []struct{ name, from, to, want string }{
		{"a hunk", "+UW", "", "x.txt +SS3"},
		{"a selection", "+UW", "+UW", "x.txt +SS3"},
		{"a selection that holds staged rows", "+SS2", "+UW", "x.txt +SS3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{"x.txt": {head: head, index: index, work: work}})
			h := changesView(t, r)
			h.openBody("x.txt")
			if c.to != "" {
				h.selectRows(c.from, c.to)
			} else {
				h.goTo(c.from)
			}
			h.keys("<C-x>")
			h.wantDialog("Discard?")
			h.keys("y")
			h.finishAllOps()
			wantState(t, r, "x.txt", trio{work: index})
			h.wantCursor(c.want)
		})
	}
}

// The discard brings back the removed row l06, so the working tree number of the staged row after it grows by one.
func TestChangesDiscardNamesAStagedRowByItsNumberAfterTheDiscard(t *testing.T) {
	t.Parallel()
	head := stageLines(10, nil)
	index := stageLines(10, map[int]string{6: "l06\nS1"})
	work := stageLines(10, map[int]string{6: "S1\nW\nW2"})
	r := trioRepo(t, map[string]trio{"x.txt": {head: head, index: index, work: work}})
	h := changesView(t, r)
	h.openBody("x.txt")
	h.goTo("+UW")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "x.txt", trio{work: index})
	h.wantCursor("x.txt +SS1")
}

func TestChangesDiscardOfAllTheRowsOfAnUntrackedFileAsksForTheFile(t *testing.T) {
	t.Parallel()
	files := map[string]trio{"u.txt": {head: absent, index: absent, work: "a\nb\n"}}
	for _, c := range []struct{ name, from, to string }{
		{"the hunk", "+Ua", ""},
		{"a selection of every row", "+Ua", "+Ub"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, files)
			h := changesView(t, r)
			h.openBody("u.txt")
			if c.to != "" {
				h.selectRows(c.from, c.to)
			} else {
				h.goTo(c.from)
			}
			h.keys("<C-x>")
			h.wantDialog("Discard?", "1 untracked file will be deleted", "u.txt")
			if flat := squash(h.screen()); strings.Contains(flat, "added line") {
				t.Errorf("the dialog counts lines:\n%s", h.screen())
			}
			h.keys("y")
			h.finishAllOps()
			h.wantExactMessage("Discarded u.txt")
			wantState(t, r, "u.txt", trio{work: absent})
		})
	}
}

func TestChangesDiscardOfSomeRowsOfAnUntrackedFileKeepsTheFile(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"u.txt": {head: absent, index: absent, work: "a\nb\nc\n"}})
	h := changesView(t, r)
	h.openBody("u.txt")
	h.selectRows("+Ub", "+Uc")
	h.keys("<C-x>")
	h.wantDialog("Discard?", "2 added lines")
	h.keys("y")
	h.finishAllOps()
	h.wantExactMessage("Discarded 2 lines")
	wantState(t, r, "u.txt", trio{work: "a\n"})
}

func TestChangesTreeWriteRefusesAnEditThatKeepsTheStatus(t *testing.T) {
	t.Parallel()
	edit := func(r *testutil.Repo) {
		r.Write("g.txt", stageLines(10, map[int]string{5: "G5", 7: "typed later"}))
	}
	t.Run("s after the display", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.treeAt("g.txt")
		edit(r)
		before := repoSnapshot(t, r)
		h.keys("s")
		h.finishAllOps()
		h.wantExactMessage("The file changed. Try again.")
		if got := repoSnapshot(t, r); got != before {
			t.Errorf("the action wrote:\n%s\nwas:\n%s", got, before)
		}
	})
	t.Run("u after the display", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.treeAt("f.txt")
		r.Write("f.txt", stageLines(30, map[int]string{3: "S3 again"}))
		r.Git("add", "f.txt")
		r.Write("f.txt", stageLines(30, map[int]string{3: "S3 again", 25: "W25"}))
		before := repoSnapshot(t, r)
		h.keys("u")
		h.finishAllOps()
		h.wantExactMessage("The file changed. Try again.")
		if got := repoSnapshot(t, r); got != before {
			t.Errorf("the action wrote:\n%s\nwas:\n%s", got, before)
		}
	})
	t.Run("ctrl-x during the dialog", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.treeAt("g.txt")
		h.keys("<C-x>")
		h.wantDialog("Discard?")
		edit(r)
		h.keys("y")
		h.finishAllOps()
		h.wantExactMessage("The file changed. Try again.")
		if got := workOf(t, r, "g.txt"); !strings.Contains(got, "typed later") {
			t.Errorf("the typed text is lost: %q", got)
		}
	})
}
