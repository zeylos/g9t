package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
)

var longText = strings.Repeat("long words in a line ", 12)

// xRepo has a.txt with changes at lines 2 and 50, and b.txt with one change. The changed lines are long.
func xRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var a, b, c strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&a, "line %d\n", i)
		if i == 2 || i == 50 {
			fmt.Fprintf(&b, "line %d %s\n", i, longText)
		} else {
			fmt.Fprintf(&b, "line %d\n", i)
		}
		if i == 5 {
			fmt.Fprintf(&c, "line %d %s\n", i, longText)
		} else {
			fmt.Fprintf(&c, "line %d\n", i)
		}
	}
	r.Write("a.txt", a.String())
	r.Write("b.txt", a.String())
	r.Commit("init")
	r.Write("a.txt", b.String())
	r.Write("b.txt", c.String())
	return r
}

func xBranchRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := branchRepo(t)
	r.Git("branch", "feature-with-a-very-long-name-that-needs-room-on-the-right-side")
	r.Write("long.txt", "long\n")
	r.Git("add", "long.txt")
	r.Commit("a very long subject line that needs room on the right side of the table")
	return r
}

type xCase struct {
	name  string
	build func(t *testing.T) *harness
}

func xCases() []xCase {
	return []xCase{
		{"diff body", func(t *testing.T) *harness {
			h := newHarness(t, xRepo(t), 80, 30)
			h.openBody("a.txt")
			return h
		}},
		{"pull request diff", func(t *testing.T) *harness {
			e := newPREnvWith(t, prRemoteURL, "TWO "+longText)
			e.answerGitHub(e.head)
			h := e.harness(80, 30)
			openedPR(t, e, h)
			h.openFile("a.txt")
			h.a.setFocusBody(true)
			return h
		}},
		{"branches table", func(t *testing.T) *harness {
			h := newTableHarness(t, xBranchRepo(t), 50, 20)
			h.command("branches")
			return h
		}},
		{"commits table", func(t *testing.T) *harness {
			h := newTableHarness(t, xBranchRepo(t), 50, 20)
			h.command("commits")
			return h
		}},
		{"review table", func(t *testing.T) *harness {
			h := newHarness(t, xRepo(t), 50, 30)
			h.openBody("a.txt")
			h.comment(diff.Added, "2", "A note. "+longText)
			h.command("review")
			return h
		}},
		{"pull request table", func(t *testing.T) *harness {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			h := e.harness(40, 20)
			h.command("pr")
			return h
		}},
		{"remotes table", func(t *testing.T) *harness {
			r := plainRepo(t)
			fakeRemote(r, "origin", "https://example.invalid/"+strings.Repeat("long/", 12)+"repository.git", "main")
			h := newHarness(t, r, 40, 20)
			h.command("remotes")
			return h
		}},
		{"views table", func(t *testing.T) *harness {
			h := newHarness(t, xRepo(t), 40, 30)
			h.keys("<C-a>")
			return h
		}},
		{"keys view", func(t *testing.T) *harness {
			h := newHarness(t, xRepo(t), 60, 30)
			h.keys("?")
			return h
		}},
		{"output view", func(t *testing.T) *harness {
			h := newHarness(t, xRepo(t), 60, 30)
			h.startOp(failOp("Stage xy", longText+"\nline two\n"))
			h.finishOps()
			return h
		}},
	}
}

func (h *harness) x() int {
	h.t.Helper()
	m := h.a.topBodyX()
	if m == nil {
		h.t.Fatalf("screen %s has no moving body", h.a.top().name())
	}
	return m.X()
}

// region returns the cells of a rectangle as text with the style of each cell, so that the colours count.
func (h *harness) region(r Rect) []string {
	h.t.Helper()
	var out []string
	for y, line := range strings.Split(h.raw(), "\n") {
		if y < r.Y || y >= r.Y+r.H {
			continue
		}
		var b strings.Builder
		var style string
		x := 0
		var st byte
		for s := line; s != ""; {
			seq, w, n, nst := ansi.DecodeSequence(s, st, nil)
			st = nst
			s = s[n:]
			if w == 0 {
				switch {
				case seq == "\x1b[m" || seq == "\x1b[0m":
					style = ""
				case strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m"):
					style += seq
				}
				continue
			}
			if x >= r.X && x < r.X+r.W {
				b.WriteString(style + "|" + seq)
			}
			x += w
		}
		out = append(out, b.String())
	}
	return out
}

func (h *harness) wantStill(before, after []string, what string) {
	h.t.Helper()
	if !slices.Equal(before, after) {
		h.t.Errorf("%s changed:\n%s\n--\n%s", what, strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
}

func TestScrollXKeysOfEachScreen(t *testing.T) {
	t.Parallel()
	for _, c := range xCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.build(t)
			h.raw()
			if got := h.x(); got != 0 {
				t.Fatalf("start offset %d", got)
			}
			legend, tree := h.region(h.a.rects.legend), h.region(h.a.rects.tree)
			bodyBefore := h.region(h.a.rects.body)
			first := scrollStep
			switch h.a.top().(type) {
			case *diffScreen, *textScreen:
			default:
				first = 1
			}
			h.keys("<Right>")
			if got := h.x(); got != first {
				t.Fatalf("<Right>: offset %d, want %d", got, first)
			}
			// At offset 1 a table can look as at offset 0, when the present layout is already the full layout cut at the right.
			if first == scrollStep && slices.Equal(bodyBefore, h.region(h.a.rects.body)) {
				t.Errorf("<Right> does not change the body")
			}
			h.wantStill(legend, h.region(h.a.rects.legend), "the legend")
			h.wantStill(tree, h.region(h.a.rects.tree), "the tree")
			h.keys("L")
			if got := h.x(); got != first+scrollStep {
				t.Fatalf("L: offset %d", got)
			}
			if slices.Equal(bodyBefore, h.region(h.a.rects.body)) {
				t.Errorf("two moves do not change the body")
			}
			h.keys("<Left>")
			if got := h.x(); got != first {
				t.Fatalf("<Left>: offset %d", got)
			}
			h.keys("H")
			if got := h.x(); got != 0 {
				t.Fatalf("H: offset %d", got)
			}
			h.keys("<Left>", "H")
			if got := h.x(); got != 0 || h.message() != "" {
				t.Errorf("press at the limit: offset %d, message %q", got, h.message())
			}
			h.keys("L", "L", "0")
			if got := h.x(); got != 0 {
				t.Errorf("0: offset %d", got)
			}
			h.keys("L", "0", "0")
			if got := h.x(); got != 0 {
				t.Errorf("second 0: offset %d", got)
			}
			h.wantStill(legend, h.region(h.a.rects.legend), "the legend after the moves")
			h.wantStill(tree, h.region(h.a.rects.tree), "the tree after the moves")
		})
	}
}

func TestScrollXTreeFocusDoesNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys("L")
	h.keys("<Tab>")
	if h.diff().bodyFocused {
		t.Fatal("the tree has no focus")
	}
	before := h.screen()
	h.keys("<Right>", "L", "<Left>", "H", "0")
	if got := h.x(); got != scrollStep {
		t.Errorf("offset %d with the tree focus, want %d", got, scrollStep)
	}
	if h.screen() != before {
		t.Errorf("the screen changed with the tree focus:\n%s\n--\n%s", before, h.screen())
	}
}

func TestScrollXTreeContextsDoNotBindTheKeys(t *testing.T) {
	t.Parallel()
	for _, ctx := range []keys.Context{keys.Tree, keys.TreeDiff, keys.Motion, keys.Global, keys.Card} {
		for _, b := range keys.Bindings(ctx) {
			if isScrollX(b.Action) {
				t.Errorf("%s binds %s", ctx, b.Action)
			}
		}
	}
}

func isScrollX(act keys.Action) bool {
	return act == keys.ScrollLeft || act == keys.ScrollRight || act == keys.ScrollStart
}

func TestScrollXInputStates(t *testing.T) {
	t.Parallel()
	all := []string{"<Right>", "<Left>", "0", "H", "L"}
	cursor := []string{"<Right>", "<Left>"}
	states := []struct {
		name string
		open func(h *harness)
		keys []string
	}{
		{"prompt", func(h *harness) { h.keys(":") }, all},
		{"search bar", func(h *harness) { h.keys("/") }, cursor},
		{"text box", func(h *harness) { h.keys("c") }, all},
		{"confirmation", func(h *harness) {
			h.a.confirmOp("Discard a.txt?", []string{"Discard"}, "Discard", okOp("Discard"))
		}, all},
		{"theme picker", func(h *harness) { h.command("theme") }, all},
	}
	for _, s := range states {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, xRepo(t), 100, 30)
			h.openBody("a.txt")
			h.keys("L")
			s.open(h)
			if h.a.input == nil {
				t.Fatal("no input state")
			}
			before := h.a.topBodyX().X()
			h.keys(s.keys...)
			if got := h.a.topBodyX().X(); got != before {
				t.Errorf("the body moved from %d to %d", before, got)
			}
			if h.a.input == nil {
				t.Errorf("the input closed")
			}
		})
	}
}

func TestScrollXInputLineKeepsCursorKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys(":")
	h.typeText("ab")
	h.keys("<Left>", "X", "L", "0")
	if got := h.screen(); !strings.Contains(got, "aXL0b") {
		t.Errorf("the prompt does not hold the text aXL0b:\n%s", got)
	}
	if h.x() != 0 {
		t.Errorf("the body moved")
	}
}

func TestScrollXKeepsTheOffsetOfAView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys("L", "L")
	h.keys("?")
	if got := h.x(); got != 0 {
		t.Errorf("the keys view starts at %d", got)
	}
	h.keys("L")
	h.keys("<Esc>", "<Esc>")
	if h.top().name() == "keys" {
		t.Fatal("the keys view is still open")
	}
	if got := h.x(); got != 2*scrollStep {
		t.Errorf("after <Esc> the offset is %d, want %d", got, 2*scrollStep)
	}
	h.keys("<C-a>")
	if got := h.x(); got != 0 {
		t.Errorf("the views table starts at %d", got)
	}
	h.keys("<Esc>")
	if got := h.x(); got != 2*scrollStep {
		t.Errorf("after the views table the offset is %d", got)
	}
}

func TestScrollXNewFileStartsAtZero(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys("L")
	h.openFile("b.txt")
	if got := h.x(); got != 0 {
		t.Errorf("the new file starts at %d", got)
	}
}

func TestScrollXStageKeepsTheOffset(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys("L")
	h.keys("s")
	h.finishAllOps()
	if h.diff().path != "a.txt" {
		t.Fatalf("the view shows %q", h.diff().path)
	}
	if got := h.x(); got != scrollStep {
		t.Errorf("after the stage the offset is %d, want %d", got, scrollStep)
	}
}

func (h *harness) wheelAt(x, y int, b tea.MouseButton, mod tea.KeyMod) {
	h.t.Helper()
	h.send(tea.MouseWheelMsg(tea.Mouse{X: x, Y: y, Button: b, Mod: mod}))
}

func center(r Rect) (int, int) { return r.X + r.W/2, r.Y + r.H/2 }

func TestScrollXMouse(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.raw()
	bx, by := center(h.a.rects.body)
	h.wheelAt(bx, by, tea.MouseWheelDown, tea.ModShift)
	if got := h.x(); got != scrollStep {
		t.Fatalf("shift and wheel down: offset %d", got)
	}
	h.wheelAt(bx, by, tea.MouseWheelRight, 0)
	if got := h.x(); got != 2*scrollStep {
		t.Errorf("wheel right: offset %d", got)
	}
	h.wheelAt(bx, by, tea.MouseWheelLeft, 0)
	h.wheelAt(bx, by, tea.MouseWheelUp, tea.ModShift)
	if got := h.x(); got != 0 {
		t.Errorf("wheel left and shift wheel up: offset %d", got)
	}
	h.wheelAt(bx, by, tea.MouseWheelUp, tea.ModShift)
	if got := h.x(); got != 0 {
		t.Errorf("at the limit: offset %d", got)
	}

	h.wheelAt(bx, by, tea.MouseWheelDown, 0)
	if got := h.x(); got != 0 {
		t.Errorf("the plain wheel moved the body to %d", got)
	}

	h.keys("L")
	tr, lg := h.a.rects.tree, h.a.rects.legend
	before := h.screen()
	tx, ty := center(tr)
	lx, ly := center(lg)
	for _, b := range []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp, tea.MouseWheelRight, tea.MouseWheelLeft} {
		h.wheelAt(tx, ty, b, tea.ModShift)
		h.wheelAt(tx, ty, b, 0)
		h.wheelAt(lx, ly, b, tea.ModShift)
		h.wheelAt(lx, ly, b, 0)
	}
	if got := h.x(); got != scrollStep {
		t.Errorf("a wheel outside the body moved it to %d", got)
	}
	h.wantStill([]string{before}, []string{h.screen()}, "the screen after the wheel on the tree and the legend")
}

func TestScrollXPlainWheelScrollsVertically(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.raw()
	before := h.screen()
	bx, by := center(h.a.rects.body)
	h.wheelAt(bx, by, tea.MouseWheelDown, 0)
	if h.screen() == before {
		t.Errorf("the plain wheel does not scroll the body")
	}
}

func TestScrollXNarrowTerminal(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 50, 30)
	h.openBody("a.txt")
	if h.a.rects.tree.W > 0 {
		t.Fatalf("the tree shows at 50 columns")
	}
	h.keys("<Right>", "L")
	if got := h.x(); got != 2*scrollStep {
		t.Errorf("offset %d", got)
	}
	h.keys("<Left>", "H", "L", "0")
	if got := h.x(); got != 0 {
		t.Errorf("offset %d", got)
	}
}

func TestScrollXKeysAreFreeInTheirContexts(t *testing.T) {
	t.Parallel()
	for _, c := range []keys.Context{keys.DiffBody, keys.Table, keys.TextView} {
		got := map[keys.Action]bool{}
		for _, b := range keys.Bindings(c) {
			got[b.Action] = true
		}
		for _, a := range []keys.Action{keys.ScrollLeft, keys.ScrollRight, keys.ScrollStart} {
			if !got[a] {
				t.Errorf("%s does not bind %s", c, a)
			}
		}
	}
}

func TestScrollXHasNoLegendHint(t *testing.T) {
	t.Parallel()
	for _, s := range legendStates() {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			h := s.open(t)
			for _, k := range []string{"<Left>", "<Right>", "H", "L", "0"} {
				if hint, ok := h.legendHint(k); ok {
					t.Errorf("the legend has a hint for %s: %+v", k, hint)
				}
			}
		})
	}
}

func TestScrollXIsNotKeptNorReplayed(t *testing.T) {
	t.Parallel()
	for _, a := range []keys.Action{keys.ScrollLeft, keys.ScrollRight, keys.ScrollStart} {
		if isMotion(a) || queueable(a) || replayable(a) || readsView(a) {
			t.Errorf("%s is a motion, kept, replayed or read-guarded", a)
		}
	}
}

func TestScrollXIsNotQueuedWhileTheViewSettles(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys("s")
	h.keys("L")
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait", len(h.a.kq))
	}
	if got := h.x(); got != scrollStep {
		t.Errorf("offset %d while the stage runs, want %d", got, scrollStep)
	}
	h.finishAllOps()
	if got := h.x(); got != scrollStep {
		t.Errorf("offset %d after the stage, want %d", got, scrollStep)
	}
	if strings.HasSuffix(h.message(), keysDroppedText) {
		t.Errorf("message %q", h.message())
	}
}

func TestScrollXKeepsWaitingKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys("s", "j")
	if len(h.a.kq) != 1 {
		t.Fatalf("%d keys wait", len(h.a.kq))
	}
	h.keys("L", "<Right>", "0", "L")
	if len(h.a.kq) != 1 || strings.HasSuffix(h.message(), keysDroppedText) {
		t.Errorf("%d keys wait, message %q", len(h.a.kq), h.message())
	}
	if got := h.x(); got != scrollStep {
		t.Errorf("offset %d, want %d", got, scrollStep)
	}
	h.finishAllOps()
}

// wideHunks is sixHunks with a long text on each changed line.
func wideHunks(t *testing.T) *testutil.Repo {
	t.Helper()
	r := sixHunks(t)
	raw, err := os.ReadFile(filepath.Join(r.Dir, "f.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		if strings.HasPrefix(l, "X") {
			l += " " + longText
		}
		b.WriteString(l + "\n")
	}
	r.Write("f.txt", b.String())
	return r
}

func TestScrollXBurstStagesTheSameHunks(t *testing.T) {
	t.Parallel()
	run := func(names ...string) (string, *harness) {
		r := wideHunks(t)
		h := newHarness(t, r, 100, 36)
		h.openBody("f.txt")
		h.keys(names...)
		h.finishAllOps()
		return cachedText(r), h
	}
	want, _ := run("s", "J", "s", "s")
	if strings.Count(want, "+X") < 2 {
		t.Fatalf("the reference burst staged too little:\n%s", want)
	}
	got, h := run("s", "J", "s", "<Right>", "s")
	if got != want {
		t.Errorf("a move key changed the staged hunks:\nwant:\n%s\ngot:\n%s", want, got)
	}
	if strings.HasSuffix(h.message(), keysDroppedText) {
		t.Errorf("message %q", h.message())
	}
	if h.x() != scrollStep {
		t.Errorf("offset %d, want %d", h.x(), scrollStep)
	}
}

func TestScrollXWorksWhileAWriteActionRuns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.startOp(okOp("Stage"))
	if !h.opBusy() {
		t.Fatal("no action runs")
	}
	h.keys("L", "<Right>")
	if got := h.x(); got != 2*scrollStep {
		t.Errorf("offset %d while an action runs", got)
	}
	if h.a.input != nil {
		t.Errorf("a key opened %T", h.a.input)
	}
	h.finishOps()
}

func TestScrollXDuringTheStartLoadIsNotKept(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, xRepo(t), 100, 30, testConfig())
	h.keys("L", "<Right>", "0")
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v", h.a.ahead)
	}
	h.run(start)
	h.settle()
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v after the load", h.a.ahead)
	}
	if got := h.x(); got != 0 {
		t.Errorf("offset %d after the load", got)
	}
}

func TestScrollXKeyDuringTheSaveOfATextBoxIsDropped(t *testing.T) {
	t.Parallel()
	h := newHarness(t, xRepo(t), 100, 30)
	h.openBody("a.txt")
	h.keys("L")
	h.keys("c")
	h.typeText("note")
	if _, ok := h.a.input.(*textBoxState); !ok {
		t.Fatalf("input %T", h.a.input)
	}
	for _, name := range []string{"<Right>", "L", "0"} {
		ok, _ := h.a.replayAction(keyMsg(name), nil)
		if ok {
			t.Errorf("%s is a replay action", name)
		}
	}
}

func TestScrollXFirstStepOfThePRTableKeepsTheFirstColumn(t *testing.T) {
	t.Parallel()
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(40, 20)
	h.command("pr")
	if !strings.Contains(h.screen(), "NUMBER") {
		t.Fatalf("the table has no NUMBER column:\n%s", h.screen())
	}
	h.keys("<Right>")
	if h.x() != 1 || !strings.Contains(h.screen(), "NUMBER") {
		t.Errorf("after the first <Right>: offset %d\n%s", h.x(), h.screen())
	}
	h.keys("<Right>")
	if h.x() != 1+scrollStep {
		t.Errorf("after the second <Right>: offset %d", h.x())
	}
	h.keys("<Left>", "<Left>")
	if h.x() != 0 {
		t.Errorf("after two <Left>: offset %d", h.x())
	}
}
