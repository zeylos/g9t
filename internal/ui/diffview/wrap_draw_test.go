package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func body(i, n int) string {
	s := fmt.Sprintf("%d_", i)
	for len(s) < n {
		s += string(rune('a' + len(s)%26))
	}
	return s[:n]
}

// viewCells returns the styled cells of each row of the view.
func viewCells(t testing.TB, m *Model) [][]cellStyle {
	t.Helper()
	var out [][]cellStyle
	for _, l := range strings.Split(check(t, m), "\n") {
		out = append(out, styled(l))
	}
	return out
}

func TestWrapDrawRowsAndGutter(t *testing.T) {
	f := fileOf(" ctx", "-"+"    "+strings.Repeat("0123456789", 5), "+"+strings.Repeat("ab日", 12), " end")
	f.Lines[2].NoEOL = true
	m := wrapModel(t, 20, 12, f)
	want := []string{
		"   1   1   ctx",
		">  2     -     0123456789012345",
		">              6789012345678901",
		">              2345678901234567",
		">              89",
		"       2 + ab日ab日ab日ab日ab日",
		"           ab日ab日ab日ab日ab日",
		"           ab日ab日",
		"            \\ No newline at en…",
		"   3   3   end",
	}
	got := strings.Split(plain(t, m), "\n")
	for i, w := range want {
		if strings.TrimRight(got[i], " ") != w {
			t.Errorf("row %d: %q, want %q", i, strings.TrimRight(got[i], " "), w)
		}
	}
	for _, l := range got[len(want):] {
		if strings.TrimSpace(l) != "" {
			t.Errorf("row after the file is not empty: %q", l)
		}
	}
}

func TestWrapDrawNoEOLMarker(t *testing.T) {
	const marker = `\ No newline at end of file`
	f := fileOf(" " + body(0, 25))
	f.Lines[0].NoEOL = true
	m := wrapModel(t, 30, 6, f)
	got := strings.Split(plain(t, m), "\n")
	if !strings.HasSuffix(strings.TrimRight(got[1], " "), marker) || strings.TrimSpace(got[1][1:m.gutter]) != "" {
		t.Errorf("a marker that does not fit has no row of its own: %q", got[1])
	}
	if got[0][m.gutter:] != body(0, 25)+spaces(5) {
		t.Errorf("first row: %q", got[0])
	}
	f = fileOf(" abc")
	f.Lines[0].NoEOL = true
	m = wrapModel(t, 40, 6, f)
	got = strings.Split(plain(t, m), "\n")
	if !strings.Contains(got[0], "abc "+marker) || strings.TrimSpace(got[1]) != "" {
		t.Errorf("a marker that fits does not follow the last cell: %q", got[:2])
	}
}

func bgOf(row theme.Row, cursor, sel bool) string {
	return bgSGR(themeDark().Background(row, cursor, sel).GetBackground())
}

// textStates returns the states of the cells of the text area of row y.
func textStates(cells [][]cellStyle, gutter, y int) []string {
	var out []string
	for _, c := range cells[y][gutter:] {
		out = append(out, c.state)
	}
	return out
}

func TestWrapDrawColoursOnEveryRow(t *testing.T) {
	long := strings.Repeat("0123456789", 5)
	f := fileOf(" ctx"+long, "+add"+long, "-del"+long, " ctx2"+long)
	type tc struct {
		name  string
		setup func(m *Model)
		line  int
		bg    string
	}
	idle := bgSGR(idleBG())
	cases := []tc{
		{"context", func(m *Model) { m.Handle(keys.Down) }, 0, bgOf(theme.RowPlain, false, false)},
		{"added", func(m *Model) {}, 1, bgOf(theme.RowAdded, false, false)},
		{"removed", func(m *Model) {}, 2, bgOf(theme.RowRemoved, false, false)},
		{"cursor", func(m *Model) {}, 0, bgSGR(cursorBG())},
		{"idle cursor", func(m *Model) { m.SetFocused(false) }, 0, idle},
		{"selection", func(m *Model) { m.Handle(keys.Select); m.Handle(keys.Down) }, 0, bgOf(theme.RowPlain, false, true)},
	}
	for _, c := range cases {
		m := wrapModel(t, 20, 20, f)
		m.Handle(keys.Top)
		c.setup(m)
		cells := viewCells(t, m)
		y, h, ok := m.LineScreenRows(c.line)
		if !ok || h < 3 {
			t.Fatalf("%s: line rows %d %d %v", c.name, y, h, ok)
		}
		for k := 0; k < h; k++ {
			for x, st := range textStates(cells, m.gutter, y+k) {
				if !strings.Contains(st, c.bg) {
					t.Errorf("%s: row %d cell %d has no background %q: %q", c.name, k, x, c.bg, st)
					break
				}
			}
		}
	}
}

func TestWrapDrawRangeMarkOnEveryRow(t *testing.T) {
	f := fileOf(" a"+strings.Repeat("x", 50), " b"+strings.Repeat("y", 50), " c")
	m := wrapModel(t, 20, 12, f)
	m.SetCards([]Card{draft("a", 0, 1, "note")})
	m.Handle(keys.Bottom)
	rows := strings.Split(plain(t, m), "\n")
	marks := 0
	for _, r := range rows[:8] {
		if strings.HasPrefix(r, "|") {
			marks++
		}
	}
	if marks != 6 {
		t.Errorf("%d rows of the range have the mark, want 6:\n%s", marks, strings.Join(rows, "\n"))
	}
}

func TestWrapDrawSearchMatchOnEachRow(t *testing.T) {
	f := fileOf(" " + strings.Repeat("aaaaabbbbb", 6))
	m := wrapModel(t, 20, 6, f)
	m.SetSearch("b")
	m.Handle(keys.Down)
	cells := viewCells(t, m)
	var sa, sb string
	for y := 0; y < 3; y++ {
		for _, c := range cells[y][m.gutter:] {
			switch c.r {
			case 'a':
				if sa == "" {
					sa = c.state
				}
				if c.state != sa {
					t.Fatalf("row %d: cells of a differ", y)
				}
			case 'b':
				if sb == "" {
					sb = c.state
				}
				if c.state != sb {
					t.Fatalf("row %d: cells of b differ", y)
				}
			}
		}
	}
	if sa == sb || sa == "" || sb == "" {
		t.Fatalf("a match is not styled: %q %q", sa, sb)
	}
}

func TestWrapDrawHighlightAcrossBreak(t *testing.T) {
	line := "ab func func func func func func"
	f := fileOf(" " + line)
	m := wrapModel(t, 10, 8, f)
	o, n := goSpans(f)
	m.SetHighlight(o, n)
	cells := viewCells(t, m)
	var flat []cellStyle
	for y := 0; y < m.layout(0).rows; y++ {
		flat = append(flat, cells[y][m.gutter:m.gutter+10]...)
	}
	var s []rune
	for _, c := range flat {
		s = append(s, c.r)
	}
	got := strings.TrimRight(string(s), " ")
	if strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(line, " ", "") {
		t.Fatalf("rows join to %q", got)
	}
	var kw, other string
	for i := 0; i+4 <= len(flat); i++ {
		if string(s[i:i+4]) != "func" {
			continue
		}
		for k := 0; k < 4; k++ {
			if kw == "" {
				kw = flat[i].state
			}
			if flat[i+k].state != kw {
				t.Fatalf("cell %d of a keyword has another style", i+k)
			}
		}
	}
	other = flat[0].state
	if kw == other {
		t.Fatalf("the keyword has the style of a name")
	}
	if flat[8].r != 'f' || flat[11].r != 'c' {
		t.Logf("break is not inside a keyword in this layout")
	}
}

func TestWrapDrawTextJoinsToDisplay(t *testing.T) {
	texts := []string{"", "  indent  and more text here", "\t\tx := 1", "日本語のテキストが長い行です", "éé 😀 a👨‍👩‍👧b", strings.Repeat("ab ", 30)}
	for _, tx := range texts {
		for tw := 2; tw <= 25; tw++ {
			m := wrapModel(t, tw, 4, fileOf(" "+tx))
			d := m.display(0)
			l := m.layout(0)
			for k := 0; k < l.rows; k++ {
				cells := ansi.Strip(m.drawWrapRow(0, k, 0))
				cells = cells[m.gutter:]
				if k > 0 {
					cells = cells[l.ind:]
				}
				a, b := l.rowRange(k)
				if strings.TrimRight(cells, " ") != strings.TrimRight(d[a:b], " ") {
					t.Fatalf("text %q tw %d: row %d is %q, want %q", tx, tw, k, cells, d[a:b])
				}
			}
		}
	}
}

func TestWrapDrawEveryWidth(t *testing.T) {
	f := parse(t, oddDiff)
	for w := 0; w <= 120; w++ {
		for _, h := range []int{1, 2, 5, 24} {
			m := newModel(t, w, h, f)
			m.SetWrap(true)
			o, n := goSpans(f)
			m.SetHighlight(o, n)
			m.SetSearch("a")
			m.SetCards([]Card{draft("a", 1, 2, "A card.")})
			check(t, m)
			m.Handle(keys.Bottom)
			check(t, m)
			m.SetFocused(false)
			check(t, m)
		}
	}
}

func TestWrapGolden(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
	}{
		{"modified", func(m *Model) { m.SetFile(load(t, "modified"), false) }},
		{"long", func(m *Model) { m.SetFile(longFile(), false) }},
		{"odd", func(m *Model) { m.SetFile(parse(t, oddDiff), false) }},
		{"cards", func(m *Model) {
			m.SetFile(longFile(), false)
			m.SetCards([]Card{draft("a", 2, 3, "Return the error. Do not log it here."), draft("b", 5, 6, "Second card.")})
		}},
		{"hunks", func(m *Model) {
			m.SetFile(longFile(), false)
			m.SetFullFile(false, 1)
		}},
		{"search", func(m *Model) {
			m.SetFile(longFile(), false)
			m.SetSearch("name")
			m.Handle(keys.NextMatch)
		}},
		{"selection", func(m *Model) {
			m.SetFile(longFile(), false)
			m.Handle(keys.Select)
			m.Handle(keys.Down)
			m.Handle(keys.Down)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, s := range [][2]int{{80, 24}, {40, 12}} {
				t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
					m := New(themeDark())
					m.setContentSize(s[0], s[1])
					m.SetFocused(true)
					m.SetWrap(true)
					c.setup(m)
					testutil.Golden(t, fmt.Sprintf("wrap-%s-%dx%d", c.name, s[0], s[1]), ansi.Strip(checkFull(t, m)))
				})
			}
		})
	}
}
