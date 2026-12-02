package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/ui/keys"
)

// linesOf returns a file with one context line for each length. A line of the length n has ceil(n/tw) rows.
func linesOf(lens ...int) diff.File {
	var ls []string
	for i, n := range lens {
		ls = append(ls, " "+body(i, n))
	}
	return fileOf(ls...)
}

func absTop(m *Model) int {
	n := m.topRow
	for r := 0; r < m.top; r++ {
		n += m.rowHeight(r)
	}
	return n
}

func totalRows(m *Model) int {
	n := 0
	for r := range m.rows {
		n += m.rowHeight(r)
	}
	return n
}

func shown(m *Model) bool {
	_, _, ok := m.rowAt(m.curRow())
	return ok
}

func mustShow(t *testing.T, m *Model, tag string) {
	t.Helper()
	if !shown(m) {
		t.Fatalf("%s: cursor row %d is not on the screen (top %d+%d)", tag, m.curRow(), m.top, m.topRow)
	}
}

func TestWrapJKOverLinesOfDifferentHeights(t *testing.T) {
	m := wrapModel(t, 10, 6, linesOf(5, 25, 3, 45, 12, 1))
	for i, want := range []int{1, 3, 1, 5, 2, 1} {
		if h := m.rowHeight(m.lineRow[i]); h != want {
			t.Fatalf("line %d has %d rows, want %d", i, h, want)
		}
	}
	for i := 1; i <= 5; i++ {
		m.Handle(keys.Down)
		if cur(m) != i {
			t.Fatalf("cursor on %d, want %d", cur(m), i)
		}
		y, h, ok := m.LineScreenRows(i)
		if !ok || y+h > 6 || h != m.rowHeight(m.lineRow[i]) {
			t.Fatalf("line %d is not all on the screen: y %d h %d ok %v", i, y, h, ok)
		}
		check(t, m)
	}
	for i := 4; i >= 0; i-- {
		m.Handle(keys.Up)
		if cur(m) != i {
			t.Fatalf("cursor on %d, want %d", cur(m), i)
		}
		if y, h, ok := m.LineScreenRows(i); !ok || y+h > 6 || h != m.rowHeight(m.lineRow[i]) {
			t.Fatalf("line %d is not all on the screen: y %d h %d ok %v", i, y, h, ok)
		}
	}
}

func TestWrapTallLineShowsItsFirstRows(t *testing.T) {
	m := wrapModel(t, 10, 4, linesOf(3, 100, 3))
	m.Handle(keys.Down)
	if y, h, ok := m.LineScreenRows(1); !ok || y != 0 || h != 4 {
		t.Fatalf("tall line at y %d h %d ok %v, want 0 and 4", y, h, ok)
	}
	if got := strings.Split(plain(t, m), "\n")[0][m.gutter:]; got != body(1, 10) {
		t.Fatalf("first row %q", got)
	}
	m.Handle(keys.Down)
	if cur(m) != 2 || !shown(m) {
		t.Fatalf("cursor %d, shown %v", cur(m), shown(m))
	}
	m.Handle(keys.Up)
	if y, _, _ := m.LineScreenRows(1); y != 0 || m.topRow != 0 {
		t.Fatalf("moving back to the tall line shows row %d of it at y %d", m.topRow, y)
	}
}

func TestWrapWheelScrollsThroughATallLine(t *testing.T) {
	m := wrapModel(t, 10, 4, linesOf(3, 100, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3))
	m.Handle(keys.Down)
	for k := 1; k <= 3; k++ {
		m.Scroll(3)
		if cur(m) != 1 {
			t.Fatalf("step %d: the cursor left the tall line: %d", k, cur(m))
		}
		if m.top != m.lineRow[1] || m.topRow != 3*k {
			t.Fatalf("step %d: top %d row %d", k, m.top, m.topRow)
		}
		rows := strings.Split(plain(t, m), "\n")
		if rows[0][m.gutter:] != body(1, 100)[10*3*k:10*(3*k+1)] {
			t.Fatalf("step %d: first row %q", k, rows[0])
		}
	}
	m.Scroll(3)
	if cur(m) == 1 || !shown(m) {
		t.Fatalf("the last row of the tall line left the screen: cursor %d", cur(m))
	}
	for i := 0; i < 20; i++ {
		m.Scroll(3)
		mustShow(t, m, "wheel down")
		check(t, m)
	}
	if cur(m) != 8 || absTop(m) != totalRows(m)-4 {
		t.Fatalf("the wheel at the end: cursor %d row %d of %d", cur(m), absTop(m), totalRows(m))
	}
	for i := 0; i < 40; i++ {
		m.Scroll(-3)
		mustShow(t, m, "wheel up")
	}
	if m.top != 0 || m.topRow != 0 || cur(m) != 1 {
		t.Fatalf("after the wheel at the top: top %d+%d cursor %d", m.top, m.topRow, cur(m))
	}
}

func TestWrapWheelAtTheEndKeepsTheCursorOnTheTallLine(t *testing.T) {
	m := wrapModel(t, 10, 4, linesOf(3, 100, 3))
	m.Handle(keys.Down)
	for i := 0; i < 6; i++ {
		m.Scroll(3)
	}
	if cur(m) != 1 || m.topRow != 7 {
		t.Fatalf("cursor %d, row %d: the cursor line still shows its tail", cur(m), m.topRow)
	}
}

func TestWrapPagesCountScreenRows(t *testing.T) {
	m := wrapModel(t, 10, 8, linesOf(15, 5, 25, 5, 5, 35, 5, 5, 45, 5, 5, 5, 15, 5, 5, 5, 25, 5))
	total := totalRows(m)
	m.Handle(keys.Top)
	m.Handle(keys.PageDown)
	if absTop(m) != 8 {
		t.Fatalf("a page moved the screen by %d rows, want 8", absTop(m))
	}
	mustShow(t, m, "page down")
	m.Handle(keys.HalfPageDown)
	if absTop(m) != 12 {
		t.Fatalf("half a page: top at row %d, want 12", absTop(m))
	}
	m.Handle(keys.HalfPageUp)
	m.Handle(keys.PageUp)
	if absTop(m) != 0 {
		t.Fatalf("back at row %d", absTop(m))
	}
	for i := 0; i < 20; i++ {
		m.Handle(keys.PageDown)
		mustShow(t, m, "page down")
		check(t, m)
	}
	if absTop(m) != total-8 || cur(m) != len(m.file.Lines)-1 {
		t.Fatalf("at the end: row %d of %d, cursor %d", absTop(m), total, cur(m))
	}
	for i := 0; i < 20; i++ {
		m.Handle(keys.PageUp)
		mustShow(t, m, "page up")
	}
	if absTop(m) != 0 || cur(m) != 0 {
		t.Fatalf("at the start: row %d, cursor %d", absTop(m), cur(m))
	}
}

func TestWrapPagesStayOnATallLine(t *testing.T) {
	m := wrapModel(t, 10, 5, linesOf(3, 200, 3))
	m.Handle(keys.Down)
	for i := 0; i < 3; i++ {
		m.Handle(keys.PageDown)
		if cur(m) != 1 {
			t.Fatalf("page %d: the cursor is on line %d", i, cur(m))
		}
	}
	if m.topRow != 15 {
		t.Fatalf("three pages: row %d, want 15", m.topRow)
	}
	m.Handle(keys.HalfPageUp)
	if cur(m) != 1 || m.topRow != 13 {
		t.Fatalf("half page up: row %d cursor %d", m.topRow, cur(m))
	}
}

func TestWrapSameAsOffForLinesOfOneRow(t *testing.T) {
	f := numbered(300, 20, 21, 90, 150, 151, 152, 290)
	acts := []keys.Action{keys.Down, keys.Down, keys.PageDown, keys.Up, keys.HalfPageDown, keys.NextHunk, keys.HalfPageUp, keys.PageUp, keys.Bottom, keys.PageUp, keys.Top, keys.NextHunk, keys.Down}
	for _, h := range []int{1, 2, 7, 24} {
		off := newModel(t, 40, h, f)
		on := newModel(t, 40, h, f)
		on.SetWrap(true)
		for n, a := range acts {
			off.Handle(a)
			on.Handle(a)
			if cur(off) != cur(on) || strings.TrimRight(plain(t, off), " \n") != strings.TrimRight(plain(t, on), " \n") && off.top+h <= len(off.rows) {
				t.Fatalf("h %d step %d (%s): wrap on shows another view", h, n, a)
			}
		}
	}
}

func TestWrapTopAndBottomWithATallLastLine(t *testing.T) {
	m := wrapModel(t, 10, 4, linesOf(5, 5, 100))
	m.Handle(keys.Bottom)
	if cur(m) != 2 || absTop(m) != totalRows(m)-4 {
		t.Fatalf("G: cursor %d, row %d of %d", cur(m), absTop(m), totalRows(m))
	}
	rows := strings.Split(plain(t, m), "\n")
	if rows[3][m.gutter:] != body(2, 100)[90:] {
		t.Fatalf("the last row of the file is not on the last row of the screen: %q", rows[3])
	}
	m.Handle(keys.Top)
	if cur(m) != 0 || m.top != 0 || m.topRow != 0 {
		t.Fatalf("gg: cursor %d, top %d+%d", cur(m), m.top, m.topRow)
	}
}

func TestWrapClickOnAnyRowOfALine(t *testing.T) {
	m := wrapModel(t, 10, 12, linesOf(5, 5, 45, 5))
	y, h, _ := m.LineScreenRows(2)
	if h != 5 {
		t.Fatalf("rows %d", h)
	}
	for k := 0; k < h; k++ {
		m.Handle(keys.Top)
		if !m.Click(y+k) || cur(m) != 2 {
			t.Fatalf("a click on row %d of the line: cursor %d", k, cur(m))
		}
	}
	m = wrapModel(t, 10, 4, linesOf(5, 100, 5))
	m.Handle(keys.Down)
	m.Scroll(6)
	if !m.Click(2) || cur(m) != 1 || m.topRow != 6 {
		t.Fatalf("a click inside a tall line moves the view: cursor %d row %d", cur(m), m.topRow)
	}
}

func TestWrapSetFileKeepKeepsTheCursorOnTheScreen(t *testing.T) {
	var ls []string
	for i := 0; i < 40; i++ {
		ls = append(ls, " "+body(i, 5+(i%5)*12))
	}
	m := wrapModel(t, 10, 9, fileOf(ls...))
	for i := 0; i < 17; i++ {
		m.Handle(keys.Down)
	}
	line := cur(m)
	y0, _ := m.cursorY()
	more := append([]string{" inserted one", " inserted two " + strings.Repeat("z", 60)}, ls...)
	m.SetFile(fileOf(more...), true)
	if cur(m) != line {
		t.Fatalf("the cursor moved from line %d to %d", line, cur(m))
	}
	mustShow(t, m, "SetFile(keep)")
	check(t, m)
	if y, _ := m.cursorY(); y != y0 {
		t.Fatalf("the cursor row moved from %d to %d", y0, y)
	}
	m.SetFile(fileOf(ls[:3]...), true)
	mustShow(t, m, "SetFile(keep) with a shorter file")
	m.SetFile(fileOf(ls...), true)
	mustShow(t, m, "SetFile(keep) with a longer file")
}

func TestWrapResizeKeepsTheCursorOnTheScreen(t *testing.T) {
	var ls []string
	for i := 0; i < 60; i++ {
		ls = append(ls, " "+body(i, 3+(i*37)%90))
	}
	m := wrapModel(t, 20, 10, fileOf(ls...))
	for i := 0; i < 25; i++ {
		m.Handle(keys.Down)
	}
	for _, s := range [][2]int{{30, 10}, {15, 10}, {12, 3}, {80, 6}, {13, 1}, {40, 20}, {60, 5}, {14, 8}} {
		m.setContentSize(s[0], s[1])
		mustShow(t, m, fmt.Sprint(s))
		if h := m.rowHeight(m.curRow()); h <= s[1] {
			if y, hh, _ := m.LineScreenRows(cur(m)); hh != h {
				t.Fatalf("%v: %d of %d rows of the cursor line show at y %d", s, hh, h, y)
			}
		}
		check(t, m)
	}
}

func TestWrapCardsBetweenWrappedLines(t *testing.T) {
	m := wrapModel(t, 20, 20, linesOf(45, 25, 5, 45))
	m.SetCards([]Card{draft("a", 1, 1, "A comment."), draft("b", 3, 3, "Last.")})
	y, h, ok := m.LineScreenRows(1)
	if !ok || h != 2 {
		t.Fatalf("line rows %d %d %v", y, h, ok)
	}
	cy, ch, ok := m.CardScreenRows("a")
	if !ok || cy != y+h || ch != 3 {
		t.Fatalf("card at %d h %d ok %v, want it below the last row of the line (%d)", cy, ch, ok, y+h)
	}
	m.Handle(keys.Top)
	if !m.Click(cy+1) || m.onCard != true {
		t.Fatalf("a click on the card does not select it")
	}
	if id, _ := m.CursorCard(); id != "a" {
		t.Fatalf("card %q", id)
	}
	m.Handle(keys.Down)
	if cur(m) != 2 {
		t.Fatalf("below the card: %d", cur(m))
	}
	if y2, _, _ := m.LineScreenRows(2); y2 != cy+ch {
		t.Fatalf("the line below the card starts at %d, want %d", y2, cy+ch)
	}
	for _, s := range [][2]int{{10, 7}, {30, 4}, {11, 3}} {
		m.setContentSize(s[0], s[1])
		for i := 0; i < 8; i++ {
			m.Handle(keys.Down)
			mustShow(t, m, fmt.Sprint("size ", s))
			check(t, m)
		}
	}
}

func TestWrapHunkFormWithSeparators(t *testing.T) {
	var ls []string
	for i := 0; i < 40; i++ {
		switch i {
		case 5:
			ls = append(ls, "+"+body(i, 55))
		case 30:
			ls = append(ls, "-"+body(i, 33))
		default:
			ls = append(ls, " "+body(i, 4))
		}
	}
	m := wrapModel(t, 20, 14, fileOf(ls...))
	m.Handle(keys.ToggleContext)
	if m.FullFile() {
		t.Fatal("the view still shows the full file")
	}
	v := plain(t, m)
	if !strings.Contains(v, "···") {
		t.Fatalf("no separator row:\n%s", v)
	}
	m.Handle(keys.NextHunk)
	mustShow(t, m, "next hunk")
	if m.rowHeight(m.curRow()) != 2 {
		t.Fatalf("the removed line has %d rows", m.rowHeight(m.curRow()))
	}
	for i := 0; i < 10; i++ {
		m.Handle(keys.Down)
		mustShow(t, m, "down")
		check(t, m)
	}
	m.Handle(keys.ToggleContext)
	mustShow(t, m, "full file again")
}

func TestWrapSetWrapKeepsTheCursorLineAndItsPlace(t *testing.T) {
	var ls []string
	for i := 0; i < 50; i++ {
		ls = append(ls, " "+body(i, 4+(i%4)*14))
	}
	f := fileOf(ls...)
	for _, h := range []int{3, 10, 24} {
		m := newModel(t, 31, h, f)
		for i := 0; i < 18; i++ {
			m.Handle(keys.Down)
		}
		line := cur(m)
		y0, _, _ := m.LineScreenRows(line)
		m.SetWrap(true)
		if cur(m) != line {
			t.Fatalf("h %d: cursor moved to %d", h, cur(m))
		}
		mustShow(t, m, "wrap on")
		check(t, m)
		if _, hh, _ := m.LineScreenRows(line); hh != m.rowHeight(m.curRow()) && m.rowHeight(m.curRow()) <= h {
			t.Fatalf("h %d: only %d rows of the cursor line show", h, hh)
		}
		if y1, _, _ := m.LineScreenRows(line); y1 != y0 && h >= 24 {
			t.Fatalf("h %d: the line moved from row %d to %d", h, y0, y1)
		}
		m.SetWrap(false)
		if cur(m) != line {
			t.Fatalf("h %d: cursor moved to %d", h, cur(m))
		}
		mustShow(t, m, "wrap off")
		if y2, _, _ := m.LineScreenRows(line); y2 != y0 && h >= 24 {
			t.Fatalf("h %d: after wrap off the line is at row %d, want %d", h, y2, y0)
		}
	}
}

func TestWrapHandleToggle(t *testing.T) {
	m := newModel(t, 40, 5, linesOf(100))
	if m.Wrap() {
		t.Fatal("wrap is on by default")
	}
	if !m.Handle(keys.ToggleWrap) || !m.Wrap() {
		t.Fatal("ToggleWrap does not turn wrap on")
	}
	if !m.Handle(keys.ToggleWrap) || m.Wrap() {
		t.Fatal("ToggleWrap does not turn wrap off")
	}
}

func TestWrapSearchShowsTheRowOfTheMatch(t *testing.T) {
	var ls []string
	for i := 0; i < 5; i++ {
		ls = append(ls, " "+body(i, 4))
	}
	long := strings.Repeat("abcdefghi ", 20)
	long = long[:32] + "NEEDLE" + long[38:]
	ls = append(ls, " "+long, " tail", " "+strings.Repeat("q", 40)+"needle again")
	m := wrapModel(t, 10, 5, fileOf(ls...))
	if n := m.SetSearch("needle"); n != 2 {
		t.Fatalf("matches %d", n)
	}
	if cur(m) != 5 || !strings.Contains(plain(t, m), "NEEDLE") {
		t.Fatalf("the first match is not on the screen:\n%s", plain(t, m))
	}
	m.Handle(keys.NextMatch)
	if cur(m) != 7 || !strings.Contains(plain(t, m), "needle") {
		t.Fatalf("the second match is not on the screen (cursor %d):\n%s", cur(m), plain(t, m))
	}
	m.Handle(keys.NextMatch)
	if cur(m) != 5 || !strings.Contains(plain(t, m), "NEEDLE") {
		t.Fatalf("the wrap-around match is not on the screen:\n%s", plain(t, m))
	}
	m.Handle(keys.PreviousMatch)
	if cur(m) != 7 || !strings.Contains(plain(t, m), "needle") {
		t.Fatalf("N: cursor %d\n%s", cur(m), plain(t, m))
	}
}

func TestWrapSearchInTallLineBelowTheScreen(t *testing.T) {
	long := strings.Repeat("abcdefghi ", 40)
	long = long[:34] + "NEEDLE" + long[40:]
	m := wrapModel(t, 10, 3, fileOf(" a", " b", " "+long))
	m.SetSearch("needle")
	if cur(m) != 2 {
		t.Fatalf("cursor %d", cur(m))
	}
	if !strings.Contains(strings.ReplaceAll(plain(t, m), "\n", ""), "NEEDLE") && !strings.Contains(plain(t, m), "NEEDL") {
		t.Fatalf("the row of the match is not shown:\n%s", plain(t, m))
	}
}

func TestWrapOffsetKeysDoNothing(t *testing.T) {
	m := wrapModel(t, 10, 5, linesOf(100))
	if m.ScrollX(5) || m.SetX(3) || m.X() != 0 || m.ScrollX(-1) {
		t.Fatal("the offset moves with wrap on")
	}
	before := m.View()
	m.ScrollX(20)
	if m.View() != before {
		t.Fatal("the view changed")
	}
}

func TestWrapOnResetsTheOffsetAndOffRestoresTheCut(t *testing.T) {
	f := longFile()
	m := newModel(t, 40, 12, f)
	m.SetX(16)
	m.SetWrap(true)
	if m.X() != 0 {
		t.Fatalf("offset %d after wrap on", m.X())
	}
	fresh := newModel(t, 40, 12, f)
	fresh.SetWrap(true)
	if m.View() != fresh.View() {
		t.Fatal("rows do not start at the text start")
	}
	m.SetWrap(false)
	plainModel := newModel(t, 40, 12, f)
	if m.View() != plainModel.View() || m.X() != 0 {
		t.Fatalf("after wrap off the view is not the present cut form:\n%s\n%s", plain(t, m), plain(t, plainModel))
	}
	if !m.SetX(5) || m.X() != 5 {
		t.Fatal("the offset does not work after wrap off")
	}
}
