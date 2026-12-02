package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func TestSizesDoNotBreak(t *testing.T) {
	f := load(t, "modified")
	for _, s := range [][2]int{{0, 0}, {1, 1}, {8, 3}, {80, 0}, {0, 24}, {5, 10}, {10, 10}, {11, 10}, {12, 4}, {80, 1}} {
		t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
			m := newModel(t, s[0], s[1], f)
			m.SetCards([]Card{draft("a", 3, 5, "Body of the card.\nSecond."), {ID: "b", Start: 8, End: 8, State: review.Sent, Flags: []string{"stale"}, Body: "x"}})
			m.SetSearch("e")
			check(t, m)
			for _, a := range []keys.Action{keys.Down, keys.Down, keys.Select, keys.PageDown, keys.NextComment, keys.NextHunk, keys.Bottom, keys.ToggleContext, keys.Top} {
				m.Handle(a)
				check(t, m)
			}
			m.SetMessage("Loading...")
			check(t, m)
			m.SetMessage("")
			m.Scroll(3)
			m.Click(0)
			check(t, m)
			m.setContentSize(s[1]+3, s[0]+2)
			check(t, m)
		})
	}
}

func TestEmptyModel(t *testing.T) {
	m := New(themeDark())
	m.setContentSize(20, 3)
	if got := plain(t, m); !strings.HasPrefix(got, "No changes") {
		t.Fatalf("got %q", got)
	}
	for _, a := range []keys.Action{keys.Down, keys.Up, keys.Top, keys.Bottom, keys.Select, keys.ToggleContext, keys.HalfPageDown} {
		m.Handle(a)
	}
	if _, ok := m.CursorLine(); ok {
		t.Fatal("cursor on an empty file")
	}
	if _, ok := m.Selection(); ok {
		t.Fatal("selection on an empty file")
	}
	if m.Handle(keys.NextHunk) || m.Handle(keys.NextMatch) || m.Handle(keys.NextComment) {
		t.Fatal("empty file must return false")
	}
	m.SetMessage("Binary file")
	if got := plain(t, m); !strings.HasPrefix(got, "Binary file") {
		t.Fatalf("got %q", got)
	}
}

func TestUnknownAction(t *testing.T) {
	m := newModel(t, 40, 10, numbered(5))
	if m.Handle(keys.Quit) {
		t.Fatal("unknown action must return false")
	}
}

func TestInitialCursor(t *testing.T) {
	m := newModel(t, 40, 10, numbered(30, 12))
	if i := cur(m); m.file.Lines[i].Text != "old 13" {
		t.Fatalf("cursor on %q", m.file.Lines[i].Text)
	}
	if h, ok := m.CurrentHunk(); !ok || h != 0 {
		t.Fatalf("CurrentHunk = %d, %v", h, ok)
	}
	m = newModel(t, 40, 10, numbered(30))
	if cur(m) != 0 {
		t.Fatalf("no hunk: cursor on %d", cur(m))
	}
	if _, ok := m.CurrentHunk(); ok {
		t.Fatal("no hunk: CurrentHunk ok")
	}
}

func TestMotion(t *testing.T) {
	for _, withCards := range []bool{false, true} {
		t.Run(fmt.Sprint("cards=", withCards), func(t *testing.T) {
			f := numbered(40, 20)
			m := newModel(t, 40, 10, f)
			if withCards {
				m.SetCards([]Card{draft("a", 0, 0, "first"), draft("z", 40, 40, "last")})
			}
			m.Handle(keys.Top)
			first := cur(m)
			if first != 0 {
				t.Fatalf("Top: %d", first)
			}
			if !m.Handle(keys.Up) || cur(m) != 0 {
				t.Fatal("Up at the first line must stay")
			}
			m.Handle(keys.Down)
			if withCards {
				if id, ok := m.CursorCard(); !ok || id != "a" {
					t.Fatalf("Down from line 0 must reach the card, got %q %v", id, ok)
				}
				m.Handle(keys.Down)
			}
			if cur(m) != 1 {
				t.Fatalf("cursor %d", cur(m))
			}
			m.Handle(keys.Bottom)
			if withCards {
				if id, ok := m.CursorCard(); !ok || id != "z" {
					t.Fatalf("Bottom must reach the last card, got %q", id)
				}
			} else if cur(m) != len(f.Lines)-1 {
				t.Fatalf("Bottom: %d", cur(m))
			}
			before := m.curRow()
			top := m.top
			m.Handle(keys.Down)
			if m.curRow() != before || m.top != top {
				t.Fatal("Down at the last row must do nothing")
			}
			check(t, m)
			m.Handle(keys.Top)
			m.Handle(keys.HalfPageDown)
			if r := m.curRow(); r < 4 || r > 7 {
				t.Fatalf("HalfPageDown moved to row %d", r)
			}
			m.Handle(keys.HalfPageUp)
			m.Handle(keys.PageDown)
			p := m.curRow()
			m.Handle(keys.PageUp)
			if m.curRow() >= p {
				t.Fatal("PageUp did not move up")
			}
			for i := 0; i < 200; i++ {
				m.Handle(keys.PageDown)
			}
			if !strings.Contains(plain(t, m), ">") {
				t.Fatal("the cursor must stay on screen")
			}
		})
	}
}

func TestCursorAlwaysVisible(t *testing.T) {
	f := numbered(60, 10, 30)
	m := newModel(t, 50, 7, f)
	m.SetCards([]Card{draft("a", 5, 6, "one\ntwo\nthree"), draft("b", 30, 31, "x")})
	acts := []keys.Action{keys.Down, keys.Down, keys.PageDown, keys.Up, keys.HalfPageDown, keys.Bottom, keys.PageUp, keys.Top, keys.NextComment, keys.NextHunk, keys.PreviousHunk}
	for n := 0; n < 300; n++ {
		m.Handle(acts[n*7%len(acts)])
		if !strings.Contains(plain(t, m), ">") {
			t.Fatalf("step %d: cursor not visible", n)
		}
	}
}

func TestSelect(t *testing.T) {
	m := newModel(t, 40, 10, numbered(30, 12))
	if r, ok := m.Selection(); !ok || r.End-r.Start != 1 || r.Start != cur(m) {
		t.Fatalf("Selection without anchor = %v %v", r, ok)
	}
	start := cur(m)
	if !m.Handle(keys.Select) || !m.HasSelection() {
		t.Fatal("Select did not start")
	}
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	if r, _ := m.Selection(); r.Start != start || r.End != start+4 {
		t.Fatalf("down: %v", r)
	}
	for range 6 {
		m.Handle(keys.Up)
	}
	if r, _ := m.Selection(); r.Start != start-3 || r.End != start+1 {
		t.Fatalf("up: %v (start %d)", r, start)
	}
	if !m.Handle(keys.Select) || m.HasSelection() {
		t.Fatal("Select did not stop")
	}
	if m.ClearSelection() {
		t.Fatal("ClearSelection with no selection must return false")
	}
	m.Handle(keys.Select)
	if !m.ClearSelection() || m.HasSelection() {
		t.Fatal("ClearSelection")
	}
}

func TestSelectHiddenLines(t *testing.T) {
	f := numbered(60, 10, 40)
	m := newModel(t, 40, 20, f)
	m.SetFullFile(false, 2)
	m.Handle(keys.Select)
	start := cur(m)
	m.Handle(keys.NextHunk)
	end := cur(m)
	if r, ok := m.Selection(); !ok || r.Start != start || r.End != end+1 || end-start < 20 {
		t.Fatalf("Selection = %v (cursor %d, start %d)", r, end, start)
	}
}

func TestSelectOnCard(t *testing.T) {
	m := newModel(t, 40, 10, numbered(20, 5))
	m.SetCards([]Card{draft("a", 3, 3, "x")})
	m.GoToCard("a")
	if m.Handle(keys.Select) || m.HasSelection() {
		t.Fatal("Select on a card must do nothing")
	}
	if _, ok := m.Selection(); ok {
		t.Fatal("Selection on a card must be false")
	}
	if _, ok := m.CursorLine(); ok {
		t.Fatal("CursorLine on a card must be false")
	}
	if _, ok := m.CurrentHunk(); ok {
		t.Fatal("CurrentHunk on a card must be false")
	}
	m.Handle(keys.Up)
	m.Handle(keys.Select)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	if _, ok := m.CursorCard(); ok {
		t.Fatal("cursor must have left the card")
	}
	if !m.HasSelection() {
		t.Fatal("selection must survive a card")
	}
}

func TestSelectionStaysAcrossCard(t *testing.T) {
	m := newModel(t, 40, 12, numbered(20, 5))
	m.SetCards([]Card{draft("a", 3, 3, "x")})
	m.Handle(keys.Top)
	m.Handle(keys.Select)
	for range 3 {
		m.Handle(keys.Down)
	}
	m.Handle(keys.Down)
	if id, ok := m.CursorCard(); !ok || id != "a" {
		t.Fatalf("cursor must reach the card, got %q", id)
	}
	m.Handle(keys.Down)
	if r, ok := m.Selection(); !ok || r.Start != 0 || r.End != 5 {
		t.Fatalf("Selection = %v %v", r, ok)
	}
}

func TestHunkJumps(t *testing.T) {
	f := numbered(80, 10, 30, 60)
	m := newModel(t, 40, 21, f)
	var starts []int
	for _, h := range f.Hunks {
		starts = append(starts, h.Start)
	}
	if cur(m) != starts[0] {
		t.Fatalf("start %d", cur(m))
	}
	if m.Handle(keys.PreviousHunk) {
		t.Fatal("PreviousHunk at the first hunk must be false")
	}
	if !m.Handle(keys.NextHunk) || cur(m) != starts[1] {
		t.Fatalf("NextHunk: %d", cur(m))
	}
	if r := m.curRow() - m.top; r < 5 || r > 8 {
		t.Fatalf("hunk is %d rows from the top, want about a third of 21", r)
	}
	m.Handle(keys.Down)
	if !m.Handle(keys.PreviousHunk) || cur(m) != starts[0] {
		t.Fatalf("PreviousHunk from inside: %d", cur(m))
	}
	m.Handle(keys.NextHunk)
	m.Handle(keys.NextHunk)
	if cur(m) != starts[2] {
		t.Fatalf("third hunk: %d", cur(m))
	}
	if m.Handle(keys.NextHunk) || cur(m) != starts[2] {
		t.Fatal("NextHunk at the last hunk must be false and not move")
	}
	m.Handle(keys.SwitchPane)
	m.GoToFirstHunk()
	if cur(m) != starts[0] {
		t.Fatal("GoToFirstHunk")
	}
	m.GoToLastHunk()
	if cur(m) != starts[2] {
		t.Fatal("GoToLastHunk")
	}
	m.SetFullFile(false, 2)
	m.GoToFirstHunk()
	if !m.Handle(keys.NextHunk) || cur(m) != starts[1] {
		t.Fatal("NextHunk in the hunk form")
	}
	if !m.Handle(keys.PreviousHunk) && cur(m) != starts[0] {
		t.Fatal("PreviousHunk in the hunk form")
	}
}

func TestHunkJumpNoHunk(t *testing.T) {
	m := newModel(t, 40, 10, numbered(20))
	if m.Handle(keys.NextHunk) || m.Handle(keys.PreviousHunk) {
		t.Fatal("no hunk: must be false")
	}
	m.GoToLastHunk()
	if cur(m) != 0 {
		t.Fatalf("GoToLastHunk with no hunk: %d", cur(m))
	}
}

func TestToggleContext(t *testing.T) {
	f := numbered(100, 50)
	m := newModel(t, 50, 12, f)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	line := cur(m)
	if !m.FullFile() {
		t.Fatal("default must be the full file")
	}
	if !m.Handle(keys.ToggleContext) || m.FullFile() {
		t.Fatal("toggle to hunks")
	}
	if cur(m) != line {
		t.Fatalf("cursor line %d, want %d", cur(m), line)
	}
	if len(m.rows) > 20 {
		t.Fatalf("hunk form has %d rows", len(m.rows))
	}
	if !strings.Contains(plain(t, m), "··· 46 lines ···") {
		t.Fatalf("no separator:\n%s", plain(t, m))
	}
	m.Handle(keys.ToggleContext)
	if !m.FullFile() || cur(m) != line {
		t.Fatal("toggle back")
	}
	p := newModel(t, 50, 12, load(t, "partial"))
	if p.Handle(keys.ToggleContext) || !p.FullFile() {
		t.Fatal("ToggleContext must do nothing on a partial file")
	}
}

func TestSetFullFileHiddenCursor(t *testing.T) {
	f := numbered(100, 10, 80)
	m := newModel(t, 50, 12, f)
	for m.curLine != 40 {
		m.Handle(keys.Down)
	}
	m.SetFullFile(false, 2)
	i := cur(m)
	if i == 40 {
		t.Fatal("line 40 must be hidden")
	}
	if d := f.Lines[i].New; d != 14 && d != 77 && d != 78 {
		t.Logf("cursor moved to line %d", i)
	}
	if m.lineRow[i] < 0 {
		t.Fatal("cursor on a hidden line")
	}
	if i < 10 || i > 90 {
		t.Fatalf("not the nearest visible line: %d", i)
	}
}

func TestSetFileKeep(t *testing.T) {
	old := numbered(40, 20)
	m := newModel(t, 40, 10, old)
	for range 5 {
		m.Handle(keys.Down)
	}
	m.Handle(keys.Select)
	m.SetSearch("line 3")
	number := m.file.Lines[cur(m)].New
	var ls []string
	for _, l := range old.Lines {
		ls = append(ls, map[diff.Kind]string{diff.Context: " ", diff.Added: "+", diff.Removed: "-"}[l.Kind]+l.Text)
	}
	ls = append([]string{"+inserted 1", "+inserted 2", "+inserted 3"}, ls...)
	m.SetFile(fileOf(ls...), true)
	if got := m.file.Lines[cur(m)].New; got != number {
		t.Fatalf("cursor on line number %d, want %d", got, number)
	}
	if m.HasSelection() {
		t.Fatal("selection must go away")
	}
	if m.Search() != "line 3" || len(m.matches) == 0 {
		t.Fatal("search must stay")
	}
	if !strings.Contains(plain(t, m), ">") {
		t.Fatal("cursor not visible")
	}
}

func TestSetFileKeepRemovedLineAndClamp(t *testing.T) {
	m := newModel(t, 40, 10, fileOf(" a", "-b", " c"))
	m.Handle(keys.Down)
	m.SetFile(fileOf(" a", " c", " d"), true)
	if got := cur(m); got != 1 {
		t.Fatalf("removed line, same index: %d", got)
	}
	m = newModel(t, 40, 10, numbered(30))
	m.Handle(keys.Bottom)
	m.SetFile(fileOf(" a", " b"), true)
	if got := cur(m); got < 0 || got > 1 {
		t.Fatalf("clamp: %d", got)
	}
	m.SetFile(diff.File{}, true)
	if cur(m) != -1 {
		t.Fatal("empty file")
	}
	check(t, m)
}

func TestSetFileKeepViewport(t *testing.T) {
	f := numbered(200, 100)
	m := newModel(t, 40, 10, f)
	for range 3 {
		m.Handle(keys.Down)
	}
	off := m.curRow() - m.top
	m.SetFile(f, true)
	if m.curRow()-m.top != off {
		t.Fatalf("offset %d, want %d", m.curRow()-m.top, off)
	}
}

func TestSetFileNew(t *testing.T) {
	m := newModel(t, 40, 10, numbered(30, 12))
	m.SetSearch("line")
	m.Handle(keys.Select)
	m.SetCards([]Card{draft("a", 1, 1, "x")})
	m.SetFile(numbered(50, 40), false)
	if m.HasSelection() || m.Search() != "" || len(m.matches) != 0 || len(m.cards) != 0 {
		t.Fatal("selection, search and cards must go away")
	}
	if i := cur(m); m.file.Lines[i].Text != "old 41" {
		t.Fatalf("cursor on %q", m.file.Lines[i].Text)
	}
}

func TestHighlightWrongText(t *testing.T) {
	f := fileOf(" func main() {", "+\tx := 1", " }")
	m := newModel(t, 40, 6, f)
	good := []highlight.Span{{Text: "func", Class: highlight.Keyword}, {Text: " main() {", Class: highlight.Plain}}
	bad := []highlight.Span{{Text: "func", Class: highlight.Keyword}, {Text: " WRONG", Class: highlight.Plain}}
	m.SetHighlight([][]highlight.Span{good, nil, nil}, [][]highlight.Span{bad})
	got := plain(t, m)
	if !strings.Contains(got, "func main() {") || strings.Contains(got, "WRONG") {
		t.Fatalf("wrong spans leaked:\n%s", got)
	}
	if !strings.Contains(got, "    x := 1") {
		t.Fatalf("missing line:\n%s", got)
	}
	m.SetHighlight(nil, nil)
	if plain(t, m) != got {
		t.Fatal("nil highlight must show the same text")
	}
	short := [][]highlight.Span{{{Text: "func main() {", Class: highlight.Keyword}}}
	m.SetHighlight(short, short)
	if plain(t, m) != got {
		t.Fatal("short span lists must show the same text")
	}
}

func TestHighlightColoursText(t *testing.T) {
	f := fileOf(" first", " func main() {")
	m := newModel(t, 40, 3, f)
	m.SetFocused(false)
	m.SetHighlight(nil, [][]highlight.Span{{{Text: "first", Class: highlight.Plain}}, {{Text: "func", Class: highlight.Keyword}, {Text: " main() {", Class: highlight.Plain}}})
	v := check(t, m)
	if !strings.Contains(v, "38;2;255;123;114;48;2;13;17;23mfunc") {
		t.Fatalf("keyword colour missing: %q", v)
	}
}

func TestHighlightTabs(t *testing.T) {
	f := fileOf(" \tx\t= 1")
	m := newModel(t, 40, 3, f)
	m.SetHighlight(nil, [][]highlight.Span{{{Text: "\tx", Class: highlight.Name}, {Text: "\t= 1", Class: highlight.Number}}})
	got := plain(t, m)
	m.SetHighlight(nil, nil)
	if plain(t, m) != got {
		t.Fatalf("tab mapping differs:\n%q\n%q", got, plain(t, m))
	}
}

func TestSetTabWidth(t *testing.T) {
	m := newModel(t, 40, 3, fileOf(" \tx"))
	if !strings.Contains(plain(t, m), "     x") || strings.Contains(plain(t, m), "         x") {
		t.Fatalf("default tab width:\n%s", plain(t, m))
	}
	m.SetTabWidth(8)
	if !strings.Contains(plain(t, m), "         x") {
		t.Fatalf("tab width 8:\n%s", plain(t, m))
	}
	m.SetTabWidth(0)
	if m.tab != 4 {
		t.Fatal("0 must select 4")
	}
}

func TestSetCardsKeepsCursor(t *testing.T) {
	m := newModel(t, 40, 12, numbered(30, 10))
	m.Handle(keys.Down)
	line := cur(m)
	m.SetCards([]Card{draft("a", 2, 3, "x"), draft("b", 20, 20, "y")})
	if cur(m) != line {
		t.Fatalf("cursor line %d, want %d", cur(m), line)
	}
	m.GoToCard("b")
	m.SetCards([]Card{draft("c", 1, 1, "z"), draft("b", 20, 21, "y\ny")})
	if id, ok := m.CursorCard(); !ok || id != "b" {
		t.Fatalf("cursor card %q %v", id, ok)
	}
	m.SetCards([]Card{draft("c", 1, 1, "z")})
	if _, ok := m.CursorCard(); ok {
		t.Fatal("the card is gone")
	}
	if cur(m) != 21 {
		t.Fatalf("cursor must fall back to the End line of the card: %d", cur(m))
	}
	m.SetCards(nil)
	check(t, m)
}

func TestCardHeightAndRows(t *testing.T) {
	m := newModel(t, 30, 30, numbered(10))
	m.SetCards([]Card{draft("a", 2, 3, ""), draft("b", 3, 3, "one two three four five six seven eight nine ten eleven twelve")})
	if h := m.cardHeight(0); h != 3 {
		t.Fatalf("empty body: height %d", h)
	}
	if h := m.cardHeight(1); h < 4 {
		t.Fatalf("wrapped body: height %d", h)
	}
	got := plain(t, m)
	if strings.Count(got, "╭") != 2 || strings.Count(got, "╰") != 2 {
		t.Fatalf("cards:\n%s", got)
	}
	if !strings.Contains(got, "draft · L3-4 · 5m") {
		t.Fatalf("header:\n%s", got)
	}
	ls := strings.Split(got, "\n")
	idx := -1
	for i, l := range ls {
		if strings.Contains(l, "line 4") {
			idx = i
		}
	}
	if !strings.Contains(ls[idx+1], "╭") {
		t.Fatal("the card must follow its End line")
	}
}

func TestCardTallerThanScreen(t *testing.T) {
	m := newModel(t, 30, 5, numbered(5))
	m.SetCards([]Card{draft("a", 1, 1, strings.Repeat("word ", 40))})
	m.GoToCard("a")
	got := plain(t, m)
	if !strings.Contains(got, "> ╭") || !strings.Contains(got, "more lines") {
		t.Fatalf("a tall card must show its top and a count of hidden lines:\n%s", got)
	}
	m.Handle(keys.Down)
	m.Handle(keys.Up)
	if id, ok := m.CursorCard(); !ok || id != "a" {
		t.Fatal("cursor must return to the card")
	}
	plain(t, m)
}

func TestCardCursorMarkerUnfocused(t *testing.T) {
	m := newModel(t, 30, 12, numbered(5))
	m.SetFocused(false)
	m.SetCards([]Card{draft("a", 1, 1, "hi")})
	m.GoToCard("a")
	if !strings.Contains(plain(t, m), "> ╭") {
		t.Fatalf("missing marker:\n%s", plain(t, m))
	}
	if v := m.View(); !strings.Contains(v, idleMarker()) || hasFaint(v) {
		t.Fatalf("the idle card cursor must have the idle background and no faint text: %q", v)
	}
	m.SetFocused(true)
	if v := m.View(); !strings.Contains(v, bgSGR(cursorBG())) || strings.Contains(v, bgSGR(idleBG())) {
		t.Fatalf("the focused card cursor must have the cursor background: %q", v)
	}
}

func TestSentCardStyle(t *testing.T) {
	m := newModel(t, 30, 12, numbered(5))
	m.SetFocused(false)
	m.SetCards([]Card{{ID: "s", Start: 1, End: 1, State: review.Sent, Label: "L2", Body: "x"}})
	if !strings.Contains(m.View(), "38;2;139;148;158;48;2;13;17;23m╭") {
		t.Fatalf("sent card must be dim: %q", m.View())
	}
}

func TestCardsVisibleInHunkForm(t *testing.T) {
	f := numbered(100, 10)
	m := newModel(t, 40, 40, f)
	m.SetFullFile(false, 1)
	m.SetCards([]Card{draft("far", 70, 72, "x")})
	for _, i := range []int{70, 71, 72} {
		if m.lineRow[i] < 0 {
			t.Fatalf("line %d hidden", i)
		}
	}
	if !m.GoToCard("far") {
		t.Fatal("GoToCard")
	}
	if !strings.Contains(plain(t, m), "line 71") {
		t.Fatal("card lines must show")
	}
}

func TestCardClampedRange(t *testing.T) {
	m := newModel(t, 40, 12, numbered(5))
	m.SetCards([]Card{draft("a", -3, 99, "x"), draft("b", 4, 2, "y")})
	check(t, m)
	if !m.GoToCard("a") || !m.GoToCard("b") {
		t.Fatal("GoToCard")
	}
	e := New(themeDark())
	e.setContentSize(30, 8)
	e.SetCards([]Card{draft("a", 0, 0, "orphan")})
	if !strings.Contains(plain(t, e), "orphan") {
		t.Fatal("card in an empty file")
	}
}

func TestCommentJumps(t *testing.T) {
	m := newModel(t, 40, 20, numbered(30, 3))
	m.SetCards([]Card{draft("a", 5, 5, "x"), draft("b", 10, 11, "y"), draft("c", 20, 20, "z")})
	m.Handle(keys.Top)
	if m.Handle(keys.PreviousComment) {
		t.Fatal("PreviousComment before the first card")
	}
	for _, id := range []string{"a", "b", "c"} {
		if !m.Handle(keys.NextComment) {
			t.Fatal("NextComment")
		}
		if got, _ := m.CursorCard(); got != id {
			t.Fatalf("got %q, want %q", got, id)
		}
	}
	if m.Handle(keys.NextComment) {
		t.Fatal("NextComment at the last card must be false (no wrap)")
	}
	if !m.Handle(keys.PreviousComment) {
		t.Fatal("PreviousComment")
	}
	if got, _ := m.CursorCard(); got != "b" {
		t.Fatalf("got %q", got)
	}
	m.Handle(keys.Down)
	if !m.Handle(keys.PreviousComment) {
		t.Fatal("PreviousComment from a line")
	}
	if got, _ := m.CursorCard(); got != "b" {
		t.Fatalf("got %q", got)
	}
}

func TestGoToNewLine(t *testing.T) {
	f := numbered(100, 10)
	m := newModel(t, 50, 12, f)
	m.SetFullFile(false, 2)
	if m.GoToNewLine(0) || m.GoToNewLine(500) {
		t.Fatal("unknown line")
	}
	if !m.GoToNewLine(60) {
		t.Fatal("GoToNewLine on a hidden line")
	}
	if !m.FullFile() {
		t.Fatal("must switch to the full file")
	}
	if got := m.file.Lines[cur(m)].New; got != 60 {
		t.Fatalf("cursor on %d", got)
	}
	if !strings.Contains(plain(t, m), "line 60") {
		t.Fatal("line must show")
	}
	m.SetFullFile(false, 2)
	if !m.GoToNewLine(11) || m.FullFile() {
		t.Fatal("visible line must not switch")
	}
}

func TestSearch(t *testing.T) {
	f := fileOf(" Alpha beta", " alpha BETA", " gamma", "+ALPHA again", " delta alpha alpha")
	m := newModel(t, 40, 8, f)
	m.Handle(keys.Top)
	if n := m.SetSearch("alpha"); n != 4 {
		t.Fatalf("case-insensitive: %d", n)
	}
	if cur(m) != 0 {
		t.Fatalf("cursor at %d", cur(m))
	}
	if n := m.SetSearch("Alpha"); n != 1 {
		t.Fatalf("case-sensitive: %d", n)
	}
	if n := m.SetSearch("zzz"); n != 0 {
		t.Fatalf("no match: %d", n)
	}
	if m.Handle(keys.NextMatch) || m.Handle(keys.PreviousMatch) {
		t.Fatal("no match: must be false")
	}
	m.Handle(keys.Top)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	if n := m.SetSearch("alpha"); n != 4 || cur(m) != 3 {
		t.Fatalf("first match at or after the cursor: n=%d cursor=%d", n, cur(m))
	}
	if !m.Handle(keys.NextMatch) || cur(m) != 4 {
		t.Fatalf("NextMatch: %d", cur(m))
	}
	if !m.Handle(keys.NextMatch) || cur(m) != 0 {
		t.Fatalf("wrap forward: %d", cur(m))
	}
	if !m.Handle(keys.PreviousMatch) || cur(m) != 4 {
		t.Fatalf("wrap back: %d", cur(m))
	}
	if !m.Handle(keys.PreviousMatch) || cur(m) != 3 {
		t.Fatalf("PreviousMatch: %d", cur(m))
	}
	if m.Search() != "alpha" {
		t.Fatal("Search")
	}
	if !m.ClearSearch() || m.Search() != "" || m.ClearSearch() {
		t.Fatal("ClearSearch")
	}
	if m.Handle(keys.NextMatch) {
		t.Fatal("no search")
	}
	m.SetSearch("alpha")
	if n := m.SetSearch(""); n != 0 || m.Search() != "" {
		t.Fatal("empty search removes it")
	}
}

func TestSearchWrapToFirstWhenNoneAfter(t *testing.T) {
	m := newModel(t, 40, 8, fileOf(" one", " two", " three"))
	m.Handle(keys.Bottom)
	if n := m.SetSearch("one"); n != 1 || cur(m) != 0 {
		t.Fatalf("n=%d cursor=%d", n, cur(m))
	}
}

func TestSearchCoversHiddenLines(t *testing.T) {
	m := newModel(t, 50, 12, numbered(100, 10))
	m.SetFullFile(false, 1)
	n := m.SetSearch("line 5")
	if n != m.MatchCount() || n < 10 {
		t.Fatalf("hunk form of a whole file: n=%d count=%d", n, m.MatchCount())
	}
	if !m.FullFile() {
		t.Fatal("a hidden match must switch to the full file")
	}
	m.SetFullFile(false, 1)
	m.Handle(keys.Top)
	for i := 0; i < n; i++ {
		m.Handle(keys.NextMatch)
		if l, ok := m.CursorLine(); !ok || !strings.Contains(m.file.Lines[l].Text, "line 5") {
			t.Fatalf("step %d: cursor %d", i, l)
		}
	}
	m.SetFullFile(false, 1)
	if m.MatchCount() != n {
		t.Fatalf("count changed to %d", m.MatchCount())
	}
	m.SetSearch("")
	m.SetSearch("line 5")
	m.SetFullFile(false, 1)
	m.Handle(keys.PreviousMatch)
	if !m.FullFile() {
		t.Fatal("a previous match that is hidden must switch to the full file")
	}
}

func TestSearchPartialFileSeesOnlyHunkForm(t *testing.T) {
	m := newModel(t, 50, 12, load(t, "partial"))
	m.SetFullFile(false, 1)
	n := m.SetSearch("e")
	if m.FullFile() || m.MatchCount() != n {
		t.Fatalf("a partial file stays in the hunk form: full=%v n=%d count=%d", m.FullFile(), n, m.MatchCount())
	}
	m.SetFullFile(true, 1)
	if m.MatchCount() <= n {
		t.Fatalf("full form %d must match more than the hunk form %d", m.MatchCount(), n)
	}
}

func TestSearchHighlight(t *testing.T) {
	m := newModel(t, 40, 6, fileOf(" foo bar", " bar foo", " baz"))
	m.SetFocused(false)
	m.SetSearch("bar")
	v := m.View()
	if !strings.Contains(v, "1;4") && !strings.Contains(v, "\x1b[1;4;") && !strings.Contains(v, ";4m") {
		t.Fatalf("match style missing: %q", v)
	}
	if !strings.Contains(v, "48;2;227;179;65") {
		t.Fatalf("current match style missing: %q", v)
	}
	if !strings.Contains(v, "48;2;99;82;40") {
		t.Fatalf("other match style missing: %q", v)
	}
	if got := plain(t, m); !strings.Contains(got, "foo bar") {
		t.Fatal(got)
	}
	m.ClearSearch()
	if v := m.View(); strings.Contains(v, "48;2;227;179;65") || strings.Contains(v, "48;2;99;82;40") {
		t.Fatal("match style must go away")
	}
}

func TestSearchFoldedUnicode(t *testing.T) {
	m := newModel(t, 40, 6, fileOf(" İstanbul ISTANBUL", " other"))
	if n := m.SetSearch("istanbul"); n != 1 {
		t.Fatalf("n=%d", n)
	}
	plain(t, m)
}

func TestFindAll(t *testing.T) {
	if got := findAll("aaa", "aa", false); len(got) != 1 {
		t.Fatalf("non overlapping: %v", got)
	}
	if got := findAll("xAbAB", "ab", true); len(got) != 2 || got[0] != [2]int{1, 3} {
		t.Fatalf("%v", got)
	}
	if findAll("abc", "", false) != nil {
		t.Fatal("empty needle")
	}
}

func TestClick(t *testing.T) {
	f := numbered(60, 10, 40)
	m := newModel(t, 40, 12, f)
	m.SetFullFile(false, 1)
	m.SetCards([]Card{draft("a", 1, 1, "body")})
	m.Handle(keys.Top)
	// The rows: sep, lines, card ...
	v := strings.Split(plain(t, m), "\n")
	row := func(sub string) int {
		for i, l := range v {
			if strings.Contains(l, sub) {
				return i
			}
		}
		t.Fatalf("no row with %q in\n%s", sub, strings.Join(v, "\n"))
		return -1
	}
	sep := row("···")
	before := cur(m)
	if m.Click(sep) || cur(m) != before {
		t.Fatal("click on a separator must do nothing")
	}
	y := row("line 2")
	if !m.Click(y) || m.file.Lines[cur(m)].Text != "line 2" {
		t.Fatalf("click on a code row: %d", cur(m))
	}
	for k := 0; k < 3; k++ {
		if !m.Click(row("╭") + k) {
			t.Fatalf("click on row %d of the card", k)
		}
		if id, ok := m.CursorCard(); !ok || id != "a" {
			t.Fatal("card not selected")
		}
	}
	if m.Click(-1) || m.Click(12) {
		t.Fatal("click outside")
	}
	short := newModel(t, 20, 10, numbered(3))
	if short.Click(5) || short.Click(9) {
		t.Fatal("click below the last row")
	}
	m.SetMessage("Loading...")
	if m.Click(0) {
		t.Fatal("click with a message")
	}
}

func TestScroll(t *testing.T) {
	m := newModel(t, 40, 10, numbered(100, 50))
	m.Handle(keys.Top)
	m.Scroll(5)
	if m.top != 5 || m.curRow() != 5 {
		t.Fatalf("top %d, cursor row %d", m.top, m.curRow())
	}
	m.Scroll(-100)
	if m.top != 0 {
		t.Fatalf("top %d", m.top)
	}
	m.Scroll(1000)
	if m.top != len(m.rows)-10 {
		t.Fatalf("top %d, rows %d", m.top, len(m.rows))
	}
	if r := m.curRow(); r < m.top || r >= m.top+10 {
		t.Fatalf("cursor row %d outside the viewport", r)
	}
	m.Scroll(-3)
	if r := m.curRow(); r < m.top || r >= m.top+10 {
		t.Fatalf("cursor row %d outside the viewport", r)
	}
	if !strings.Contains(plain(t, m), ">") {
		t.Fatal("cursor not visible")
	}
	New(themeDark()).Scroll(3)
}

func TestScrollWithCards(t *testing.T) {
	m := newModel(t, 40, 10, numbered(40))
	m.SetCards([]Card{draft("a", 5, 5, "x\ny"), draft("b", 6, 6, "z")})
	for i := 0; i < 60; i++ {
		m.Scroll(1)
		if !strings.Contains(plain(t, m), ">") {
			t.Fatalf("step %d: cursor not visible", i)
		}
	}
	for i := 0; i < 60; i++ {
		m.Scroll(-1)
		if !strings.Contains(plain(t, m), ">") {
			t.Fatalf("up step %d: cursor not visible", i)
		}
	}
}

func TestRangeSign(t *testing.T) {
	m := newModel(t, 40, 14, numbered(10))
	m.SetCards([]Card{draft("a", 2, 4, "x")})
	m.Handle(keys.Top)
	ls := strings.Split(plain(t, m), "\n")
	for i := 0; i < 8; i++ {
		first := ls[i][:1]
		switch {
		case i == 0 && first != ">":
			t.Fatalf("row 0: %q", first)
		case i >= 2 && i <= 4 && first != "|":
			t.Fatalf("row %d: %q", i, first)
		case i == 1 && first != " ":
			t.Fatalf("row 1: %q", first)
		}
	}
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	if !strings.HasPrefix(strings.Split(plain(t, m), "\n")[2], ">") {
		t.Fatal("the cursor wins over the range sign")
	}
}

func TestBackgroundsOfRows(t *testing.T) {
	m := newModel(t, 30, 6, fileOf("+added", "-removed", " plain", " more"))
	m.SetFocused(false)
	m.Handle(keys.Bottom)
	v := strings.Split(m.View(), "\n")
	if !strings.Contains(v[0], "48;2;3;58;22") || !strings.Contains(v[1], "48;2;103;6;12") || !strings.Contains(v[2], "48;2;13;17;23") {
		t.Fatalf("backgrounds: %q", v[:3])
	}
}

func TestCursorMarkerWithoutFocus(t *testing.T) {
	m := newModel(t, 30, 4, fileOf(" a", " b"))
	m.SetFocused(false)
	if !strings.HasPrefix(plain(t, m), ">") {
		t.Fatal("marker")
	}
	v := strings.Split(m.View(), "\n")
	if !strings.Contains(v[0], idleMarker()) || hasFaint(v[0]) || strings.Contains(v[1], bgSGR(idleBG())) {
		t.Fatalf("the idle cursor row must have the idle background and no faint text: %q", v[:2])
	}
	m.SetFocused(true)
	if v := strings.Split(m.View(), "\n"); !strings.Contains(v[0], bgSGR(cursorBG())) || strings.Contains(v[0], bgSGR(idleBG())) {
		t.Fatalf("the focused cursor row must have the cursor background: %q", v[0])
	}
}

func TestMessageWins(t *testing.T) {
	m := newModel(t, 30, 4, numbered(3))
	m.SetMessage("Loading...")
	got := plain(t, m)
	if !strings.HasPrefix(got, "Loading...") || strings.Contains(got, "line") {
		t.Fatalf("got %q", got)
	}
	m.SetMessage("")
	if !strings.Contains(plain(t, m), "line") {
		t.Fatal("message must go away")
	}
}

func TestGapLineRows(t *testing.T) {
	f := fileOf("@@ -1,2 +1,2 @@ head", " a", "+b", "@@ -50,2 +51,2 @@ tail", " c", "-d")
	m := newModel(t, 40, 8, f)
	got := plain(t, m)
	if !strings.Contains(got, "@@ -1,2 +1,2 @@ head") || !strings.Contains(got, "@@ -50,2 +51,2 @@ tail") {
		t.Fatalf("gap lines:\n%s", got)
	}
	m.Handle(keys.Top)
	if cur(m) != 1 {
		t.Fatalf("cursor must skip the gap line: %d", cur(m))
	}
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	if cur(m) != 4 {
		t.Fatalf("cursor must skip the gap line: %d", cur(m))
	}
}

func TestFileAccessor(t *testing.T) {
	f := numbered(3)
	m := newModel(t, 20, 4, f)
	if len(m.File().Lines) != len(f.Lines) {
		t.Fatal("File")
	}
}

func TestLargeNumbers(t *testing.T) {
	f := fileOf(" a")
	f.Lines[0].Old, f.Lines[0].New = 12345, 12346
	m := newModel(t, 40, 3, f)
	if got := plain(t, m); !strings.Contains(got, "12345 12346") {
		t.Fatalf("number columns:\n%s", got)
	}
}

func TestGoToCardUnknown(t *testing.T) {
	m := newModel(t, 40, 10, numbered(10))
	m.SetCards([]Card{draft("a", 1, 1, "x")})
	if m.GoToCard("nope") {
		t.Fatal("unknown card")
	}
	if !m.GoToCard("a") {
		t.Fatal("known card")
	}
}

func TestMatchStepsFromCard(t *testing.T) {
	m := newModel(t, 40, 14, fileOf(" hit", " b", " hit", " d", " hit"))
	m.SetCards([]Card{draft("a", 2, 2, "x")})
	m.SetSearch("hit")
	m.GoToCard("a")
	m.Handle(keys.NextMatch)
	if cur(m) != 4 {
		t.Fatalf("next from the card: %d", cur(m))
	}
	m.GoToCard("a")
	m.Handle(keys.PreviousMatch)
	if cur(m) != 2 {
		t.Fatalf("previous from the card: %d", cur(m))
	}
}

func TestMotionReturnsTrue(t *testing.T) {
	m := newModel(t, 40, 10, numbered(3))
	for _, a := range []keys.Action{keys.Down, keys.Up, keys.Top, keys.Bottom, keys.HalfPageDown, keys.HalfPageUp, keys.PageDown, keys.PageUp} {
		if !m.Handle(a) {
			t.Fatalf("%s must return true", a)
		}
	}
}

func TestSelectionEndsOnCard(t *testing.T) {
	m := newModel(t, 40, 14, numbered(20, 5))
	m.SetCards([]Card{draft("a", 3, 3, "x")})
	m.Handle(keys.Top)
	m.Handle(keys.Select)
	for range 4 {
		m.Handle(keys.Down)
	}
	if id, ok := m.CursorCard(); !ok || id != "a" {
		t.Fatalf("cursor must be on the card, got %q", id)
	}
	if r, ok := m.Selection(); !ok || r.Start != 0 || r.End != 4 {
		t.Fatalf("Selection = %v %v", r, ok)
	}
}

func TestScreenRow(t *testing.T) {
	m := newModel(t, 40, 6, numbered(20, 5))
	m.SetCards([]Card{draft("a", 1, 1, "x")})
	m.Handle(keys.Top)
	if y, ok := m.ScreenRow(0); !ok || y != 0 {
		t.Fatalf("ScreenRow(0) = %d %v", y, ok)
	}
	if y, ok := m.ScreenRow(1); !ok || y != 1 {
		t.Fatalf("ScreenRow(1) = %d %v", y, ok)
	}
	cy, ch, ok := m.CardScreenRows("a")
	if !ok || cy != 2 || ch < 3 {
		t.Fatalf("CardScreenRows = %d %d %v", cy, ch, ok)
	}
	if y, ok := m.ScreenRow(2); ok && y < cy+ch {
		t.Fatalf("line 2 must be below the card, got %d", y)
	}
	if _, ok := m.ScreenRow(19); ok {
		t.Fatal("a line below the viewport must not be visible")
	}
	if _, ok := m.ScreenRow(-1); ok {
		t.Fatal("index -1 must not be visible")
	}
	if _, _, ok := m.CardScreenRows("none"); ok {
		t.Fatal("unknown card must not be visible")
	}
	m.Handle(keys.Bottom)
	if _, ok := m.ScreenRow(0); ok {
		t.Fatal("a line above the viewport must not be visible")
	}
	y, ok := m.ScreenRow(19)
	if !ok || !strings.Contains(strings.Split(plain(t, m), "\n")[y], m.File().Lines[19].Text) {
		t.Fatalf("ScreenRow(19) = %d %v", y, ok)
	}
	m.SetMessage("Binary file")
	if _, ok := m.ScreenRow(19); ok {
		t.Fatal("no line is drawn under a message")
	}
}
