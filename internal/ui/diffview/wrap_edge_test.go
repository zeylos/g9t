package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/ui/keys"
)

func tallLine() string { return "+" + strings.Repeat("word ", 80) }

func TestWrapGGShowsTheFirstRowOfTheFile(t *testing.T) {
	var ls []string
	for i := 0; i < 10; i++ {
		ls = append(ls, fmt.Sprintf(" ctx %d", i))
	}
	ls = append(ls, tallLine(), " after")
	f := fileOf(ls...)
	for _, wrap := range []bool{false, true} {
		m := newModel(t, 60, 6, f)
		m.SetWrap(wrap)
		m.SetFullFile(false, 0)
		m.Handle(keys.Bottom)
		m.Handle(keys.Top)
		if first := strings.Split(plain(t, m), "\n")[0]; !strings.Contains(first, "···") {
			t.Errorf("wrap %v: gg does not show the separator: %q", wrap, first)
		}
		if !shown(m) {
			t.Errorf("wrap %v: the cursor line is not on the screen", wrap)
		}
	}
}

func TestWrapGShowsTheLastRowOfTheFile(t *testing.T) {
	ls := []string{tallLine()}
	for i := 0; i < 20; i++ {
		ls = append(ls, fmt.Sprintf(" ctx %d", i))
	}
	f := fileOf(ls...)
	m := newModel(t, 60, 6, f)
	m.SetWrap(true)
	m.SetFullFile(false, 0)
	m.Handle(keys.Bottom)
	rows := strings.Split(plain(t, m), "\n")
	if last := rows[len(rows)-1]; !strings.Contains(last, "···") {
		t.Errorf("G does not show the last separator: %q", last)
	}
}

func TestWrapDownOnTheLastLineScrollsThroughIt(t *testing.T) {
	ls := []string{" a", " b", " c", tallLine()}
	m := newModel(t, 60, 6, fileOf(ls...))
	m.SetWrap(true)
	m.Handle(keys.Bottom)
	m.Scroll(-100)
	start := absTop(m)
	last := totalRows(m) - 6
	if start >= last {
		t.Fatalf("the view is at %d, the end is at %d", start, last)
	}
	for p := start; p < last; p++ {
		m.Handle(keys.Down)
		if got := absTop(m); got != p+1 {
			t.Fatalf("Down moves the view from %d to %d", p, got)
		}
		if !shown(m) {
			t.Fatal("the cursor line left the screen")
		}
	}
	m.Handle(keys.Down)
	if absTop(m) != last {
		t.Errorf("Down moves the view past the end: %d", absTop(m))
	}
}

func TestWrapUpOnTheFirstLineScrollsThroughIt(t *testing.T) {
	ls := []string{tallLine(), " a", " b", " c", " d", " e", " f", " g"}
	m := newModel(t, 60, 6, fileOf(ls...))
	m.SetWrap(true)
	m.Handle(keys.Top)
	m.Scroll(3)
	if shown(m) && absTop(m) == 0 {
		t.Fatal("the view did not move")
	}
	for p := absTop(m); p > 0; p-- {
		m.Handle(keys.Up)
		if got := absTop(m); got != p-1 {
			t.Fatalf("Up moves the view from %d to %d", p, got)
		}
	}
}

func TestWrapDownOnTheLastLineWithWrapOffDoesNothing(t *testing.T) {
	m := newModel(t, 60, 6, fileOf(" a", " b", " c", tallLine()))
	m.Handle(keys.Bottom)
	before := plain(t, m)
	m.Handle(keys.Down)
	m.Handle(keys.Up)
	m.Handle(keys.Down)
	if plain(t, m) != before {
		t.Error("Down on the last line changed the view with wrap off")
	}
}

func TestWrapShowLineEnd(t *testing.T) {
	var ls []string
	for i := 0; i < 10; i++ {
		ls = append(ls, fmt.Sprintf(" ctx %d", i))
	}
	ls = append(ls, tallLine())
	for i := 0; i < 30; i++ {
		ls = append(ls, fmt.Sprintf(" tail %d", i))
	}
	m := newModel(t, 60, 20, fileOf(ls...))
	m.SetWrap(true)
	idx := 10
	m.goLine(idx, false)
	before, _ := m.CursorLine()
	if !m.ShowLineEnd(idx, 7) {
		t.Fatal("ShowLineEnd does nothing for a line that the screen cuts")
	}
	y, h, ok := m.LineScreenRows(idx)
	if !ok || y+h != 20-7 {
		t.Errorf("the line ends at row %d, want %d (ok %v)", y+h, 20-7, ok)
	}
	if after, _ := m.CursorLine(); after != before {
		t.Errorf("the cursor moved from line %d to line %d", before, after)
	}
	if m.ShowLineEnd(idx, 7) {
		t.Error("a second call moves the view again")
	}
	if m.ShowLineEnd(-1, 7) || m.ShowLineEnd(len(ls), 7) || m.ShowLineEnd(idx, 20) {
		t.Error("a bad index or a room that is too large changes the view")
	}
	m.SetWrap(false)
	if m.ShowLineEnd(idx, 7) {
		t.Error("ShowLineEnd works with wrap off")
	}
}

func TestWrapShowLineEndKeepsAShortLineThatFits(t *testing.T) {
	m := newModel(t, 60, 20, numbered(40))
	m.SetWrap(true)
	m.goLine(5, false)
	before := plain(t, m)
	if m.ShowLineEnd(3, 7) || plain(t, m) != before {
		t.Error("ShowLineEnd moves a line that already has room below it")
	}
	m.goLine(20, false)
	if !m.ShowLineEnd(30, 7) {
		t.Fatal("ShowLineEnd does nothing for a line below the screen")
	}
	if y, h, ok := m.LineScreenRows(30); !ok || y+h != 13 {
		t.Errorf("line 30 ends at row %d (ok %v)", y+h, ok)
	}
}

func TestWrapShowLineEndKeepsTheCursorLineOnTheScreen(t *testing.T) {
	var ls []string
	for i := 0; i < 12; i++ {
		ls = append(ls, " "+strings.Repeat(fmt.Sprintf("w%d ", i), 40))
	}
	m := newModel(t, 40, 12, fileOf(ls...))
	m.SetWrap(true)
	m.goLine(2, false)
	m.Handle(keys.Top)
	m.goLine(2, false)
	m.Scroll(-1000)
	if !shown(m) {
		t.Fatal("the cursor line is not on the screen")
	}
	cursor := cur(m)
	m.ShowLineEnd(5, 7)
	if cur(m) != cursor || !shown(m) {
		t.Errorf("cursor %d (was %d), shown %v", cur(m), cursor, shown(m))
	}
	m.goLine(9, false)
	m.ShowLineEnd(2, 7)
	if cur(m) != 9 || !shown(m) {
		t.Errorf("cursor %d, shown %v after a move up", cur(m), shown(m))
	}
}
