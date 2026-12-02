package overlay

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func press(s string) tea.KeyPressMsg {
	switch s {
	case "<Esc>":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "<CR>":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "<C-s>":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	case "<C-e>":
		return tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}
	case "<Left>":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "<Right>":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "<Up>":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "<Down>":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "<End>":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "<Tab>":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "<S-Tab>":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "<C-n>":
		return tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}
	case "<C-p>":
		return tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	case "<C-Left>":
		return tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModCtrl}
	case "<Home>":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "<BS>":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func typeText(b *TextBox, s string) {
	for _, r := range s {
		if r == '\n' {
			b.Update(press("<CR>"))
			continue
		}
		b.Update(press(string(r)))
	}
}

func plain(s string) string { return ansi.Strip(s) }

func checkRect(t *testing.T, out string, w, h int) {
	t.Helper()
	if h == 0 {
		if out != "" {
			t.Fatalf("want empty output, got %q", out)
		}
		return
	}
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), h, plain(out))
	}
	for i, l := range lines {
		if got := text.Width(l); got != w {
			t.Fatalf("line %d has width %d, want %d: %q", i, got, w, plain(l))
		}
	}
}

func checkSameWidth(t *testing.T, out string) int {
	t.Helper()
	lines := strings.Split(out, "\n")
	w := text.Width(lines[0])
	for i, l := range lines {
		if text.Width(l) != w {
			t.Fatalf("line %d has width %d, want %d:\n%s", i, text.Width(l), w, plain(out))
		}
	}
	return w
}

func theTheme() *theme.Theme { return theme.Default(true) }

func TestMenuLookup(t *testing.T) {
	m := Menu{Title: "Yank", Items: []MenuItem{{"y", "text", "text"}, {"r", "ref", "ref"}}}
	if id, ok := m.Lookup("r"); !ok || id != "ref" {
		t.Fatalf("got %q %v", id, ok)
	}
	if id, ok := m.Lookup("z"); ok || id != "" {
		t.Fatalf("got %q %v", id, ok)
	}
	if _, ok := (Menu{}).Lookup("y"); ok {
		t.Fatal("empty menu matched")
	}
}

func TestConfirmUpdate(t *testing.T) {
	type step struct {
		key  string
		want Answer
	}
	for name, tc := range map[string]struct {
		make  func() *Confirm
		steps []step
	}{
		"normal at start": {func() *Confirm { return NewConfirm(theTheme(), "Delete?", nil) }, []step{
			{"<CR>", No}, {"y", Yes}, {"n", No}, {"<Esc>", No}, {"x", Pending}, {"Y", Pending}, {"<Up>", Pending},
		}},
		"normal after a focus key": {func() *Confirm { return NewConfirm(theTheme(), "Delete?", nil) }, []step{
			{"<Tab>", Pending}, {"<CR>", Yes}, {"<Tab>", Pending}, {"<CR>", No},
		}},
		"stop at start": {func() *Confirm { return NewConfirm(theTheme(), "Stop?", nil).AsStop() }, []step{
			{"<CR>", Yes}, {"<Esc>", Pending}, {"y", Yes}, {"n", No}, {"<Left>", Pending}, {"<CR>", No},
		}},
		"notice": {func() *Confirm { return NewConfirm(theTheme(), "Done", nil).AsNotice() }, []step{
			{"<CR>", Yes}, {"y", Yes}, {"n", No}, {"<Esc>", No}, {"<Tab>", Pending}, {"<CR>", Yes}, {"x", Pending},
		}},
	} {
		c := tc.make()
		for _, st := range tc.steps {
			if got := c.Update(press(st.key)); got != st.want {
				t.Errorf("%s: %s: got %d, want %d", name, st.key, got, st.want)
			}
		}
		if c.Update(tea.WindowSizeMsg{}) != Pending {
			t.Errorf("%s: a message that is not a key must be pending", name)
		}
	}
}

func TestConfirmView(t *testing.T) {
	th := theTheme()
	two := NewConfirm(th, "Delete the comment?", []string{"internal/git/log.go:12-14", "Fix the name"})
	out := two.View(80, 40)
	w, h := two.Size(80, 40)
	checkRect(t, out, w, h)
	testutil.Golden(t, "confirm_two_lines", plain(out)+"\n")

	long := NewConfirm(th, "Discard the file?", []string{strings.Repeat("a long line ", 8)})
	out = long.View(40, 40)
	w, h = long.Size(40, 40)
	if w != 40 {
		t.Fatalf("width %d, want 40", w)
	}
	checkRect(t, out, w, h)
	testutil.Golden(t, "confirm_long_line", plain(out)+"\n")

	for _, mw := range []int{0, 1, 2, 3, 4, 5, 10, 17, 100} {
		w, h := two.Size(mw, 40)
		if w > mw {
			t.Errorf("maxWidth %d: width %d", mw, w)
		}
		checkRect(t, two.View(mw, 40), w, h)
	}
}

func TestTextBoxTyping(t *testing.T) {
	b := NewTextBox(theTheme(), "Comment", "")
	typeText(b, "hello")
	if b.Value() != "hello" {
		t.Fatalf("got %q", b.Value())
	}
	b.Update(press("<CR>"))
	typeText(b, "world")
	if b.Value() != "hello\nworld" {
		t.Fatalf("got %q", b.Value())
	}
	if !b.Changed() {
		t.Fatal("must be changed")
	}
}

func TestTextBoxEvents(t *testing.T) {
	b := NewTextBox(theTheme(), "Comment", "start")
	if ev, _ := b.Update(press("<Esc>")); ev != BoxCancelled {
		t.Fatalf("got %d", ev)
	}
	if b.Changed() {
		t.Fatal("must not be changed")
	}
	typeText(b, "x")
	if ev, _ := b.Update(press("<Esc>")); ev != BoxCancelAsk {
		t.Fatalf("got %d", ev)
	}
	if ev, _ := b.Update(press("<C-s>")); ev != BoxSaved {
		t.Fatalf("got %d", ev)
	}
	empty := NewTextBox(theTheme(), "Comment", "")
	if ev, _ := empty.Update(press("<C-s>")); ev != BoxSaved {
		t.Fatalf("got %d", ev)
	}
	if ev, _ := b.Update(press("a")); ev != BoxNone {
		t.Fatalf("got %d", ev)
	}
}

func TestTextBoxEditorKeyDoesNotMoveCursor(t *testing.T) {
	b := NewTextBox(theTheme(), "Comment", "")
	typeText(b, "abc def")
	b.Update(press("<Home>"))
	x0, y0, _ := b.Cursor()
	if ev, _ := b.Update(press("<C-e>")); ev != BoxEditor {
		t.Fatalf("got %d", ev)
	}
	x1, y1, _ := b.Cursor()
	if x0 != x1 || y0 != y1 {
		t.Fatalf("cursor moved from %d,%d to %d,%d", x0, y0, x1, y1)
	}
	if b.Value() != "abc def" {
		t.Fatalf("got %q", b.Value())
	}
}

func TestTextBoxSetValueAndChanged(t *testing.T) {
	b := NewTextBox(theTheme(), "Comment", "old")
	if b.Changed() {
		t.Fatal("must not be changed")
	}
	b.SetValue("new\ntext")
	if b.Value() != "new\ntext" || !b.Changed() {
		t.Fatalf("got %q changed %v", b.Value(), b.Changed())
	}
	b.SetValue("old")
	if b.Changed() {
		t.Fatal("must not be changed")
	}
}

func TestTextBoxPasteAndMotions(t *testing.T) {
	b := NewTextBox(theTheme(), "Comment", "")
	b.Update(tea.PasteMsg{Content: "one\ntwo"})
	if b.Value() != "one\ntwo" {
		t.Fatalf("got %q", b.Value())
	}
	b.Update(press("<C-Left>"))
	b.Update(press("X"))
	if b.Value() != "one\nXtwo" {
		t.Fatalf("word motion: got %q", b.Value())
	}
	b.Update(press("<BS>"))
	b.Update(press("<Left>"))
	b.Update(press("Y"))
	if b.Value() != "oneY\ntwo" {
		t.Fatalf("got %q", b.Value())
	}
}

func TestTextBoxCursor(t *testing.T) {
	b := NewTextBox(theTheme(), "Comment", "")
	b.SetSize(60, 10)
	x0, y0, ok := b.Cursor()
	if !ok {
		t.Fatal("no cursor")
	}
	if x0 != 2 || y0 != 1 {
		t.Fatalf("start %d,%d", x0, y0)
	}
	typeText(b, "abc")
	x1, y1, _ := b.Cursor()
	if x1 != x0+3 || y1 != y0 {
		t.Fatalf("after typing %d,%d", x1, y1)
	}
	b.Update(press("<CR>"))
	x2, y2, _ := b.Cursor()
	if x2 != 2 || y2 != y0+1 {
		t.Fatalf("after newline %d,%d", x2, y2)
	}
	typeText(b, strings.Repeat("z", 200))
	x3, y3, ok := b.Cursor()
	if !ok || x3 < 2 || x3 > 57 || y3 < 1 || y3 > 8 {
		t.Fatalf("cursor outside the box: %d,%d", x3, y3)
	}
}

func TestTextBoxView(t *testing.T) {
	th := theTheme()
	b := NewTextBox(th, "Comment on internal/git/log.go:12-14", "")
	b.SetSize(60, 10)
	checkRect(t, b.View(), 60, 10)
	testutil.Golden(t, "textbox_empty", plain(b.View())+"\n")

	b = NewTextBox(th, "Comment on internal/git/log.go:12-14", "")
	b.SetSize(60, 10)
	typeText(b, "First line\nSecond line\nThird line")
	checkRect(t, b.View(), 60, 10)
	testutil.Golden(t, "textbox_three_lines", plain(b.View())+"\n")

	b = NewTextBox(th, "Comment on internal/git/log.go:12-14", "")
	b.SetSize(60, 10)
	b.SetValue(strings.Repeat("a very long line of text ", 6) + "\nshort")
	checkRect(t, b.View(), 60, 10)
	testutil.Golden(t, "textbox_long_line", plain(b.View())+"\n")

	b.SetValue(strings.Repeat("many lines\n", 30))
	checkRect(t, b.View(), 60, 10)
}

func TestTextBoxSizes(t *testing.T) {
	for _, sz := range [][2]int{{20, 5}, {0, 0}, {1, 1}, {19, 4}, {21, 6}, {100, 3}, {30, 40}} {
		b := NewTextBox(theTheme(), "A long title that does not fit in the border", "x\ny")
		b.SetSize(sz[0], sz[1])
		w, h := sz[0], sz[1]
		fits := w >= 20 && h >= 5
		check := func() {
			if w == 0 || h == 0 {
				if b.View() != "" {
					t.Errorf("size %v: view must be empty", sz)
				}
			} else {
				checkRect(t, b.View(), w, h)
			}
			x, y, ok := b.Cursor()
			if ok && (!fits || x < 2 || x > w-3 || y < 1 || y > h-2) {
				t.Errorf("size %v: cursor %d,%d outside the inner area", sz, x, y)
			}
		}
		check()
		typeText(b, "more text to type here")
		check()
	}
}

func message() string {
	var b strings.Builder
	b.WriteString("Add the overlay package\n\n")
	for i := 3; i <= 60; i++ {
		if i%10 == 0 {
			fmt.Fprintf(&b, "\tline %d has a Tab and the word needle\n", i)
		} else {
			fmt.Fprintf(&b, "Line %d of the commit message\n", i)
		}
	}
	return b.String()
}

func newView(w, h int) *TextView {
	v := NewTextView(theTheme())
	v.SetSize(w, h)
	v.SetText("commit 1234567", message())
	return v
}

func TestTextViewGolden(t *testing.T) {
	v := newView(80, 24)
	checkRect(t, v.View(), 80, 24)
	testutil.Golden(t, "textview_top", plain(v.View())+"\n")

	v.Handle(keys.PageDown)
	v.Handle(keys.Down)
	checkRect(t, v.View(), 80, 24)
	testutil.Golden(t, "textview_scrolled", plain(v.View())+"\n")

	v.Handle(keys.Bottom)
	checkRect(t, v.View(), 80, 24)
	testutil.Golden(t, "textview_bottom", plain(v.View())+"\n")

	v = newView(80, 24)
	if n := v.SetSearch("line 40"); n != 1 {
		t.Fatalf("got %d matches", n)
	}
	checkRect(t, v.View(), 80, 24)
	testutil.Golden(t, "textview_search", plain(v.View())+"\n")
}

func TestTextViewScroll(t *testing.T) {
	v := newView(40, 11) // 10 text rows, 61 lines: max top 51
	top := func() int { return v.top }
	for _, a := range []keys.Action{keys.Up, keys.Top, keys.HalfPageUp, keys.PageUp} {
		v.Handle(a)
		if top() != 0 {
			t.Fatalf("%s at top: %d", a, top())
		}
	}
	v.Handle(keys.Down)
	if top() != 1 {
		t.Fatalf("down: %d", top())
	}
	v.Handle(keys.HalfPageDown)
	if top() != 6 {
		t.Fatalf("half page down: %d", top())
	}
	v.Handle(keys.PageDown)
	if top() != 16 {
		t.Fatalf("page down: %d", top())
	}
	v.Handle(keys.HalfPageUp)
	v.Handle(keys.PageUp)
	if top() != 1 {
		t.Fatalf("up: %d", top())
	}
	v.Handle(keys.Bottom)
	max := top()
	if max != len(v.lines)-10 {
		t.Fatalf("bottom: %d", max)
	}
	for _, a := range []keys.Action{keys.Down, keys.HalfPageDown, keys.PageDown, keys.Bottom} {
		if !v.Handle(a) || top() != max {
			t.Fatalf("%s at bottom: %d", a, top())
		}
	}
	v.Scroll(-1000)
	if top() != 0 {
		t.Fatal("scroll below zero")
	}
	v.Scroll(1000)
	if top() != max {
		t.Fatal("scroll above the bottom")
	}
	if v.Handle(keys.Quit) {
		t.Fatal("unknown action handled")
	}
	if v.Handle(keys.NextMatch) || v.Handle(keys.PreviousMatch) {
		t.Fatal("match action without a search")
	}
}

func TestTextViewSearch(t *testing.T) {
	v := newView(80, 11)
	if n := v.SetSearch("NEEDLE"); n != 0 {
		t.Fatalf("upper case must be exact: %d", n)
	}
	if n := v.SetSearch("needle"); n != 6 {
		t.Fatalf("lower case must ignore case: %d", n)
	}
	if n := v.SetSearch("Line 5"); n != 10 {
		t.Fatalf("got %d", n)
	}
	if n := v.SetSearch("line 5"); n != 11 {
		t.Fatalf("got %d", n)
	}

	v.SetSearch("needle")
	cur := func() int { return v.matchLines[v.current] }
	first := cur()
	for i := 0; i < 5; i++ {
		if !v.Handle(keys.NextMatch) {
			t.Fatal("no next match")
		}
	}
	if cur() == first {
		t.Fatal("did not move")
	}
	if !v.Handle(keys.NextMatch) || cur() != first {
		t.Fatalf("no wrap forward: %d", cur())
	}
	if !v.Handle(keys.PreviousMatch) || cur() == first {
		t.Fatal("no wrap backward")
	}
	if line := cur(); line < v.top || line >= v.top+10 {
		t.Fatalf("current match %d outside the window at %d", line, v.top)
	}

	v.Handle(keys.Bottom)
	v.SetSearch("needle")
	if cur() != v.matchLines[0] && v.matchLines[v.current] < v.top {
		t.Fatal("search before the top line")
	}

	if !v.ClearSearch() || v.ClearSearch() {
		t.Fatal("ClearSearch result")
	}
	v.SetSearch("needle")
	if v.SetSearch("") != 0 || v.Handle(keys.NextMatch) {
		t.Fatal("empty search must remove the search")
	}
	if v.SetSearch("zzz") != 0 {
		t.Fatal("no match expected")
	}
}

func TestTextViewMatchStyle(t *testing.T) {
	v := newView(80, 11)
	v.SetSearch("needle")
	if !strings.Contains(v.View(), "\x1b[") {
		t.Skip("no colour in this environment")
	}
	if plain(v.View()) == v.View() {
		t.Fatal("matches not styled")
	}
}

func TestTextViewText(t *testing.T) {
	v := newView(40, 5)
	if v.Text() != message() {
		t.Fatal("Text changed")
	}
	if !strings.Contains(plain(v.View()), "commit 1234567") {
		t.Fatal("title missing")
	}
}

func TestTextViewSizes(t *testing.T) {
	long := "x\ty" + strings.Repeat("long ", 50) + "\n\n日本語日本語日本語日本語\n"
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {5, 2}, {80, 24}, {3, 0}, {0, 3}, {200, 3}} {
		v := NewTextView(theTheme())
		v.SetSize(sz[0], sz[1])
		checkRect(t, v.View(), sz[0], sz[1])
		v.SetText("a very long title for the view", long)
		checkRect(t, v.View(), sz[0], sz[1])
		v.SetSearch("long")
		checkRect(t, v.View(), sz[0], sz[1])
		v.Handle(keys.Bottom)
		v.Handle(keys.NextMatch)
		checkRect(t, v.View(), sz[0], sz[1])
		v.SetText("", "")
		checkRect(t, v.View(), sz[0], sz[1])
	}
}
