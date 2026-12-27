package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
)

func TestMenu(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	var picked []string
	open := func() {
		h.a.openMenu(overlayMenu(), func(id string) tea.Cmd { picked = append(picked, id); return nil })
	}
	open()
	if leg := squash(h.legend()); !strings.Contains(leg, "<y> text") || !strings.Contains(leg, "<p> patch") || strings.Contains(leg, "next hunk") {
		t.Errorf("menu legend: %s", leg)
	}
	h.keys("p")
	if len(picked) != 1 || picked[0] != "patch" || h.a.input != nil {
		t.Errorf("picked %v", picked)
	}
	open()
	h.keys("<Esc>")
	if h.a.input != nil || len(picked) != 1 {
		t.Error("<Esc> did not close the menu")
	}
	open()
	h.keys("x")
	if h.a.input != nil || len(picked) != 1 {
		t.Error("an unknown key did not close the menu with no action")
	}
	if h.top().name() != "changes" || h.a.bodyFocus() != true {
		t.Error("the screen changed")
	}
}

func TestConfirm(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	ran := 0
	ask := func() {
		h.a.askConfirm("Discard a.go", []string{"3 changed lines"}, "Discard", func() tea.Cmd { ran++; return nil })
	}
	ask()
	if !strings.Contains(h.screen(), "Discard a.go") {
		t.Error("the box does not show")
	}
	h.keys("j", "z", "<Space>", "<Up>", "Y")
	if h.a.input == nil || ran != 0 {
		t.Error("another key than y, n, <Esc>, <CR> and the focus keys acted")
	}
	h.keys("y")
	if ran != 1 || h.a.input != nil {
		t.Errorf("y: ran %d", ran)
	}
	ask()
	h.keys("<CR>")
	if ran != 1 || h.a.input != nil {
		t.Errorf("<CR> at start: ran %d, input %T", ran, h.a.input)
	}
	ask()
	h.keys("<Tab>", "<CR>")
	if ran != 2 || h.a.input != nil {
		t.Errorf("<Tab> <CR>: ran %d, input %T", ran, h.a.input)
	}
	ask()
	h.keys("n")
	ask()
	h.keys("<Esc>")
	if ran != 2 || h.a.input != nil {
		t.Error("n or <Esc> ran the action")
	}
}

func TestTextBox(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	var saved []string
	open := func(initial string) {
		h.a.openTextBox("Comment", initial, func(s string) tea.Cmd { saved = append(saved, s); return nil })
	}
	open("")
	h.typeText("hello")
	h.keys("<CR>")
	h.typeText("world")
	if !strings.Contains(h.screen(), "world") {
		t.Error("the box does not show the text")
	}
	if h.a.View().Cursor == nil {
		t.Error("no terminal cursor in the text box")
	}
	h.keys("<C-s>")
	if len(saved) != 1 || saved[0] != "hello\nworld" || h.a.input != nil {
		t.Errorf("saved %q", saved)
	}

	open("")
	h.keys("<Esc>")
	if h.a.input != nil || len(saved) != 1 {
		t.Error("<Esc> on an unchanged box did not cancel")
	}

	open("")
	h.typeText("x")
	h.keys("<Esc>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatal("no confirmation after <Esc> on a changed box")
	}
	h.keys("n")
	if _, ok := h.a.input.(*textBoxState); !ok {
		t.Fatal("n did not return to the box")
	}
	h.keys("<Esc>", "y")
	if h.a.input != nil || len(saved) != 1 {
		t.Error("y did not discard the text")
	}

	open("start")
	h.keys("<C-e>")
	if len(h.execs) != 1 {
		t.Fatal("no editor command")
	}
	args := h.execs[0].Args
	path := args[len(args)-1]
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "start" {
		t.Fatalf("temporary file: %q %v", data, err)
	}
	if err := os.WriteFile(path, []byte("edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.send(h.editorDone[0](nil))
	if _, statErr := os.Stat(path); statErr == nil {
		t.Error("the temporary file stays")
	}
	h.keys("<C-s>")
	if len(saved) != 2 || saved[1] != "edited" {
		t.Errorf("saved %q", saved)
	}
}

func TestMessages(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	var timers []tea.Msg
	h.a.after = func(d time.Duration, m tea.Msg) tea.Cmd {
		if d != 5*time.Second {
			t.Errorf("duration %v", d)
		}
		timers = append(timers, m)
		return nil
	}
	h.run(h.a.warn("first"))
	h.run(h.a.info("second"))
	if h.message() != "second" || len(timers) != 2 {
		t.Fatalf("message %q, %d timers", h.message(), len(timers))
	}
	h.send(timers[0])
	if h.message() != "second" {
		t.Error("an old timer cleared the new message")
	}
	h.send(timers[1])
	if h.message() != "" {
		t.Errorf("message %q after the timer", h.message())
	}
	h.run(h.a.warn("third"))
	h.keys("j")
	if h.message() != "" {
		t.Error("a key did not clear the message")
	}
}

func TestFailAndCopy(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	err := &git.Error{Args: []string{"x"}, Stderr: "\nfatal: broken\nmore detail\n", ExitCode: 128}
	h.run(h.a.fail("Open file", err))
	if h.message() != "Open file: fatal: broken" {
		t.Errorf("message %q", h.message())
	}
	if h.top().name() != "output" || !strings.Contains(h.screen(), "more detail") {
		t.Error("no output view")
	}
	h.run(h.a.fail("Open file", err))
	if len(h.a.stack) != 2 {
		t.Error("the same failure pushed a second output view")
	}
	h.keys("<Esc>")
	h.run(h.a.copy("first line\nsecond"))
	if got := h.copied(); len(got) != 1 || got[0] != "first line\nsecond" {
		t.Errorf("copied %q", got)
	}
	if h.message() != "Copied first line (2 lines)" {
		t.Errorf("message %q", h.message())
	}
}

func TestEscapeOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("j", "j", "j")
	line := mustLine(t, h)
	h.keys("g", "<Esc>")
	if !h.a.bodyFocus() {
		t.Error("<Esc> with a pending key moved the focus")
	}
	h.keys("g")
	if mustLine(t, h) != line {
		t.Error("the dropped key still counted")
	}
	h.keys("V", "j")
	if !h.diff().dv.HasSelection() {
		t.Fatal("no selection")
	}
	h.keys("<Esc>")
	if h.diff().dv.HasSelection() || !h.a.bodyFocus() {
		t.Error("<Esc> did not remove the selection first")
	}
	h.keys("<Esc>")
	if !h.a.bodyFocus() || len(h.a.stack) != 1 {
		t.Error("<Esc> on the last view must change nothing")
	}
}

func TestLayoutRules(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		w, h                  int
		legend, msg, sep, bar int
		tree                  bool
	}{
		{120, 36, 4, 1, 0, 3, true},
		{120, 16, 4, 1, 0, 3, true},
		{120, 15, 4, 1, 1, 0, true},
		{120, 7, 4, 1, 1, 0, true},
		{120, 6, 4, 0, 1, 0, true},
		{120, 5, 3, 0, 1, 0, true},
		{120, 3, 1, 0, 1, 0, true},
		{120, 2, 0, 0, 1, 0, true},
		{120, 1, 0, 0, 0, 0, true},
		{59, 30, 4, 1, 0, 3, false},
		{60, 30, 4, 1, 0, 3, true},
	} {
		t.Run(fmt.Sprint(tc.w, "x", tc.h), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, cleanRepo(t), tc.w, tc.h)
			g := h.a.geo
			if g.legendRows != tc.legend || g.msgRows != tc.msg || g.sepRows != tc.sep || g.barRows != tc.bar || g.hasTree != tc.tree {
				t.Errorf("%dx%d: %+v", tc.w, tc.h, g)
			}
			if g.bodyH < 1 {
				t.Errorf("%dx%d: body height %d", tc.w, tc.h, g.bodyH)
			}
			if g.hasTree && g.bodyW+g.treeW+1 != tc.w {
				t.Errorf("%dx%d: widths %d + %d", tc.w, tc.h, g.bodyW, g.treeW)
			}
			h.screen()
		})
	}
	h := newHarness(t, cleanRepo(t), 120, 36)
	if r := h.a.rects; r.body.W != 79 || r.tree.W != 40 || r.tree.X != 80 || r.legend.H != 4 || r.body.Y != 7 || r.body.H != 28 {
		t.Errorf("rects %+v", r)
	}
}

func TestPromptDrawing(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 100, 30)
	h.keys(":")
	h.typeText("q")
	ls := h.lines()
	if !strings.Contains(ls[4], "╭") || !strings.Contains(ls[5], ":q") || !strings.Contains(ls[6], "╰") {
		t.Errorf("prompt rows:\n%s\n%s\n%s", ls[4], ls[5], ls[6])
	}
	c := h.a.View().Cursor
	if c == nil || c.Position.Y != 5 {
		t.Errorf("cursor %+v", c)
	}
	h.keys("<Esc>")
	if h.a.View().Cursor != nil {
		t.Error("cursor with no input")
	}
}

func TestRefNamesRefresh(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	if g := h.a.complete("diff fea"); g != "" {
		t.Errorf("ghost %q", g)
	}
	r.Git("branch", "feature")
	h.poll()
	if g := h.a.complete("diff fea"); g != "ture" {
		t.Errorf("ghost %q after the ref change", g)
	}
}

func TestReviewStubs(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 100, 30)
	h.keys(":")
	h.typeText("review clear all")
	h.keys("<CR>")
	if h.message() != "No comments" {
		t.Errorf("message %q", h.message())
	}
	h.keys(":")
	h.typeText("review clear nothing")
	h.keys("<CR>")
	if !strings.HasPrefix(h.message(), "Usage: :review") {
		t.Errorf("message %q", h.message())
	}
}
