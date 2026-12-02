package table

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func dropColumns() []Column {
	return []Column{
		{Title: "NAME", Max: 12},
		{Title: "AUTHOR", Max: 10, Drop: 1},
		{Title: "AGE", Max: 4, Drop: 2},
		{Title: "SUBJECT", Flex: true, MinFlex: 20},
	}
}

func dropRows() []Row {
	return []Row{
		{ID: "a", Cells: []string{"alpha", "alice", "5d", "First subject line that is fairly long"}},
		{ID: "b", Cells: []string{"beta", "bob", "5h", "Second subject"}},
		{ID: "c", Cells: []string{"gamma", "", "", "Third"}},
		{ID: "d", Cells: []string{"日本語の名前", "日本人", "1y", "日本語の件名 with wide characters inside"}},
	}
}

func dropTable(w, h int) *Model {
	m := New(theme.Default(true))
	m.SetColumns(dropColumns())
	m.SetSize(w, h)
	m.SetRows(dropRows())
	return m
}

func viewLines(t *testing.T, m *Model, w, h int) []string {
	t.Helper()
	return strings.Split(ansi.Strip(checkView(t, m, w, h)), "\n")
}

func TestScrollXLimits(t *testing.T) {
	m := newTable(60, 10, branchRows(10))
	m.ensureWidths()
	want := m.fullTotal - 60 + 1
	if want <= 1 {
		t.Fatalf("full layout %d does not exceed the pane", m.fullTotal)
	}
	if m.X() != 0 {
		t.Fatalf("start offset %d", m.X())
	}
	if m.ScrollX(-3) || m.X() != 0 {
		t.Error("ScrollX(-3) at 0 must not change the offset")
	}
	if !m.ScrollX(3) || m.X() != 1 {
		t.Errorf("the first ScrollX(3) must stop at 1: x=%d", m.X())
	}
	if !m.ScrollX(3) || m.X() != 4 {
		t.Errorf("ScrollX(3): x=%d", m.X())
	}
	if !m.ScrollX(1000) || m.X() != want {
		t.Errorf("ScrollX(1000): x=%d, want %d", m.X(), want)
	}
	if m.ScrollX(1) || m.SetX(want+50) || m.X() != want {
		t.Error("the offset must stop at F - T + 1")
	}
	if !m.SetX(-5) || m.X() != 0 {
		t.Errorf("SetX(-5): x=%d", m.X())
	}
	if m.SetX(0) {
		t.Error("SetX(0) at 0 must report no change")
	}
}

func TestScrollXSequenceOnTheFullLayout(t *testing.T) {
	m := newTable(60, 10, branchRows(10))
	m.ensureWidths()
	for i, step := range []struct{ delta, want int }{{1, 1}, {8, 9}, {-8, 1}, {-1, 0}} {
		if !m.ScrollX(step.delta) || m.X() != step.want {
			t.Fatalf("step %d: ScrollX(%d) gave x=%d, want %d", i, step.delta, m.X(), step.want)
		}
	}
	m.SetX(5)
	if !m.ScrollX(-100) || m.X() != 1 {
		t.Errorf("a large negative step from 5 must stop at 1: x=%d", m.X())
	}
	m.SetX(0)
	cells := strings.Fields(viewLines(t, m, 60, 10)[0])
	m.SetX(1)
	ls := viewLines(t, m, 60, 10)
	if !strings.HasPrefix(ls[0], "     BRANCH") {
		t.Errorf("the first cell of the full layout is not visible at offset 1: %q (present layout %q)", ls[0], cells)
	}
	if strings.HasPrefix(ls[0][2:], "…") {
		t.Errorf("offset 1 hides text on the left: %q", ls[0])
	}
}

func TestOffsetZeroComputesNoWidths(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns(branchColumns())
	m.SetSize(60, 10)
	m.SetRows(branchRows(50))
	if m.widthsValid {
		t.Fatal("SetSize, SetColumns and SetRows computed the widths at offset 0")
	}
	m.SetSize(80, 10)
	m.SetRows(branchRows(20))
	m.SetColumns(branchColumns())
	_ = m.X()
	if m.widthsValid {
		t.Error("a call at offset 0 computed the widths")
	}
	m.View()
	if !m.widthsValid {
		t.Error("View must compute the widths")
	}
	m.SetX(100)
	m.SetSize(70, 10)
	if !m.widthsValid {
		t.Error("a moved table must compute the widths")
	}
}

func TestScrollXNothingToShow(t *testing.T) {
	m := simpleTable(80, 6, 3)
	if m.ScrollX(8) || m.X() != 0 || m.SetX(4) {
		t.Errorf("a table that fits must not scroll: x=%d", m.X())
	}
}

func TestScrollXZeroIsPresentLayout(t *testing.T) {
	m := newTable(60, 10, branchRows(10))
	before := m.View()
	m.ScrollX(8)
	if m.View() == before {
		t.Error("the view did not change at offset 8")
	}
	m.SetX(0)
	if m.View() != before {
		t.Error("SetX(0) must give back the present layout")
	}
}

func TestScrollXReachesDroppedColumn(t *testing.T) {
	m := dropTable(40, 8)
	if h := viewLines(t, m, 40, 8)[0]; strings.Contains(h, "AGE") || strings.Contains(h, "AUTHOR") {
		t.Fatalf("the present layout must drop columns: %q", h)
	}
	before := m.View()
	if !m.ScrollX(8) {
		t.Fatal("ScrollX(8) must work")
	}
	seen := map[string]bool{}
	for x := 1; x <= m.maxX(); x++ {
		m.SetX(x)
		h := viewLines(t, m, 40, 8)[0]
		for _, c := range dropColumns() {
			if strings.Contains(h, c.Title) {
				seen[c.Title] = true
			}
		}
	}
	for _, title := range []string{"AUTHOR", "AGE"} {
		if !seen[title] {
			t.Errorf("column %s never shows", title)
		}
	}
	m.SetX(0)
	if m.View() != before {
		t.Error("SetX(0) must give back the present layout")
	}
}

func TestScrollXSmallestStepShowsFullLayout(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "A"}, {Title: "B", Drop: 1}, {Title: "C", Flex: true, MinFlex: 55}})
	m.SetSize(60, 5)
	m.SetRows([]Row{{ID: "1", Cells: []string{"a1", "b1", "c1"}}})
	if m.fullTotal > 60 {
		t.Fatalf("full layout %d must fit", m.fullTotal)
	}
	if h := viewLines(t, m, 60, 5)[0]; strings.Contains(h, "B") {
		t.Fatalf("column B must drop: %q", h)
	}
	if m.maxX() != 1 {
		t.Fatalf("maxX = %d, want 1", m.maxX())
	}
	if !m.ScrollX(5) || m.X() != 1 || m.ScrollX(1) {
		t.Errorf("x = %d", m.X())
	}
	got := viewLines(t, m, 60, 5)
	if !strings.Contains(got[0], "B") || !strings.Contains(got[1], "b1") {
		t.Errorf("the full layout does not show: %q", got[:2])
	}
	if strings.Contains(strings.Join(got, ""), "…") {
		t.Errorf("nothing is hidden, but an ellipsis shows: %q", got)
	}
	if !strings.HasPrefix(got[0], "  A") {
		t.Errorf("the columns must not move: %q", got[0])
	}
}

func TestScrollXFlexColumnLimit(t *testing.T) {
	m := New(theme.Default(true))
	m.SetColumns([]Column{{Title: "A"}, {Title: "S", Flex: true}})
	m.SetSize(50, 4)
	m.SetRows([]Row{{ID: "1", Cells: []string{"a", strings.Repeat("x", 500)}}})
	m.ensureWidths()
	if want := gutter + 1 + gap + flexFullMax; m.fullTotal != want {
		t.Errorf("full layout %d, want %d", m.fullTotal, want)
	}
	m.SetSize(400, 4)
	m.ensureWidths()
	if want := 400 - gutter - 1 - gap; m.widths[1] != want {
		t.Errorf("present flex %d, want %d", m.widths[1], want)
	}
	if m.fullWidth[1] < m.widths[1] {
		t.Errorf("full flex %d is narrower than the present flex %d", m.fullWidth[1], m.widths[1])
	}
}

func TestScrollXKeepAndClamp(t *testing.T) {
	m := newTable(60, 10, branchRows(10))
	m.SetX(1000)
	max0 := m.X()
	m.SetFilter("topic-1")
	m.Handle(keys.Down)
	m.Handle(keys.Bottom)
	m.Handle(keys.Select)
	if m.X() != max0 {
		t.Errorf("filter, cursor or selection changed the offset: %d -> %d", max0, m.X())
	}
	m.SetFilter("")
	m.SetRows(branchRows(10))
	if m.X() != max0 {
		t.Errorf("same rows changed the offset: %d -> %d", max0, m.X())
	}
	m.SetRows(branchRows(10)[:3])
	if m.X() != m.maxX() {
		t.Errorf("narrower rows: x=%d, max=%d, before %d", m.X(), m.maxX(), max0)
	}
	m.SetRows(branchRows(10))
	if m.X() > m.maxX() {
		t.Errorf("x=%d over max %d", m.X(), m.maxX())
	}
	m.SetX(1000)
	m.SetSize(120, 10)
	if m.X() != m.maxX() || m.X() > m.fullTotal-120+1 {
		t.Errorf("resize: x=%d max=%d", m.X(), m.maxX())
	}
	m.SetSize(300, 10)
	if m.X() != 0 {
		t.Errorf("a pane wider than the layout: x=%d", m.X())
	}
	m.SetSize(60, 10)
	m.SetX(1000)
	m.SetColumns(branchColumns()[:2])
	if m.X() != m.maxX() {
		t.Errorf("SetColumns: x=%d max=%d", m.X(), m.maxX())
	}
}

func TestScrollXAlignment(t *testing.T) {
	m := newTable(50, 12, branchRows(8))
	start := func(s, sub string) int {
		i := strings.Index(s, sub)
		if i < 0 {
			return -1
		}
		return text.Width(s[:i])
	}
	found := 0
	for x := 0; x <= m.maxX(); x++ {
		m.SetX(x)
		ls := viewLines(t, m, 50, 12)
		hu := start(ls[0], "UPSTREAM")
		if hu < 0 {
			continue
		}
		for _, l := range ls[1:] {
			if i := start(l, "origin/feature/topic-0"); i >= 0 {
				found++
				if i != hu {
					t.Errorf("x=%d: UPSTREAM at %d, values at %d", x, hu, i)
				}
			}
		}
	}
	if found == 0 {
		t.Error("no value found")
	}
}

func TestScrollXEllipsisAndGutter(t *testing.T) {
	m := newTable(50, 12, branchRows(8))
	m.SetMarked("main")
	m.SetX(8)
	ls := viewLines(t, m, 50, 12)
	if !strings.HasPrefix(ls[0][2:], "…") {
		t.Errorf("header: %q", ls[0])
	}
	for _, l := range ls[1:6] {
		if !strings.HasPrefix(l[2:], "…") {
			t.Errorf("row has no left ellipsis: %q", l)
		}
	}
	for _, l := range ls[3:6] {
		if !strings.HasSuffix(l, "…") {
			t.Errorf("row has no right ellipsis: %q", l)
		}
	}
	for _, l := range ls[1:] {
		if strings.HasPrefix(l, "> ") {
			return
		}
	}
	t.Errorf("the mark is gone: %q", ls)
}

func TestScrollXEndHasNoRightEllipsis(t *testing.T) {
	m := newTable(50, 12, branchRows(8))
	m.SetX(1000)
	for _, l := range viewLines(t, m, 50, 12) {
		if strings.HasSuffix(l, "…") && !strings.HasSuffix(strings.TrimSpace(l), "cut…") {
			t.Errorf("right ellipsis at the end of the layout: %q", l)
		}
	}
}

func TestScrollXWideAndEmptyCells(t *testing.T) {
	m := dropTable(30, 8)
	m.SetRows(append(dropRows(), Row{ID: "e", Cells: nil}, Row{ID: "f", Cells: []string{"", "", "", ""}}))
	for x := 0; x <= m.maxX(); x++ {
		m.SetX(x)
		got := strings.Join(viewLines(t, m, 30, 8), "\n")
		if strings.ContainsRune(got, '�') {
			t.Fatalf("x=%d: broken character\n%s", x, got)
		}
	}
	m.SetX(0)
	m = dropTable(20, 8)
	for x := 0; x <= m.maxX(); x++ {
		m.SetX(x)
		viewLines(t, m, 20, 8)
	}
}

func TestScrollXTinyPanes(t *testing.T) {
	for _, w := range []int{0, 1, 2, 3, 4, 5} {
		m := dropTable(w, 5)
		m.SetX(100)
		checkView(t, m, w, 5)
		m.SetMarked("a")
		m.SetLoading(true)
		checkView(t, m, w, 5)
	}
}

func TestScrollXPainted(t *testing.T) {
	for _, dark := range []bool{true, false} {
		m := New(theme.New("github", dark, colorprofile.TrueColor))
		m.SetColumns(branchColumns())
		m.SetSize(40, 12)
		m.SetRows(branchRows(6))
		m.SetMarked("main")
		m.Handle(keys.Select)
		m.Handle(keys.Down)
		for _, focused := range []bool{true, false} {
			m.SetFocused(focused)
			for _, x := range []int{0, 1, 8, 1000} {
				m.SetX(x)
				if bad := themetest.Unpainted(m.View()); len(bad) != 0 {
					t.Errorf("dark=%v focused=%v x=%d: unpainted cells:\n%s", dark, focused, x, strings.Join(bad, "\n"))
				}
			}
		}
	}
}

func TestScrollXRowLookup(t *testing.T) {
	m := newTable(40, 8, branchRows(10))
	m.SetX(8)
	if !m.Click(3) {
		t.Fatal("click")
	}
	if r, _ := m.Cursor(); r.ID != branchRows(10)[2].ID {
		t.Errorf("cursor on %q", r.ID)
	}
}

func TestGoldenScrollX(t *testing.T) {
	cases := []struct {
		name string
		mk   func() *Model
	}{
		{"branches", func() *Model { return newTable(80, 12, branchRows(30)) }},
		{"dropped", func() *Model { return dropTable(40, 8) }},
	}
	for _, c := range cases {
		for _, x := range []int{1, 8, 1000} {
			m := c.mk()
			m.SetX(x)
			label := fmt.Sprint(x)
			if x == 1000 {
				label = "max"
			}
			testutil.Golden(t, "scrollx_"+c.name+"_x"+label, plain(t, m, m.width, m.height))
		}
	}
}
