package app

import (
	"strings"
	"testing"
)

func TestIdleBarIsEmpty(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	if row := h.lines()[5]; strings.TrimSpace(strings.Trim(row, "│")) != "" || !strings.HasPrefix(row, "│") {
		t.Errorf("bar row: %q", row)
	}
	if h.a.input != nil || h.a.View().Cursor != nil {
		t.Error("the idle bar must not take the input or the cursor")
	}
}

func TestIdleBarShowsSearchAndFilter(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("/")
	h.typeText("new")
	h.keys("<CR>")
	if !strings.Contains(h.lines()[5], "│ /new") {
		t.Errorf("bar row: %q", h.lines()[5])
	}
	h.keys("<Esc>")
	if row := h.lines()[5]; strings.Contains(row, "/") {
		t.Errorf("bar row: %q", row)
	}
}

func TestBarHeights(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	ls := h.lines()
	if len(ls) != 36 || !strings.HasPrefix(ls[4], "╭") || !strings.HasPrefix(ls[6], "╰") || strings.HasPrefix(ls[7], "╰") {
		t.Errorf("bar rows:\n%s", strings.Join(ls[3:8], "\n"))
	}
	if g := h.a.geo; g.bodyY != 7 || g.bodyH != 28 {
		t.Errorf("geometry %+v", g)
	}
	h.keys(":")
	if h.a.geo.bodyY != 7 || h.a.geo.bodyH != 28 {
		t.Errorf("the layout moved when the prompt opened: %+v", h.a.geo)
	}
	if !strings.Contains(h.lines()[3], "Review:") {
		t.Errorf("the prompt covers the legend: %q", h.lines()[3])
	}
}

func TestBarHidesOnSmallHeight(t *testing.T) {
	t.Parallel()
	for h, bar := range map[int]int{16: 3, 15: 0} {
		hn := newHarness(t, dirtyRepo(t), 100, h)
		g := hn.a.geo
		if g.barRows != bar || g.bodyH != h-1-4-bar-(1-bar/3) {
			t.Errorf("height %d: %+v", h, g)
		}
		if n := len(hn.lines()); n != h {
			t.Errorf("height %d: %d lines", h, n)
		}
	}
	h := newHarness(t, dirtyRepo(t), 100, 14)
	if strings.Contains(h.lines()[4], "╭") {
		t.Errorf("idle bar shows: %q", h.lines()[4])
	}
	h.keys(":")
	if !strings.Contains(h.lines()[3], "╭") || !strings.Contains(h.lines()[4], ":") {
		t.Errorf("prompt rows:\n%s", strings.Join(h.lines()[3:7], "\n"))
	}
}

func TestMouseClickFirstBodyRow(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	y := h.a.rects.body.Y
	if y != 7 {
		t.Fatalf("body starts at %d", y)
	}
	h.keys("<Tab>")
	h.click(20, y)
	if !h.a.bodyFocus() {
		t.Error("a click on the first body row did not focus the body")
	}
	first := mustLine(t, h.harness)
	h.click(20, y+1)
	if next := mustLine(t, h.harness); next != first+1 {
		t.Errorf("lines %d and %d for the first two body rows", first, next)
	}
	h.click(20, y)
	if mustLine(t, h.harness) != first {
		t.Error("the first body row does not map to the first line")
	}
	h.keys("<Tab>")
	h.click(20, y-1)
	if h.a.bodyFocus() {
		t.Error("a click on the bar changed the focus")
	}
}
