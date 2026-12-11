package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
)

type mouseHarness struct {
	*harness
	now time.Time
}

func newMouseHarness(t *testing.T, repo *testutil.Repo, w, h int) *mouseHarness {
	t.Helper()
	m := &mouseHarness{harness: newHarness(t, repo, w, h), now: time.Unix(1000, 0)}
	m.a.now = func() time.Time { return m.now }
	return m
}

func (h *mouseHarness) mouse(msg tea.Msg) { h.t.Helper(); h.send(msg) }

func (h *mouseHarness) press(x, y int) {
	h.mouse(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
}

func (h *mouseHarness) move(x, y int) {
	h.mouse(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
}

func (h *mouseHarness) release(x, y int) {
	h.mouse(tea.MouseReleaseMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
}

func (h *mouseHarness) click(x, y int) { h.press(x, y); h.release(x, y) }

func (h *mouseHarness) doubleClick(x, y int) {
	h.click(x, y)
	h.now = h.now.Add(100 * time.Millisecond)
	h.click(x, y)
}

func (h *mouseHarness) wheel(x, y int, down bool) {
	b := tea.MouseWheelUp
	if down {
		b = tea.MouseWheelDown
	}
	h.mouse(tea.MouseWheelMsg(tea.Mouse{X: x, Y: y, Button: b}))
}

// hold presses at the first cell and moves to the second one without a release. The frame then shows the mouse selection.
func (h *mouseHarness) hold(x1, y1, x2, y2 int) {
	h.press(x1, y1)
	h.move(x2, y2)
}

func (h *mouseHarness) drag(x1, y1, x2, y2 int) {
	h.hold(x1, y1, x2, y2)
	h.release(x2, y2)
}

func (h *mouseHarness) lastCopy() (string, bool) {
	c := h.copied()
	if len(c) == 0 {
		return "", false
	}
	return c[len(c)-1], true
}

// reverseMask tells for each cell of a styled line whether the reverse video is on.
func reverseMask(line string) []bool {
	var mask []bool
	on := false
	var p ansi.Parser
	state := byte(0)
	for len(line) > 0 {
		seq, w, n, st := ansi.DecodeSequence(line, state, &p)
		state, line = st, line[n:]
		if w == 0 {
			if isSGR(seq) {
				for _, param := range strings.Split(strings.TrimSuffix(seq[2:], "m"), ";") {
					switch param {
					case "7":
						on = true
					case "", "0", "27":
						on = false
					}
				}
			}
			continue
		}
		for i := 0; i < w; i++ {
			mask = append(mask, on)
		}
	}
	return mask
}

func (h *mouseHarness) reverseCells() map[[2]int]bool {
	h.t.Helper()
	out := map[[2]int]bool{}
	for y, l := range strings.Split(h.raw(), "\n") {
		for x, on := range reverseMask(l) {
			if on {
				out[[2]int{x, y}] = true
			}
		}
	}
	return out
}

func runesAt(s string, from, to int) string {
	r := []rune(s)
	return strings.TrimRight(string(r[from:min(to, len(r))]), " ")
}

func dirRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("pkg/a.go", goSource(8, "old"))
	r.Write("pkg/b.go", goSource(2, "old"))
	r.Write("top.txt", "one\n")
	r.Commit("first")
	r.Write("pkg/a.go", strings.Replace(goSource(8, "old"), `"old", 1`, `"new", 1`, 1))
	r.Write("pkg/b.go", strings.Replace(goSource(2, "old"), `"old", 0`, `"new", 0`, 1))
	r.Write("top.txt", "two\n")
	return r
}

func (h *mouseHarness) rowOf(sub string, from, to int) int {
	h.t.Helper()
	for y, l := range h.lines() {
		if y >= from && y < to && strings.Contains(l, sub) {
			return y
		}
	}
	h.t.Fatalf("no row with %q in\n%s", sub, h.screen())
	return -1
}

func cursorRow(h *mouseHarness) int {
	h.t.Helper()
	for y, l := range h.lines() {
		if y >= 5 && y < 23 && strings.HasPrefix(l, ">") {
			return y
		}
	}
	return -1
}

func TestMouseWheelBody(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.keys("<Tab>")
	if h.a.bodyFocus() {
		t.Fatal("the focus must be in the tree")
	}
	before := h.screen()
	h.wheel(10, 10, true)
	after := h.screen()
	if before == after {
		t.Fatal("the wheel did not scroll the body")
	}
	if h.a.bodyFocus() {
		t.Error("the wheel moved the focus")
	}
	h.wheel(10, 10, false)
	if h.screen() != before {
		t.Error("wheel up does not undo wheel down")
	}
	for i := 0; i < 30; i++ {
		h.wheel(10, 10, true)
	}
	bottom := h.screen()
	h.wheel(10, 10, true)
	if h.screen() != bottom {
		t.Error("the body moves below the end")
	}
	for i := 0; i < 30; i++ {
		h.wheel(10, 10, false)
	}
	top := h.screen()
	h.wheel(10, 10, false)
	if h.screen() != top {
		t.Error("the body moves above the start")
	}
}

func manyRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("seed.txt", "x\n")
	r.Commit("first")
	for i := 0; i < 40; i++ {
		r.Write("file"+string(rune('a'+i/10))+string(rune('0'+i%10))+".txt", "new\n")
	}
	return r
}

func TestMouseWheelTree(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, manyRepo(t), 100, 24)
	h.keys("<Tab>")
	before := h.screen()
	h.wheel(70, 8, true)
	if h.a.bodyFocus() {
		t.Error("the wheel moved the focus")
	}
	if h.screen() == before {
		t.Error("the wheel did not scroll the tree")
	}
	for i := 0; i < 20; i++ {
		h.wheel(70, 8, true)
	}
	bottom := h.screen()
	h.wheel(70, 8, true)
	if h.screen() != bottom {
		t.Error("the tree moves below the end")
	}
	for i := 0; i < 20; i++ {
		h.wheel(70, 8, false)
	}
	top := h.screen()
	h.wheel(70, 8, false)
	if h.screen() != top {
		t.Error("the tree moves above the start")
	}
}

func TestMouseWheelIgnoredOverLegendSeparatorMessage(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	before := h.screen()
	for _, y := range []int{0, 3, 4, 23} {
		h.wheel(10, y, true)
		h.wheel(70, y, true)
	}
	h.wheel(64, 10, true)
	if h.screen() != before {
		t.Error("the wheel changed the screen outside the panes")
	}
}

func TestMouseClickBodyMovesCursorAndFocus(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.keys("<Tab>")
	if h.a.bodyFocus() {
		t.Fatal("the focus must be in the tree")
	}
	h.click(20, 14)
	if !h.a.bodyFocus() {
		t.Error("the click did not move the focus to the body")
	}
	if got := cursorRow(h); got != 14 {
		t.Errorf("cursor row = %d, want 14", got)
	}
}

func TestMouseClickTreeMovesCursorAndFocus(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	if !h.a.bodyFocus() {
		t.Fatal("the focus must be in the body")
	}
	h.click(70, 10)
	if h.a.bodyFocus() {
		t.Error("the click did not move the focus to the tree")
	}
	if path, _, _ := h.diff().tr.CursorPath(); path != "d.txt" {
		t.Errorf("tree cursor = %q, want d.txt", path)
	}
	if h.diff().path != "a.go" {
		t.Errorf("a single click opened %q", h.diff().path)
	}
}

func TestMouseDoubleClickTreeOpensFile(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.doubleClick(70, 10)
	if h.diff().path != "d.txt" {
		t.Errorf("open file = %q, want d.txt", h.diff().path)
	}
	if !h.a.bodyFocus() {
		t.Error("the focus must move to the body as with <CR>")
	}
}

func TestMouseDoubleClickTreeTogglesDirectory(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirRepo(t), 100, 24)
	row := h.rowOf("pkg", 5, 23)
	count := func() int { return strings.Count(h.screen(), ".go") }
	before := count()
	h.doubleClick(70, row)
	if count() >= before {
		t.Errorf("the double click did not close the directory:\n%s", h.screen())
	}
	if h.a.bodyFocus() {
		t.Error("the focus must stay in the tree")
	}
	h.now = h.now.Add(time.Second)
	h.doubleClick(70, row)
	if count() != before {
		t.Errorf("the second double click did not open the directory:\n%s", h.screen())
	}
}

func TestMouseSlowClicksAreSingle(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.click(70, 10)
	h.now = h.now.Add(401 * time.Millisecond)
	h.click(70, 10)
	if h.diff().path != "a.go" {
		t.Errorf("two slow clicks opened %q", h.diff().path)
	}
	h.now = h.now.Add(399 * time.Millisecond)
	h.click(70, 10)
	if h.diff().path != "d.txt" {
		t.Errorf("a fast second click did not open: %q", h.diff().path)
	}
}

func TestMouseDoubleClickOnTwoCellsIsSingle(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.click(70, 9)
	h.now = h.now.Add(100 * time.Millisecond)
	h.click(71, 9)
	if h.diff().path != "a.go" {
		t.Errorf("clicks on two cells opened %q", h.diff().path)
	}
}

func TestMouseClickOnSeparatorAndLegendDoNothing(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.keys("<Tab>")
	before := h.screen()
	for _, p := range [][2]int{{10, 4}, {10, 1}, {64, 10}, {10, 23}} {
		h.doubleClick(p[0], p[1])
	}
	if h.screen() != before || h.a.bodyFocus() {
		t.Error("a click outside the panes changed the state")
	}
}

func TestMouseDragInOneLine(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	line := h.lines()[11]
	h.drag(10, 11, 24, 11)
	got, ok := h.lastCopy()
	if !ok || got != strings.TrimRight(runesAt(line, 10, 25), " ") {
		t.Errorf("copied %q, want %q", got, runesAt(line, 10, 25))
	}
	if !strings.HasPrefix(h.message(), "Copied") {
		t.Errorf("message = %q", h.message())
	}
	if len(h.reverseCells()) != 0 {
		t.Error("reverse video remains after the release")
	}
}

func TestMouseDragOverThreeLines(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	ls := h.lines()
	want := strings.Join([]string{runesAt(ls[9], 8, 63), runesAt(ls[10], 0, 63), runesAt(ls[11], 0, 21)}, "\n")
	h.drag(8, 9, 20, 11)
	got, _ := h.lastCopy()
	if got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	if strings.Contains(got, "│") || strings.Contains(got, "Unstaged") {
		t.Errorf("the copy has text outside the pane: %q", got)
	}
}

func TestMouseDragBackwardCopiesSameText(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.drag(8, 9, 20, 11)
	forward, _ := h.lastCopy()
	h.drag(20, 11, 8, 9)
	backward, _ := h.lastCopy()
	if forward == "" || forward != backward {
		t.Errorf("forward %q, backward %q", forward, backward)
	}
}

func TestMouseDragIsClampedToThePane(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	ls := h.lines()
	h.drag(30, 9, 90, 12)
	got, _ := h.lastCopy()
	want := strings.Join([]string{runesAt(ls[9], 30, 63), runesAt(ls[10], 0, 63), runesAt(ls[11], 0, 63), runesAt(ls[12], 0, 63)}, "\n")
	if got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	h.drag(30, 9, 5, -20)
	got, _ = h.lastCopy()
	want = strings.Join([]string{runesAt(ls[7], 5, 63), runesAt(ls[8], 0, 63), runesAt(ls[9], 0, 31)}, "\n")
	if got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

func TestMouseDragInTree(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	ls := h.lines()
	h.drag(65, 8, 70, 9)
	got, _ := h.lastCopy()
	want := runesAt(ls[8], 65, 100) + "\n" + runesAt(ls[9], 65, 71)
	if got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	if strings.Contains(got, "│") {
		t.Error("the copy has the separator")
	}
}

func TestMouseDragInLegend(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	x := cellOf(h.lines()[0], "<J> next hunk")
	if x < 0 {
		t.Fatalf("no next hunk hint:\n%s", h.legend())
	}
	h.drag(x, 0, x+12, 0)
	got, ok := h.lastCopy()
	if !ok || got != "<J> next hunk" {
		t.Errorf("copied %q", got)
	}
}

func TestMouseDragInMessageRow(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.drag(0, 8, 10, 8)
	first, _ := h.lastCopy()
	if first == "" {
		t.Fatal("no copy")
	}
	h.drag(0, 23, 5, 23)
	got, _ := h.lastCopy()
	if got != "Copied" {
		t.Errorf("copied %q", got)
	}
}

func TestMouseDragOverSpacesCopiesNothing(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.drag(12, 10, 50, 10)
	if c := h.copied(); len(c) != 0 {
		t.Errorf("copied %q", c)
	}
	h.drag(66, 17, 90, 19)
	if c := h.copied(); len(c) != 0 {
		t.Errorf("copied %q", c)
	}
}

func TestMouseSelectionIsReverseVideoOnlyOnTheCells(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.hold(8, 9, 20, 11)
	got := h.reverseCells()
	want := map[[2]int]bool{}
	for x := 8; x < 63; x++ {
		want[[2]int{x, 9}] = true
	}
	for x := 0; x < 63; x++ {
		want[[2]int{x, 10}] = true
	}
	for x := 0; x <= 20; x++ {
		want[[2]int{x, 11}] = true
	}
	if len(got) != len(want) {
		t.Errorf("%d cells in reverse video, want %d", len(got), len(want))
	}
	for c := range want {
		if !got[c] {
			t.Fatalf("cell %v is not in reverse video", c)
		}
	}
	h.release(20, 11)
	if len(h.reverseCells()) != 0 {
		t.Error("reverse video remains after the release")
	}
}

func wideRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("w.go", "package main\n")
	r.Commit("first")
	r.Write("w.go", "package main\n\n// 日本語 abc 👨‍👩‍👧 def\nvar x = \"日本語\"\n")
	return r
}

func TestMouseWideCharactersAtTheEnds(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, wideRepo(t), 100, 24)
	y := h.rowOf("日本語 abc", 5, 23)
	line := h.lines()[y]
	x0 := ansi.StringWidth(line[:strings.Index(line, "日")])
	h.hold(x0+1, y, x0+3, y)
	if n := len(h.reverseCells()); n != 4 {
		t.Errorf("%d cells in reverse video, want 4", n)
	}
	h.release(x0+3, y)
	if got, _ := h.lastCopy(); got != "日本" {
		t.Errorf("copied %q, want 日本", got)
	}
	e0 := ansi.StringWidth(line[:strings.Index(line, "👨")])
	ew := ansi.StringWidth("👨‍👩‍👧")
	h.drag(e0+ew-1, y, e0+ew+3, y)
	if got, _ := h.lastCopy(); got != "👨‍👩‍👧 def" {
		t.Errorf("copied %q", got)
	}
	h.drag(e0-1, y, e0, y)
	if got, _ := h.lastCopy(); got != "👨‍👩‍👧" && got != " 👨‍👩‍👧" {
		t.Errorf("copied %q", got)
	}
}

func TestMouseSyntaxColoursKeepFrameAndText(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.poll()
	plain := h.lines()[10]
	h.hold(10, 10, 40, 10)
	h.raw()
	h.release(40, 10)
	got, _ := h.lastCopy()
	if got != runesAt(plain, 10, 41) {
		t.Errorf("copied %q, want %q", got, runesAt(plain, 10, 41))
	}
}

func TestMouseRefreshDuringDragCopiesTheFrameOfTheRelease(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newMouseHarness(t, r, 100, 24)
	before := h.lines()
	h.hold(8, 8, 20, 9)
	r.Write("a.go", goSource(8, "other"))
	r.Write("new.txt", "changed\n")
	h.poll()
	after := h.lines()
	want := strings.Join([]string{runesAt(after[8], 8, 63), runesAt(after[9], 0, 21)}, "\n")
	old := strings.Join([]string{runesAt(before[8], 8, 63), runesAt(before[9], 0, 21)}, "\n")
	if want == old {
		t.Fatal("the refresh did not change the selected rows")
	}
	h.release(20, 9)
	if got, _ := h.lastCopy(); got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

func TestMouseKeyDuringDragEndsIt(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.hold(8, 9, 20, 11)
	h.keys("j")
	if len(h.reverseCells()) != 0 {
		t.Error("the key did not end the selection")
	}
	h.release(20, 11)
	if c := h.copied(); len(c) != 0 {
		t.Errorf("copied %q", c)
	}
}

func TestMouseResizeDuringDragEndsIt(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.hold(8, 9, 20, 11)
	h.width, h.height = 90, 24
	h.send(tea.WindowSizeMsg{Width: 90, Height: 24})
	h.release(20, 11)
	if c := h.copied(); len(c) != 0 || len(h.reverseCells()) != 0 {
		t.Errorf("copied %q", c)
	}
}

func TestMouseNewPressEndsSelection(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.hold(8, 9, 20, 11)
	h.press(30, 14)
	if len(h.reverseCells()) != 0 {
		t.Error("the new press did not end the selection")
	}
	h.release(30, 14)
	if c := h.copied(); len(c) != 0 {
		t.Errorf("copied %q", c)
	}
}

func TestMouseIgnoredInInputState(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.keys(":")
	if h.a.input == nil {
		t.Fatal("the prompt is not open")
	}
	h.click(10, 11)
	h.drag(8, 9, 20, 11)
	h.wheel(10, 11, true)
	h.doubleClick(70, 7)
	p, ok := h.a.input.(*promptState)
	if !ok || p.in.Value() != "" {
		t.Error("the mouse changed the prompt")
	}
	if c := h.copied(); len(c) != 0 {
		t.Errorf("copied %q", c)
	}
	if h.diff().path != "a.go" {
		t.Error("the mouse opened a file")
	}
}

func TestMouseOtherButtonsAreIgnored(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.keys("<Tab>")
	h.mouse(tea.MouseClickMsg(tea.Mouse{X: 10, Y: 11, Button: tea.MouseRight}))
	h.mouse(tea.MouseMotionMsg(tea.Mouse{X: 20, Y: 11, Button: tea.MouseRight}))
	h.mouse(tea.MouseReleaseMsg(tea.Mouse{X: 20, Y: 11, Button: tea.MouseRight}))
	if h.a.bodyFocus() || len(h.copied()) != 0 {
		t.Error("the right button had an effect")
	}
}

func TestMouseTextScreenWheelAndClick(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.run(h.a.push(newTextScreen(h.a, "message", "message", numberedLines(60))))
	if h.top().name() == "diff" {
		t.Fatal("the message did not open")
	}
	before := h.screen()
	h.click(10, 8)
	if h.screen() != before {
		t.Error("a click changed the text screen")
	}
	h.wheel(10, 8, true)
	if h.screen() == before {
		t.Error("the wheel did not scroll the text screen")
	}
	h.wheel(10, 8, false)
	if h.screen() != before {
		t.Error("the wheel up did not come back")
	}
}

func TestMouseAtEverySizeAndOutside(t *testing.T) {
	t.Parallel()
	sizes := [][2]int{{0, 0}, {1, 1}, {10, 3}, {40, 10}, {80, 24}, {200, 50}}
	for _, sz := range sizes {
		t.Run(fmt.Sprint(sz), func(t *testing.T) {
			t.Parallel()
			h := newMouseHarness(t, dirtyRepo(t), sz[0], sz[1])
			pts := []int{-5, 0, 1, 9, 79, 500}
			for _, x := range pts {
				for _, y := range pts {
					h.click(x, y)
					h.doubleClick(x, y)
					h.wheel(x, y, true)
					h.wheel(x, y, false)
					h.hold(x, y, y, x)
					h.raw()
					h.release(y, x)
				}
			}
			h.drag(0, 0, sz[0], sz[1])
			h.raw()
		})
	}
}

func numberedLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

func TestMouseKeysViewWheelAndClick(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 100, 24)
	h.command("keys")
	before := h.screen()
	h.wheel(10, 8, true)
	if h.screen() == before {
		t.Error("the wheel did not scroll the keys view")
	}
	h.click(10, 8)
	h.click(10, 8)
	if h.top().name() != "keys" || len(h.a.stack) != 2 {
		t.Errorf("a click opened %s", h.top().name())
	}
}
