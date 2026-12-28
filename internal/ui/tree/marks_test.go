package tree

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func changesItems() []Item {
	return []Item{
		{"src/log.go", 'M', MarkPartly},
		{"src/mod.go", 'M', MarkStaged},
		{"src/dirty.go", 'M', MarkUnstaged},
		{"src/new.go", 'A', MarkStaged},
		{"src/newer.go", 'A', MarkPartly},
		{"src/scratch.txt", '?', MarkUnstaged},
		{"src/gone.go", 'D', MarkStaged},
		{"src/lost.go", 'D', MarkUnstaged},
		{"src/half.go", 'D', MarkPartly},
		{"src/moved.go", 'R', MarkStaged},
		{"src/moved2.go", 'R', MarkPartly},
		{"src/clash.go", 'U', MarkUnstaged},
		{"src/plain.go", 0, MarkNone},
	}
}

func changesModel(w, h int, profile colorprofile.Profile) *Model {
	m := New(theme.New("github", true, profile))
	m.SetSize(w, h)
	m.SetTitle("Changes")
	m.SetItems(changesItems())
	return m
}

func TestMarkGlyphsAreOneCell(t *testing.T) {
	for k, want := range map[Mark]string{MarkStaged: "●", MarkUnstaged: "○", MarkPartly: "◐"} {
		if got := k.glyph(); got != want || text.Width(got) != 1 {
			t.Errorf("mark %d: glyph %q width %d, want %q width 1", k, got, text.Width(got), want)
		}
	}
	if MarkNone.glyph() != "" {
		t.Errorf("MarkNone has a glyph: %q", MarkNone.glyph())
	}
}

func TestMarksGolden(t *testing.T) {
	cases := map[string]func() *Model{
		"marks_40x16": func() *Model { return changesModel(40, 16, colorprofile.TrueColor) },
		"marks_current_40x16": func() *Model {
			m := changesModel(40, 16, colorprofile.TrueColor)
			m.SetCurrent("src/mod.go")
			return m
		},
		"marks_focused_40x16": func() *Model {
			m := changesModel(40, 16, colorprofile.TrueColor)
			m.SetFocused(true)
			m.MoveTo("src/log.go")
			return m
		},
		"marks_narrow_14x16": func() *Model { return changesModel(14, 16, colorprofile.TrueColor) },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) { testutil.Golden(t, name, view(t, mk())+"\n") })
	}
}

func TestMarksSGRGolden(t *testing.T) {
	m := changesModel(30, 16, colorprofile.TrueColor)
	m.SetCurrent("src/mod.go")
	m.SetFocused(true)
	m.MoveTo("src/dirty.go")
	raw := strings.ReplaceAll(m.View(), "\x1b", "ESC")
	testutil.Golden(t, "marks_sgr_30x16", raw+"\n")
}

var fgPattern = regexp.MustCompile(`(^|;)(38;2;\d+;\d+;\d+|38;5;\d+|3[0-7]|9[0-7])`)

// shown maps each printed word of a view to the foreground of its cell. Adjacent cells with one style form one word, because lipgloss cuts an underlined text into one cell for each character.
func shown(raw string) map[string]string {
	out := map[string]string{}
	var prevCodes, word string
	flush := func() {
		if w := strings.TrimSpace(word); w != "" {
			fg := ""
			if loc := fgPattern.FindStringSubmatch(prevCodes); loc != nil {
				fg = loc[2]
			}
			out[w] = fg
		}
		word = ""
	}
	for _, seg := range strings.Split(raw, "\x1b[m") {
		i := strings.IndexByte(seg, 'm')
		if i < 0 || !strings.HasPrefix(seg, "\x1b[") {
			continue
		}
		codes := seg[2:i]
		if codes != prevCodes {
			flush()
		}
		prevCodes = codes
		word += seg[i+1:]
	}
	flush()
	return out
}

func colourOf(got map[string]string, word string) string {
	for w, fg := range got {
		if strings.HasSuffix(w, word) {
			return fg
		}
	}
	return ""
}

func TestNameLetterAndMarkShareOneColour(t *testing.T) {
	type state struct {
		name  string
		setup func(m *Model, path string)
	}
	states := []state{
		{"normal", func(m *Model, p string) {}},
		{"cursor", func(m *Model, p string) { m.SetFocused(true); m.MoveTo(p) }},
		{"idle", func(m *Model, p string) { m.MoveTo(p) }},
		{"current", func(m *Model, p string) { m.SetCurrent(p) }},
		{"selected", func(m *Model, p string) {
			m.SetFocused(true)
			m.MoveTo(p)
			m.Handle(keys.Select)
			m.Handle(keys.Down)
		}},
	}
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
		for _, dark := range []bool{true, false} {
			for _, st := range states {
				for _, it := range changesItems() {
					if it.Status == 0 {
						continue
					}
					for _, mk := range []Mark{it.Mark, MarkNone} {
						m := New(theme.New("github", dark, profile))
						m.SetSize(40, 16)
						one := it
						one.Mark = mk
						m.SetItems([]Item{one, {Path: "z.go"}})
						st.setup(m, it.Path)
						got := shown(m.View())
						base := it.Path[strings.LastIndex(it.Path, "/")+1:]
						id := fmt.Sprintf("%v dark=%v %s %c mark=%d", profile, dark, st.name, it.Status, mk)
						name, letter := colourOf(got, base), colourOf(got, string(rune(it.Status)))
						if name == "" || letter == "" {
							t.Errorf("%s: empty colour, name %q, letter %q", id, name, letter)
						}
						if name != letter {
							t.Errorf("%s: name %q, letter %q", id, name, letter)
						}
						if mk != MarkNone && colourOf(got, mk.glyph()) != letter {
							t.Errorf("%s: mark %q, letter %q", id, got[mk.glyph()], letter)
						}
					}
				}
			}
		}
	}
}

func TestNameWithoutLetterKeepsTheFileStyle(t *testing.T) {
	th := theme.New("github", true, colorprofile.TrueColor)
	want := shown(th.TreeFile.Render("x"))["x"]
	if want == "" {
		t.Fatal("the TreeFile style has no foreground")
	}
	m := New(th)
	m.SetSize(40, 16)
	m.SetItems(changesItems())
	got := shown(m.View())
	if c := colourOf(got, "plain.go"); c != want {
		t.Errorf("a file with no letter has the colour %q, want the TreeFile colour %q", c, want)
	}
}

func TestMarkedRowsKeepLettersInOneColumn(t *testing.T) {
	sets := map[string][]Item{
		"mixed": {{"a.go", 'M', MarkStaged}, {"b.go", 'A', MarkNone}, {"d.go", 'D', MarkPartly}, {"e.go", '?', MarkNone}, {"日本語.go", 'M', MarkUnstaged}},
		"wide":  {{"a.go", 'M', MarkNone}, {"日本語.go", 'R', MarkNone}, {"日本語2.go", 'U', MarkStaged}},
		"plain": {{"a.go", 'M', MarkNone}, {"b.go", 'A', MarkNone}, {"日本語.go", 'D', MarkNone}},
	}
	var flat []Item
	for _, it := range changesItems() {
		it.Path = strings.TrimPrefix(it.Path, "src/")
		if it.Status != 0 {
			flat = append(flat, it)
		}
	}
	slices.SortFunc(flat, func(a, b Item) int { return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)) })
	sets["changes"] = flat
	for name, items := range sets {
		for w := 2; w <= 24; w++ {
			m := New(theme.Default(true))
			m.SetSize(w, len(items)+1)
			m.SetItems(items)
			marked := name != "plain"
			col := w - 1
			if marked && w >= 7 {
				col = w - 4
			}
			lines := strings.Split(view(t, m), "\n")[1:]
			for i, it := range items {
				id := fmt.Sprintf("%s width %d row %q", name, w, lines[i])
				if got := text.Width(lines[i]); got != w {
					t.Errorf("%s: cell width %d", id, got)
				}
				if got := cellAt(lines[i], col); got != string(rune(it.Status)) {
					t.Errorf("%s: cell %d is %q, want the letter %c", id, col, got, it.Status)
				}
				if g := it.Mark.glyph(); g != "" && w >= 7 && cellAt(lines[i], w-2) != g {
					t.Errorf("%s: no mark %q in the last cell but one", id, g)
				}
			}
		}
	}
}

func TestMarkChangeRebuildsTheRows(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(20, 3)
	m.SetItems([]Item{{"a.go", 'M', MarkStaged}})
	before := m.View()
	m.SetItems([]Item{{"a.go", 'M', MarkUnstaged}})
	if m.View() == before {
		t.Error("a new mark does not change the view")
	}
	if m.Len() != 1 {
		t.Errorf("Len %d, want 1", m.Len())
	}
}

func TestMarkNoneKeepsTheLetterLayout(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(12, 3)
	m.SetItems([]Item{{"a.go", 'M', MarkNone}})
	if got := rowsOf(t, m)[0]; got != " a.go      M" {
		t.Errorf("row %q", got)
	}
}
