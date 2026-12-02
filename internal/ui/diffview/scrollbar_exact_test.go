package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/ui/keys"
)

// tabbedLines returns lines whose embedded tabs make the real height far from the estimate.
func tabbedLines(n int) []string {
	ls := make([]string, n)
	for i := range ls {
		ls[i] = " x" + strings.Repeat("\ty", 8+i%9)
	}
	return ls
}

func exactRows(t *testing.T, m *Model, f diff.File, cards []Card) int {
	t.Helper()
	ref := newModel(t, m.outer, m.height, f)
	ref.SetWrap(m.wrap)
	ref.SetCards(cards)
	sum := 0
	for _, r := range ref.rows {
		switch r.kind {
		case rowLine:
			if ref.wrap {
				sum += ref.layout(r.idx).height()
			} else {
				sum++
			}
		case rowCard:
			sum += ref.cardHeight(r.idx)
		default:
			sum++
		}
	}
	return sum
}

func scrollThrough(t *testing.T, m *Model) {
	t.Helper()
	m.Handle(keys.Top)
	for step := 0; step < 100000; step++ {
		top, row := m.top, m.topRow
		m.Scroll(1)
		checkFull(t, m)
		if m.top == top && m.topRow == row {
			return
		}
	}
	t.Fatal("scroll does not end")
}

func walkThumb(t *testing.T, m *Model, delta int, prev int) {
	t.Helper()
	for step := 0; step < 100000; step++ {
		top, row := m.top, m.topRow
		m.Scroll(delta)
		if m.top == top && m.topRow == row {
			return
		}
		first, _ := thumbRows(barOf(t, m))
		if delta > 0 && first < prev || delta < 0 && first > prev {
			t.Fatalf("step %d, delta %d: the thumb top moved from %d to %d against the scroll", step, delta, prev, first)
		}
		prev = first
	}
}

func TestScrollbarSteadyThumbHoldsWhenEstimatesAreWrong(t *testing.T) {
	// The estimate counts an inner tab as half a tab stop. The layout expands it to the next tab stop, which is almost the whole stop after the first tab.
	ls := make([]string, 600)
	for i := range ls {
		ls[i] = " x" + strings.Repeat("\t", 120+i%25)
	}
	for _, delta := range []int{1, -1} {
		t.Run(fmt.Sprint(delta), func(t *testing.T) {
			f := fileOf(ls...)
			m := newModel(t, 50, 12, f)
			m.SetWrap(true)
			m.Handle(keys.Top)
			checkFull(t, m)
			est, _ := m.rowTotals()
			if exact := exactRows(t, m, f, nil); est*3 > exact*2 {
				t.Fatalf("the estimate %d is too close to the exact total %d", est, exact)
			}
			if delta > 0 {
				m.Scroll(est / 2)
			} else {
				m.Handle(keys.Bottom)
				m.Scroll(-est / 2)
			}
			first, _ := thumbRows(barOf(t, m))
			walkThumb(t, m, delta, first)
		})
	}
}

func TestSteadyThumbKeepsThePlaceAgainstTheScrollDirection(t *testing.T) {
	m := newModel(t, 50, 12, numbered(200))
	m.SetWrap(true)
	m.hEpoch = 1
	m.top, m.topRow = 10, 0
	if got := m.steadyThumb(5, 1, false); got != 5 {
		t.Fatalf("first thumb %d", got)
	}
	m.top = 11
	if got := m.steadyThumb(3, 1, false); got != 5 {
		t.Errorf("scrolled down: thumb %d, want it to stay at 5", got)
	}
	m.top = 9
	if got := m.steadyThumb(8, 1, false); got != 5 {
		t.Errorf("scrolled up: thumb %d, want it to stay at 5", got)
	}
}

func TestScrollbarTotalIsExactAfterEveryLineIsLaidOut(t *testing.T) {
	f := fileOf(tabbedLines(120)...)
	m := newModel(t, 50, 12, f)
	m.SetWrap(true)
	checkFull(t, m)
	want := exactRows(t, m, f, nil)
	if before, _ := m.rowTotals(); before == want {
		t.Fatalf("the estimate %d already equals the exact total", before)
	}
	scrollThrough(t, m)
	if got, _ := m.rowTotals(); got != want {
		t.Errorf("total %d, want the exact %d", got, want)
	}
}

func TestScrollbarTotalIsExactAfterEveryCardIsLaidOut(t *testing.T) {
	f := numbered(40)
	var cards []Card
	for i := 0; i < 10; i++ {
		cards = append(cards, draft(fmt.Sprint("c", i), i*3, i*3, strings.Repeat("abcdefg ", 9+i)))
	}
	m := newModel(t, 50, 12, f)
	m.SetCards(cards)
	checkFull(t, m)
	want := exactRows(t, m, f, cards)
	if before, _ := m.rowTotals(); before == want {
		t.Fatalf("the estimate %d already equals the exact total", before)
	}
	scrollThrough(t, m)
	if got, _ := m.rowTotals(); got != want {
		t.Errorf("total %d, want the exact %d", got, want)
	}
}

func TestScrollbarWidthChangeDropsExactHeights(t *testing.T) {
	f := fileOf(tabbedLines(120)...)
	m := newModel(t, 50, 12, f)
	m.SetWrap(true)
	scrollThrough(t, m)
	m.setContentSize(70, 12)
	m.Handle(keys.Top)
	checkFull(t, m)
	fresh := newModel(t, 70, 12, f)
	fresh.SetWrap(true)
	checkFull(t, fresh)
	got, _ := m.rowTotals()
	if want, _ := fresh.rowTotals(); got != want {
		t.Errorf("total %d after the width change, a fresh model has %d", got, want)
	}
}

func TestSetFileKeepForgetsHeightOfChangedLine(t *testing.T) {
	ls := tabbedLines(60)
	m := newModel(t, 50, 12, fileOf(ls...))
	m.SetWrap(true)
	scrollThrough(t, m)
	m.Handle(keys.Bottom)
	checkFull(t, m)
	long := m.estHeight(m.lineRow[5])
	ls[5] = " short"
	f := fileOf(ls...)
	m.SetFile(f, true)
	if m.top <= 5 {
		t.Fatalf("line 5 is in view (top %d)", m.top)
	}
	if got := m.estHeight(m.lineRow[5]); got != 1 || long == 1 {
		t.Errorf("height of the changed line %d, want 1 (it was %d)", got, long)
	}
}
