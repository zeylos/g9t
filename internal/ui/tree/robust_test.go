package tree

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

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
	if !utf8.ValidString(v) {
		t.Fatalf("%s: invalid UTF-8: %q", ctx, v)
	}
	onlyStyles(t, ctx, v)
}

func hostileTree() *Model {
	m := New(theme.Default(true))
	m.SetTitle("Title\t" + hostile)
	m.SetEmptyText(hostile)
	m.SetItems([]Item{
		{Path: "dir/sub/file.go", Status: 'M'},
		{Path: "dir/x.go", Status: 'A'},
		{Path: "日本語/ファイル.txt", Status: 'D'},
		{Path: "a\tb/n\nl.go", Status: 'M'},
		{Path: hostile + "/" + hostile, Status: 'U'},
		{Path: "emoji😀😀/👨‍👩‍👧❤️❤️🇫🇷🇩🇪.go", Status: '?'},
		{Path: "\xff\xfe/\x7f.txt"},
		{Path: "top.go", Status: 'R'},
	})
	return m
}

func TestControlCharactersNeverReachTheTerminal(t *testing.T) {
	m := hostileTree()
	m.SetSize(60, 12)
	m.SetLoading(true)
	onlyStyles(t, "rows", m.View())
	m.SetFilter(hostile)
	onlyStyles(t, "filter", m.View())
	if strings.ContainsAny(m.Filter(), "\x1b\x07\x08") {
		t.Errorf("filter keeps a control character: %q", m.Filter())
	}
	m.SetItems(nil)
	m.SetFilter("")
	onlyStyles(t, "empty text", m.View())
	if !strings.Contains(ansi.Strip(m.View()), "?]52;c;QQ==") {
		t.Errorf("empty text: %q", ansi.Strip(m.View()))
	}
}

func TestPathsAreReturnedRaw(t *testing.T) {
	m := hostileTree()
	m.SetSize(60, 12)
	if !slices.Contains(m.Files(), hostile+"/"+hostile) {
		t.Errorf("path changed: %q", m.Files())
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
		m := hostileTree()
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

func TestCutInsidePrefixKeepsValidText(t *testing.T) {
	for w := 1; w < 14; w++ {
		m := New(theme.Default(true))
		m.SetSize(w, 6)
		m.SetItems([]Item{{Path: "dir/sub/file.go", Status: 'M'}, {Path: "dir/x.go", Status: 'M'}})
		checkGeometry(t, fmt.Sprint("width ", w), m.View(), w, 6)
		for i, l := range strings.Split(m.View(), "\n") {
			if plain := ansi.Strip(l); !utf8.ValidString(plain) || strings.Contains(plain, "\ufffd") {
				t.Errorf("width %d line %d: %q", w, i, plain)
			}
			if strings.Contains(l, "\x1b[m\xe2") || strings.Contains(l, "\xe2\x1b") || strings.Contains(l, "\xe2\x80\x1b") {
				t.Errorf("width %d line %d: a style splits a character: %q", w, i, l)
			}
		}
	}
}

func TestDuplicatePaths(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(40, 10)
	m.SetItems([]Item{{Path: "a.go", Status: 'M'}, {Path: "a.go", Status: 'U'}, {Path: "b.go", Status: 'A'}, {Path: "b.go", Status: 'D'}, {Path: "c.go"}})
	if got := m.Files(); !slices.Equal(got, []string{"a.go", "b.go", "c.go"}) {
		t.Fatalf("files: %q", got)
	}
	rows := rowsOf(t, m)
	if !strings.HasSuffix(rows[0], " U") || !strings.HasSuffix(rows[1], " A") || rows[2] != " c.go" {
		t.Errorf("rows: %q", rows[:4])
	}
	var seq []string
	for range 4 {
		p, ok := m.Step(1)
		seq = append(seq, fmt.Sprintf("%s %v", p, ok))
	}
	if want := []string{"a.go true", "b.go true", "c.go true", " false"}; !slices.Equal(seq, want) {
		t.Errorf("Step: %q", seq)
	}
}

func TestClosedStateFollowsAMergedChain(t *testing.T) {
	m := newModel(40, 10, "a/b/f.go:M", "a/g.go:A")
	m.Handle(keys.Top)
	m.Handle(keys.ToggleDirectory)
	if !m.closed["a"] {
		t.Fatalf("closed: %v", m.closed)
	}
	m.SetItems(items("a/b/f.go:M"))
	if got := rowsOf(t, m); got[0] != " ▸ a/b" || got[1] != "" {
		t.Errorf("the merged directory must stay closed: %q", got[:3])
	}
	m.SetItems(items("a/b/f.go:M", "a/g.go:A"))
	if got := rowsOf(t, m); got[0] != " ▾ a" {
		t.Errorf("split: %q", got[:4])
	}
}

func TestStepMovesTheCursorWithFocus(t *testing.T) {
	m := newModel(40, 10, "a/x.go", "b/y.go", "z.go")
	m.Handle(keys.Top)
	m.Handle(keys.ToggleDirectory)
	m.SetFocused(true)
	for _, want := range []string{"a/x.go", "b/y.go", "z.go"} {
		p, ok := m.Step(1)
		if !ok || p != want {
			t.Fatalf("Step: %q %v, want %q", p, ok, want)
		}
		if got := cursorPath(m); got != want {
			t.Errorf("the cursor is on %q, want %q", got, want)
		}
	}
	if m.closed["a"] {
		t.Error("the parent of the first file must open")
	}
	m.SetCurrent("b/y.go")
	if got := cursorPath(m); got != "z.go" {
		t.Errorf("SetCurrent with focus must keep the cursor: %q", got)
	}
}

func TestEmptyText(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(20, 4)
	m.SetTitle("T")
	if got := rowsOf(t, m); got[0] != "" {
		t.Errorf("default: %q", got)
	}
	m.SetEmptyText("No files")
	if got := rowsOf(t, m); got[0] != "No files" {
		t.Errorf("text: %q", got)
	}
	m.SetItems(items("a.go"))
	m.SetFilter("zzz")
	if got := rowsOf(t, m); got[0] != "No matches" {
		t.Errorf("filter: %q", got)
	}
}

func TestLoadingShowsAtTheRightEndOfTheTitle(t *testing.T) {
	for _, w := range []int{20, 30, 80} {
		m := New(theme.Default(true))
		m.SetSize(w, 3)
		m.SetTitle(strings.Repeat("Long title ", 10))
		m.SetLoading(true)
		if head := strings.Split(view(t, m), "\n")[0]; !strings.HasSuffix(head, " (loading)") || !strings.HasPrefix(head, " Long") {
			t.Errorf("width %d: %q", w, head)
		}
	}
}

func TestPageKeysMoveTheViewWithTheCursor(t *testing.T) {
	spec := make([]string, 100)
	for i := range spec {
		spec[i] = fmt.Sprintf("f%03d.go", i)
	}
	m := newModel(30, 11, spec...)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	row := m.cursor - m.offset
	for _, a := range []keys.Action{keys.PageDown, keys.HalfPageDown, keys.PageDown, keys.HalfPageUp, keys.PageUp} {
		m.Handle(a)
		if got := m.cursor - m.offset; got != row {
			t.Fatalf("%s: the cursor moved from screen row %d to %d", a, row, got)
		}
	}
	m.Handle(keys.Bottom)
	m.Handle(keys.PageDown)
	if m.cursor != 99 || m.offset != 90 {
		t.Errorf("at the end: cursor %d offset %d", m.cursor, m.offset)
	}
}

func TestSelectWithoutRows(t *testing.T) {
	m := newModel(30, 6, "a.go")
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
	m := newModel(30, 6, "École/a.go", "école/b.go", "x.go")
	m.SetFilter("école")
	if m.Len() != 2 {
		t.Errorf("lower case filter: %d files", m.Len())
	}
	m.SetFilter("École")
	if m.Len() != 1 {
		t.Errorf("upper case filter: %d files", m.Len())
	}
}

func TestSetTheme(t *testing.T) {
	m := newModel(30, 6, "a.go:M")
	dark := m.View()
	m.SetTheme(theme.Default(false))
	if m.View() == dark {
		t.Error("the new theme must change the styles")
	}
}

func randItems(r *rand.Rand) []Item {
	segs := []string{"a", "b", "c", "A", "日本", "é", "😀", "x y", "long-directory-name-here", "d\te", "n\nl", "\x1b[2J", "f.go", "B.txt"}
	out := make([]Item, r.Intn(25))
	for i := range out {
		p := make([]string, 1+r.Intn(4))
		for j := range p {
			p[j] = segs[r.Intn(len(segs))]
		}
		st := "AMDRCTU?"[r.Intn(8)]
		if r.Intn(5) == 0 {
			st = 0
		}
		out[i] = Item{Path: strings.Join(p, "/"), Status: st}
	}
	return out
}

var fuzzActions = []keys.Action{keys.Down, keys.Up, keys.Top, keys.Bottom, keys.HalfPageDown, keys.HalfPageUp, keys.PageDown, keys.PageUp, keys.Select, keys.CollapseOrParent, keys.ToggleDirectory, keys.Open}

func TestRandomActions(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for iter := range 150 {
		m := New(theme.Default(true))
		w, h := r.Intn(201), r.Intn(61)
		m.SetSize(w, h)
		m.SetTitle(randString(r))
		m.SetEmptyText(randString(r))
		for step := range 40 {
			ctx := fmt.Sprintf("iter %d step %d", iter, step)
			switch r.Intn(13) {
			case 0, 1:
				m.SetItems(randItems(r))
			case 2:
				m.SetFilter([]string{"", "a", "A", "日", "e", "zzz", "/", hostile}[r.Intn(8)])
			case 3:
				w, h = r.Intn(201), r.Intn(61)
				m.SetSize(w, h)
			case 4:
				m.SetFocused(r.Intn(2) == 0)
			case 5:
				if fs := m.Files(); len(fs) > 0 {
					m.SetCurrent(fs[r.Intn(len(fs))])
				}
			case 6:
				m.Step(r.Intn(3) - 1)
			case 7:
				m.Click(r.Intn(h + 2))
			case 8:
				m.Scroll(r.Intn(21) - 10)
			case 9:
				m.Open()
			case 10:
				m.SetLoading(r.Intn(2) == 0)
			default:
				m.Handle(fuzzActions[r.Intn(len(fuzzActions))])
			}
			checkGeometry(t, ctx, m.View(), w, h)
			n := len(m.rows)
			if n == 0 {
				if _, _, ok := m.CursorPath(); ok || m.Selected() != nil {
					t.Fatalf("%s: empty tree has a cursor", ctx)
				}
				continue
			}
			if m.cursor < 0 || m.cursor >= n {
				t.Fatalf("%s: cursor %d n %d", ctx, m.cursor, n)
			}
			if body := max(h-1, 0); body > 0 && (m.cursor < m.offset || m.cursor >= m.offset+body) {
				t.Fatalf("%s: cursor %d outside the view at %d with %d rows", ctx, m.cursor, m.offset, body)
			}
			var all []string
			m.root.walkFiles(func(f *fileNode) { all = append(all, f.path) })
			if !slices.Equal(all, m.Files()) {
				t.Fatalf("%s: Files does not list the files of the tree", ctx)
			}
			if p, isDir, _ := m.CursorPath(); !isDir && !m.HasSelection() {
				if sel := m.Selected(); len(sel) != 1 || sel[0] != p {
					t.Fatalf("%s: Selected %q, cursor %q", ctx, sel, p)
				}
			}
		}
	}
}
