package overlay

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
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
	if h <= 0 {
		if v != "" {
			t.Fatalf("%s: empty size, view %q", ctx, v)
		}
		return
	}
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Fatalf("%s: %d lines, want %d", ctx, len(lines), h)
	}
	for i, l := range lines {
		if got := text.Width(l); got != w {
			t.Fatalf("%s: line %d has width %d, want %d: %q", ctx, i, got, w, l)
		}
	}
	if !utf8.ValidString(v) {
		t.Fatalf("%s: invalid UTF-8", ctx)
	}
	onlyStyles(t, ctx, v)
}

func TestConfirmControlCharacters(t *testing.T) {
	c := NewConfirm(theTheme(), hostile, []string{hostile, "a\tb\nc"})
	onlyStyles(t, "confirm", c.View(80, 20))
}

func TestConfirmSizeSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("size sweep")
	}
	lines := []string{hostile, "日本語日本語日本語日本語", "👨‍👩‍👧❤️🇫🇷", "a\tb\r\nc", strings.Repeat("long ", 30), "", "x", "y"}
	for _, n := range []int{0, 3, len(lines)} {
		c := NewConfirm(theTheme(), "Title\t"+hostile, lines[:n])
		for mh := 0; mh <= 40; mh++ {
			for mw := 0; mw <= 200; mw++ {
				if n != len(lines) && mw > 40 && mw%9 != 0 && mw < 195 {
					continue
				}
				w, h := c.Size(mw, mh)
				v := c.View(mw, mh)
				if w > mw || h > mh {
					t.Fatalf("lines %d max %dx%d: size %dx%d", n, mw, mh, w, h)
				}
				checkGeometry(t, fmt.Sprintf("lines %d max %dx%d", n, mw, mh), v, w, h)
				if w == 0 && v != "" {
					t.Fatalf("max %dx%d: view of an empty size", mw, mh)
				}
			}
		}
	}
}

func TestConfirmKeepsTitleAndButtons(t *testing.T) {
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = fmt.Sprintf("subject line %d", i)
	}
	c := NewConfirm(theTheme(), "Discard?", lines)
	if w, h := c.Size(80, 100); w == 0 || h != 36 {
		t.Errorf("full size %dx%d", w, h)
	}
	for mh := 2; mh <= 40; mh++ {
		_, h := c.Size(80, mh)
		out := plain(c.View(80, mh))
		if !strings.Contains(out, "Discard?") || !strings.Contains(out, "Yes") {
			t.Fatalf("max height %d: title or buttons lost:\n%s", mh, out)
		}
		if h != min(mh, 36) {
			t.Errorf("max height %d: height %d", mh, h)
		}
		if mh >= 3 && mh < 32 {
			rows := strings.Split(out, "\n")
			want := fmt.Sprintf("… %d more lines", len(lines)-(mh-3))
			if !strings.Contains(rows[len(rows)-2], want) {
				t.Errorf("max height %d: want %q:\n%s", mh, want, out)
			}
		}
	}
	if w, h := c.Size(80, 1); w != 0 || h != 0 {
		t.Errorf("height 1: %dx%d", w, h)
	}
}

func TestConfirmDropsBlankRowsFirst(t *testing.T) {
	c := NewConfirm(theTheme(), "Title", []string{"line"})
	for mh, want := range map[int]string{20: ".T.l.b.", 7: ".T.l.b.", 6: ".T.l.b", 5: "T.l.b", 4: "Tl.b", 3: "Tlb"} {
		var got string
		for _, r := range strings.Split(plain(c.View(40, mh)), "\n") {
			switch f := strings.TrimSpace(r); {
			case f == "":
				got += "."
			case strings.HasPrefix(f, "Title"):
				got += "T"
			case f == "line":
				got += "l"
			default:
				got += "b"
			}
		}
		if got != want {
			t.Errorf("max height %d: rows %q, want %q", mh, got, want)
		}
	}
}

func TestConfirmSetTheme(t *testing.T) {
	c := NewConfirm(theTheme(), "T", []string{"a"})
	dark := c.View(40, 20)
	c.SetTheme(theme.Default(false))
	if c.View(40, 20) == dark {
		t.Error("the new theme must change the styles")
	}
}

func TestTextBoxTitleIsOneLine(t *testing.T) {
	for _, title := range []string{"a\tb", "x\ny", "a\r\nb", hostile, "日本語日本語日本語日本語日本語日本語"} {
		b := NewTextBox(theTheme(), title, "")
		b.SetSize(30, 6)
		checkGeometry(t, fmt.Sprintf("title %q", title), b.View(), 30, 6)
	}
}

func TestTextBoxDoesNotChangeTheText(t *testing.T) {
	b := NewTextBox(theTheme(), "T", "a\tb\r\nc\rd")
	if b.Changed() {
		t.Fatalf("Changed before any key: %q", b.Value())
	}
	if ev, _ := b.Update(press("<Esc>")); ev != BoxCancelled {
		t.Errorf("Esc without edit: %v", ev)
	}
	if got := b.Value(); got != "a    b\nc\nd" {
		t.Errorf("value %q", got)
	}
	b.Update(tea.PasteMsg{Content: "x\r\ny\rz"})
	if got := b.Value(); !strings.HasSuffix(got, "x\ny\nz") {
		t.Errorf("paste: %q", got)
	}
	if !b.Changed() {
		t.Error("a paste must change the text")
	}
	if ev, _ := b.Update(press("<Esc>")); ev != BoxCancelAsk {
		t.Errorf("Esc after edit: %v", ev)
	}
	if ev, _ := b.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); ev != BoxCancelAsk {
		t.Errorf("C-c after edit: %v", ev)
	}
	clean := NewTextBox(theTheme(), "T", "same")
	if ev, _ := clean.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); ev != BoxCancelled {
		t.Errorf("C-c without edit: %v", ev)
	}
}

func TestTextBoxSetValueKeepsTheInitialText(t *testing.T) {
	b := NewTextBox(theTheme(), "T", "first")
	b.SetValue("second\r\nthird")
	if !b.Changed() || b.Value() != "second\nthird" {
		t.Errorf("Changed %v value %q", b.Changed(), b.Value())
	}
	b.SetValue("first")
	if b.Changed() {
		t.Error("the initial text must stay")
	}
}

func TestTextBoxHasNoSizeLimit(t *testing.T) {
	long := strings.Repeat("0123456789", 5000)
	b := NewTextBox(theTheme(), "T", long)
	if b.Value() != long || b.Changed() {
		t.Error("a long line was cut")
	}
	many := strings.Repeat("line\n", 500) + "end"
	b = NewTextBox(theTheme(), "T", many)
	if b.Value() != many {
		t.Errorf("500 lines: %d bytes, want %d", len(b.Value()), len(many))
	}
}

func TestTextBoxDisabledKeys(t *testing.T) {
	disabled := []tea.KeyPressMsg{
		{Code: 'v', Mod: tea.ModCtrl}, {Code: 'c', Mod: tea.ModCtrl | tea.ModShift},
		{Code: tea.KeyLeft, Mod: tea.ModShift}, {Code: tea.KeyRight, Mod: tea.ModShift},
		{Code: tea.KeyUp, Mod: tea.ModShift}, {Code: tea.KeyDown, Mod: tea.ModShift},
		{Code: tea.KeyRight, Mod: tea.ModShift | tea.ModCtrl}, {Code: tea.KeyLeft, Mod: tea.ModShift | tea.ModAlt},
		{Code: 'g', Mod: tea.ModCtrl}, {Code: 't', Mod: tea.ModCtrl},
		{Code: 'c', Mod: tea.ModAlt}, {Code: 'l', Mod: tea.ModAlt}, {Code: 'u', Mod: tea.ModAlt},
		{Code: 'k', Mod: tea.ModCtrl}, {Code: 'u', Mod: tea.ModCtrl}, {Code: 'd', Mod: tea.ModCtrl},
		{Code: 'n', Mod: tea.ModCtrl}, {Code: 'p', Mod: tea.ModCtrl},
	}
	for _, k := range disabled {
		b := NewTextBox(theTheme(), "T", "abc\ndef")
		b.Update(press("<Left>"))
		ev, cmd := b.Update(k)
		if ev != BoxNone || cmd != nil {
			t.Errorf("%s: event %v, command %v", k.String(), ev, cmd != nil)
		}
		b.Update(press("X"))
		if got := b.Value(); got != "abc\ndeXf" {
			t.Errorf("%s: value %q", k.String(), got)
		}
	}
	kept := NewTextBox(theTheme(), "T", "abc def")
	kept.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if got := kept.Value(); got != "abc " {
		t.Errorf("C-w: %q", got)
	}
}

func TestTextBoxSizeSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("size sweep")
	}
	for _, initial := range []string{"", "日本語日本語\n" + strings.Repeat("long ", 40) + "\n👨‍👩‍👧❤️🇫🇷\ta\tb"} {
		b := NewTextBox(theTheme(), "Title\t"+hostile+"日本語", initial)
		for h := 0; h <= 60; h++ {
			for w := 0; w <= 200; w++ {
				fits := w >= 20 && h >= 5
				if fits && (h > 9 && h%10 != 0 || w > 40 && w%7 != 0 && w < 195) {
					continue
				}
				b.SetSize(w, h)
				ctx := fmt.Sprintf("%dx%d", w, h)
				checkGeometry(t, ctx, b.View(), w, h)
				x, y, ok := b.Cursor()
				if ok && (!fits || x < 2 || x > w-3 || y < 1 || y > h-2) {
					t.Fatalf("%s: cursor %d,%d", ctx, x, y)
				}
				if !fits && ok {
					t.Fatalf("%s: a box that is too small has a cursor", ctx)
				}
			}
		}
	}
}

func TestTextViewControlCharacters(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetSize(60, 6)
	raw := "a\tb\n" + hostile + "\nlast\rline\n"
	v.SetText(hostile, raw)
	onlyStyles(t, "view", v.View())
	v.SetSearch("52")
	onlyStyles(t, "search", v.View())
	if v.Text() != raw {
		t.Errorf("Text changed: %q", v.Text())
	}
	if got := strings.Split(plain(v.View()), "\n")[1]; !strings.HasPrefix(got, "a   b") {
		t.Errorf("tab stops: %q", got)
	}
}

func TestTextViewSizeSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("size sweep")
	}
	var b strings.Builder
	for i := range 40 {
		b.WriteString(pool[i%len(pool)] + " line " + fmt.Sprint(i) + "\n")
	}
	v := NewTextView(theTheme())
	v.SetText("Title\t"+hostile, b.String())
	for _, search := range []string{"", "line", "日"} {
		v.SetSearch(search)
		for h := 0; h <= 60; h++ {
			for w := 0; w <= 200; w++ {
				if (search != "line" && h > 12 || h > 20) && w > 30 && w%11 != 0 && w < 195 {
					continue
				}
				v.SetSize(w, h)
				checkGeometry(t, fmt.Sprintf("%dx%d search %q", w, h, search), v.View(), w, h)
			}
		}
	}
}

func TestTextViewCountsLines(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetSize(40, 6)
	v.SetText("T", "aa aa aa\nb\naa\nÉcole école\nx")
	if n := v.SetSearch("aa"); n != 2 || v.MatchCount() != 2 {
		t.Errorf("count %d, MatchCount %d, want 2 lines", n, v.MatchCount())
	}
	if n := v.SetSearch("école"); n != 1 {
		t.Errorf("lower case rule: %d", n)
	}
	if n := v.SetSearch("École"); n != 1 {
		t.Errorf("upper case rule: %d", n)
	}
	if n := v.SetSearch("ÉCOLE"); n != 0 || v.MatchCount() != 0 {
		t.Errorf("exact case rule: %d", n)
	}
	v.SetSearch("aa")
	first := v.matchLines[v.current]
	v.Handle(keys.NextMatch)
	if v.matchLines[v.current] == first {
		t.Error("NextMatch must go to the next line")
	}
	v.ClearSearch()
	if v.MatchCount() != 0 {
		t.Error("ClearSearch must clear the count")
	}
}

func TestTextViewSetTheme(t *testing.T) {
	v := NewTextView(theTheme())
	v.SetSize(20, 3)
	v.SetText("T", "a")
	dark := v.View()
	v.SetTheme(theme.Default(false))
	if v.View() == dark {
		t.Error("the new theme must change the styles")
	}
}

func TestTextBoxSetTheme(t *testing.T) {
	b := NewTextBox(theTheme(), "T", "a")
	dark := b.View()
	other := theme.Default(true)
	other.DialogBorder = other.DialogBorder.Foreground(lipgloss.Red)
	b.SetTheme(other)
	if b.View() == dark {
		t.Error("the new theme must change the styles")
	}
}

func TestRandomActions(t *testing.T) {
	th := theTheme()
	r := rand.New(rand.NewSource(5))
	randKey := func() tea.Msg {
		codes := []rune{tea.KeyEnter, tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd, tea.KeyBackspace, tea.KeyDelete, tea.KeyPgDown, tea.KeyPgUp}
		switch r.Intn(7) {
		case 0, 1:
			return tea.KeyPressMsg{Code: codes[r.Intn(len(codes))]}
		case 2:
			return tea.PasteMsg{Content: randString(r)}
		}
		s := pool[r.Intn(len(pool))]
		c, _ := utf8.DecodeRuneInString(s)
		if c == utf8.RuneError || c < 0x20 {
			c, s = 'q', "q"
		}
		return tea.KeyPressMsg{Code: c, Text: s}
	}
	for iter := range 60 {
		w, h := r.Intn(201), r.Intn(61)
		lines := make([]string, r.Intn(4))
		for i := range lines {
			lines[i] = randString(r)
		}
		c := NewConfirm(th, randString(r), lines)
		cw, ch := c.Size(w, h)
		checkGeometry(t, fmt.Sprint("confirm ", iter), c.View(w, h), cw, ch)

		tv := NewTextView(th)
		tv.SetSize(w, h)
		var b strings.Builder
		for range r.Intn(80) {
			b.WriteString(randString(r) + "\n")
		}
		tv.SetText(randString(r), b.String())
		for step := range 15 {
			switch r.Intn(4) {
			case 0:
				tv.SetSearch([]string{"", "a", "A", "日", "e", "long", "\t", "😀"}[r.Intn(8)])
			case 1:
				tv.Scroll(r.Intn(41) - 20)
			default:
				tv.Handle([]keys.Action{keys.Down, keys.Up, keys.Top, keys.Bottom, keys.HalfPageDown, keys.HalfPageUp, keys.PageDown, keys.PageUp, keys.NextMatch, keys.PreviousMatch}[r.Intn(10)])
			}
			checkGeometry(t, fmt.Sprint("text view ", iter, " ", step), tv.View(), w, h)
		}

		tb := NewTextBox(th, randString(r), randString(r))
		tb.SetSize(w, h)
		for step := range 25 {
			tb.Update(randKey())
			if r.Intn(10) == 0 {
				w, h = r.Intn(201), r.Intn(61)
				tb.SetSize(w, h)
			}
			checkGeometry(t, fmt.Sprint("text box ", iter, " ", step, " ", w, "x", h), tb.View(), w, h)
			if x, y, ok := tb.Cursor(); ok && (x < 2 || x > w-3 || y < 1 || y > h-2) {
				t.Fatalf("text box cursor %d,%d outside %dx%d", x, y, w, h)
			}
		}
	}
	_ = ansi.Strip
}
