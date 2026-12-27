package app

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

// numberedEdit edits lines with new texts that no other row has, so that each row has a text of its own.
func numberedEdit(rng *rand.Rand, base []string, tag string, n *int) []string {
	cur := append([]string{}, base...)
	for e, k := 0, 1+rng.IntN(4); e < k; e++ {
		at := rng.IntN(len(cur) + 1)
		switch rng.IntN(3) {
		case 0:
			if at < len(cur) {
				m := min(1+rng.IntN(3), len(cur)-at)
				cur = append(cur[:at:at], cur[at+m:]...)
			}
		default:
			var ins []string
			for j := 0; j < 1+rng.IntN(3); j++ {
				*n++
				ins = append(ins, tag+strconv.Itoa(*n))
			}
			cur = append(cur[:at:at], append(ins, cur[at:]...)...)
		}
	}
	return cur
}

func joinLines(ls []string) string {
	if len(ls) == 0 {
		return ""
	}
	return strings.Join(ls, "\n") + "\n"
}

// discardLevel tells which discard the range r asks for: 1 for the unstaged and index only rows, 2 for the staged rows alone, 0 for none.
func discardLevel(f diff.File, r diff.Range) int {
	for i := r.Start; i < r.End; i++ {
		if s := f.Lines[i].Stage; s == diff.Unstaged || s == diff.IndexOnly {
			return 1
		}
	}
	if stagedOnly(f, r) {
		return 2
	}
	return 0
}

// The cursor goes to the nearest row that stays. An index only row outside the range stays, and it has no number: it is named from the row before it.
func TestChangesCursorAfterAStagedDiscardStaysOnAnIndexOnlyRowBelow(t *testing.T) {
	t.Parallel()
	head := stageLines(10, nil)
	index, work := stageLines(10, map[int]string{7: "I1\nI2"}), stageLines(10, map[int]string{7: "I1"})
	r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: index, work: work}})
	h := changesView(t, r)
	h.openBody("m.txt")
	h.goTo("+SI1")
	h.keys("V", "<C-x>")
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "m.txt", trio{head: head, index: stageLines(10, map[int]string{7: "I2"}), work: stageLines(10, map[int]string{7: ""})})
	if got := h.cursor(); !strings.HasSuffix(got, "I2") {
		t.Errorf("cursor %q, want the index only row I2\nrows:\n%s", got, strings.Join(h.rows(), "\n"))
	}
}

// Level 1 and level 2 name the rows that stay by the same function. A random file, a random range, and the nearest row that stays: the row below wins a tie.
func TestChangesCursorAfterDiscardProperty(t *testing.T) {
	runProps(t, "cursor after a discard", func(t *testing.T, seed uint64) bool {
		rng := rand.New(rand.NewPCG(seed, 4242))
		var head []string
		for i := 1; i <= 6+rng.IntN(14); i++ {
			head = append(head, fmt.Sprintf("L%d", i))
		}
		n := 0
		index := numberedEdit(rng, head, "I", &n)
		work := numberedEdit(rng, index, "W", &n)
		r := trioRepo(t, map[string]trio{"m.txt": {head: joinLines(head), index: joinLines(index), work: joinLines(work)}})
		h := changesView(t, r)
		h.openBody("m.txt")
		d := h.diff()
		f := d.dv.File()
		var rows []int
		for i, l := range f.Lines {
			if l.Kind != diff.Gap {
				rows = append(rows, i)
			}
		}
		if len(rows) == 0 {
			return false
		}
		c0 := rows[rng.IntN(len(rows))]
		if rng.IntN(2) == 0 {
			end := min(c0+rng.IntN(4), len(f.Lines)-1)
			h.selectRows(rowText(f.Lines[c0]), rowText(f.Lines[end]))
		} else {
			h.goTo(rowText(f.Lines[c0]))
		}
		rg, _, ok := d.changesRange(h.a, f)
		c, cok := d.dv.CursorLine()
		if !ok || !cok {
			return false
		}
		level := discardLevel(f, rg)
		if level == 0 {
			return false
		}
		leaves := func(i int) bool {
			l := f.Lines[i]
			if i < rg.Start || i >= rg.End || l.Kind != diff.Added {
				return false
			}
			return level == 1 && l.Stage == diff.Unstaged || level == 2 && l.Stage == diff.Staged
		}
		predicted := ""
	search:
		for dd := 0; dd < len(f.Lines); dd++ {
			for _, i := range []int{c + dd, c - dd} {
				if i >= 0 && i < len(f.Lines) && f.Lines[i].Kind != diff.Gap && !leaves(i) {
					predicted = f.Lines[i].Text
					break search
				}
			}
		}
		before := strings.Join(h.rowsOf(f), "\n")
		h.keys("<C-x>")
		if _, open := h.a.input.(*confirmState); !open {
			return false
		}
		h.keys("y")
		h.finishAllOps()
		top, isDiff := h.a.top().(*diffScreen)
		if !strings.HasPrefix(h.message(), "Discarded") || !isDiff || top.path != "m.txt" || predicted == "" {
			return false
		}
		g := top.dv.File()
		i, ok := top.dv.CursorLine()
		shown := false
		for _, l := range g.Lines {
			shown = shown || l.Kind != diff.Gap && l.Text == predicted
		}
		if !shown {
			return false
		}
		if !ok || g.Lines[i].Text != predicted {
			got := "<none>"
			if ok {
				got = rowText(g.Lines[i])
			}
			t.Errorf("level %d: cursor on %s, want the row %q; cursor was row %d, range %v\nbefore:\n%s\nafter:\n%s", level, got, predicted, c, rg, before, strings.Join(h.rowsOf(g), "\n"))
		}
		return true
	})
}

// Level 1 names the rows that stay with the same function: an index only row outside the range has no number either.
func TestChangesCursorAfterAnUnstagedDiscardStaysOnAnIndexOnlyRowOutsideTheRange(t *testing.T) {
	t.Parallel()
	head := stageLines(6, nil)
	index, work := head+"I1\n", head+"W1\n"
	r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: index, work: work}})
	h := changesView(t, r)
	h.openBody("m.txt")
	h.goTo("+UW1")
	h.keys("V", "<C-x>")
	h.wantDialog("Discard?")
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "m.txt", trio{index: index, work: head})
	if got := h.cursor(); !strings.HasSuffix(got, "I1") {
		t.Errorf("cursor %q, want the index only row I1\nrows:\n%s", got, strings.Join(h.rows(), "\n"))
	}
}
