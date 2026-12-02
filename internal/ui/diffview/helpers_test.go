package diffview

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func load(t testing.TB, name string) diff.File {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name+".diff"))
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, string(raw))
}

func parse(t testing.TB, raw string) diff.File {
	t.Helper()
	f, err := diff.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// fileOf builds a file from lines that start with ' ', '+', '-' or '@' (a Gap line).
func fileOf(lines ...string) diff.File {
	var f diff.File
	o, n := 1, 1
	for _, s := range lines {
		l := diff.Line{Text: s[1:]}
		switch s[0] {
		case ' ':
			l.Kind, l.Old, l.New = diff.Context, o, n
			o, n = o+1, n+1
		case '+':
			l.Kind, l.New = diff.Added, n
			n++
		case '-':
			l.Kind, l.Old = diff.Removed, o
			o++
		case '@':
			l.Kind, l.Text = diff.Gap, s
			f.Partial = true
		}
		f.Lines = append(f.Lines, l)
	}
	start := -1
	for i, l := range f.Lines {
		ch := l.Kind == diff.Added || l.Kind == diff.Removed
		if ch && start < 0 {
			start = i
		}
		if !ch && start >= 0 {
			f.Hunks = append(f.Hunks, diff.Hunk{Start: start, End: i})
			start = -1
		}
	}
	if start >= 0 {
		f.Hunks = append(f.Hunks, diff.Hunk{Start: start, End: len(f.Lines)})
	}
	return f
}

// numbered returns n context lines "line 1" ... "line n", with the changes at the given positions (0-based): a change replaces the line with "-old" and "+new".
func numbered(n int, changes ...int) diff.File {
	var ls []string
	isChange := map[int]bool{}
	for _, c := range changes {
		isChange[c] = true
	}
	for i := 0; i < n; i++ {
		if isChange[i] {
			ls = append(ls, fmt.Sprintf("-old %d", i+1), fmt.Sprintf("+new %d", i+1))
		} else {
			ls = append(ls, fmt.Sprintf(" line %d", i+1))
		}
	}
	return fileOf(ls...)
}

func newModel(t testing.TB, w, h int, f diff.File) *Model {
	t.Helper()
	m := New(theme.Default(true))
	m.setContentSize(w, h)
	m.SetFocused(true)
	m.SetFile(f, false)
	return m
}

func check(t testing.TB, m *Model) string {
	t.Helper()
	ls := strings.Split(checkFull(t, m), "\n")
	for i, l := range ls {
		ls[i] = ansi.Truncate(l, m.width, "")
	}
	return strings.Join(ls, "\n")
}

// checkFull checks the size of the View and returns it with the scrollbar column.
func checkFull(t testing.TB, m *Model) string {
	t.Helper()
	v := m.View()
	if m.height == 0 {
		if v != "" {
			t.Fatalf("height 0: View = %q", v)
		}
		return v
	}
	ls := strings.Split(v, "\n")
	if len(ls) != m.height {
		t.Fatalf("View has %d lines, want %d", len(ls), m.height)
	}
	for i, l := range ls {
		if w := text.Width(l); w != m.outer {
			t.Fatalf("line %d has width %d, want %d: %q", i, w, m.outer, ansi.Strip(l))
		}
	}
	return v
}

func plain(t testing.TB, m *Model) string {
	t.Helper()
	return ansi.Strip(check(t, m))
}

func cur(m *Model) int {
	i, ok := m.CursorLine()
	if !ok {
		return -1
	}
	return i
}

func goTo(t testing.TB, m *Model, newLine int) {
	t.Helper()
	if !m.GoToNewLine(newLine) {
		t.Fatalf("GoToNewLine(%d) failed", newLine)
	}
}

func draft(id string, start, end int, body string) Card {
	return Card{ID: id, Start: start, End: end, Label: fmt.Sprintf("L%d-%d", start+1, end+1), Age: "5m", State: review.Draft, Body: body}
}

// goSpans gives simple Go colours to both sides of f.
func goSpans(f diff.File) (old, new [][]highlight.Span) {
	for _, l := range f.Lines {
		switch l.Kind {
		case diff.Context:
			sp := tokenize(l.Text)
			old, new = append(old, sp), append(new, sp)
		case diff.Removed:
			old = append(old, tokenize(l.Text))
		case diff.Added:
			new = append(new, tokenize(l.Text))
		}
	}
	return old, new
}

var keywords = map[string]bool{"func": true, "if": true, "return": true, "package": true, "import": true, "type": true, "struct": true, "map": true}

func tokenize(s string) []highlight.Span {
	var out []highlight.Span
	add := func(t string, c highlight.Class) {
		if t == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Class == c {
			out[n-1].Text += t
			return
		}
		out = append(out, highlight.Span{Text: t, Class: c})
	}
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case strings.HasPrefix(s[i:], "//"):
			add(s[i:], highlight.Comment)
			i = len(s)
		case c == '"':
			j := strings.IndexByte(s[i+1:], '"')
			end := len(s)
			if j >= 0 {
				end = i + 2 + j
			}
			add(s[i:end], highlight.String)
			i = end
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_':
			j := i
			for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] == '_' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			cl := highlight.Name
			if keywords[s[i:j]] {
				cl = highlight.Keyword
			}
			add(s[i:j], cl)
			i = j
		default:
			add(s[i:i+1], highlight.Plain)
			i++
		}
	}
	return out
}

func themeDark() *theme.Theme { return theme.Default(true) }

var sgrPattern = regexp.MustCompile("\x1b\\[([0-9;]*)m")

func hasFaint(s string) bool {
	for _, m := range sgrPattern.FindAllStringSubmatch(s, -1) {
		params := strings.Split(m[1], ";")
		for i := 0; i < len(params); i++ {
			n, _ := strconv.Atoi(params[i])
			switch {
			case (n == 38 || n == 48) && i+1 < len(params) && params[i+1] == "2":
				i += 4
			case (n == 38 || n == 48) && i+1 < len(params) && params[i+1] == "5":
				i += 2
			case n == 2:
				return true
			}
		}
	}
	return false
}

func bgSGR(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func cursorBG() color.Color { return themeDark().Cursor.GetBackground() }

func idleBG() color.Color { return themeDark().IdleBackground(theme.RowPlain).GetBackground() }

func idleMarker() string {
	r, g, b, _ := themeDark().Fill(theme.SurfaceBody).GetForeground().RGBA()
	return fmt.Sprintf("\x1b[1;38;2;%d;%d;%d;%sm>", r>>8, g>>8, b>>8, bgSGR(idleBG()))
}

// setContentSize sizes the component so that the content has the given width and the scrollbar column in addition to it.
func (m *Model) setContentSize(w, h int) {
	if w > 0 {
		w++
	}
	m.SetSize(w, h)
}
