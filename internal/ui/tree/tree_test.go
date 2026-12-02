package tree

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func items(spec ...string) []Item {
	out := make([]Item, len(spec))
	for i, s := range spec {
		out[i] = Item{Path: s}
		if p, st, ok := strings.Cut(s, ":"); ok {
			out[i] = Item{Path: p, Status: st[0]}
		}
	}
	return out
}

func newModel(w, h int, spec ...string) *Model {
	m := New(theme.Default(true))
	m.SetSize(w, h)
	m.SetItems(items(spec...))
	return m
}

func view(t *testing.T, m *Model) string {
	t.Helper()
	v := m.View()
	if m.height == 0 {
		if v != "" {
			t.Fatalf("height 0: want empty view, got %q", v)
		}
		return ""
	}
	lines := strings.Split(v, "\n")
	if len(lines) != m.height {
		t.Fatalf("want %d lines, got %d:\n%s", m.height, len(lines), v)
	}
	for i, l := range lines {
		if w := text.Width(l); w != m.width {
			t.Fatalf("line %d: want width %d, got %d: %q", i, m.width, w, ansi.Strip(l))
		}
	}
	return ansi.Strip(v)
}

func rowsOf(t *testing.T, m *Model) []string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(view(t, m), "\n")[1:] {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

func cursorPath(m *Model) string {
	p, _, _ := m.CursorPath()
	return p
}

func bigItems() []Item {
	return items(
		".github/workflows/ci.yml:M",
		"cmd/g9t/main.go:M",
		"cmd/g9t/flags.go:A",
		"internal/ui/tree/tree.go:A",
		"internal/ui/tree/tree_test.go:A",
		"internal/ui/text/text.go:M",
		"internal/git/diff/parse.go:R",
		"internal/git/diff/parse_test.go:C",
		"internal/git/exec.go:D",
		"docs/guide/intro/index.md:T",
		"docs/guide/intro/Setup.md:U",
		"docs/README.md:M",
		"README.md:M",
		"go.mod:M",
		"go.sum:M",
		"scripts/release.sh:?",
		"scripts/deploy/prod/run.sh:A",
		"assets/日本語/ファイル.txt:A",
		"a b/with space.txt:M",
		"Makefile",
		"internal/very/long/directory/name/that/goes/on/and/on/a_really_long_file_name_with_tail.go:M",
		"zeta/one.txt:M",
		"zeta/Two.txt:D",
		"alpha.txt:A",
		"Beta.txt:M",
	)
}

func bigModel(w, h int) *Model {
	m := New(theme.Default(true))
	m.SetSize(w, h)
	m.SetTitle("Unstaged")
	m.SetItems(bigItems())
	return m
}

func TestGolden(t *testing.T) {
	sizes := [][2]int{{40, 24}, {30, 10}}
	cases := map[string]func(w, h int) *Model{
		"tree": func(w, h int) *Model { return bigModel(w, h) },
		"closed": func(w, h int) *Model {
			m := bigModel(w, h)
			m.closed["docs/guide/intro"] = true
			m.closed["internal/ui/tree"] = true
			m.flatten()
			return m
		},
		"filter": func(w, h int) *Model {
			m := bigModel(w, h)
			m.SetFilter("ui/t")
			return m
		},
		"empty": func(w, h int) *Model {
			m := New(theme.Default(true))
			m.SetSize(w, h)
			m.SetTitle("Preview")
			m.SetEmptyText("No files")
			return m
		},
		"loading": func(w, h int) *Model {
			m := bigModel(w, h)
			m.SetTitle("Commit a1b2c3d")
			m.SetLoading(true)
			return m
		},
	}
	for name, mk := range cases {
		for _, s := range sizes {
			t.Run(fmt.Sprintf("%s_%dx%d", name, s[0], s[1]), func(t *testing.T) {
				m := mk(s[0], s[1])
				testutil.Golden(t, fmt.Sprintf("%s_%dx%d", name, s[0], s[1]), view(t, m)+"\n")
			})
		}
	}
}

func TestMergeRule(t *testing.T) {
	cases := []struct {
		name  string
		spec  []string
		wantD []string
	}{
		{"one child dir", []string{"a/b/f.txt"}, []string{" ▾ a/b", " │ f.txt"}},
		{"child dir plus file", []string{"a/b/f.txt", "a/g.txt"}, []string{" ▾ a", " │ ▾ b", " │ │ f.txt", " │ g.txt"}},
		{"chain of three", []string{"a/b/c/f.txt"}, []string{" ▾ a/b/c", " │ f.txt"}},
		{"top level file", []string{"x.txt", "a/b/f.txt"}, []string{" ▾ a/b", " │ f.txt", " x.txt"}},
		{"two child dirs", []string{"a/b/f.txt", "a/c/g.txt"}, []string{" ▾ a", " │ ▾ b", " │ │ f.txt", " │ ▾ c", " │ │ g.txt"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newModel(30, 12, c.spec...)
			got := rowsOf(t, m)[:len(c.wantD)]
			if !slices.Equal(got, c.wantD) {
				t.Fatalf("want %q got %q", c.wantD, got)
			}
		})
	}
}

func TestSortOrder(t *testing.T) {
	m := newModel(30, 12, "b.txt", "A.txt", "Zdir/x", "adir/y", "Bdir/z", "a.txt", "c.txt")
	want := []string{"▾ adir", "▾ Bdir", "▾ Zdir", "A.txt", "a.txt", "b.txt", "c.txt"}
	var got []string
	for _, r := range rowsOf(t, m) {
		r = strings.TrimSpace(r)
		if r == "" || strings.HasPrefix(r, "│") {
			continue
		}
		got = append(got, r)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("want %q got %q", want, got)
	}
	if f := m.Files(); f[0] != "adir/y" || f[len(f)-1] != "c.txt" {
		t.Fatalf("bad Files order: %q", f)
	}
}

func TestSetItemsKeepsState(t *testing.T) {
	m := newModel(30, 12, "a/x.txt", "a/y.txt", "b/z.txt", "b/w.txt", "c/q.txt", "c/r.txt")
	m.cursor = m.indexOf(&rowKey{"b", true})
	m.Handle(keys.ToggleDirectory)
	m.cursor = m.indexOf(&rowKey{"c", true})
	m.Handle(keys.ToggleDirectory)
	m.cursor = m.indexOf(&rowKey{"a/y.txt", false})
	m.SetItems(items("a/x.txt", "a/y.txt", "a/n.txt", "b/z.txt", "b/w.txt"))
	if !m.closed["b"] || m.closed["c"] {
		t.Fatalf("closed state wrong: %v", m.closed)
	}
	if p := cursorPath(m); p != "a/y.txt" {
		t.Fatalf("cursor lost: %q", p)
	}
	// cursor path gone: falls to the current file
	m.SetCurrent("a/n.txt")
	m.SetItems(items("a/x.txt", "a/n.txt", "b/z.txt"))
	if p := cursorPath(m); p != "a/n.txt" {
		t.Fatalf("want current file, got %q", p)
	}
	// no current: first file
	m.SetCurrent("")
	m.cursor = 0
	m.SetItems(items("k/b.txt", "k/a.txt"))
	if p := cursorPath(m); p != "k/a.txt" {
		t.Fatalf("want first file, got %q", p)
	}
}

func TestSetItemsSameItemsNoChange(t *testing.T) {
	m := bigModel(40, 12)
	m.Handle(keys.Bottom)
	m.Handle(keys.Select)
	m.Handle(keys.Up)
	before := m.View()
	cur, off, anchor := m.cursor, m.offset, m.anchor
	root := m.root
	m.SetItems(bigItems())
	if m.root != root || m.View() != before || m.cursor != cur || m.offset != off || m.anchor != anchor || !m.hasAnchor {
		t.Fatal("same items changed the model")
	}
}

func TestSetCurrent(t *testing.T) {
	spec := []string{"a/b/x.txt", "a/b/y.txt", "a/z.txt", "c/f.txt"}
	m := newModel(30, 12, spec...)
	m.closed["a/b"] = true
	m.flatten()
	m.SetFocused(true)
	m.SetCurrent("a/b/y.txt")
	if !m.closed["a/b"] {
		t.Fatal("focused: directory opened")
	}
	if m.Current() != "a/b/y.txt" {
		t.Fatal("current not set")
	}
	m.SetFocused(false)
	m.SetCurrent("a/b/y.txt")
	if m.closed["a/b"] {
		t.Fatal("unfocused: directory still closed")
	}
	if p := cursorPath(m); p != "a/b/y.txt" {
		t.Fatalf("cursor at %q", p)
	}
	m.SetCurrent("")
	if m.Current() != "" {
		t.Fatal("current not removed")
	}
	view(t, m)
}

func TestStep(t *testing.T) {
	m := newModel(30, 12, "a/b/x.txt", "a/b/y.txt", "c.txt")
	m.closed["a/b"] = true
	m.flatten()
	if p, ok := m.Step(-1); !ok || p != "c.txt" {
		t.Fatalf("no current, -1: %q %v", p, ok)
	}
	m.SetCurrent("")
	if p, ok := m.Step(1); !ok || p != "a/b/x.txt" {
		t.Fatalf("no current, +1: %q %v", p, ok)
	}
	if p, ok := m.Step(1); !ok || p != "a/b/y.txt" {
		t.Fatalf("got %q %v", p, ok)
	}
	if p, ok := m.Step(1); !ok || p != "c.txt" {
		t.Fatalf("got %q %v", p, ok)
	}
	if p, ok := m.Step(1); ok || p != "" {
		t.Fatalf("edge: %q %v", p, ok)
	}
	if m.Current() != "c.txt" {
		t.Fatal("current changed at edge")
	}
	m.Step(-1)
	if p, ok := m.Step(-1); !ok || p != "a/b/x.txt" {
		t.Fatalf("got %q %v", p, ok)
	}
	if m.closed["a/b"] {
		t.Fatal("step did not open parent")
	}
	if _, ok := m.Step(-1); ok {
		t.Fatal("edge expected")
	}
	if _, ok := New(theme.Default(true)).Step(1); ok {
		t.Fatal("empty tree step")
	}
}

func TestOpen(t *testing.T) {
	m := newModel(30, 12, "a/x.txt", "a/y.txt", "z.txt")
	if p, f := m.Open(); !f || p != "a/x.txt" {
		t.Fatalf("on first file: %q %v", p, f)
	}
	m.Handle(keys.Top)
	if p, f := m.Open(); f || p != "" || !m.closed["a"] {
		t.Fatalf("on directory: %q %v closed=%v", p, f, m.closed)
	}
	if got := rowsOf(t, m); got[0] != " ▸ a" {
		t.Fatalf("got %q", got)
	}
	m.Open()
	if m.closed["a"] {
		t.Fatal("not reopened")
	}
	if p, f := New(theme.Default(true)).Open(); f || p != "" {
		t.Fatal("empty tree")
	}
}

func TestCollapseOrParent(t *testing.T) {
	m := newModel(30, 12, "a/b/c/x.txt", "a/b/y.txt", "a/z.txt", "top.txt", "q/r/s/f.txt", "q/r/s/g.txt")
	// rows: a, b, c, x, y, z, q/r/s, f, g, top
	m.cursor = m.indexOf(&rowKey{"a/b/c", true})
	m.Handle(keys.CollapseOrParent)
	if !m.closed["a/b/c"] || cursorPath(m) != "a/b/c" {
		t.Fatalf("open dir not closed: %v", m.closed)
	}
	m.Handle(keys.CollapseOrParent)
	if p := cursorPath(m); p != "a/b" {
		t.Fatalf("closed dir: want parent a/b, got %q", p)
	}
	m.cursor = m.indexOf(&rowKey{"a/z.txt", false})
	m.Handle(keys.CollapseOrParent)
	if p := cursorPath(m); p != "a" {
		t.Fatalf("file: want a, got %q", p)
	}
	m.Handle(keys.CollapseOrParent) // open top-level dir: closes
	m.Handle(keys.CollapseOrParent) // closed top-level: nothing
	if p := cursorPath(m); p != "a" || !m.closed["a"] {
		t.Fatalf("top level: %q", p)
	}
	m.cursor = m.indexOf(&rowKey{"top.txt", false})
	if !m.Handle(keys.CollapseOrParent) || cursorPath(m) != "top.txt" {
		t.Fatal("top-level file moved")
	}
	m.cursor = m.indexOf(&rowKey{"q/r/s/f.txt", false})
	m.Handle(keys.CollapseOrParent)
	if p := cursorPath(m); p != "q/r/s" {
		t.Fatalf("merged parent: %q", p)
	}
}

func TestToggleDirectory(t *testing.T) {
	m := newModel(30, 12, "a/x.txt", "a/y.txt", "z.txt")
	m.Handle(keys.Top)
	m.Handle(keys.ToggleDirectory)
	if got := rowsOf(t, m); got[0] != " ▸ a" || got[1] != " z.txt" {
		t.Fatalf("got %q", got)
	}
	m.Handle(keys.ToggleDirectory)
	if m.closed["a"] {
		t.Fatal("not open")
	}
	m.Handle(keys.Down)
	m.Handle(keys.ToggleDirectory)
	if len(m.closed) != 0 {
		t.Fatal("toggle on file changed state")
	}
	if m.Handle(keys.Quit) {
		t.Fatal("unknown action handled")
	}
}

func TestMotion(t *testing.T) {
	var spec []string
	for i := range 20 {
		spec = append(spec, fmt.Sprintf("f%02d.txt", i))
	}
	m := newModel(20, 11, spec...) // 10 body rows
	m.Handle(keys.PageDown)
	if m.cursor != 10 {
		t.Fatalf("page down: %d", m.cursor)
	}
	m.Handle(keys.HalfPageUp)
	if m.cursor != 5 {
		t.Fatalf("half up: %d", m.cursor)
	}
	m.Handle(keys.Bottom)
	if m.cursor != 19 || m.offset != 10 {
		t.Fatalf("bottom: %d %d", m.cursor, m.offset)
	}
	m.Handle(keys.Down)
	if m.cursor != 19 {
		t.Fatal("down past end")
	}
	m.Handle(keys.Top)
	m.Handle(keys.Up)
	if m.cursor != 0 || m.offset != 0 {
		t.Fatal("top")
	}
	m.Handle(keys.HalfPageDown)
	m.Handle(keys.PageUp)
	if m.cursor != 0 {
		t.Fatalf("page up: %d", m.cursor)
	}
}

func TestSelection(t *testing.T) {
	m := newModel(30, 12, "a/x.txt", "a/y.txt", "b/z.txt", "w.txt")
	// rows: a, x, y, b, z, w
	m.Handle(keys.Top)
	if got := m.Selected(); !slices.Equal(got, []string{"a/x.txt", "a/y.txt"}) {
		t.Fatalf("cursor dir: %q", got)
	}
	if m.HasSelection() {
		t.Fatal("selection before Select")
	}
	m.Handle(keys.Select)
	if !m.HasSelection() {
		t.Fatal("no selection")
	}
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	want := []string{"a/x.txt", "a/y.txt", "b/z.txt"}
	if got := m.Selected(); !slices.Equal(got, want) {
		t.Fatalf("range: %q", got)
	}
	view(t, m)
	if !m.ClearSelection() || m.HasSelection() || m.ClearSelection() {
		t.Fatal("clear")
	}
	m.Handle(keys.Top)
	m.Handle(keys.Select)
	m.Handle(keys.Select)
	if m.HasSelection() {
		t.Fatal("Select twice must stop")
	}
	m.Handle(keys.Select)
	m.SetItems(items("w.txt"))
	if m.HasSelection() {
		t.Fatal("anchor row gone must clear selection")
	}
}

func TestFilter(t *testing.T) {
	m := newModel(30, 12, "src/Foo/a.go", "src/foo/b.go", "docs/c.md", "d.go")
	m.closed["src/Foo"] = true
	m.flatten()
	m.SetFilter("foo")
	if m.Len() != 2 || m.Filter() != "foo" {
		t.Fatalf("lower filter: %d", m.Len())
	}
	if got := rowsOf(t, m)[:6]; !slices.Equal(got, []string{" ▾ src", " │ ▾ Foo", " │ │ a.go", " │ ▾ foo", " │ │ b.go", ""}) {
		t.Fatalf("got %q", got)
	}
	m.SetFilter("Foo")
	if m.Len() != 1 || m.Files()[0] != "src/Foo/a.go" {
		t.Fatalf("upper filter: %q", m.Files())
	}
	m.SetFilter("GO")
	if m.Len() != 0 {
		t.Fatal("upper case must match exactly")
	}
	if got := rowsOf(t, m); got[0] != "No matches" {
		t.Fatalf("got %q", got)
	}
	m.SetFilter("")
	if m.Len() != 4 || !m.closed["src/Foo"] {
		t.Fatalf("closed state lost: %v", m.closed)
	}
	if got := rowsOf(t, m); !slices.Contains(got, " │ ▸ Foo") {
		t.Fatalf("closed dir not shown closed: %q", got)
	}
}

func TestFilesFirstLen(t *testing.T) {
	m := New(theme.Default(true))
	if _, ok := m.First(); ok || m.Len() != 0 || len(m.Files()) != 0 {
		t.Fatal("empty")
	}
	m.SetItems(items("z.txt", "d/b.txt", "d/a.txt", "e/f/g.txt"))
	want := []string{"d/a.txt", "d/b.txt", "e/f/g.txt", "z.txt"}
	if f := m.Files(); !slices.Equal(f, want) {
		t.Fatalf("files %q", f)
	}
	if p, ok := m.First(); !ok || p != "d/a.txt" || m.Len() != 4 {
		t.Fatal("first/len")
	}
	m.Files()[0] = "x"
	if m.Files()[0] != "d/a.txt" {
		t.Fatal("Files returns internal slice")
	}
}

func TestClickScroll(t *testing.T) {
	var spec []string
	for i := range 30 {
		spec = append(spec, fmt.Sprintf("f%02d.txt", i))
	}
	m := newModel(20, 6, spec...) // 5 body rows
	if m.Click(0) || m.Click(6) {
		t.Fatal("click outside rows")
	}
	if !m.Click(3) || cursorPath(m) != "f02.txt" {
		t.Fatalf("click: %q", cursorPath(m))
	}
	m.Scroll(10)
	if m.offset != 10 || m.cursor != 10 {
		t.Fatalf("scroll: off=%d cur=%d", m.offset, m.cursor)
	}
	if !m.Click(1) || cursorPath(m) != "f10.txt" {
		t.Fatalf("click after scroll: %q", cursorPath(m))
	}
	m.Scroll(1000)
	if m.offset != 25 {
		t.Fatalf("scroll clamp: %d", m.offset)
	}
	m.Scroll(-1000)
	if m.offset != 0 {
		t.Fatalf("scroll clamp: %d", m.offset)
	}
	small := newModel(20, 6, "a.txt")
	if small.Click(2) {
		t.Fatal("click below last row")
	}
	view(t, m)
}

func TestWideAndControl(t *testing.T) {
	m := newModel(20, 6, "日本語/ファイル.txt:M", "tab\tname\n.txt:A", "emoji😀😀😀😀😀😀😀😀.txt:D")
	rows := rowsOf(t, m)
	if rows[0] != " ▾ 日本語" {
		t.Fatalf("got %q", rows[0])
	}
	if !strings.Contains(strings.Join(rows, "\n"), "tab name .txt") {
		t.Fatalf("control chars: %q", rows)
	}
	if !strings.HasSuffix(rows[1], " M") {
		t.Fatalf("status lost: %q", rows)
	}
	if p, _, _ := m.CursorPath(); p != "日本語/ファイル.txt" {
		t.Fatalf("path: %q", p)
	}
	if m.Files()[2] != "tab\tname\n.txt" {
		t.Fatalf("real path changed: %q", m.Files())
	}
	for w := 1; w < 14; w++ {
		m.SetSize(w, 7)
		view(t, m)
	}
}

func TestStatusLetterAndCut(t *testing.T) {
	m := newModel(16, 4, "a_very_long_file_name.go:M", "short:D")
	rows := rowsOf(t, m)
	if !strings.HasSuffix(rows[0], "… M") {
		t.Fatalf("cut: %q", rows[0])
	}
	if text.Width(rows[0]) != 16 || !strings.HasSuffix(rows[1], " D") {
		t.Fatalf("letter: %q", rows)
	}
	n := newModel(10, 3, "plain")
	if rows := rowsOf(t, n); rows[0] != " plain" {
		t.Fatalf("status 0: %q", rows)
	}
}

func TestSmallSizes(t *testing.T) {
	for _, s := range [][2]int{{0, 0}, {1, 1}, {3, 2}, {0, 3}, {3, 0}, {1, 5}, {2, 5}} {
		for _, spec := range [][]string{nil, {"a/b/c.txt:M", "d.txt:A", "日本.txt:D"}} {
			m := newModel(s[0], s[1], spec...)
			m.SetTitle("Unstaged")
			m.SetLoading(true)
			m.SetFocused(true)
			view(t, m)
			m.Handle(keys.Select)
			m.Handle(keys.Bottom)
			m.Handle(keys.PageDown)
			m.Scroll(3)
			m.Click(1)
			m.Selected()
			view(t, m)
		}
	}
	m := newModel(3, 2, "abc.txt:M")
	if got := strings.Split(view(t, m), "\n"); len(got) != 2 {
		t.Fatalf("3x2: %q", got)
	}
	m.SetSize(-4, -2)
	if m.View() != "" {
		t.Fatal("negative size")
	}
}

func TestCursorVisible(t *testing.T) {
	var spec []string
	for i := range 40 {
		spec = append(spec, fmt.Sprintf("d%02d/f.txt", i))
	}
	m := newModel(20, 8, spec...)
	m.Handle(keys.Bottom)
	if !strings.Contains(view(t, m), "f.txt") {
		t.Fatal("cursor row not shown")
	}
	m.SetSize(20, 3)
	if m.cursor < m.offset || m.cursor >= m.offset+2 {
		t.Fatalf("cursor outside view: %d %d", m.cursor, m.offset)
	}
}

func TestSpeedBuildAndView(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector slows the code")
	}
	var its []Item
	for d := range 2000 {
		for f := range 10 {
			its = append(its, Item{Path: fmt.Sprintf("pkg%d/sub%d/dir%04d/file%02d.go", d%7, d%13, d, f), Status: 'M'})
		}
	}
	m := New(theme.Default(true))
	m.SetSize(40, 50)
	buildLimit, viewLimit := testutil.SpeedLimit(200*time.Millisecond), testutil.SpeedLimit(5*time.Millisecond)
	build := testutil.Best(3, buildLimit, func() time.Duration {
		start := time.Now()
		m.SetItems(its)
		return time.Since(start)
	})
	m.View()
	var views []time.Duration
	for range 21 {
		start := time.Now()
		m.View()
		views = append(views, time.Since(start))
	}
	viewT := testutil.Median(views)
	t.Logf("SetItems 20000 files: %v (limit %v); View 40x50: median %v (limit %v)", build, buildLimit, viewT, viewLimit)
	if build > buildLimit {
		t.Errorf("build too slow: %v", build)
	}
	if viewT > viewLimit {
		t.Errorf("view too slow: %v", viewT)
	}
	m.Handle(keys.Bottom)
	start := time.Now()
	m.View()
	t.Logf("View at bottom: %v", time.Since(start))
}

func TestGuidesMarkerAndCopiedPaths(t *testing.T) {
	m := newModel(30, 8, "a/b/f.txt:M", "a/b/g.txt:A", "a/h.txt:M", "z.txt:?")
	m.SetTitle("Unstaged")
	m.SetCurrent("a/b/g.txt")
	rows := rowsOf(t, m)
	want := []string{" ▾ a", " │ ▾ b", " │ │ f.txt", "▎│ │ g.txt"}
	for i, w := range want {
		if !strings.HasPrefix(rows[i], w) {
			t.Errorf("row %d: want prefix %q, got %q", i, w, rows[i])
		}
	}
	if !strings.HasPrefix(strings.Split(view(t, m), "\n")[0], " Unstaged ─") {
		t.Errorf("title: %q", view(t, m))
	}
	m.Handle(keys.Select)
	m.Handle(keys.Bottom)
	for _, p := range m.Selected() {
		if strings.ContainsAny(p, "│▾▸▎") {
			t.Errorf("path with a drawing character: %q", p)
		}
	}
	if p, _, _ := m.CursorPath(); strings.ContainsAny(p, "│▾▸▎") {
		t.Errorf("cursor path: %q", p)
	}
}

func TestStatusStyles(t *testing.T) {
	th := theme.Default(true)
	seen := map[string]byte{}
	for _, s := range []byte{'A', 'M', 'D', 'R', '?', 'U'} {
		k := statusStyle(th, s).Render("x")
		if prev, dup := seen[k]; dup {
			t.Errorf("status %c and %c share a style", prev, s)
		}
		seen[k] = s
	}
}

func TestForcedStyleLeavesNoHole(t *testing.T) {
	for _, dark := range []bool{true, false} {
		m := New(theme.New("github", dark, colorprofile.TrueColor))
		m.SetSize(30, 12)
		m.SetItems(items("a/b.go:M", "a/c.go", "d.go:A"))
		m.SetCurrent("d.go")
		for _, focused := range []bool{true, false} {
			m.SetFocused(focused)
			if bad := themetest.Unpainted(m.View()); len(bad) != 0 {
				t.Errorf("dark=%v focused=%v: unpainted cells:\n%s", dark, focused, strings.Join(bad, "\n"))
			}
		}
	}
}
