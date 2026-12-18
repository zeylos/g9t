package app

import (
	"fmt"
	"math/rand/v2"
	"regexp"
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
	h.wantExactMessage("Staged lines 172-173 of p.py")
	selectAddedBlankPair(t, h)
	h.doOp("s")
	h.wantExactMessage("Staged lines 186-187 of p.py")
	wantNoRemoved(t, h)
	if got := r.Git("diff", "--cached", "--numstat", "--", "p.py"); got != "4\t0\tp.py" {
		t.Errorf("staged numstat %q", got)
	}
	wantIndex := append(append(append([]string{}, base[:pos]...), "", "", "", ""), base[pos:]...)
	if got, want := r.Git("show", ":p.py"), strings.TrimSpace(strings.Join(wantIndex, "\n")); got != want {
		t.Errorf("the index differs from the base plus four blank lines in the gap of the block")
	}
}

// selectAddedBlankPair puts the cursor on the first two next rows that the view shows as added blank lines, then selects both.
func selectAddedBlankPair(t *testing.T, h *harness) {
	t.Helper()
	blank := regexp.MustCompile(`^\s*>?\s+\d+ \+ *(│|$)`)
	rows := h.lines()
	cursor := -1
	for i, l := range rows {
		if strings.HasPrefix(strings.TrimLeft(l, " "), ">") && strings.Contains(l, "│") {
			cursor = i
		}
	}
	if cursor < 0 {
		t.Fatalf("no cursor row:\n%s", h.screen())
	}
	for i := 0; i+1 < len(rows); i++ {
		if blank.MatchString(rows[i]) && blank.MatchString(rows[i+1]) {
			for ; cursor < i; cursor++ {
				h.keys("j")
			}
			for ; cursor > i; cursor-- {
				h.keys("k")
			}
			h.keys("V", "j")
			return
		}
	}
	t.Fatalf("no pair of added blank rows:\n%s", h.screen())
}

func wantNoRemoved(t *testing.T, h *harness) {
	t.Helper()
	removed := regexp.MustCompile(`^\s*\d+\s+-(\s|$)`)
	for _, l := range h.lines() {
		if removed.MatchString(l) {
			t.Errorf("the view shows a removed line: %q", l)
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
	h.wantExactMessage("Staged the hunk at line 40001 of big.txt")
	if got := r.Git("diff", "--cached", "--numstat", "--", "big.txt"); got != "1\t0\tbig.txt" {
		t.Errorf("staged numstat %q", got)
	}
}
