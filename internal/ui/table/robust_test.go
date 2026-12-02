package table

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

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
	if h == 0 {
		if v != "" {
			t.Fatalf("%s: height 0 view %q", ctx, v)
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
	onlyStyles(t, ctx, v)
}

func hostileTable() *Model {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "ID\t" + hostile, Max: 8}, {Title: "NAME\n", Max: 12}, {Title: "日本語❤️"}})
	m.SetEmptyText(hostile)
	m.SetRows([]Row{
		{ID: "a", Cells: []string{"*", hostile, "x\ty"}},
		{ID: "b", Cells: []string{"日本語日本語", "👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧", "a\r\nb\nc"}, Dim: true},
		{ID: "c", Cells: []string{"\xff\xfe", "\x7f\u0085", "🇫🇷🇩🇪"}},
		{ID: "d", Cells: []string{"é", "à́b", "​"}},
	})
	m.SetMarked("b")
	return m
}

func TestControlCharactersNeverReachTheTerminal(t *testing.T) {
	m := hostileTable()
	m.SetSize(60, 8)
	m.SetLoading(true)
	onlyStyles(t, "rows", m.View())
	m.SetFilter(hostile)
	onlyStyles(t, "no match", m.View())
	if strings.ContainsAny(m.Filter(), "\x1b\x07\x08") {
		t.Errorf("filter keeps a control character: %q", m.Filter())
	}
	m.SetRows(nil)
	m.SetFilter("")
	m.SetLoading(false)
	onlyStyles(t, "empty text", m.View())
	if !strings.Contains(ansi.Strip(m.View()), "?]52;c;QQ==") {
		t.Errorf("empty text: %q", ansi.Strip(m.View()))
	}
}

func TestCellsAreReturnedRaw(t *testing.T) {
	m := hostileTable()
	m.SetSize(60, 8)
	if r, _ := m.Cursor(); r.Cells[1] != hostile {
		t.Errorf("cell changed: %q", r.Cells[1])
	}
}

func TestSizeSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("size sweep")
	}
	configs := []struct {
		loading bool
		filter  string
		heights []int
	}{
		{true, "", nil},
		{false, "", []int{0, 1, 2, 3, 4, 7, 24, 60}},
		{false, "a", []int{0, 1, 2, 5, 60}},
		{false, "zzz", []int{0, 1, 2, 3, 24}},
	}
	for _, c := range configs {
		m := hostileTable()
		m.SetLoading(c.loading)
		m.SetFilter(c.filter)
		heights := c.heights
		if heights == nil {
			for h := 0; h <= 60; h++ {
				heights = append(heights, h)
			}
		}
		for _, h := range heights {
			for w := 0; w <= 200; w++ {
				m.SetSize(w, h)
				checkGeometry(t, fmt.Sprintf("%dx%d loading=%v filter=%q", w, h, c.loading, c.filter), m.View(), w, h)
			}
		}
	}
}

func randRows(r *rand.Rand, ncol int) []Row {
	n := r.Intn(30)
	if r.Intn(5) == 0 {
		n = 0
	}
	rows := make([]Row, n)
	for i := range rows {
		cells := make([]string, r.Intn(ncol+2))
		for j := range cells {
			cells[j] = randString(r)
		}
		rows[i] = Row{ID: fmt.Sprint(r.Intn(40)), Cells: cells, Dim: r.Intn(3) == 0}
	}
	return rows
}

var fuzzActions = []keys.Action{keys.Down, keys.Up, keys.Top, keys.Bottom, keys.HalfPageDown, keys.HalfPageUp, keys.PageDown, keys.PageUp, keys.Select, keys.Open}

func TestRandomActions(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for iter := range 150 {
		m := New(theme.Default(true))
		ncol := r.Intn(6)
		cols := make([]Column, ncol)
		for i := range cols {
			cols[i] = Column{Title: randString(r), Max: r.Intn(3) * r.Intn(20)}
		}
		m.SetColumns(cols)
		m.SetEmptyText(randString(r))
		w, h := r.Intn(201), r.Intn(61)
		m.SetSize(w, h)
		for step := range 40 {
			ctx := fmt.Sprintf("iter %d step %d", iter, step)
			switch r.Intn(12) {
			case 0:
				m.SetRows(randRows(r, ncol))
			case 1:
				m.SetFilter([]string{"", "a", "A", "日", "e", "x", "zzz", hostile}[r.Intn(8)])
			case 2:
				w, h = r.Intn(201), r.Intn(61)
				m.SetSize(w, h)
			case 3:
				m.SetLoading(r.Intn(2) == 0)
			case 4:
				m.SetFocused(r.Intn(2) == 0)
			case 5:
				m.SetMarked(fmt.Sprint(r.Intn(40)))
			case 6:
				m.Click(r.Intn(h + 2))
			case 7:
				m.Scroll(r.Intn(21) - 10)
			case 8:
				m.SelectID(fmt.Sprint(r.Intn(40)))
			case 9:
				m.ClearSelection()
			default:
				m.Handle(fuzzActions[r.Intn(len(fuzzActions))])
			}
			checkGeometry(t, ctx, m.View(), w, h)
			n := m.Len()
			if n == 0 {
				if _, ok := m.Cursor(); ok || m.Selected() != nil || m.HasSelection() {
					t.Fatalf("%s: empty table has a cursor or a selection", ctx)
				}
				continue
			}
			if m.cursor < 0 || m.cursor >= n || m.anchor >= n {
				t.Fatalf("%s: cursor %d anchor %d n %d", ctx, m.cursor, m.anchor, n)
			}
			if dh := max(h-1, 0); dh > 0 && (m.cursor < m.top || m.cursor >= m.top+dh) {
				t.Fatalf("%s: cursor %d outside the view at %d with %d rows", ctx, m.cursor, m.top, dh)
			}
			c, _ := m.Cursor()
			found := false
			for _, s := range m.Selected() {
				found = found || s.ID == c.ID
			}
			if !found {
				t.Fatalf("%s: the cursor row is not in Selected", ctx)
			}
		}
	}
}

func TestMarkGutterHidesNothing(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "", Max: 1}, {Title: "BRANCH"}})
	m.SetSize(30, 4)
	m.SetRows([]Row{{ID: "main", Cells: []string{"*", "main"}}, {ID: "dev", Cells: []string{"", "dev"}}})
	m.SetMarked("main")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if !strings.HasPrefix(lines[1], "> *  main") {
		t.Errorf("marked row: %q", lines[1])
	}
	for _, i := range []int{0, 2} {
		if !strings.HasPrefix(lines[i], "  ") || strings.Contains(lines[i], ">") {
			t.Errorf("line %d must have a blank gutter: %q", i, lines[i])
		}
	}
	wide := New(theme.Default(true))
	wide.SetColumns([]Column{{Title: "TAG"}})
	wide.SetSize(10, 2)
	wide.SetRows([]Row{{ID: "a", Cells: []string{"日本"}}})
	wide.SetMarked("a")
	if got := strings.Split(ansi.Strip(wide.View()), "\n")[1]; !strings.HasPrefix(got, "> 日本") {
		t.Errorf("wide cell: %q", got)
	}
}

func TestMarkedRowKeepsMarkedStyle(t *testing.T) {
	th := theme.Default(true)
	m := New(th)
	m.SetColumns([]Column{{Title: "A"}})
	m.SetSize(10, 3)
	m.SetRows([]Row{{ID: "first", Cells: []string{"y"}}, {ID: "a", Cells: []string{"x"}}})
	plain := strings.Split(m.View(), "\n")[2]
	m.SetMarked("a")
	marked := strings.Split(m.View(), "\n")[2]
	if !strings.Contains(marked, th.Pane(th.Marked).Render("x")) || strings.Contains(plain, th.Pane(th.Marked).Render("x")) {
		t.Errorf("marked style: %q", marked)
	}
	if !strings.Contains(marked, th.Pane(th.Marked).Render("> ")) {
		t.Errorf("mark sign style: %q", marked)
	}
}

func TestLoadingShowsAtTheRightEndOfTheHeader(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "HASH"}, {Title: "SUBJECT"}})
	for _, w := range []int{20, 40, 80} {
		m.SetSize(w, 3)
		m.SetRows([]Row{{ID: "a", Cells: []string{"a1b2c3d", strings.Repeat("long subject ", 10)}}})
		m.SetLoading(true)
		head := strings.Split(ansi.Strip(m.View()), "\n")[0]
		if !strings.HasSuffix(head, " (loading)") {
			t.Errorf("width %d: %q", w, head)
		}
		if !strings.HasPrefix(head, "  HASH") {
			t.Errorf("width %d: the title must stay: %q", w, head)
		}
	}
}

func TestPageKeysMoveTheViewWithTheCursor(t *testing.T) {
	m := simpleTable(30, 11, 100)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	row := m.cursor - m.top
	for _, a := range []keys.Action{keys.PageDown, keys.HalfPageDown, keys.PageDown, keys.HalfPageUp, keys.PageUp} {
		m.Handle(a)
		if got := m.cursor - m.top; got != row {
			t.Fatalf("%s: the cursor moved from screen row %d to %d", a, row, got)
		}
	}
	m.Handle(keys.PageDown)
	if m.cursor != 3+10-5+10+5 && m.top == 0 {
		t.Errorf("the view did not move: cursor %d top %d", m.cursor, m.top)
	}
	m.Handle(keys.Bottom)
	m.Handle(keys.PageDown)
	if m.cursor != 99 || m.top != 100-10 {
		t.Errorf("at the end: cursor %d top %d", m.cursor, m.top)
	}
}

func TestSelectWithoutRows(t *testing.T) {
	m := simpleTable(30, 6, 3)
	m.SetFilter("zzz")
	if m.Handle(keys.Select) || m.HasSelection() {
		t.Error("Select must return false when no row shows")
	}
	m.SetFilter("")
	if !m.Handle(keys.Select) || !m.HasSelection() {
		t.Error("Select must work with rows")
	}
}

func TestFilterCaseRule(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "A"}})
	m.SetSize(20, 6)
	m.SetRows([]Row{{ID: "1", Cells: []string{"École"}}, {ID: "2", Cells: []string{"école"}}, {ID: "3", Cells: []string{"x"}}})
	m.SetFilter("école")
	if m.Len() != 2 {
		t.Errorf("lower case filter: %d rows", m.Len())
	}
	m.SetFilter("École")
	if m.Len() != 1 {
		t.Errorf("upper case filter: %d rows", m.Len())
	}
}

func TestSetTheme(t *testing.T) {
	m := simpleTable(20, 4, 2)
	dark := m.View()
	m.SetTheme(theme.Default(false))
	if m.View() == dark {
		t.Error("the new theme must change the styles")
	}
}
