package app

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

func TestChangesStayGoalOnAFileWithNoNumberedRow(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, key, row, want string }{
		{"s on the last row", "s", "-Ip4", "ad.txt -Ip3"},
		{"u on the last row", "u", "-Ip4", "ad.txt -Ip3"},
		{"s on the first row", "s", "-Ip1", "ad.txt -Ip2"},
		{"u on the first row", "u", "-Ip1", "ad.txt -Ip2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{"ad.txt": {head: absent, index: "p1\np2\np3\np4\n", work: absent}})
			h := changesView(t, r)
			h.openBody("ad.txt")
			h.selectRows(c.row, c.row)
			h.pressAndFinish(c.key)
			h.wantCursor(c.want)
		})
	}
}

func TestChangesStayGoalOnANumberedFile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, index, row, want string
	}{
		{"the row before is the nearest", "h\np1\np2\np3\n", "-Ip3", "x.txt -Ip2"},
		{"the row after is the nearest", "p1\np2\np3\nh\n", "-Ip1", "x.txt -Ip2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{"x.txt": {head: "h\n", index: c.index, work: "h\n"}})
			h := changesView(t, r)
			h.openBody("x.txt")
			h.selectRows(c.row, c.row)
			h.pressAndFinish("s")
			h.wantCursor(c.want)
		})
	}
}

func TestChangesCursorAfterDiscardStaysOnAnIndexOnlyRow(t *testing.T) {
	t.Parallel()
	head := stageLines(10, nil)
	index := stageLines(10, map[int]string{5: "l05\nI1\nI2"})
	work := stageLines(10, map[int]string{5: "l05\nW1"})
	r := trioRepo(t, map[string]trio{"x.txt": {head: head, index: index, work: work}})
	h := changesView(t, r)
	h.openBody("x.txt")
	h.goTo("-II2")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "x.txt", trio{head: head, index: index, work: index})
	h.wantCursor("x.txt +SI2")
}

func treeLeaveRepo(t testing.TB) map[string]trio {
	base := stageLines(12, nil)
	files := map[string]trio{"m.txt": {head: absent, index: "p1\np2\n", work: absent}}
	for _, p := range []string{"a", "b", "y", "z"} {
		files[p+".txt"] = trio{head: base, index: base, work: edits(12, map[int]string{3: strings.ToUpper(p) + "3"})}
	}
	return files
}

func TestChangesTreeWriteOnAFileThatLeavesMovesToTheNextFile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ key, want string }{{"s", "y.txt"}, {"u", "y.txt"}} {
		t.Run(c.key, func(t *testing.T) {
			t.Parallel()
			var got [2]string
			for i, body := range []bool{false, true} {
				h := changesView(t, trioRepo(t, treeLeaveRepo(t)))
				if body {
					h.openBody("m.txt")
				} else {
					h.openTree("m.txt")
					h.treeAt("m.txt")
				}
				h.pressAndFinish(c.key)
				p, _, _ := h.diff().tr.CursorPath()
				got[i] = p
			}
			if got[0] != c.want || got[1] != c.want {
				t.Errorf("tree cursor after %s: tree %q, body %q, want %q", c.key, got[0], got[1], c.want)
			}
		})
	}
}

func TestChangesTreeWriteOnAFileThatStaysKeepsTheTreeCursor(t *testing.T) {
	t.Parallel()
	body := stageLines(12, nil)
	files := map[string]trio{
		"a.txt": {head: body, index: body, work: edits(12, map[int]string{3: "A3"})},
		"m.txt": {head: body, index: edits(12, map[int]string{3: "M3"}), work: edits(12, map[int]string{3: "M3", 8: "M8"})},
		"z.txt": {head: body, index: body, work: edits(12, map[int]string{3: "Z3"})},
	}
	for _, key := range []string{"s", "u"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			h := changesView(t, trioRepo(t, files))
			h.openTree("m.txt")
			h.treeAt("m.txt")
			h.pressAndFinish(key)
			if p, _, _ := h.diff().tr.CursorPath(); p != "m.txt" {
				t.Errorf("tree cursor %q, want m.txt", p)
			}
		})
	}
}

// sidesOfRows rebuilds the HEAD, index and working tree texts of a merged file from its rows.
func sidesOfRows(f diff.File) (head, index, work string) {
	pick := func(keep func(l diff.Line) bool) string {
		var rows []diff.Line
		for _, l := range f.Lines {
			if l.Kind != diff.Gap && keep(l) {
				rows = append(rows, l)
			}
		}
		return joinRows(rows)
	}
	head = pick(func(l diff.Line) bool {
		return l.Kind == diff.Context || l.Kind == diff.Removed && l.Stage != diff.IndexOnly
	})
	index = pick(func(l diff.Line) bool {
		return l.Kind == diff.Context || l.Kind == diff.Removed && l.Stage != diff.Staged || l.Kind == diff.Added && l.Stage == diff.Staged
	})
	work = pick(func(l diff.Line) bool { return l.Kind == diff.Context || l.Kind == diff.Added })
	return head, index, work
}

func sameText(got, want string) bool { return got == want || want == "" && got == absent }

// discardPositions numbers the rows of the working tree after the discard. A row that is not in it has number 0.
func discardPositions(f diff.File, taken []bool) []int {
	pos := make([]int, len(f.Lines))
	n := 0
	for i, l := range f.Lines {
		in := false
		switch {
		case l.Kind == diff.Gap:
		case l.Kind == diff.Context, l.Kind == diff.Added && l.Stage == diff.Staged:
			in = true
		case l.Kind == diff.Added && l.Stage == diff.Unstaged:
			in = !taken[i]
		case l.Kind == diff.Removed && l.Stage == diff.Unstaged, l.Stage == diff.IndexOnly:
			in = taken[i]
		}
		if in {
			n++
			pos[i] = n
		}
	}
	return pos
}

// discardTarget is the nearest row (the row below on a tie) that is in the file after the discard and that has a number.
func discardTarget(f diff.File, cursor int, taken []bool, pos []int) int {
	for d := 0; d < len(f.Lines); d++ {
		for _, i := range []int{cursor + d, cursor - d} {
			if i < 0 || i >= len(f.Lines) || f.Lines[i].Kind == diff.Gap || taken[i] && f.Lines[i].Kind == diff.Added {
				continue
			}
			if f.Lines[i].Old > 0 || pos[i] > 0 {
				return i
			}
		}
	}
	return -1
}

func TestChangesDiscardCursorProperty(t *testing.T) {
	runProps(t, "discard cursor", func(t *testing.T, seed uint64) bool {
		return discardCursorCase(t, seed)
	})
}

func discardCursorCase(t *testing.T, seed uint64) bool {
	rng := rand.New(rand.NewPCG(seed, 92))
	files := propNoisyTrios(rng, 1)
	r := trioRepo(t, files)
	h := changesView(t, r)
	d := h.diff()
	if !d.hasFile || d.merged == nil || len(d.dv.File().Hunks) == 0 || d.dv.File().Partial {
		return false
	}
	f := d.dv.File()
	e, _ := changeEntry(d.chg, "f1.txt")
	if e.Unstaged != nil && e.Unstaged.Status == '?' {
		return false
	}
	rg, ok := propRange(rng, h, f)
	if !ok {
		return false
	}
	taken, any := takenRows(f, rg, doDiscard)
	if !any {
		return false
	}
	before := state(t, r, "f1.txt")
	cursor := cursorIndex(h)
	target := discardTarget(f, cursor, taken, discardPositions(f, taken))
	h.keys("<C-x>")
	if _, ok := h.a.input.(*confirmState); !ok {
		return false
	}
	h.keys("y")
	h.finishAllOps()
	if got, want := state(t, r, "f1.txt").work, oracleWork(f, taken); !sameText(got, want) {
		t.Errorf("working tree %q, want %q", got, want)
	}
	if target < 0 || !h.diff().hasFile || h.diff().path != "f1.txt" {
		return true
	}
	g := h.diff().dv.File()
	idx, on := h.diff().dv.CursorLine()
	if !on {
		t.Errorf("no cursor row")
		return true
	}
	got, want := g.Lines[idx], f.Lines[target]
	pos := discardPositions(f, taken)
	same := got.Text == want.Text && got.CR == want.CR
	if want.Old > 0 {
		same = same && got.Old == want.Old
	} else {
		same = same && got.New == pos[target]
	}
	if !same {
		t.Errorf("discard of rows %v, cursor on row %d: now on %q (old %d, new %d), want row %d %q (new %d)\nbefore (work %q):\n%s\nafter:\n%s",
			rg, cursor, rowText(got), got.Old, got.New, target, rowText(want), pos[target], before.work, strings.Join(h.rowsOf(f), "\n"), strings.Join(h.rowsOf(g), "\n"))
	}
	return true
}
