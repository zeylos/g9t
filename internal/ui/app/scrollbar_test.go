package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func longDiffRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var a, b strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&a, "line %d\n", i)
		fmt.Fprintf(&b, "line %d changed\n", i)
	}
	r.Write("long.txt", a.String())
	r.Commit("first")
	r.Write("long.txt", b.String())
	return r
}

// barCol returns the screen column of the scrollbar of the body.
func barCol(h *mouseHarness) int {
	h.t.Helper()
	col, ok := h.diff().dv.BarColumn()
	if !ok {
		h.t.Fatal("the body has no scrollbar column")
	}
	return h.a.rects.body.X + col
}

func TestScrollbarShowsInTheDiffBody(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, longDiffRepo(t), 100, 24)
	col := barCol(h)
	if col != h.a.rects.body.X+h.a.rects.body.W-1 {
		t.Fatalf("scrollbar column %d, body %+v", col, h.a.rects.body)
	}
	var thumb, track int
	for y := h.a.rects.body.Y; y < h.a.rects.body.Y+h.a.rects.body.H; y++ {
		switch []rune(h.lines()[y])[col] {
		case '┃':
			thumb++
		case '│':
			track++
		}
	}
	if thumb == 0 || track == 0 {
		t.Errorf("thumb rows %d, track rows %d\n%s", thumb, track, h.screen())
	}
}

func TestMouseClickOnTheScrollbarDoesNothing(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, longDiffRepo(t), 100, 24)
	h.keys("<Tab>")
	if h.a.bodyFocus() {
		t.Fatal("the focus must be in the tree")
	}
	before := cursorRow(h)
	col := barCol(h)
	h.click(col, 14)
	h.doubleClick(col, 16)
	if h.a.bodyFocus() {
		t.Error("a click on the scrollbar moved the focus")
	}
	if got := cursorRow(h); got != before {
		t.Errorf("cursor row %d, want %d", got, before)
	}
	h.click(col-1, 14)
	if got := cursorRow(h); got != 14 {
		t.Errorf("a click next to the scrollbar: cursor row %d, want 14", got)
	}
}

func TestMouseDragDoesNotCopyTheScrollbar(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, longDiffRepo(t), 100, 24)
	col := barCol(h)
	ls := h.lines()
	h.drag(col-6, 9, col, 11)
	got, _ := h.lastCopy()
	if strings.ContainsAny(got, "│┃") {
		t.Errorf("the copied text has the scrollbar: %q", got)
	}
	want := strings.Join([]string{runesAt(ls[9], col-6, col), runesAt(ls[10], 0, col), runesAt(ls[11], 0, col)}, "\n")
	if got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	h.hold(col-3, 9, col, 9)
	for pos, on := range h.reverseCells() {
		if on && pos[0] == col {
			t.Errorf("the scrollbar cell %v is in reverse video", pos)
		}
	}
}

func TestMouseDragAlongTheScrollbarSelectsNothing(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, longDiffRepo(t), 100, 24)
	col := barCol(h)
	h.hold(col, 9, col, 13)
	for pos, on := range h.reverseCells() {
		if on {
			t.Errorf("cell %v is selected", pos)
		}
	}
	h.release(col, 13)
	if got, ok := h.lastCopy(); ok {
		t.Errorf("copied %q", got)
	}
}

func TestMouseDragFromTheScrollbarIntoTheTextDoesNothing(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, longDiffRepo(t), 100, 24)
	col := barCol(h)
	before := cursorRow(h)
	h.hold(col, 9, col-10, 9)
	for pos, on := range h.reverseCells() {
		if on {
			t.Errorf("cell %v is selected", pos)
		}
	}
	h.release(col-10, 9)
	if got, ok := h.lastCopy(); ok {
		t.Errorf("copied %q", got)
	}
	if got := cursorRow(h); got != before {
		t.Errorf("cursor row %d, want %d", got, before)
	}
}

func TestMouseWheelOverTheScrollbarScrolls(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, longDiffRepo(t), 100, 24)
	col := barCol(h)
	before := h.screen()
	h.wheel(col, 12, true)
	h.wheel(col, 12, true)
	if h.screen() == before {
		t.Error("the wheel over the scrollbar did not scroll")
	}
}
