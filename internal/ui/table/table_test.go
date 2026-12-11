package table

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func branchColumns() []Column {
	return []Column{
		{Title: "", Max: 1},
		{Title: "BRANCH", Max: 30},
		{Title: "UPSTREAM", Max: 30},
		{Title: "AGE", Max: 4},
		{Title: "SUBJECT"},
	}
}

func branchRows(n int) []Row {
	rows := []Row{
		{ID: "unstaged", Cells: []string{"", "Unstaged changes", "", "", ""}, Dim: true},
		{ID: "staged", Cells: []string{"", "Staged changes", "", "", ""}, Dim: true},
	}
	ages := []string{"5s", "5m", "5h", "5d", "5w", "5y"}
	for i := range n {
		cur := ""
		if i == 0 {
			cur = "*"
		}
		name := fmt.Sprintf("feature/topic-%02d", i)
		if i == 0 {
			name = "main"
		}
		if i == 7 {
			name = "feature/a-very-long-branch-name-that-needs-an-ellipsis-at-the-end"
		}
		rows = append(rows, Row{
			ID: name,
			Cells: []string{cur, name, "origin/" + name, ages[i%len(ages)],
				fmt.Sprintf("Subject number %d of the last commit on this branch, quite long to test the cut", i)},
		})
	}
	return rows
}

func newTable(w, h int, rows []Row) *Model {
	m := New(theme.Default(true))
	m.SetColumns(branchColumns())
	m.SetEmptyText("No branches")
	m.SetSize(w, h)
	m.SetRows(rows)
	return m
}

func checkView(t *testing.T, m *Model, w, h int) string {
	t.Helper()
	v := m.View()
	if h == 0 {
		if v != "" {
			t.Fatalf("height 0: view = %q", v)
		}
		return v
	}
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Fatalf("got %d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if got := text.Width(l); got != w {
			t.Fatalf("line %d has width %d, want %d: %q", i, got, w, ansi.Strip(l))
		}
	}
	return v
}

func plain(t *testing.T, m *Model, w, h int) string {
	t.Helper()
	return ansi.Strip(checkView(t, m, w, h)) + "\n"
}

var sizes = [][2]int{{80, 24}, {200, 50}}

func golden(t *testing.T, name string, build func(w, h int) *Model) {
	for _, s := range sizes {
		t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
			testutil.Golden(t, fmt.Sprintf("%s_%dx%d", name, s[0], s[1]), plain(t, build(s[0], s[1]), s[0], s[1]))
		})
	}
}

func TestGoldenBranches(t *testing.T) {
	golden(t, "branches", func(w, h int) *Model { return newTable(w, h, branchRows(30)) })
}

func TestGoldenEmpty(t *testing.T) {
	golden(t, "empty", func(w, h int) *Model { return newTable(w, h, nil) })
}

func TestGoldenLoading(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		golden(t, "loading_empty", func(w, h int) *Model {
			m := newTable(w, h, nil)
			m.SetLoading(true)
			return m
		})
	})
	t.Run("rows", func(t *testing.T) {
		golden(t, "loading_rows", func(w, h int) *Model {
			m := newTable(w, h, branchRows(30))
			m.SetLoading(true)
			return m
		})
	})
}

func TestGoldenFiltered(t *testing.T) {
	golden(t, "filtered", func(w, h int) *Model {
		m := newTable(w, h, branchRows(30))
		m.SetFilter("topic-1")
		return m
	})
}

func TestGoldenSelectionAndMark(t *testing.T) {
	golden(t, "selection_mark", func(w, h int) *Model {
		m := newTable(w, h, branchRows(30))
		m.SelectID("feature/topic-03")
		m.Handle(keys.Select)
		m.Handle(keys.Down)
		m.Handle(keys.Down)
		m.SetMarked("feature/topic-10")
		return m
	})
}

func TestStylesAppear(t *testing.T) {
	m := newTable(80, 10, branchRows(5))
	m.SetMarked("feature/topic-02")
	v := m.View()
	if !strings.Contains(v, "\x1b[") {
		t.Fatal("no style in the view")
	}
	lines := strings.Split(v, "\n")
	if lines[1] == ansi.Strip(lines[1]) {
		t.Error("dim row has no style")
	}
	if !strings.Contains(ansi.Strip(lines[5]), markSign) {
		t.Errorf("marked row has no sign: %q", ansi.Strip(lines[5]))
	}
}

func TestFocusChangesCursorStyle(t *testing.T) {
	m := newTable(80, 5, branchRows(5))
	a := m.View()
	m.SetFocused(false)
	if m.View() == a {
		t.Error("focus has no effect on the style")
	}
}

func ids(rows []Row) string {
	var s []string
	for _, r := range rows {
		s = append(s, r.ID)
	}
	return strings.Join(s, ",")
}

func simple(n int) []Row {
	rows := make([]Row, n)
	for i := range rows {
		id := fmt.Sprintf("r%d", i)
		rows[i] = Row{ID: id, Cells: []string{id, "name " + id}}
	}
	return rows
}

func simpleTable(w, h, n int) *Model {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "ID"}, {Title: "NAME"}})
	m.SetSize(w, h)
	m.SetRows(simple(n))
	return m
}

func cur(t *testing.T, m *Model) string {
	t.Helper()
	r, ok := m.Cursor()
	if !ok {
		t.Fatal("no cursor row")
	}
	return r.ID
}

func TestCursorFollowsID(t *testing.T) {
	m := simpleTable(40, 6, 10)
	m.SelectID("r4")
	rows := simple(10)
	rows[0], rows[4] = rows[4], rows[0]
	m.SetRows(rows)
	if cur(t, m) != "r4" {
		t.Errorf("cursor = %s", cur(t, m))
	}
	checkView(t, m, 40, 6)
}

func TestCursorClampWhenIDGone(t *testing.T) {
	m := simpleTable(40, 6, 10)
	m.SelectID("r8")
	m.SetRows(simple(5))
	if cur(t, m) != "r4" {
		t.Errorf("clamped cursor = %s, want r4", cur(t, m))
	}
	m.SelectID("r2")
	rows := simple(5)
	m.SetRows(append(rows[:2:2], rows[3:]...))
	if cur(t, m) != "r3" {
		t.Errorf("same index cursor = %s, want r3", cur(t, m))
	}
	m.SetRows(nil)
	if _, ok := m.Cursor(); ok {
		t.Error("cursor on an empty table")
	}
	if m.Selected() != nil {
		t.Error("Selected must be nil")
	}
	checkView(t, m, 40, 6)
}

func TestMotionLimits(t *testing.T) {
	m := simpleTable(40, 6, 20)
	m.Handle(keys.Up)
	if cur(t, m) != "r0" {
		t.Error("up at top")
	}
	m.Handle(keys.HalfPageUp)
	m.Handle(keys.PageUp)
	m.Handle(keys.Top)
	if cur(t, m) != "r0" {
		t.Error("top")
	}
	m.Handle(keys.Bottom)
	if cur(t, m) != "r19" || !m.AtLastRow() {
		t.Error("bottom")
	}
	for _, a := range []keys.Action{keys.Down, keys.HalfPageDown, keys.PageDown} {
		m.Handle(a)
		if cur(t, m) != "r19" {
			t.Errorf("%s at bottom", a)
		}
	}
	if m.Handle(keys.Quit) {
		t.Error("Quit must not be handled")
	}
	checkView(t, m, 40, 6)
}

func TestPageSizes(t *testing.T) {
	m := simpleTable(40, 11, 100) // 10 data rows
	m.Handle(keys.PageDown)
	if cur(t, m) != "r10" {
		t.Errorf("page down: %s", cur(t, m))
	}
	m.Handle(keys.HalfPageDown)
	if cur(t, m) != "r15" {
		t.Errorf("half page down: %s", cur(t, m))
	}
	m.Handle(keys.HalfPageUp)
	m.Handle(keys.PageUp)
	if cur(t, m) != "r0" {
		t.Errorf("up: %s", cur(t, m))
	}
	m.SetSize(40, 1)
	m.Handle(keys.PageDown)
	if cur(t, m) != "r1" {
		t.Errorf("page at height 1: %s", cur(t, m))
	}
}

func TestSelection(t *testing.T) {
	m := simpleTable(40, 8, 10)
	m.SelectID("r4")
	m.Handle(keys.Select)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	if got := ids(m.Selected()); got != "r4,r5,r6" {
		t.Errorf("down: %s", got)
	}
	m.Handle(keys.Select)
	if m.HasSelection() || ids(m.Selected()) != "r6" {
		t.Error("second Select must stop the selection")
	}
	m.Handle(keys.Select)
	for range 3 {
		m.Handle(keys.Up)
	}
	if got := ids(m.Selected()); got != "r3,r4,r5,r6" {
		t.Errorf("up: %s", got)
	}
	checkView(t, m, 40, 8)
	if !m.ClearSelection() || m.ClearSelection() || m.HasSelection() {
		t.Error("ClearSelection")
	}
}

func TestSelectionAfterSetRows(t *testing.T) {
	m := simpleTable(40, 8, 10)
	m.SelectID("r2")
	m.Handle(keys.Select)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	rows := simple(10)
	rows[0], rows[9] = rows[9], rows[0]
	m.SetRows(rows)
	if got := ids(m.Selected()); got != "r2,r3,r4" {
		t.Errorf("kept: %s", got)
	}
	m.SetRows(append(simple(10)[:2:2], simple(10)[3:]...)) // anchor r2 gone
	if m.HasSelection() {
		t.Error("anchor gone: selection must end")
	}
	m.Handle(keys.Select)
	m.Handle(keys.Down)
	m.SetRows(simple(10)[:4]) // cursor row gone, if beyond
	m.SelectID("r3")
	m.Handle(keys.Select)
	m.SetRows(simple(3))
	if m.HasSelection() {
		t.Error("cursor end gone: selection must end")
	}
}

func TestFilter(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "A"}, {Title: "B"}})
	m.SetSize(40, 8)
	m.SetRows([]Row{
		{ID: "1", Cells: []string{"alpha", "x"}},
		{ID: "2", Cells: []string{"Beta", "y"}},
		{ID: "3", Cells: []string{"gamma", "ALPHA"}},
		{ID: "4", Cells: []string{"delta", "z"}},
	})
	m.SetFilter("alpha")
	if m.Len() != 2 || m.Total() != 4 || m.Filter() != "alpha" {
		t.Errorf("lowercase: len %d total %d", m.Len(), m.Total())
	}
	m.SetFilter("Alpha")
	if m.Len() != 0 {
		t.Errorf("upper case must match the case: %d", m.Len())
	}
	if _, ok := m.Cursor(); ok {
		t.Error("cursor with no row")
	}
	v := plain(t, m, 40, 8)
	if !strings.Contains(v, noMatchText) {
		t.Errorf("no match text missing:\n%s", v)
	}
	m.SetFilter("ALPHA")
	if m.Len() != 1 || cur(t, m) != "3" {
		t.Error("ALPHA")
	}
	m.SetFilter("")
	if m.Len() != 4 || cur(t, m) != "3" {
		t.Error("cursor must stay on its ID after the filter is removed")
	}
	m.SelectID("4")
	m.SetFilter("a")
	if cur(t, m) != "4" {
		t.Error("cursor stays when visible")
	}
	m.SetFilter("beta")
	if cur(t, m) != "2" {
		t.Error("cursor goes to the first row")
	}
	m.SetFilter("t")
	m.SetFilter("zzz")
	m.SetFilter("")
	if cur(t, m) != "1" {
		t.Errorf("after no row, cursor = %s", cur(t, m))
	}
	m.SelectID("2")
	m.Handle(keys.Select)
	m.SetFilter("beta")
	if !m.HasSelection() {
		t.Error("selection with visible ends must stay")
	}
	m.SetFilter("alpha")
	if m.HasSelection() {
		t.Error("selection with a hidden end must end")
	}
	if m.SelectID("2") {
		t.Error("SelectID on a hidden row")
	}
}

func TestMarked(t *testing.T) {
	m := simpleTable(20, 5, 3)
	m.SetMarked("r1")
	lines := strings.Split(plain(t, m, 20, 5), "\n")
	if !strings.HasPrefix(lines[2], markSign) || strings.HasPrefix(lines[1], markSign) {
		t.Errorf("mark:\n%s", strings.Join(lines, "\n"))
	}
	m.SetMarked("")
	if strings.Contains(plain(t, m, 20, 5), markSign) {
		t.Error("mark not removed")
	}
	m.SetMarked("r0")
	m.SetSize(1, 3)
	checkView(t, m, 1, 3)
}

func TestMarkedWithWideAndEmptyFirstColumn(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: ""}, {Title: "N"}})
	m.SetSize(10, 3)
	m.SetRows([]Row{{ID: "a", Cells: []string{"", "x"}}, {ID: "b", Cells: []string{"日本", "y"}}})
	m.SetMarked("a")
	lines := strings.Split(plain(t, m, 10, 3), "\n")
	if !strings.HasPrefix(lines[1], markSign) {
		t.Errorf("empty column: %q", lines[1])
	}
	m.SetMarked("b")
	lines = strings.Split(plain(t, m, 10, 3), "\n")
	if !strings.HasPrefix(lines[2], "> 日本") {
		t.Errorf("wide: %q", lines[2])
	}
}

func TestAtLastRow(t *testing.T) {
	m := simpleTable(40, 6, 3)
	if m.AtLastRow() {
		t.Error("first row")
	}
	m.Handle(keys.Bottom)
	if !m.AtLastRow() {
		t.Error("last row")
	}
	m.SetRows(nil)
	if m.AtLastRow() {
		t.Error("empty")
	}
}

func TestClick(t *testing.T) {
	m := simpleTable(40, 6, 3)
	if m.Click(0) {
		t.Error("header")
	}
	if !m.Click(2) || cur(t, m) != "r1" {
		t.Error("row")
	}
	if m.Click(4) || m.Click(5) || m.Click(6) || m.Click(-1) {
		t.Error("below the last row")
	}
	m = simpleTable(40, 4, 20)
	m.Scroll(5)
	if !m.Click(1) || cur(t, m) != "r5" {
		t.Errorf("click after scroll: %s", cur(t, m))
	}
	if m.Click(4) {
		t.Error("outside the component")
	}
}

func TestScroll(t *testing.T) {
	m := simpleTable(40, 6, 20) // 5 data rows
	m.Scroll(3)
	if cur(t, m) != "r3" {
		t.Errorf("cursor kept inside: %s", cur(t, m))
	}
	if !strings.Contains(plain(t, m, 40, 6), "r3 ") || strings.Contains(plain(t, m, 40, 6), "r2 ") {
		t.Errorf("viewport:\n%s", plain(t, m, 40, 6))
	}
	m.Scroll(100)
	if cur(t, m) != "r19" && !strings.Contains(plain(t, m, 40, 6), "r19") {
		t.Error("scroll end")
	}
	m.Scroll(-1000)
	if cur(t, m) != "r4" {
		t.Errorf("scroll top: %s", cur(t, m))
	}
	m.SetSize(40, 1)
	m.Scroll(2)
	m.SetSize(0, 0)
	m.Scroll(2)
}

func TestScrollKeepsCursorVisible(t *testing.T) {
	m := simpleTable(40, 6, 50)
	for range 30 {
		m.Handle(keys.Down)
		if !strings.Contains(plain(t, m, 40, 6), fmt.Sprintf("r%d ", mustIdx(t, m))) {
			t.Fatalf("cursor %s not in view", cur(t, m))
		}
	}
	m.Handle(keys.Top)
	if !strings.Contains(plain(t, m, 40, 6), "r0 ") {
		t.Error("top not shown")
	}
}

func mustIdx(t *testing.T, m *Model) int {
	t.Helper()
	var n int
	fmt.Sscanf(cur(t, m), "r%d", &n)
	return n
}

func TestWideCharacters(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "NAME", Max: 6}, {Title: "X"}})
	rows := []Row{
		{ID: "a", Cells: []string{"日本語日本語", "😀 ok"}},
		{ID: "b", Cells: []string{"emoji 😀😀😀", "👨‍👩‍👧 family"}},
		{ID: "c", Cells: []string{"tab\there\nnl", "é"}},
	}
	for w := 0; w <= 30; w++ {
		m.SetSize(w, 5)
		m.SetRows(rows)
		checkView(t, m, w, 5)
	}
	m.SetSize(30, 5)
	v := plain(t, m, 30, 5)
	if !strings.Contains(v, "日本… ") || !strings.Contains(v, "tab h… ") {
		t.Errorf("cells:\n%s", v)
	}
}

func TestSmallSizes(t *testing.T) {
	for _, s := range [][2]int{{0, 0}, {1, 1}, {5, 2}, {20, 3}, {0, 5}, {5, 0}, {1, 4}, {3, 1}} {
		m := newTable(s[0], s[1], branchRows(30))
		checkView(t, m, s[0], s[1])
		for _, a := range []keys.Action{keys.Down, keys.PageDown, keys.Select, keys.Bottom, keys.HalfPageUp, keys.Top} {
			m.Handle(a)
			checkView(t, m, s[0], s[1])
		}
		m.SetMarked("main")
		m.SetLoading(true)
		m.SetFilter("topic")
		checkView(t, m, s[0], s[1])
		m.SetFilter("zzz")
		checkView(t, m, s[0], s[1])
		m.SetRows(nil)
		checkView(t, m, s[0], s[1])
		m.Click(0)
		m.Click(1)
		m.Scroll(1)
	}
	m := New(theme.Default(true))
	checkView(t, m, 0, 0)
	m.SetSize(10, 3)
	checkView(t, m, 10, 3)
	m.SetSize(-5, -5)
	checkView(t, m, 0, 0)
}

func TestNarrowShrinksLastColumnFirst(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "AAAA"}, {Title: "BBBB"}, {Title: "CCCC"}})
	m.SetSize(11, 2)
	m.SetRows([]Row{{ID: "1", Cells: []string{"aaaa", "bbbb", "cccc"}}})
	lines := strings.Split(plain(t, m, 11, 2), "\n")
	if lines[0] != "  AAAA  BB…" || lines[1] != "  aaaa  bb…" {
		t.Errorf("last column first: %q %q", lines[0], lines[1])
	}
	m.SetSize(6, 2)
	lines = strings.Split(plain(t, m, 6, 2), "\n")
	if lines[1] != "  aaaa" {
		t.Errorf("second column cut: %q", lines[1])
	}
	m.SetSize(3, 2)
	lines = strings.Split(plain(t, m, 3, 2), "\n")
	if lines[1] != "  …" {
		t.Errorf("first column cut: %q", lines[1])
	}
}

func TestColumnWidthStableDuringScroll(t *testing.T) {
	m := simpleTable(40, 4, 30)
	rows := simple(30)
	rows[25].Cells[0] = "a long cell"
	m.SetRows(rows)
	a := strings.Index(strings.Split(plain(t, m, 40, 4), "\n")[0], "NAME")
	m.Handle(keys.Top)
	m.Scroll(3)
	if b := strings.Index(strings.Split(plain(t, m, 40, 4), "\n")[0], "NAME"); a != b || a != gutter+len("a long cell")+2 {
		t.Errorf("header moved: %d %d", a, b)
	}
}

func TestSelectedWithMissingCells(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "A"}, {Title: "B"}, {Title: "C", Style: lipgloss.NewStyle().Bold(true)}})
	m.SetSize(20, 3)
	m.SetRows([]Row{{ID: "x", Cells: []string{"1"}}, {ID: "y", Cells: []string{"1", "2", "3", "4"}}})
	checkView(t, m, 20, 3)
}

func TestSpeedView(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector slows the code")
	}
	m := New(theme.Default(true))
	m.SetColumns(branchColumns())
	m.SetSize(200, 50)
	rows := make([]Row, 50000)
	for i := range rows {
		id := fmt.Sprintf("%040x", i)
		rows[i] = Row{ID: id, Cells: []string{"", "branch-" + id[30:], "origin/branch", "5d", "A subject line " + id}}
	}
	m.SetRows(rows)
	m.SelectID(rows[25000].ID)
	m.View()
	var times []time.Duration
	for range 21 {
		start := time.Now()
		m.View()
		times = append(times, time.Since(start))
	}
	med, limit := testutil.Median(times), testutil.SpeedLimit(5*time.Millisecond)
	t.Logf("View with 50000 rows at 200x50: median %v (limit %v)", med, limit)
	if med > limit {
		t.Errorf("View takes %v, want less than %v", med, limit)
	}
}

func TestSelectionStyle(t *testing.T) {
	m := simpleTable(30, 6, 5)
	before := strings.Split(m.View(), "\n")
	m.Handle(keys.Select)
	m.Handle(keys.Down)
	m.Handle(keys.Down)
	after := strings.Split(m.View(), "\n")
	if before[2] == after[2] || before[3] == after[3] {
		t.Error("selected rows have no style")
	}
	if before[4] != after[4] {
		t.Error("row outside the selection changed")
	}
}

func TestForcedStyleLeavesNoHole(t *testing.T) {
	for _, dark := range []bool{true, false} {
		for _, rows := range [][]Row{branchRows(6), nil} {
			m := New(theme.New("github", dark, colorprofile.TrueColor))
			m.SetColumns(branchColumns())
			m.SetEmptyText("No branches")
			m.SetSize(80, 14)
			m.SetRows(rows)
			m.SetMarked("main")
			for _, focused := range []bool{true, false} {
				m.SetFocused(focused)
				if bad := themetest.Unpainted(m.View()); len(bad) != 0 {
					t.Errorf("dark=%v rows=%d focused=%v: unpainted cells:\n%s", dark, len(rows), focused, strings.Join(bad, "\n"))
				}
			}
		}
	}
}

func styledTable(th *theme.Theme, width int, pushed ...string) *Model {
	m := New(th)
	m.SetColumns([]Column{{Title: "HASH", Style: th.TableID}, {Title: "NAME"}})
	m.SetSize(width, 8)
	rows := simple(5)
	for i := range rows {
		rows[i].Cells[0] = "hash" + rows[i].ID
		if slices.Contains(pushed, rows[i].ID) {
			rows[i].CellStyles = map[int]lipgloss.Style{0: th.TablePushed}
		}
	}
	m.SetRows(rows)
	return m
}

func hashColour(t *testing.T, m *Model, id string) string {
	t.Helper()
	for _, line := range strings.Split(m.View(), "\n") {
		for _, r := range themetest.Runs(line) {
			if strings.Contains(r.Text, "hash"+id) {
				return r.FG
			}
		}
	}
	t.Fatalf("no run for %s in\n%s", id, ansi.Strip(m.View()))
	return ""
}

func styleColour(st lipgloss.Style) string {
	return themetest.Runs(st.Render("x"))[0].FG
}

func TestCellStyle(t *testing.T) {
	th := theme.New("github", true, colorprofile.TrueColor)
	plainID, pushed := styleColour(th.RowStyle(th.TableID, false, false)), styleColour(th.RowStyle(th.TablePushed, false, false))
	if plainID == pushed {
		t.Fatal("the two hash styles have the same colour")
	}
	t.Run("normal row", func(t *testing.T) {
		m := styledTable(th, 40, "r2")
		m.SelectID("r0")
		if got := hashColour(t, m, "r2"); got != pushed {
			t.Errorf("pushed row has %q, want %q", got, pushed)
		}
		if got := hashColour(t, m, "r3"); got != plainID {
			t.Errorf("other row has %q, want %q", got, plainID)
		}
	})
	t.Run("cursor row", func(t *testing.T) {
		m := styledTable(th, 40, "r1")
		m.SelectID("r1")
		want := styleColour(th.RowStyle(th.TablePushed, true, false))
		if got := hashColour(t, m, "r1"); got != want {
			t.Errorf("cursor row has %q, want %q", got, want)
		}
		m.SetFocused(false)
		if got, want := hashColour(t, m, "r1"), styleColour(th.RowStyleIdle(th.TablePushed)); got != want {
			t.Errorf("idle cursor row has %q, want %q", got, want)
		}
	})
	t.Run("selected row", func(t *testing.T) {
		m := styledTable(th, 40, "r1")
		m.SelectID("r1")
		m.Handle(keys.Select)
		m.Handle(keys.Down)
		want := styleColour(th.RowStyle(th.TablePushed, false, true))
		if got := hashColour(t, m, "r1"); got != want {
			t.Errorf("selected row has %q, want %q", got, want)
		}
	})
	t.Run("marked row", func(t *testing.T) {
		m := styledTable(th, 40, "r2")
		m.SelectID("r0")
		m.SetMarked("r2")
		want := styleColour(th.RowStyle(th.Marked, false, false))
		if got := hashColour(t, m, "r2"); got != want || want == pushed {
			t.Errorf("marked row has %q, want %q", got, want)
		}
	})
	t.Run("dim row", func(t *testing.T) {
		m := styledTable(th, 40, "r2")
		m.SelectID("r0")
		rows := simple(5)
		for i := range rows {
			rows[i].Cells[0] = "hash" + rows[i].ID
		}
		rows[2].Dim = true
		rows[2].CellStyles = map[int]lipgloss.Style{0: th.TablePushed}
		m.SetRows(rows)
		want := styleColour(th.RowStyle(th.TableDim, false, false))
		if got := hashColour(t, m, "r2"); got != want || want == pushed {
			t.Errorf("dim row has %q, want %q", got, want)
		}
	})
	t.Run("horizontal offset", func(t *testing.T) {
		m := styledTable(th, 12, "r2", "r1")
		m.SelectID("r1")
		if !m.ScrollX(1) {
			t.Fatal("the offset did not change")
		}
		if got, want := hashColour(t, m, "r2"), pushed; got != want {
			t.Errorf("pushed row has %q, want %q", got, want)
		}
		if got, want := hashColour(t, m, "r1"), styleColour(th.RowStyle(th.TablePushed, true, false)); got != want {
			t.Errorf("cursor row has %q, want %q", got, want)
		}
		if got := hashColour(t, m, "r3"); got != plainID {
			t.Errorf("other row has %q, want %q", got, plainID)
		}
	})
}

func TestFilterWords(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "A"}, {Title: "B"}})
	m.SetSize(40, 8)
	m.SetRows([]Row{
		{ID: "1", Cells: []string{"alpha", "one two"}},
		{ID: "2", Cells: []string{"Beta", "two"}},
		{ID: "3", Cells: []string{"alpha beta", "x"}},
	})
	tests := []struct {
		name, filter string
		want         []string
	}{
		{"one word", "alpha", []string{"1", "3"}},
		{"two cells", "alpha two", []string{"1"}},
		{"one cell reverse", "beta alpha", []string{"3"}},
		{"missing word", "alpha zzz", nil},
		{"extra spaces", "  alpha \t  two  ", []string{"1"}},
		{"smart case per word", "Beta two", []string{"2"}},
		{"smart case lower word", "beta two", []string{"2"}},
		{"upper word is case sensitive", "Alpha two", nil},
		{"spaces", "   ", []string{"1", "2", "3"}},
	}
	for _, tc := range tests {
		m.SetFilter(tc.filter)
		var got []string
		for _, i := range m.visible {
			got = append(got, m.rows[i].ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: filter %q got %v, want %v", tc.name, tc.filter, got, tc.want)
		}
	}
	m.SetFilter("   ")
	if m.Filter() != "" {
		t.Errorf("filter of spaces = %q, want empty", m.Filter())
	}
}
