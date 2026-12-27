package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/config"
	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
)

var wrapFill = strings.Repeat("abcd efgh ijkl ", 20)

// wrapRepo has f.txt with 100 lines. The lines 3, 4, 5, 20 and 90 are changed to long lines.
// The line 90 holds one Q at its end, so that a search for Q finds a cell in the last row of a wrapped line.
func wrapRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var a, b strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&a, "row %d\n", i)
		switch i {
		case 3, 4, 5, 20:
			fmt.Fprintf(&b, "L%d %send%d\n", i, wrapFill, i)
		case 90:
			fmt.Fprintf(&b, "L%d %sQ\n", i, wrapFill)
		default:
			fmt.Fprintf(&b, "row %d\n", i)
		}
	}
	r.Write("f.txt", a.String())
	r.Commit("init")
	r.Write("f.txt", b.String())
	return r
}

func newWrapHarness(t *testing.T, r *testutil.Repo, w, h int) *harness {
	t.Helper()
	return newHarnessConfig(t, r, w, h, wrapConfig())
}

func wrapOpen(t *testing.T) *harness {
	t.Helper()
	h := newWrapHarness(t, wrapRepo(t), 120, 40)
	h.openBody("f.txt")
	return h
}

func (h *harness) wrapped() bool { return h.diff().dv.Wrap() }

func (h *harness) rowsWith(sub string) int {
	n := 0
	for _, l := range h.lines() {
		if strings.Contains(l, sub) {
			n++
		}
	}
	return n
}

// bodyCut reports whether a row of the body ends with the mark of a cut line.
func (h *harness) bodyCut() bool {
	b := h.a.rects.body
	for y, l := range h.lines() {
		if y < b.Y || y >= b.Y+b.H {
			continue
		}
		r := []rune(l)
		if b.X+b.W <= len(r) && strings.Contains(string(r[b.X:b.X+b.W]), "…") {
			return true
		}
	}
	return false
}

func (h *harness) textWrap() bool {
	h.t.Helper()
	s, ok := h.a.top().(*textScreen)
	if !ok {
		h.t.Fatalf("top screen is %s", h.a.top().name())
	}
	return s.tv.Wrap()
}

func (h *harness) lineAt(text string) int {
	h.t.Helper()
	for i, l := range h.diff().dv.File().Lines {
		if strings.HasPrefix(l.Text, text) && l.Kind == diff.Added {
			return i
		}
	}
	h.t.Fatalf("no added line %q", text)
	return -1
}

func (h *harness) wrapCursor() int {
	h.t.Helper()
	i, ok := h.diff().dv.CursorLine()
	if !ok {
		h.t.Fatal("no cursor line")
	}
	return i
}

func TestWrapOptionStartsTheDiffView(t *testing.T) {
	t.Parallel()
	on := newWrapHarness(t, wrapRepo(t), 120, 40)
	on.openBody("f.txt")
	if !on.wrapped() {
		t.Fatal("the diff view has wrap off with the default option")
	}
	if got := on.screen(); on.bodyCut() || on.rowsWith("ijkl") < 3 {
		t.Errorf("a long line does not show on several rows:\n%s", got)
	}
	off := newHarness(t, wrapRepo(t), 120, 40)
	off.openBody("f.txt")
	if off.wrapped() {
		t.Fatal("the diff view has wrap on with wrap = false")
	}
	if got := off.screen(); !off.bodyCut() {
		t.Errorf("a long line is not cut:\n%s", got)
	}
}

func TestWrapOptionIsAppliedAtTheCreationOfTheView(t *testing.T) {
	t.Parallel()
	for _, wrap := range []bool{true, false} {
		cfg := testConfig()
		cfg.Diff.Wrap = wrap
		h := newHarnessConfig(t, wrapRepo(t), 120, 40, cfg)
		d := newDiffScreen(h.a, git.Pair{Kind: git.PairSides, Base: git.Index(), Compare: git.Worktree()}, "", "")
		if d.dv.Wrap() != wrap {
			t.Errorf("wrap %v: a new diff view has wrap %v", wrap, d.dv.Wrap())
		}
		if ts := newTextScreen(h.a, "x", "x", "text"); ts.tv.Wrap() != wrap {
			t.Errorf("wrap %v: a new text view has wrap %v", wrap, ts.tv.Wrap())
		}
	}
}

func TestWrapOptionStartsTheTextViews(t *testing.T) {
	t.Parallel()
	long := longText + "\nline two\n"
	for _, wrap := range []bool{true, false} {
		cfg := testConfig()
		cfg.Diff.Wrap = wrap
		h := newHarnessConfig(t, xRepo(t), 60, 30, cfg)
		h.startOp(failOp("Stage xy", long))
		h.finishOps()
		if h.a.top().name() != "output" || h.textWrap() != wrap {
			t.Fatalf("wrap %v: output view %s wrap %v", wrap, h.a.top().name(), h.textWrap())
		}
		if cut := h.bodyCut(); cut == wrap {
			t.Errorf("wrap %v: cut %v in\n%s", wrap, cut, h.screen())
		}
		if wrap && h.rowsWith("words in a line") < 3 {
			t.Errorf("the line does not show on several rows:\n%s", h.screen())
		}
		h.keys("<Esc>")
		h.run(h.a.push(newTextScreen(h.a, "message", "message", "x")))
		if h.a.top().name() != "message" || h.textWrap() != wrap {
			t.Errorf("wrap %v: the message view has wrap %v", wrap, h.textWrap())
		}
	}
}

func TestWrapKeyTogglesTheDiffBody(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.keys("w")
	if h.wrapped() || !h.bodyCut() || h.message() != "" {
		t.Errorf("after w: wrap %v, message %q\n%s", h.wrapped(), h.message(), h.screen())
	}
	h.keys("w")
	if !h.wrapped() || h.bodyCut() {
		t.Errorf("after the second w: wrap %v", h.wrapped())
	}
}

func TestWrapKeyDoesNothingWithTheTreeFocus(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.keys("<Tab>")
	if h.diff().bodyFocused {
		t.Fatal("the tree has no focus")
	}
	before := h.screen()
	h.keys("w")
	if !h.wrapped() || h.screen() != before || h.message() != "" {
		t.Errorf("w changed the view with the tree focus: wrap %v, message %q", h.wrapped(), h.message())
	}
	h.keys("<Tab>", "w")
	if h.wrapped() {
		t.Error("w does not work after the focus returns to the body")
	}
}

func TestWrapKeyInTheTextViews(t *testing.T) {
	t.Parallel()
	open := map[string]func(h *harness){
		"output":  func(h *harness) { h.startOp(failOp("Stage xy", longText+"\nline two\n")); h.finishOps() },
		"message": func(h *harness) { h.run(h.a.push(newTextScreen(h.a, "message", "message", longText+"\n"))) },
	}
	for name, f := range open {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newWrapHarness(t, xRepo(t), 60, 30)
			f(h)
			if h.a.top().name() != name || !h.textWrap() {
				t.Fatalf("view %s wrap %v", h.a.top().name(), h.textWrap())
			}
			h.keys("w")
			if h.textWrap() || h.message() != "" {
				t.Errorf("after w: wrap %v, message %q", h.textWrap(), h.message())
			}
			if !h.bodyCut() {
				t.Errorf("the line is not cut:\n%s", h.screen())
			}
			h.keys("w")
			if !h.textWrap() {
				t.Error("the second w does not turn wrap on")
			}
		})
	}
}

func TestWrapKeyInATableDoesNothing(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{"branches", "commits"} {
		h := newTableHarness(t, xBranchRepo(t), 80, 20)
		h.command(cmd)
		before := h.screen()
		h.keys("w")
		if h.screen() != before || h.message() != "" || h.a.input != nil {
			t.Errorf("%s: w changed the table: message %q\n%s", cmd, h.message(), h.screen())
		}
	}
}

func TestWrapKeyInTheRawWindowDoesNothing(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, dirtyRepo(t), 80, 24)
	h.rawGit("log")
	h.feedRaw(longText + "\nsecond\n")
	win := h.win()
	if win.tv.Wrap() {
		t.Fatal("the raw window has wrap on")
	}
	before := h.screen()
	h.keys("w")
	if h.a.input != win || win.tv.Wrap() || h.screen() != before {
		t.Errorf("w changed the raw window:\n%s", h.screen())
	}
	h.keys("x")
	if h.screen() != before {
		t.Errorf("the key x and the key w do not act in the same way")
	}
}

func TestWrapKeyInTheInputStates(t *testing.T) {
	t.Parallel()
	t.Run("text box", func(t *testing.T) {
		t.Parallel()
		h := wrapOpen(t)
		h.keys("c")
		h.typeText("two words")
		if got := h.a.textBox().box.Value(); got != "two words" || !h.wrapped() {
			t.Errorf("box %q, wrap %v", got, h.wrapped())
		}
	})
	t.Run("confirmation", func(t *testing.T) {
		t.Parallel()
		h := wrapOpen(t)
		h.a.confirmOp("Discard f.txt?", []string{"Discard"}, "Discard", okOp("Discard"))
		h.keys("w")
		if h.a.input == nil || !h.wrapped() {
			t.Errorf("input %T, wrap %v", h.a.input, h.wrapped())
		}
	})
	t.Run("prompt", func(t *testing.T) {
		t.Parallel()
		h := wrapOpen(t)
		h.keys(":", "w")
		if h.a.input == nil || !h.wrapped() || !strings.Contains(h.screen(), ":w") {
			t.Errorf("input %T, wrap %v", h.a.input, h.wrapped())
		}
	})
	t.Run("search bar", func(t *testing.T) {
		t.Parallel()
		h := wrapOpen(t)
		h.keys("/", "w")
		if h.a.input == nil || !h.wrapped() {
			t.Errorf("input %T, wrap %v", h.a.input, h.wrapped())
		}
	})
}

func TestWrapEachViewHasItsOwnSetting(t *testing.T) {
	t.Parallel()
	cfg := wrapConfig()
	cfg.Diff.Wrap = false
	h := newHarnessConfig(t, wrapRepo(t), 120, 40, cfg)
	h.openBody("f.txt")
	h.keys("w")
	if !h.wrapped() {
		t.Fatal("w does not turn wrap on")
	}
	h.run(h.a.push(newTextScreen(h.a, "message", "message", "x")))
	if h.textWrap() {
		t.Error("the message view does not start with the option value")
	}
	h.keys("w", "<Esc>")
	if h.a.top().name() == "message" || !h.wrapped() {
		t.Errorf("the diff view lost its setting: wrap %v", h.wrapped())
	}
	h.run(h.a.push(newTextScreen(h.a, "message", "message", "x")))
	if h.textWrap() {
		t.Error("a new message view does not start with the option value")
	}
}

func TestWrapSecondDiffViewStartsWithTheOption(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, branchRepo(t), 120, 40)
	h.command("diff main feature")
	h.settle()
	d := h.diff()
	if !d.dv.Wrap() {
		t.Fatal("the first diff view has wrap off")
	}
	h.keys("w")
	if d.dv.Wrap() {
		t.Fatal("w does not turn wrap off")
	}
	h.command("commits")
	h.keys("<CR>")
	h.settle()
	if s, ok := h.a.top().(*diffScreen); !ok || s == d || !s.dv.Wrap() {
		t.Errorf("the diff view of a commit does not start with the option value: %T", h.a.top())
	}
}

func TestWrapSettingStaysAfterARefresh(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.keys("w")
	h.keys("<C-l>")
	h.settle()
	h.finishAllOps()
	if h.wrapped() {
		t.Error("a refresh turned wrap on")
	}
	h.keys("w")
	h.openFile("f.txt")
	if !h.wrapped() {
		t.Error("a second load of the file turned wrap off")
	}
}

func TestWrapSettingStaysInAFileChange(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, xRepo(t), 120, 30)
	h.openBody("a.txt")
	h.keys("w")
	h.openFile("b.txt")
	if h.diff().path != "b.txt" || h.wrapped() {
		t.Errorf("file %q, wrap %v", h.diff().path, h.wrapped())
	}
}

// A command opens a new view, and the new view starts with the option diff.wrap: the setting of the view that it replaces is not carried.
func TestWrapSwitchKeepsTheSettingOfTheView(t *testing.T) {
	t.Parallel()
	for _, start := range []bool{true, false} {
		r := xRepo(t)
		r.Git("add", "-A")
		h := newWrapHarness(t, r, 120, 30)
		h.openBody("a.txt")
		h.diff().dv.SetWrap(start)
		h.command("diff HEAD INDEX")
		h.openBody("a.txt")
		if !h.diff().inStagedView() || !h.wrapped() {
			t.Fatalf("start %v: staged pair %v, wrap %v, want the option value true", start, h.diff().inStagedView(), h.wrapped())
		}
		h.keys("w")
		if h.wrapped() {
			t.Fatalf("start %v: w did not turn wrap off in the staged pair", start)
		}
		h.command("diff")
		h.openBody("a.txt")
		if !h.diff().inChanges() || !h.wrapped() {
			t.Errorf("start %v: changes view %v, wrap %v after the command, want the option value true", start, h.diff().inChanges(), h.wrapped())
		}
	}
}

func TestWrapContextSettingIsNotCarriedBySwitch(t *testing.T) {
	t.Parallel()
	r := xRepo(t)
	r.Git("add", "a.txt")
	h := newHarness(t, r, 120, 30)
	h.openBody("a.txt")
	full := h.diff().dv.FullFile()
	h.keys("z")
	if h.diff().dv.FullFile() == full {
		t.Fatal("z does not toggle")
	}
	// The next view of the same file is the staged pair: it starts with the default.
	h.command("diff HEAD INDEX")
	h.settle()
	if !h.diff().inStagedView() {
		t.Fatalf("the staged pair is not open")
	}
	if got := h.diff().dv.FullFile(); got != full {
		t.Errorf("the new view carries the z setting: %v", got)
	}
}

func TestWrapMoveKeysDoNothingWithWrapOn(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	before := h.screen()
	h.keys("<Right>", "L", "<Left>", "H", "0")
	bx, by := center(h.a.rects.body)
	h.wheelAt(bx, by, tea.MouseWheelDown, tea.ModShift)
	h.wheelAt(bx, by, tea.MouseWheelRight, 0)
	if h.x() != 0 || h.screen() != before || h.message() != "" {
		t.Errorf("a move key acted with wrap on: offset %d, message %q", h.x(), h.message())
	}
	h.keys("w", "<Right>", "L")
	if got := h.x(); got != 2*scrollStep {
		t.Errorf("after w the offset is %d, want %d", got, 2*scrollStep)
	}
	h.wheelAt(bx, by, tea.MouseWheelUp, tea.ModShift)
	if got := h.x(); got != scrollStep {
		t.Errorf("shift and wheel: offset %d, want %d", got, scrollStep)
	}
}

func TestWrapStageHunk(t *testing.T) {
	t.Parallel()
	r := wrapRepo(t)
	h := newWrapHarness(t, r, 120, 40)
	h.openBody("f.txt")
	h.keys("J")
	h.keys("s")
	h.finishAllOps()
	got := cachedText(r)
	if !strings.Contains(got, "+L20 ") || strings.Contains(got, "L3 ") || strings.Contains(got, "L90") {
		t.Errorf("the index does not hold exactly the hunk of the line 20:\n%s", got)
	}
}

func TestWrapStageSelectedLines(t *testing.T) {
	t.Parallel()
	r := wrapRepo(t)
	h := newWrapHarness(t, r, 120, 40)
	h.openBody("f.txt")
	h.goLine(diff.Added, "L3 ")
	h.keys("V", "j", "s")
	h.finishAllOps()
	got := cachedText(r)
	for _, want := range []string{"+L3 ", "+L4 "} {
		if !strings.Contains(got, want) {
			t.Errorf("the index lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "L5 ") || strings.Contains(got, "\n-row") {
		t.Errorf("the index holds more than the two lines:\n%s", got)
	}
}

func TestWrapYankCopiesTheCompleteLine(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.goLine(diff.Added, "L20 ")
	yankEq(t, h, "yy", "L20 "+wrapFill+"end20")
}

func TestWrapCommentBoxIsBelowTheLastRowOfTheLine(t *testing.T) {
	t.Parallel()
	r := wrapRepo(t)
	h := newWrapHarness(t, r, 120, 40)
	h.openBody("f.txt")
	h.goLine(diff.Added, "L4 ")
	idx := h.wrapCursor()
	y, rows, ok := h.diff().dv.LineScreenRows(idx)
	if !ok || rows < 3 {
		t.Fatalf("the line shows on %d rows (ok %v)", rows, ok)
	}
	h.keys("c")
	tb := h.a.textBox()
	if tb == nil {
		t.Fatal("no text box")
	}
	span, ok := tb.anchor()
	if !ok || span.first != y || span.last != y+rows-1 {
		t.Fatalf("span %+v (ok %v), want %d to %d", span, ok, y, y+rows-1)
	}
	_, by, _, _ := boxRect(h.a.geo.bodyW, h.a.geo.bodyH, &span)
	if by != y+rows {
		t.Errorf("the box starts at row %d, the line ends at row %d", by, y+rows-1)
	}
	title := -1
	for i, l := range h.lines() {
		if strings.Contains(l, "Comment on") {
			title = i
		}
	}
	if want := h.a.geo.bodyY + y + rows; title != want {
		t.Errorf("the box shows at screen row %d, want %d", title, want)
	}
	if h.rowsWith("end4") != 1 {
		t.Errorf("the last row of the line is covered:\n%s", h.screen())
	}
	h.typeText("note")
	h.keys("<C-s>")
	h.finishAllOps()
	cs := draftOf(t, r).Comments
	if len(cs) != 1 || cs[0].StartLine != 4 || cs[0].EndLine != 4 || cs[0].Body != "note" {
		t.Errorf("comments %+v", cs)
	}
}

func TestWrapCommentBoxNeverCoversTheLine(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.goLine(diff.Added, "L20 ")
	idx := h.wrapCursor()
	h.keys("c")
	y, rows, ok := h.diff().dv.LineScreenRows(idx)
	if !ok {
		t.Fatal("the line is not on the screen")
	}
	span, _ := h.a.textBox().anchor()
	_, by, _, bh := boxRect(h.a.geo.bodyW, h.a.geo.bodyH, &span)
	if by < y+rows && by+bh > y {
		t.Errorf("the box rows %d to %d cover the line rows %d to %d", by, by+bh-1, y, y+rows-1)
	}
	if by != y+rows {
		t.Errorf("the box is not below the line: box at %d, line ends at %d", by, y+rows-1)
	}
}

func TestWrapClickOnASecondRowPutsTheCursorOnTheLine(t *testing.T) {
	t.Parallel()
	h := &mouseHarness{harness: newWrapHarness(t, wrapRepo(t), 120, 40), now: time.Unix(1000, 0)}
	h.a.now = func() time.Time { return h.now }
	h.openBody("f.txt")
	idx := h.lineAt("L4 ")
	y, rows, ok := h.diff().dv.LineScreenRows(idx)
	if !ok || rows < 3 {
		t.Fatalf("the line shows on %d rows (ok %v)", rows, ok)
	}
	body := h.a.rects.body
	h.click(body.X+10, body.Y+y+1)
	if got := h.wrapCursor(); got != idx {
		t.Errorf("the cursor is on line %d, want %d", got, idx)
	}
	h.click(body.X+10, body.Y+y+rows-1)
	if got := h.wrapCursor(); got != idx {
		t.Errorf("the cursor is on line %d after the click on the last row, want %d", got, idx)
	}
}

func TestWrapNextHunkShowsTheLine(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.keys("J")
	if got := h.diff().dv.File().Lines[h.wrapCursor()].Text; got != "row 20" {
		t.Fatalf("J reaches %q", got)
	}
	h.keys("j")
	idx := h.wrapCursor()
	if got := h.diff().dv.File().Lines[idx].Text; !strings.HasPrefix(got, "L20 ") {
		t.Fatalf("j reaches %q", got)
	}
	if _, rows, ok := h.diff().dv.LineScreenRows(idx); !ok || rows < 3 || h.rowsWith("end20") != 1 {
		t.Errorf("the line shows on %d rows (ok %v):\n%s", rows, ok, h.screen())
	}
	h.keys("K")
	if got := h.diff().dv.File().Lines[h.wrapCursor()].Text; got != "row 3" {
		t.Errorf("K reaches %q", got)
	}
}

func TestWrapSearchShowsTheRowOfTheMatch(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.keys("/")
	h.typeText("Q")
	h.keys("<CR>")
	idx := h.wrapCursor()
	if got := h.diff().dv.File().Lines[idx].Text; !strings.HasSuffix(got, "Q") {
		t.Fatalf("the cursor line is %q", got)
	}
	if _, _, ok := h.diff().dv.LineScreenRows(idx); !ok || !strings.Contains(h.screen(), "Q") {
		t.Errorf("the match is not on the screen:\n%s", h.screen())
	}
	h.keys("gg", "n")
	if got := h.diff().dv.File().Lines[h.wrapCursor()].Text; !strings.HasSuffix(got, "Q") {
		t.Errorf("n reaches %q", got)
	}
	if !strings.Contains(h.screen(), "Q") {
		t.Errorf("the match of n is not on the screen:\n%s", h.screen())
	}
}

func TestWrapKeyWaitsWhileAStageRuns(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newWrapHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "w")
	if !h.wrapped() || len(h.a.kq) != 1 {
		t.Errorf("wrap %v, %d keys wait, want wrap on and 1 key", h.wrapped(), len(h.a.kq))
	}
	h.finishAllOps()
	if got := cachedText(r); !strings.Contains(got, "+X10") || strings.Contains(got, "X25") {
		t.Errorf("wrong index:\n%s", got)
	}
	if len(h.a.kq) != 0 || h.opBusy() || h.wrapped() {
		t.Errorf("%d keys wait, busy %v, wrap %v", len(h.a.kq), h.opBusy(), h.wrapped())
	}
}

func TestWrapKeyWaitsWhileTheViewSettles(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newWrapHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s")
	pending := h.ops
	h.ops = nil
	cmd := h.hold(pending[0]())
	h.keys("w")
	if !h.wrapped() || len(h.a.kq) != 1 {
		t.Errorf("wrap %v, %d keys wait", h.wrapped(), len(h.a.kq))
	}
	h.run(cmd)
	h.finishAllOps()
	if h.wrapped() || len(h.a.kq) != 0 {
		t.Errorf("wrap %v, %d keys wait after the refresh", h.wrapped(), len(h.a.kq))
	}
	if got := cachedText(r); !strings.Contains(got, "+X10") || strings.Contains(got, "X25") {
		t.Errorf("wrong index:\n%s", got)
	}
}

func TestWrapKeyWaitsInTheQueueWithTheKeptKeys(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newWrapHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "s")
	if len(h.a.kq) != 1 {
		t.Fatalf("%d keys wait, want 1", len(h.a.kq))
	}
	h.keys("w")
	if len(h.a.kq) != 2 || !h.wrapped() || strings.Contains(h.message(), keysDroppedText) {
		t.Errorf("%d keys wait, wrap %v, message %q", len(h.a.kq), h.wrapped(), h.message())
	}
	h.finishAllOps()
	got := cachedText(r)
	if !strings.Contains(got, "+X10") || !strings.Contains(got, "+X25") || strings.Contains(got, "X40") {
		t.Errorf("wrong hunks in the index:\n%s", got)
	}
	if h.wrapped() || len(h.a.kq) != 0 {
		t.Errorf("wrap %v, %d keys wait at the end", h.wrapped(), len(h.a.kq))
	}
}

func TestWrapKeyIsKeptLikeZ(t *testing.T) {
	t.Parallel()
	a := keys.ToggleWrap
	if isMotion(a) || !queueable(a) || replayable(a) || readsView(a) || isScrollKey(a) {
		t.Errorf("the wrap key has the wrong class")
	}
	if replayable(keys.ToggleContext) != replayable(a) || queueable(keys.ToggleContext) != queueable(a) {
		t.Errorf("the wrap key and the key z have different rules")
	}
}

// altRepo has f.txt with 80 lines. Each odd line is changed to a long line that has the text C and its number.
func altRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var a, b strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&a, "row %d\n", i)
		if i%2 == 1 {
			fmt.Fprintf(&b, "C%d %s\n", i, wrapFill)
		} else {
			fmt.Fprintf(&b, "row %d\n", i)
		}
	}
	r.Write("f.txt", a.String())
	r.Commit("init")
	r.Write("f.txt", b.String())
	return r
}

func TestWrapKeptPageKeyReachesTheSameLineAfterW(t *testing.T) {
	t.Parallel()
	staged := func(burst bool) string {
		r := altRepo(t)
		h := newWrapHarness(t, r, 100, 30)
		h.openBody("f.txt")
		if burst {
			h.keys("s", "<C-d>", "w", "s")
		} else {
			h.keys("s")
			h.finishAllOps()
			h.keys("<C-d>", "w", "s")
		}
		h.finishAllOps()
		var out []string
		for _, l := range strings.Split(cachedText(r), "\n") {
			if strings.HasPrefix(l, "+C") {
				out = append(out, strings.Fields(l)[0])
			}
		}
		return strings.Join(out, ",")
	}
	seq, burst := staged(false), staged(true)
	if seq == "" || seq != burst {
		t.Errorf("in order: %q; typed at once: %q", seq, burst)
	}
}

func TestWrapKeyKeptKeysDoNotChangeTheHunksOfABurst(t *testing.T) {
	t.Parallel()
	staged := func(wrap bool, names ...string) string {
		r := wideHunks(t)
		cfg := testConfig()
		cfg.Diff.Wrap = wrap
		h := newHarnessConfig(t, r, 100, 36, cfg)
		h.openBody("f.txt")
		h.keys(names...)
		h.finishAllOps()
		return cachedText(r)
	}
	want := staged(false, "s", "J", "s", "J", "s", "J")
	for _, ks := range [][]string{
		{"s", "J", "s", "J", "s", "J"},
		{"s", "J", "s", "w", "J", "s", "J"},
		{"w", "s", "J", "w", "s", "w", "J", "s", "J"},
	} {
		if got := staged(true, ks...); got != want {
			t.Errorf("%v with wrap on:\nwant\n%s\ngot\n%s", ks, want, got)
		}
	}
}

func TestWrapKeyTypedWhileACommentSavesIsDropped(t *testing.T) {
	t.Parallel()
	h := wrapOpen(t)
	h.goLine(diff.Added, "L3 ")
	h.keys("c")
	h.typeText("note")
	pending := h.heldKeys("<C-s>")
	if h.a.savingBox() == nil {
		t.Fatal("the box does not save")
	}
	pending = tea.Batch(pending, h.heldKeys("w"))
	if !h.wrapped() {
		t.Fatal("w ran while the box saved")
	}
	h.run(pending)
	h.finishAllOps()
	if h.a.input != nil || !h.wrapped() {
		t.Errorf("input %T, wrap %v: the kept w must do nothing", h.a.input, h.wrapped())
	}
	if !strings.Contains(h.message(), textTypedDropped) {
		t.Errorf("message %q", h.message())
	}
}

func typedBeforeWrapLoad(t *testing.T, r *testutil.Repo, command string, ks ...string) *harness {
	t.Helper()
	h := newWrapHarness(t, r, 120, 36)
	h.keys(":")
	h.typeText(command)
	cmd := h.hold(keyMsg("<CR>"))
	h.keys(ks...)
	h.run(cmd)
	h.settle()
	return h
}

func TestWrapKeyKeptAfterAReviewKeyGoesIntoTheBox(t *testing.T) {
	t.Parallel()
	h := typedBeforeWrapLoad(t, wrapRepo(t), "diff", "c", "w", "x")
	if tb := h.a.textBox(); tb != nil {
		if got := tb.box.Value(); got != "wx" {
			t.Errorf("box %q", got)
		}
	}
	if !h.wrapped() {
		t.Error("a kept w turned wrap off")
	}
}

func TestWrapKeyBeforeTheFirstLoadIsKeptForTheNewView(t *testing.T) {
	t.Parallel()
	h := typedBeforeWrapLoad(t, wrapRepo(t), "diff", "w")
	if h.wrapped() {
		t.Error("the new view does not have the toggle of the kept w")
	}
}

func TestWrapHasNoLegendHint(t *testing.T) {
	t.Parallel()
	for _, s := range legendStates() {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			h := s.open(t)
			if hint, ok := h.legendHint("w"); ok {
				t.Errorf("the legend has a hint for w: %+v", hint)
			}
		})
	}
}

func TestWrapKeysListTheKey(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	body := keysText(h)
	for _, want := range []string{"w  wrap or cut long lines  :diff", "w  wrap or cut long lines  text-view"} {
		if !strings.Contains(body, want) {
			t.Errorf("the keys view lacks %q", want)
		}
	}
}

func TestWrapKeyIsBoundInTheBodies(t *testing.T) {
	t.Parallel()
	for _, c := range []keys.Context{keys.DiffBody, keys.TextView} {
		got := map[keys.Action]bool{}
		for _, b := range keys.Bindings(c) {
			got[b.Action] = true
		}
		if !got[keys.ToggleWrap] {
			t.Errorf("%s does not bind %s", c, keys.ToggleWrap)
		}
	}
}

func TestWrapConfigDefaultIsOn(t *testing.T) {
	t.Parallel()
	a := New(Options{Config: config.Default()}).(*Model)
	if !a.cfg.Diff.Wrap {
		t.Error("the default option is off")
	}
}

// shortWrapRepo has f.txt with 60 lines. The line 30 is a long line of two or three rows. The line 31 has the marker END.
func shortWrapRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var a, b strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&a, "row %d\n", i)
		if i == 30 {
			fmt.Fprintf(&b, "S%s END\n", strings.Repeat(" ab cd", 25))
		} else {
			fmt.Fprintf(&b, "row %d\n", i)
		}
	}
	r.Write("f.txt", a.String())
	r.Commit("init")
	r.Write("f.txt", b.String())
	return r
}

func tallRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var a, b strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&a, "row %d\n", i)
		if i == 5 {
			fmt.Fprintf(&b, "T%sEND\n", strings.Repeat("abcd efgh ", 301))
		} else {
			fmt.Fprintf(&b, "row %d\n", i)
		}
	}
	r.Write("f.txt", a.String())
	r.Commit("init")
	r.Write("f.txt", b.String())
	return r
}

// wantBoxBelowTheEnd checks that the box starts at the row after the row that holds END, with the least height, and that the row of END shows.
func (h *harness) wantBoxBelowTheEnd() {
	h.t.Helper()
	tb := h.a.textBox()
	if tb == nil {
		h.t.Fatal("no text box")
	}
	span, ok := tb.anchor()
	if !ok {
		h.t.Fatal("the box has no anchor")
	}
	_, by, _, bh := boxRect(h.a.geo.bodyW, h.a.geo.bodyH, &span)
	if by != span.last+1 || bh < boxMinRows {
		h.t.Errorf("span %+v, box at %d with %d rows, bodyH %d", span, by, bh, h.a.geo.bodyH)
	}
	lines := h.lines()
	if row := h.a.geo.bodyY + by - 1; row < 0 || row >= len(lines) || !strings.Contains(lines[row], "END") {
		h.t.Errorf("the row above the box does not hold the end of the line:\n%s", h.screen())
	}
}

func TestWrapCommentOnATwoRowLineAtTheBottom(t *testing.T) {
	t.Parallel()
	r := shortWrapRepo(t)
	// The mark cell widens the gutter, so 120 cells keep the line on two or three rows.
	h := newWrapHarness(t, r, 120, 24)
	h.openBody("f.txt")
	h.goLine(diff.Added, "S ab")
	idx := h.wrapCursor()
	if _, rows, _ := h.diff().dv.LineScreenRows(idx); rows < 2 || rows > 3 {
		t.Fatalf("the line shows on %d rows", rows)
	}
	h.keys("c")
	h.wantBoxBelowTheEnd()
	h.typeText("note")
	h.keys("<C-s>")
	h.finishAllOps()
	if cs := draftOf(t, r).Comments; len(cs) != 1 || cs[0].StartLine != 30 || cs[0].EndLine != 30 {
		t.Errorf("comments %+v", cs)
	}
}

func TestWrapCommentOnALineThatTheBottomCuts(t *testing.T) {
	t.Parallel()
	r := shortWrapRepo(t)
	h := newWrapHarness(t, r, 100, 24)
	h.openBody("f.txt")
	h.goLine(diff.Added, "S ab")
	idx := h.wrapCursor()
	y, _, _ := h.diff().dv.LineScreenRows(idx)
	h.diff().dv.Scroll(-(h.a.geo.bodyH - 1 - y))
	if got := h.wrapCursor(); got != idx {
		t.Fatalf("the cursor moved to line %d", got)
	}
	if y, rows, ok := h.diff().dv.LineScreenRows(idx); !ok || y != h.a.geo.bodyH-1 || rows != 1 {
		t.Fatalf("the line is at row %d with %d rows (ok %v)", y, rows, ok)
	}
	h.keys("c")
	h.wantBoxBelowTheEnd()
	h.typeText("note")
	h.keys("<C-s>")
	h.finishAllOps()
	if cs := draftOf(t, r).Comments; len(cs) != 1 || cs[0].StartLine != 30 {
		t.Errorf("comments %+v", cs)
	}
}

func TestWrapCommentOnALineTallerThanTheBody(t *testing.T) {
	t.Parallel()
	r := tallRepo(t)
	h := newWrapHarness(t, r, 80, 20)
	h.openBody("f.txt")
	h.goLine(diff.Added, "Tabcd")
	h.keys("c")
	h.wantBoxBelowTheEnd()
	if got := h.screen(); !strings.Contains(got, "abcd efgh") {
		t.Errorf("the box covers the complete line:\n%s", got)
	}
	h.typeText("tall")
	h.keys("<C-s>")
	h.finishAllOps()
	if cs := draftOf(t, r).Comments; len(cs) != 1 || cs[0].StartLine != 5 || cs[0].EndLine != 5 {
		t.Errorf("comments %+v", cs)
	}
}

func TestWrapCommentWithWrapOffDoesNotScroll(t *testing.T) {
	t.Parallel()
	h := newHarness(t, tallRepo(t), 80, 20)
	h.openBody("f.txt")
	h.goLine(diff.Added, "Tabcd")
	y, rows, _ := h.diff().dv.LineScreenRows(h.wrapCursor())
	h.keys("c")
	if y2, rows2, _ := h.diff().dv.LineScreenRows(h.wrapCursor()); y2 != y || rows2 != rows {
		t.Errorf("the line moved from %d (%d rows) to %d (%d rows)", y, rows, y2, rows2)
	}
}

func TestWrapUnstageSelectedLines(t *testing.T) {
	t.Parallel()
	r := wrapRepo(t)
	r.Git("add", "f.txt")
	h := newWrapHarness(t, r, 120, 40)
	h.openBody("f.txt")
	if !h.diff().inChanges() || !h.wrapped() {
		t.Fatalf("changes %v, wrap %v", h.diff().inChanges(), h.wrapped())
	}
	h.goLine(diff.Added, "L3 ")
	h.keys("V", "j", "u")
	h.finishAllOps()
	got := cachedText(r)
	for _, bad := range []string{"+L3 ", "+L4 "} {
		if strings.Contains(got, bad) {
			t.Errorf("the index still holds %q:\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "+L5 ") || !strings.Contains(got, "+L20 ") {
		t.Errorf("the index lost other lines:\n%s", got)
	}
	if !h.wrapped() || h.diff().dv.File().Lines[h.lineAt("L3 ")].Stage != diff.Unstaged || h.diff().dv.File().Lines[h.lineAt("L5 ")].Stage != diff.Staged {
		t.Errorf("the rows do not show the lines L3 as unstaged and L5 as staged")
	}
}

func TestWrapCursorLineStaysOnTheScreenAfterAStage(t *testing.T) {
	t.Parallel()
	h := newWrapHarness(t, wrapRepo(t), 80, 30)
	h.openBody("f.txt")
	h.goLine(diff.Added, "L20 ")
	h.keys("s")
	h.finishAllOps()
	idx, ok := h.diff().dv.CursorLine()
	if !ok {
		t.Fatal("no cursor")
	}
	if _, _, ok := h.diff().dv.LineScreenRows(idx); !ok {
		t.Errorf("the cursor line is not on the screen after the stage:\n%s", h.screen())
	}
}

// A w typed while :diff HEAD INDEX opens toggles the new view.
func TestWrapKeyTypedWhileTheSwitchOpensIsCarried(t *testing.T) {
	t.Parallel()
	r := xRepo(t)
	r.Git("add", "a.txt")
	h := newWrapHarness(t, r, 120, 30)
	h.openBody("a.txt")
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("w")
	h.run(cmd)
	h.settle()
	if !h.diff().inStagedView() || h.wrapped() {
		t.Errorf("staged %v, wrap %v: the new view must carry the toggle", h.diff().inStagedView(), h.wrapped())
	}
}

func TestWrapCommentOnAnUpwardSelectionKeepsTheCursorOnTheScreen(t *testing.T) {
	t.Parallel()
	for _, save := range []bool{true, false} {
		r := wrapRepo(t)
		h := newWrapHarness(t, r, 80, 24)
		h.openBody("f.txt")
		h.goLine(diff.Added, "L5 ")
		h.keys("V", "k", "k")
		cursor := h.wrapCursor()
		if got := h.diff().dv.File().Lines[cursor].Text; !strings.HasPrefix(got, "L3 ") {
			t.Fatalf("the cursor is on %q", got[:3])
		}
		h.keys("c")
		if h.a.textBox() == nil {
			t.Fatal("no text box")
		}
		if _, _, ok := h.diff().dv.LineScreenRows(cursor); !ok {
			t.Errorf("save %v: the cursor line left the screen:\n%s", save, h.screen())
		}
		if save {
			h.typeText("n")
			h.keys("<C-s>")
			h.finishAllOps()
			if cs := draftOf(t, r).Comments; len(cs) != 1 || cs[0].StartLine != 3 || cs[0].EndLine != 5 {
				t.Errorf("comments %+v", cs)
			}
		} else {
			h.keys("<Esc>")
			if _, _, ok := h.diff().dv.LineScreenRows(h.wrapCursor()); !ok {
				t.Errorf("after Esc the cursor line is not on the screen:\n%s", h.screen())
			}
		}
	}
}

func TestWrapCommentDoesNotScrollWhenTheBoxDoesNotOpen(t *testing.T) {
	t.Parallel()
	r := shortWrapRepo(t)
	h := newWrapHarness(t, r, 16, 24)
	h.openBody("f.txt")
	h.goLine(diff.Added, "S ab")
	idx := h.wrapCursor()
	y, _, _ := h.diff().dv.LineScreenRows(idx)
	h.diff().dv.Scroll(-(h.a.geo.bodyH - 1 - y))
	y0, rows0, _ := h.diff().dv.LineScreenRows(idx)
	h.keys("c")
	if m := strings.TrimSuffix(h.message(), "…"); h.a.textBox() != nil || !strings.HasPrefix(tooSmallDialog, m) || m == "" {
		t.Fatalf("box %v, message %q", h.a.textBox() != nil, h.message())
	}
	if y1, rows1, _ := h.diff().dv.LineScreenRows(idx); y1 != y0 || rows1 != rows0 {
		t.Errorf("the body moved: row %d (%d rows) to row %d (%d rows)", y0, rows0, y1, rows1)
	}
}
