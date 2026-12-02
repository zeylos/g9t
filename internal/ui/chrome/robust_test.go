package chrome

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const hostile = "\x1b]52;c;QQ==\x07\x1b[2J\x08\x07"

// onlyStyles fails when raw has a control character or an escape sequence that is not a style sequence.
func onlyStyles(t *testing.T, ctx, raw string) {
	t.Helper()
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == 0x1b:
			j := i + 1
			if j >= len(raw) || raw[j] != '[' {
				t.Fatalf("%s: escape sequence that is not a style in %q", ctx, raw)
			}
			for j++; j < len(raw) && (raw[j] >= '0' && raw[j] <= '9' || raw[j] == ';' || raw[j] == ':'); j++ {
			}
			if j >= len(raw) || raw[j] != 'm' {
				t.Fatalf("%s: escape sequence that is not a style in %q", ctx, raw)
			}
			i = j
		case c < 0x20 && c != '\n' || c == 0x7f:
			t.Fatalf("%s: control byte %#x in %q", ctx, c, raw)
		case c == 0xc2 && i+1 < len(raw) && raw[i+1] >= 0x80 && raw[i+1] <= 0x9f:
			t.Fatalf("%s: C1 control in %q", ctx, raw)
		}
	}
}

var pool = []string{
	"", "a", "main", "feature/topic", "日本語", "ファイル", "é", "à́b",
	"😀", "👨‍👩‍👧", "❤️", "❤️❤️❤️❤️❤️❤️", "🇫🇷🇩🇪", "a\tb", "x\ny", "a\r\nb", "\r", "\x1b[31mred\x1b[0m",
	hostile, "\x08\x08", "\x00", "\x7f", "​", "‮", "\xff\xfe", "\u0085",
	"long long long long long long long long long long long long long long long text",
	"*", " ", "  ", "a/b/c", "AbC", "abc",
}

func randString(r *rand.Rand) string {
	var b strings.Builder
	for range r.Intn(4) {
		b.WriteString(pool[r.Intn(len(pool))])
	}
	return b.String()
}

func checkGeometry(t *testing.T, ctx, v string, w, h int) {
	t.Helper()
	if w <= 0 && h == 1 {
		if v != "" {
			t.Fatalf("%s: width 0 view %q", ctx, v)
		}
		return
	}
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Fatalf("%s: %d lines, want %d: %q", ctx, len(lines), h, v)
	}
	for i, l := range lines {
		if got := text.Width(l); got != max(w, 0) {
			t.Fatalf("%s: line %d has width %d, want %d: %q", ctx, i, got, w, l)
		}
	}
	if !utf8.ValidString(v) {
		t.Fatalf("%s: invalid UTF-8", ctx)
	}
	onlyStyles(t, ctx, v)
}

func TestControlCharactersNeverReachTheTerminal(t *testing.T) {
	outputs := map[string]string{
		"legend label": Legend(th, 120, []Context{{Label: hostile, Value: "v"}}, nil),
		"legend value": Legend(th, 120, []Context{{Label: "L", Value: hostile, Marked: true}}, nil),
		"legend key":   Legend(th, 120, nil, byFour([]Hint{{Key: hostile, Desc: "d"}})),
		"legend desc":  Legend(th, 120, nil, byFour([]Hint{{Key: "y", Desc: hostile}})),
		"separator":    Separator(th, 60, hostile),
		"message":      Message(th, 60, Failure, hostile),
		"message 2":    Message(th, 60, Info, "first\n"+hostile),
	}
	in := NewInput(th, ":")
	in.SetHistory([]string{hostile})
	in.SetCompleter(func(string) string { return hostile })
	outputs["input ghost"] = in.View(60)
	in.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	outputs["input history"] = in.View(60)
	in.Reset()
	in.SetValue(hostile)
	outputs["input value"] = in.View(60)
	in.Reset()
	in.Update(tea.PasteMsg{Content: hostile})
	outputs["input paste"] = in.View(60)
	for name, v := range outputs {
		onlyStyles(t, name, v)
	}
	if strings.ContainsAny(in.Value(), "\x1b\x07\x08") {
		t.Errorf("value keeps a control character: %q", in.Value())
	}
}

func TestSizeSweepLegendAndBars(t *testing.T) {
	ctx := []Context{
		{Label: "Base\t", Value: "main"},
		{Label: hostile, Value: "日本語日本語日本語日本語日本語日本語日本語日本語", Marked: true},
		{Label: "L", Value: "👨‍👩‍👧❤️🇫🇷\n\x00"},
		{Label: "é", Value: strings.Repeat("v", 100)},
	}
	hints := make([]Hint, 0, 14)
	for i, p := range pool {
		if i%2 == 0 {
			hints = append(hints, Hint{Key: p, Desc: pool[(i+5)%len(pool)]})
		}
	}
	for w := 0; w <= 200; w++ {
		checkGeometry(t, fmt.Sprint("legend ", w), Legend(th, w, ctx, byFour(hints)), w, 4)
		checkGeometry(t, fmt.Sprint("legend context ", w), Legend(th, w, ctx, nil), w, 4)
		checkGeometry(t, fmt.Sprint("legend hints ", w), Legend(th, w, nil, byFour(hints)), w, 4)
		for _, label := range pool {
			checkGeometry(t, fmt.Sprintf("separator %d %q", w, label), Separator(th, w, label), w, 1)
			checkGeometry(t, fmt.Sprintf("message %d %q", w, label), Message(th, w, MessageKind(w%3), label), w, 1)
		}
	}
}

func TestLegendValueGivesWayToFirstHintColumn(t *testing.T) {
	long := strings.Repeat("v", 100)
	got := lines(Legend(th, 40, []Context{{Label: "View", Value: long}}, byFour(sampleHints())))
	if !strings.HasPrefix(got[0], "View: vvv") || !strings.Contains(got[0], "…") || !strings.Contains(got[0], "<CR>") {
		t.Errorf("the value must be cut before the hints go: %q", got[0])
	}
}

func TestInputGraphemeClusters(t *testing.T) {
	for _, s := range []string{"❤️❤️❤️❤️❤️❤️❤️❤️❤️❤️❤️❤️", "👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧", "🇫🇷🇩🇪🇫🇷🇩🇪🇫🇷🇩🇪🇫🇷🇩🇪", "éééééééééééé", "a\u0301b\u0301c\u0301"} {
		for w := 0; w <= 40; w++ {
			in := NewInput(th, ":")
			in.SetValue(s)
			checkGeometry(t, fmt.Sprintf("%q width %d", s, w), in.View(w), w, 3)
			for range 4 {
				in.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
				checkGeometry(t, fmt.Sprintf("%q width %d after left", s, w), in.View(w), w, 3)
			}
		}
	}
}

func TestInputEditsByCluster(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue("a❤️b👨‍👩‍👧")
	if x, _, ok := in.Cursor(80); !ok || x != 3+1+2+1+2 {
		t.Fatalf("cursor at the end: %d %v", x, ok)
	}
	in.Update(named(tea.KeyLeft))
	if x, _, _ := in.Cursor(80); x != 3+1+2+1 {
		t.Errorf("one Left must skip the family: %d", x)
	}
	in.Update(named(tea.KeyLeft))
	in.Update(named(tea.KeyLeft))
	if x, _, _ := in.Cursor(80); x != 3+1 {
		t.Errorf("Left skips the heart: %d", x)
	}
	in.Update(named(tea.KeyRight))
	in.Update(named(tea.KeyBackspace))
	if got := in.Value(); got != "ab👨‍👩‍👧" {
		t.Errorf("Backspace: %q", got)
	}
	in.Update(named(tea.KeyRight))
	in.Update(named(tea.KeyLeft))
	in.Update(named(tea.KeyDelete))
	if got := in.Value(); got != "a👨‍👩‍👧" {
		t.Errorf("Delete: %q", got)
	}
	in.SetValue("one ❤️❤️ 👨‍👩‍👧")
	in.Update(ctrl('w'))
	if got := in.Value(); got != "one ❤️❤️ " {
		t.Errorf("C-w: %q", got)
	}
	in.Update(ctrl('w'))
	if got := in.Value(); got != "one " {
		t.Errorf("C-w: %q", got)
	}
	in.SetValue("e")
	in.Update(tea.KeyPressMsg{Code: '\u0301', Text: "\u0301"})
	if got := in.Value(); got != "e\u0301" {
		t.Errorf("combining mark: %q", got)
	}
	in.Update(named(tea.KeyBackspace))
	if got := in.Value(); got != "" {
		t.Errorf("a combining mark belongs to its base: %q", got)
	}
}

func TestInputCursorDoesNotChangeState(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue(strings.Repeat("abcdefghij", 10))
	before := *in
	for _, w := range []int{-1, 0, 2, 3, 4, 5, 30, 200} {
		in.Cursor(w)
	}
	if in.offset != before.offset || in.cursor != before.cursor || len(in.cells) != len(before.cells) {
		t.Errorf("Cursor changed the state: offset %d to %d", before.offset, in.offset)
	}
	x, y, ok := in.Cursor(30)
	if !ok || y != 1 || x < 3 || x > 28 {
		t.Errorf("cursor before the first View: %d,%d,%v", x, y, ok)
	}
	view := in.View(30)
	if x2, _, _ := in.Cursor(30); x2 != x {
		t.Errorf("Cursor changed after View: %d and %d in %q", x, x2, ansi.Strip(view))
	}
}

func TestInputCursorWithoutTextArea(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue("abc")
	for _, w := range []int{-5, 0, 1, 2, 3} {
		if _, _, ok := in.Cursor(w); ok {
			t.Errorf("width %d has no text cell", w)
		}
	}
	if _, _, ok := in.Cursor(4); !ok {
		t.Error("width 4 has a text cell")
	}
}

func TestInputCtrlHIsBackspace(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue("abc")
	if ev := in.Update(ctrl('h')); ev != Changed || in.Value() != "ab" {
		t.Errorf("C-h: %v %q", ev, in.Value())
	}
}

func TestInputCleansEveryText(t *testing.T) {
	in := NewInput(th, ":")
	in.SetHistory([]string{"one\r\ntwo", "a\tb\nc"})
	in.Update(named(tea.KeyUp))
	if got := in.Value(); got != "a b c" {
		t.Errorf("history: %q", got)
	}
	in.Update(named(tea.KeyUp))
	if got := in.Value(); got != "one two" {
		t.Errorf("history: %q", got)
	}
	checkGeometry(t, "history", in.View(40), 40, 3)
	in.SetValue("x\r\ny\x00z")
	if got := in.Value(); got != "x y?z" {
		t.Errorf("SetValue: %q", got)
	}
	in.SetCompleter(func(string) string { return "g\nh" })
	in.Reset()
	in.Update(named(tea.KeyTab))
	if got := in.Value(); got != "g h" {
		t.Errorf("ghost: %q", got)
	}
}

func TestSetTheme(t *testing.T) {
	in := NewInput(th, ":")
	in.SetValue("a")
	dark := in.View(20)
	other := theme.Default(true)
	other.PromptBorder = other.PromptBorder.Foreground(lipgloss.Red)
	in.SetTheme(other)
	if in.View(20) == dark {
		t.Error("the new theme must change the styles")
	}
}

func TestRandomInputActions(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	codes := []rune{tea.KeyEnter, tea.KeyEscape, tea.KeyTab, tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd, tea.KeyBackspace, tea.KeyDelete}
	randKey := func() tea.Msg {
		switch r.Intn(8) {
		case 0:
			return tea.KeyPressMsg{Code: codes[r.Intn(len(codes))]}
		case 1:
			return tea.KeyPressMsg{Code: rune("aeuwchx"[r.Intn(7)]), Mod: tea.ModCtrl}
		case 2:
			return tea.PasteMsg{Content: randString(r)}
		case 3:
			return tea.KeyPressMsg{Code: 'x', Text: "x", Mod: tea.ModAlt}
		}
		s := pool[r.Intn(len(pool))]
		c, _ := utf8.DecodeRuneInString(s)
		return tea.KeyPressMsg{Code: c, Text: s}
	}
	for iter := range 150 {
		in := NewInput(th, ":")
		if r.Intn(2) == 0 {
			in.SetCompleter(func(s string) string { return pool[len(s)%len(pool)] })
		}
		hist := make([]string, r.Intn(4))
		for i := range hist {
			hist[i] = randString(r)
		}
		in.SetHistory(hist)
		w := r.Intn(201)
		for step := range 40 {
			ctx := fmt.Sprintf("iter %d step %d width %d", iter, step, w)
			if r.Intn(10) == 0 {
				w = r.Intn(201)
			}
			in.Update(randKey())
			if v := in.Value(); !utf8.ValidString(v) || strings.ContainsAny(v, "\x1b\x00\x07\n\t\r") {
				t.Fatalf("%s: value %q", ctx, v)
			}
			view := in.View(w)
			checkGeometry(t, ctx, view, w, 3)
			x, y, ok := in.Cursor(w)
			if !ok {
				continue
			}
			if x < 1 || x >= w-1 || y != 1 {
				t.Fatalf("%s: cursor %d,%d", ctx, x, y)
			}
			pad, _ := in.layout(w)
			start := 1 + pad + 1
			mid := ansi.Strip(strings.Split(view, "\n")[1])
			got, want := ansi.Cut(mid, start, x), joinCells(in.cells[in.offset:in.cursor])
			if visibleRunes(got) != visibleRunes(want) {
				t.Fatalf("%s: text before the cursor is %q, want %q", ctx, got, want)
			}
		}
	}
}

// visibleRunes removes the runes that have no width, because a cut can keep or drop them.
func visibleRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if text.Width(string(r)) == 0 {
			return -1
		}
		return r
	}, s)
}
