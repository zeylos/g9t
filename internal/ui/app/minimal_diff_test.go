package app

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestStageBlankPairsShowsNoDeletedLine(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(4, 1))
	var base []string
	for i := 0; i < 400; i++ {
		if rng.IntN(100) < 25 {
			base = append(base, "")
		} else {
			base = append(base, fmt.Sprintf("x%d = %d", i, i%5))
		}
	}
	pos := 100 + rng.IntN(200)
	var block []string
	for j := 0; j < 34; j++ {
		switch j {
		case 3, 8, 9, 15, 22, 23, 28:
			block = append(block, "")
		default:
			block = append(block, fmt.Sprintf("new%d()", j))
		}
	}
	r := stageRepo(t)
	r.Write("p.py", strings.Join(base, "\n")+"\n")
	r.Commit("py")
	r.Write("p.py", strings.Join(append(append(append([]string{}, base[:pos]...), block...), base[pos:]...), "\n")+"\n")
	h := newHarness(t, r, 120, 60)
	h.openBody("p.py")
	selectAddedBlankPair(t, h)
	h.doOp("s")
	h.wantExactMessage("Staged 2 lines")
	selectAddedBlankPair(t, h)
	h.doOp("s")
	h.wantExactMessage("Staged 2 lines")
	wantNoRemoved(t, h)
	if got := r.Git("diff", "--cached", "--numstat", "--", "p.py"); got != "4\t0\tp.py" {
		t.Errorf("staged numstat %q", got)
	}
	wantIndex := append(append(append([]string{}, base[:pos]...), "", "", "", ""), base[pos:]...)
	if got, want := r.Git("show", ":p.py"), strings.TrimSpace(strings.Join(wantIndex, "\n")); got != want {
		t.Errorf("the index differs from the base plus four blank lines in the gap of the block")
	}
}

// selectAddedBlankPair selects the first two next rows that the view shows as unstaged added blank lines.
func selectAddedBlankPair(t *testing.T, h *harness) {
	t.Helper()
	rows := h.rows()
	for i := 0; i+1 < len(rows); i++ {
		if rows[i] == "+U" && rows[i+1] == "+U" {
			h.keys("gg")
			for n := 0; n < len(rows); n++ {
				if idx, ok := h.diff().dv.CursorLine(); ok && idx == i {
					break
				}
				h.keys("j")
			}
			h.keys("V", "j")
			return
		}
	}
	t.Fatalf("no pair of unstaged added blank rows:\n%s", h.screen())
}

// wantNoRemoved checks that the merged rows hold no removed line.
func wantNoRemoved(t *testing.T, h *harness) {
	t.Helper()
	for _, row := range h.rows() {
		if strings.HasPrefix(row, "-") {
			t.Errorf("the view shows a removed line: %q", row)
		}
	}
}

func TestStageHunkAboveTheMinimalSizeLimit(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	rng := rand.New(rand.NewPCG(5, 7))
	for i := 0; i < 40000; i++ {
		b.WriteString([]string{"a\n", "b\n", "c\n"}[rng.IntN(3)])
	}
	r := stageRepo(t)
	r.Write("big.txt", b.String())
	r.Commit("big")
	r.Write("big.txt", b.String()+"tail\n")
	h := newHarness(t, r, 120, 40)
	h.openBody("big.txt")
	h.doOp("s")
	h.wantExactMessage("Staged hunk (1 line)")
	if got := r.Git("diff", "--cached", "--numstat", "--", "big.txt"); got != "1\t0\tbig.txt" {
		t.Errorf("staged numstat %q", got)
	}
}
