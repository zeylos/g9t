package chrome

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

var th = theme.Default(true)

func checkBlock(t *testing.T, out string, lines, width int) {
	t.Helper()
	got := strings.Split(out, "\n")
	if len(got) != lines {
		t.Fatalf("width %d: %d lines, want %d:\n%q", width, len(got), lines, out)
	}
	for i, l := range got {
		if w := text.Width(l); w != max(width, 0) {
			t.Fatalf("width %d: line %d has %d cells: %q", width, i, w, ansi.Strip(l))
		}
	}
}

func plain(s string) string { return ansi.Strip(s) + "\n" }

func sampleContext() []Context {
	return []Context{
		{Label: "Base", Value: "main"},
		{Label: "Compare", Value: "feature/long-branch (working tree)"},
		{Label: "View", Value: "branches > commits(100) main > diff(7) > comment card on a very long file path name"},
	}
}

func sampleHints() []Hint {
	return []Hint{
		{"<CR>", "open"}, {"J", "next hunk"}, {"K", "previous hunk"}, {"c", "comment"},
		{"y", "yank"}, {"s", "stage"}, {"u", "unstage"}, {":", "prompt"},
		{"!", "git command"}, {"/", "search"}, {"t", "toggle tree"}, {"<C-l>", "refresh"},
		{"?", "help"}, {"<C-c>", "quit"},
	}
}

func TestLegendGolden(t *testing.T) {
	for _, w := range []int{200, 120, 80, 60, 30} {
		out := Legend(th, w, sampleContext(), byFour(sampleHints()))
		checkBlock(t, out, 4, w)
		testutil.Golden(t, fmt.Sprintf("legend_%d", w), plain(out))
	}
	ctx := sampleContext()
	ctx[0] = Context{Label: "Base", Value: "main (marked)", Marked: true}
	out := Legend(th, 100, ctx, byFour(sampleHints()))
	checkBlock(t, out, 4, 100)
	testutil.Golden(t, "legend_marked", plain(out))

	menu := []Hint{{"y", "text"}, {"r", "reference"}, {"p", "patch"}, {"f", "file path"}}
	out = Legend(th, 100, ctx, byFour(menu))
	checkBlock(t, out, 4, 100)
	testutil.Golden(t, "legend_menu", plain(out))

	out = Legend(th, 100, ctx, nil)
	checkBlock(t, out, 4, 100)
	testutil.Golden(t, "legend_no_hints", plain(out))
}

func TestLegendSizes(t *testing.T) {
	for _, w := range []int{-1, 0, 1, 5, 17, 40} {
		checkBlock(t, Legend(th, w, sampleContext(), byFour(sampleHints())), 4, w)
		checkBlock(t, Legend(th, w, nil, nil), 4, w)
		checkBlock(t, Legend(th, w, nil, byFour(sampleHints())), 4, w)
		checkBlock(t, Legend(th, w, sampleContext(), nil), 4, w)
	}
}

func lines(s string) []string { return strings.Split(ansi.Strip(s), "\n") }

func byFour(hs []Hint) [][]Hint {
	var out [][]Hint
	for i := 0; i < len(hs); i += 4 {
		out = append(out, hs[i:min(i+4, len(hs))])
	}
	return out
}

func TestLegendColumnWithEmptyRow(t *testing.T) {
	cols := [][]Hint{{{"!", "git"}, {}, {"?", "help"}}, {{"y", "yank"}}}
	got := lines(Legend(th, 40, nil, cols))
	want := []string{"<!> git    <y> yank", "", "<?> help", ""}
	for i, w := range want {
		if strings.TrimRight(got[i], " ") != w {
			t.Errorf("row %d: %q, want %q", i, got[i], w)
		}
	}
}

func TestLegendEmptyColumnTakesNoWidth(t *testing.T) {
	with := lines(Legend(th, 40, nil, [][]Hint{{{"a", "one"}}, nil, {{}, {}}, {{"b", "two"}}}))
	without := lines(Legend(th, 40, nil, [][]Hint{{{"a", "one"}}, {{"b", "two"}}}))
	for i := range with {
		if with[i] != without[i] {
			t.Errorf("row %d: %q, want %q", i, with[i], without[i])
		}
	}
}

func TestLegendDropsColumnsFromTheRight(t *testing.T) {
	cols := [][]Hint{{{"a", "one"}}, {{"b", "two"}}, {{"c", "three"}}, {{"d", "four"}}, {{"e", "five"}}}
	// Columns of 7, 7 and 9 cells with two gaps of 3 cells.
	got := lines(Legend(th, 7+3+7+3+9, nil, cols))
	if !strings.Contains(got[0], "<c> three") || strings.Contains(got[0], "<d>") {
		t.Errorf("three columns expected: %q", got[0])
	}
	got = lines(Legend(th, 7+3+7+3+9-1, nil, cols))
	if strings.Contains(got[0], "<c>") || !strings.Contains(got[0], "<b> two") {
		t.Errorf("two columns expected: %q", got[0])
	}
}

func TestLegendKeepsFourRows(t *testing.T) {
	col := []Hint{{"a", "1"}, {"b", "2"}, {"c", "3"}, {"d", "4"}, {"e", "5"}, {"f", "6"}}
	out := Legend(th, 40, nil, [][]Hint{col})
	checkBlock(t, out, 4, 40)
	if strings.Contains(out, "<e>") || strings.Contains(out, "<f>") {
		t.Errorf("a fifth row shows: %q", ansi.Strip(out))
	}
}

func TestLegendColumnFill(t *testing.T) {
	hints := []Hint{{"a", "one"}, {"b", "two"}, {"c", "three"}, {"d", "four"}, {"e", "five"}, {"f", "six"}}
	got := lines(Legend(th, 40, nil, byFour(hints)))
	want := []string{
		"<a> one     <e> five",
		"<b> two     <f> six",
		"<c> three",
		"<d> four",
	}
	for i, w := range want {
		if strings.TrimRight(got[i], " ") != w {
			t.Errorf("row %d: %q, want %q", i, got[i], w)
		}
	}
}

func TestLegendContextBlock(t *testing.T) {
	got := lines(Legend(th, 60, []Context{{Label: "Base", Value: "main"}, {Label: "Compare", Value: "x"}}, byFour([]Hint{{"a", "one"}})))
	if !strings.HasPrefix(got[0], "Base:    main") || !strings.HasPrefix(got[1], "Compare: x") {
		t.Errorf("context not aligned: %q", got)
	}
	if !strings.HasPrefix(got[2], strings.Repeat(" ", 60)) || strings.TrimSpace(got[3]) != "" {
		t.Errorf("empty rows not empty: %q", got)
	}
	if !strings.Contains(got[0], "main"+strings.Repeat(" ", 3)+"<a> one") {
		t.Errorf("gap is not 3 cells: %q", got[0])
	}
}

func TestLegendDropsLastColumns(t *testing.T) {
	var hints []Hint
	for i := range 12 {
		hints = append(hints, Hint{fmt.Sprintf("%c", 'a'+i), "desc"})
	}
	ctx := []Context{{Label: "Base", Value: "main"}}
	// Context 10 cells, then 3 columns of "<a> desc" (8 cells) with gaps of 3.
	full := lines(Legend(th, 10+3*3+3*8, ctx, byFour(hints)))
	if !strings.Contains(full[0], "<i>") {
		t.Errorf("three columns expected: %q", full[0])
	}
	two := lines(Legend(th, 10+3*3+3*8-1, ctx, byFour(hints)))
	if !strings.Contains(two[0], "<e>") || strings.Contains(two[0], "<i>") {
		t.Errorf("two columns expected: %q", two[0])
	}
	if strings.Contains(two[3], "<l>") {
		t.Errorf("column not dropped: %q", two[3])
	}
}

func TestLegendValueMinimum(t *testing.T) {
	long := strings.Repeat("v", 100)
	hints := sampleHints()
	ctx := []Context{{Label: "View", Value: long}}
	got := lines(Legend(th, 70, ctx, byFour(hints)))
	if !strings.HasPrefix(got[0], "View: "+strings.Repeat("v", 16)) || !strings.Contains(got[0], "<CR>") {
		t.Errorf("minimum value or hints lost: %q", got[0])
	}
	// With room for part of the value, the hints keep priority and all show.
	wide := lines(Legend(th, 120, ctx, byFour(hints)))
	all := strings.Join(wide, "\n")
	if !strings.Contains(wide[0], "…") || !strings.Contains(all, "quit") || !strings.Contains(all, "<?>") {
		t.Errorf("hints must keep priority: %q", wide)
	}
	short := lines(Legend(th, 200, []Context{{Label: "View", Value: "short"}}, byFour(hints)))
	if strings.Contains(short[0], "…") {
		t.Errorf("short value cut: %q", short[0])
	}
}

func TestLegendKeyBrackets(t *testing.T) {
	got := lines(Legend(th, 40, nil, byFour([]Hint{{"<CR>", "open"}, {"j", "down"}, {"<C-x>", "cut"}})))
	for i, w := range []string{"<CR>  open", "<j>   down", "<C-x> cut"} {
		if strings.TrimRight(got[i], " ") != w {
			t.Errorf("row %d: %q, want %q", i, got[i], w)
		}
	}
}

func TestLegendWideCharacters(t *testing.T) {
	ctx := []Context{{Label: "Vue", Value: strings.Repeat("日本語", 20)}}
	for _, w := range []int{30, 60, 90, 120} {
		out := Legend(th, w, ctx, byFour(sampleHints()))
		checkBlock(t, out, 4, w)
	}
	got := lines(Legend(th, 70, ctx, byFour(sampleHints())))
	if !strings.Contains(got[0], "…") {
		t.Errorf("wide value not cut: %q", got[0])
	}
}

func TestSeparator(t *testing.T) {
	out := Separator(th, 20, "")
	checkBlock(t, out, 1, 20)
	testutil.Golden(t, "separator", plain(out))
	out = Separator(th, 20, "/main")
	checkBlock(t, out, 1, 20)
	testutil.Golden(t, "separator_label", plain(out))
	if got := ansi.Strip(Separator(th, 20, "/main")); got != "── /main ───────────" {
		t.Errorf("got %q", got)
	}
	for _, w := range []int{-1, 0, 1, 2, 5, 6, 7, 8, 9} {
		checkBlock(t, Separator(th, w, "/main"), 1, w)
		checkBlock(t, Separator(th, w, "日本語日本語"), 1, w)
		checkBlock(t, Separator(th, w, ""), 1, w)
	}
	if got := ansi.Strip(Separator(th, 12, "/very long label")); !strings.Contains(got, "…") {
		t.Errorf("label not cut: %q", got)
	}
}

func TestMessage(t *testing.T) {
	cases := []struct {
		name string
		kind MessageKind
		s    string
	}{
		{"message_info", Info, "Copied main"},
		{"message_warning", Warning, "Unknown command: foo"},
		{"message_failure", Failure, "fatal: bad revision 'x'\nsecond line"},
	}
	for _, c := range cases {
		out := Message(th, 40, c.kind, c.s)
		checkBlock(t, out, 1, 40)
		if strings.Contains(ansi.Strip(out), "second") {
			t.Errorf("second line shown: %q", out)
		}
		testutil.Golden(t, c.name, plain(out))
		for _, w := range []int{-1, 0, 1, 5} {
			checkBlock(t, Message(th, w, c.kind, c.s), 1, w)
		}
	}
	long := ansi.Strip(Message(th, 10, Info, "0123456789abcdef"))
	if long != "012345678…" {
		t.Errorf("got %q", long)
	}
	checkBlock(t, Message(th, 10, Info, "日本語日本語日本語"), 1, 10)
}

func key(code rune, text string, mod tea.KeyMod) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code, Text: text, Mod: mod})
}

func typeText(in *Input, s string) {
	for _, r := range s {
		in.Update(key(r, string(r), 0))
	}
}

func named(code rune) tea.KeyPressMsg { return key(code, "", 0) }
func ctrl(r rune) tea.KeyPressMsg     { return key(r, "", tea.ModCtrl) }

func TestInputTyping(t *testing.T) {
	in := NewInput(th, ":")
	if ev := in.Update(key('d', "d", 0)); ev != Changed {
		t.Fatalf("event %v", ev)
	}
	typeText(in, "iff main")
	if in.Value() != "diff main" {
		t.Fatalf("value %q", in.Value())
	}
	if x, y, _ := in.Cursor(80); x != 1+1+1+9 || y != 1 {
		t.Errorf("cursor %d,%d", x, y)
	}
	if ev := in.Update(key('J', "J", tea.ModShift)); ev != Changed || in.Value() != "diff mainJ" {
		t.Errorf("shifted text: %v %q", ev, in.Value())
	}
	if ev := in.Update(key('x', "x", tea.ModAlt)); ev != None {
		t.Errorf("alt text: %v", ev)
	}
	if ev := in.Update(tea.MouseClickMsg{}); ev != None {
		t.Errorf("mouse: %v", ev)
	}
}

func TestInputEditing(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue("one two three")
	cur := func() int { x, _, _ := in.Cursor(80); return x - 3 }
	if cur() != 13 {
		t.Fatalf("cursor %d", cur())
	}
	steps := []struct {
		msg   tea.KeyPressMsg
		ev    Event
		value string
		cur   int
	}{
		{ctrl('w'), Changed, "one two ", 8},
		{ctrl('w'), Changed, "one ", 4},
		{named(tea.KeyLeft), None, "one ", 3},
		{named(tea.KeyBackspace), Changed, "onetwo"[:2] + " ", 2},
		{named(tea.KeyDelete), Changed, "on", 2},
		{named(tea.KeyDelete), None, "on", 2},
		{ctrl('a'), None, "on", 0},
		{named(tea.KeyBackspace), None, "on", 0},
		{named(tea.KeyRight), None, "on", 1},
		{named(tea.KeyHome), None, "on", 0},
		{named(tea.KeyEnd), None, "on", 2},
		{ctrl('a'), None, "on", 0},
		{ctrl('e'), None, "on", 2},
		{named(tea.KeyRight), None, "on", 2},
		{ctrl('u'), Changed, "", 0},
		{ctrl('u'), None, "", 0},
		{ctrl('w'), None, "", 0},
	}
	for i, s := range steps {
		if ev := in.Update(s.msg); ev != s.ev || in.Value() != s.value || cur() != s.cur {
			t.Fatalf("step %d: event %v value %q cursor %d, want %v %q %d", i, ev, in.Value(), cur(), s.ev, s.value, s.cur)
		}
	}
	in.SetValue("abc def")
	in.Update(named(tea.KeyLeft))
	in.Update(ctrl('u'))
	if in.Value() != "f" || cur() != 0 {
		t.Errorf("C-u in the middle: %q %d", in.Value(), cur())
	}
	in.SetValue("ab  ")
	in.Update(ctrl('w'))
	if in.Value() != "" {
		t.Errorf("C-w with trailing spaces: %q", in.Value())
	}
	in.SetValue("x")
	in.Update(ctrl('a'))
	in.Update(typeKey('y'))
	if in.Value() != "yx" {
		t.Errorf("insert at the start: %q", in.Value())
	}
}

func typeKey(r rune) tea.KeyPressMsg { return key(r, string(r), 0) }

func TestInputEnds(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue("log")
	for _, c := range []struct {
		msg tea.KeyPressMsg
		ev  Event
	}{
		{named(tea.KeyEnter), Submitted},
		{named(tea.KeyEscape), Cancelled},
		{ctrl('c'), Cancelled},
	} {
		if ev := in.Update(c.msg); ev != c.ev {
			t.Errorf("event %v, want %v", ev, c.ev)
		}
	}
	if in.Value() != "log" {
		t.Errorf("value %q", in.Value())
	}
	in.Reset()
	if in.Value() != "" {
		t.Errorf("reset: %q", in.Value())
	}
	if x, _, _ := in.Cursor(80); x != 3 {
		t.Errorf("cursor after reset %d", x)
	}
}

func completer(text string) string {
	for _, c := range []string{"branches", "commits", "diff"} {
		if text != "" && strings.HasPrefix(c, text) && c != text {
			return c[len(text):]
		}
	}
	return ""
}

func TestInputGhost(t *testing.T) {
	in := NewInput(th, ":")
	in.SetCompleter(completer)
	typeText(in, "co")
	if got := lines(in.View(30))[1]; !strings.Contains(got, ":comm") && !strings.Contains(got, ":commits") {
		t.Errorf("ghost missing: %q", got)
	}
	if ev := in.Update(named(tea.KeyTab)); ev != Changed || in.Value() != "commits" {
		t.Fatalf("tab: %v %q", ev, in.Value())
	}
	if ev := in.Update(named(tea.KeyTab)); ev != None || in.Value() != "commits" {
		t.Errorf("tab without ghost: %v %q", ev, in.Value())
	}
	in.Reset()
	typeText(in, "di")
	in.Update(named(tea.KeyLeft))
	if got := lines(in.View(30))[1]; strings.Contains(got, "diff") {
		t.Errorf("ghost shown with the cursor in the middle: %q", got)
	}
	if ev := in.Update(named(tea.KeyTab)); ev != None || in.Value() != "di" {
		t.Errorf("tab with the cursor in the middle: %v %q", ev, in.Value())
	}
	in.Update(named(tea.KeyEnd))
	if got := lines(in.View(30))[1]; !strings.Contains(got, ":diff") {
		t.Errorf("ghost missing at the end: %q", got)
	}
	if x, _, _ := in.Cursor(80); x != 1+1+1+2 {
		t.Errorf("cursor with ghost %d", x)
	}
	noGhost := NewInput(th, ":")
	typeText(noGhost, "x")
	if ev := noGhost.Update(named(tea.KeyTab)); ev != None {
		t.Errorf("tab without completer: %v", ev)
	}
}

func TestInputHistory(t *testing.T) {
	in := NewInput(th, ":")
	in.SetHistory([]string{"one", "two", "three"})
	if ev := in.Update(named(tea.KeyDown)); ev != None {
		t.Errorf("down at the end: %v", ev)
	}
	typeText(in, "dra")
	want := []string{"three", "two", "one", "one"}
	for i, w := range want {
		ev := in.Update(named(tea.KeyUp))
		if in.Value() != w {
			t.Fatalf("up %d: %q, want %q", i, in.Value(), w)
		}
		if wantEv := map[bool]Event{true: Changed, false: None}[i < 3]; ev != wantEv {
			t.Errorf("up %d: event %v", i, ev)
		}
	}
	for _, w := range []string{"two", "three", "dra"} {
		if ev := in.Update(named(tea.KeyDown)); ev != Changed || in.Value() != w {
			t.Fatalf("down: %v %q, want %q", ev, in.Value(), w)
		}
	}
	if ev := in.Update(named(tea.KeyDown)); ev != None || in.Value() != "dra" {
		t.Errorf("down past the end: %v %q", ev, in.Value())
	}
	in.Update(named(tea.KeyUp))
	if x, _, _ := in.Cursor(80); x != 3+5 {
		t.Errorf("cursor after history %d", x)
	}
	in.Reset()
	in.Update(named(tea.KeyUp))
	if in.Value() != "three" {
		t.Errorf("after reset: %q", in.Value())
	}
	empty := NewInput(th, ":")
	if ev := empty.Update(named(tea.KeyUp)); ev != None {
		t.Errorf("up with no history: %v", ev)
	}
}

func TestInputPaste(t *testing.T) {
	in := NewInput(th, "!")
	typeText(in, "ab")
	in.Update(named(tea.KeyLeft))
	if ev := in.Update(tea.PasteMsg{Content: "x\ny\r\nz\tw"}); ev != Changed {
		t.Errorf("event %v", ev)
	}
	if in.Value() != "ax y z wb" {
		t.Errorf("value %q", in.Value())
	}
	if x, _, _ := in.Cursor(80); x != 3+1+7 {
		t.Errorf("cursor %d", x)
	}
	if ev := in.Update(tea.PasteMsg{Content: ""}); ev != None {
		t.Errorf("empty paste %v", ev)
	}
}

func TestInputWideCharacter(t *testing.T) {
	in := NewInput(th, ":")
	typeText(in, "日a本")
	if x, _, _ := in.Cursor(80); x != 3+2+1+2 {
		t.Errorf("cursor %d", x)
	}
	in.Update(named(tea.KeyLeft))
	if x, _, _ := in.Cursor(80); x != 3+3 {
		t.Errorf("cursor %d", x)
	}
	in.Update(named(tea.KeyBackspace))
	if in.Value() != "日本" {
		t.Errorf("value %q", in.Value())
	}
	for _, w := range []int{4, 5, 6, 7, 8, 20} {
		checkBlock(t, in.View(w), 3, w)
	}
}

func TestInputView(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue("diff main")
	out := in.View(30)
	checkBlock(t, out, 3, 30)
	testutil.Golden(t, "input_text", plain(out))

	in.SetCompleter(completer)
	in.SetValue("co")
	out = in.View(30)
	checkBlock(t, out, 3, 30)
	testutil.Golden(t, "input_ghost", plain(out))

	in.SetCompleter(nil)
	in.SetValue("diff feature/a-very-long-branch-name-that-does-not-fit")
	out = in.View(30)
	checkBlock(t, out, 3, 30)
	testutil.Golden(t, "input_long", plain(out))
	x, y, _ := in.Cursor(30)
	if y != 1 || x >= 30-1 {
		t.Errorf("cursor %d,%d outside the box", x, y)
	}
	in.Update(ctrl('a'))
	out = in.View(30)
	if !strings.Contains(lines(out)[1], ":diff feature") {
		t.Errorf("scroll back: %q", lines(out)[1])
	}
	if x, _, _ := in.Cursor(80); x != 3 {
		t.Errorf("cursor at the start %d", x)
	}
}

func TestInputScrollKeepsCursorVisible(t *testing.T) {
	in := NewInput(th, "/")
	in.SetCompleter(completer)
	typeText(in, strings.Repeat("ab日", 12))
	for _, w := range []int{-1, 0, 1, 2, 3, 4, 5, 6, 8, 12, 40} {
		for step := range 40 {
			out := in.View(w)
			checkBlock(t, out, 3, w)
			x, y, _ := in.Cursor(w)
			if w >= 6 && (x < 1 || x > w-2 || y != 1) {
				t.Fatalf("width %d step %d: cursor %d,%d", w, step, x, y)
			}
			if step < 20 {
				in.Update(named(tea.KeyLeft))
			} else {
				in.Update(named(tea.KeyRight))
			}
		}
	}
}

func TestInputSizes(t *testing.T) {
	in := NewInput(th, ":")
	in.SetCompleter(completer)
	for _, v := range []string{"", "co", "日本語日本語日本語日本語"} {
		in.SetValue(v)
		for _, w := range []int{-1, 0, 1, 2, 3, 5, 6, 7, 30} {
			checkBlock(t, in.View(w), 3, w)
			in.Cursor(w)
		}
	}
}

func TestLegendKeepsHelpAtNarrowWidth(t *testing.T) {
	hints := append([]Hint{{"<CR>", "open"}, {"?", "help"}, {":", "prompt"}}, sampleHints()...)
	for _, w := range []int{20, 30, 40, 60} {
		out := Legend(th, w, sampleContext(), byFour(hints))
		checkBlock(t, out, 4, w)
		if got := plain(out); !strings.Contains(got, "<?>  help") {
			t.Errorf("width %d: help hint lost:\n%s", w, got)
		}
	}
	out := plain(Legend(th, 40, sampleContext(), byFour(hints)))
	if !strings.Contains(out, "…") {
		t.Errorf("width 40: the context value must show the ellipsis:\n%s", out)
	}
}

func TestLegendDrawsFiveColumns(t *testing.T) {
	var cols [][]Hint
	for i := range 7 {
		cols = append(cols, []Hint{{string(rune('a' + i)), "x"}})
	}
	got := lines(Legend(th, 100, nil, cols))[0]
	if !strings.Contains(got, "<e>") || strings.Contains(got, "<f>") {
		t.Errorf("five columns expected: %q", got)
	}
	cols[1] = nil
	got = lines(Legend(th, 100, nil, cols))[0]
	if !strings.Contains(got, "<f>") || strings.Contains(got, "<g>") {
		t.Errorf("an empty column must not count: %q", got)
	}
}

func TestLegendValueFloor(t *testing.T) {
	long := []Context{{Label: "View", Value: strings.Repeat("v", 60)}}
	cols := [][]Hint{{{"a", "one"}}, {{"b", "two"}}}
	// Label 5 and a space, value 10, gap 3, then columns of 7 and 7 with a gap of 3.
	got := lines(Legend(th, 6+10+3+7+3+7, long, cols))[0]
	if !strings.Contains(got, "<b> two") || !strings.Contains(got, strings.Repeat("v", 9)+"…") {
		t.Errorf("the value must give way to 10 cells before a column drops: %q", got)
	}
	got = lines(Legend(th, 6+10+3+7+3+7-1, long, cols))[0]
	if strings.Contains(got, "<b>") {
		t.Errorf("the last column must drop: %q", got)
	}
}
