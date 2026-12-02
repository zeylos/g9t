package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/config"
)

// sweepProblems returns what is wrong with the frame and the rectangles at the size of the harness.
func sweepProblems(h *harness) (probs []string) {
	content := h.a.View().Content
	if h.width <= 0 || h.height <= 0 {
		if content != "" {
			probs = append(probs, fmt.Sprintf("view of an empty terminal is %q", content))
		}
		return probs
	}
	lines := strings.Split(content, "\n")
	if len(lines) != h.height {
		probs = append(probs, fmt.Sprintf("%d lines, want %d", len(lines), h.height))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != h.width {
			probs = append(probs, fmt.Sprintf("line %d has width %d, want %d: %q", i, w, h.width, ansi.Strip(l)))
			break
		}
	}
	body, tree := h.a.rects.body, h.a.rects.tree
	inside := func(name string, r Rect) {
		if r.W == 0 && r.H == 0 {
			return
		}
		if r.X < 0 || r.Y < 0 || r.W < 0 || r.H < 0 || r.X+r.W > h.width || r.Y+r.H > h.height {
			probs = append(probs, fmt.Sprintf("rectangle %s %+v is outside %dx%d", name, r, h.width, h.height))
		}
	}
	inside("body", body)
	inside("tree", tree)
	if body.W > 0 && body.H > 0 && tree.W > 0 && tree.H > 0 &&
		body.X < tree.X+tree.W && tree.X < body.X+body.W && body.Y < tree.Y+tree.H && tree.Y < body.Y+body.H {
		probs = append(probs, fmt.Sprintf("rectangles overlap: body %+v, tree %+v", body, tree))
	}
	return probs
}

func sweepClicks(h *harness) {
	for _, p := range [][2]int{{-1, -1}, {h.width, h.height}, {10000, 10000}, {0, 0}} {
		m := tea.Mouse{X: p[0], Y: p[1], Button: tea.MouseLeft}
		h.a.Update(tea.MouseClickMsg(m))
		h.a.Update(tea.MouseReleaseMsg(m))
	}
}

func TestSizeSweep(t *testing.T) {
	t.Parallel()
	type state struct {
		name  string
		setup func(h *harness)
		cfg   func(c *config.Config)
	}
	states := []state{
		{"diff", func(h *harness) {}, nil},
		{"diff-tree-hidden", func(h *harness) { h.keys("t") }, nil},
		{"tree-left", func(h *harness) {}, func(c *config.Config) { c.Tree.Side = "left" }},
		{"tree-right", func(h *harness) {}, func(c *config.Config) { c.Tree.Side = "right" }},
		{"branches", func(h *harness) { h.command("branches") }, nil},
		{"commits", func(h *harness) { h.command("commits") }, nil},
		{"tags", func(h *harness) { h.command("tags") }, nil},
		{"stash", func(h *harness) { h.command("stash") }, nil},
		{"review", func(h *harness) { h.command("review") }, nil},
		{"help", func(h *harness) { h.keys("?") }, nil},
		{"output", func(h *harness) {
			h.run(h.a.push(newTextScreen(h.a, "output", "output", strings.Repeat("a long line of output text\n", 50))))
		}, nil},
		{"prompt", func(h *harness) { h.keys(":") }, nil},
		{"prompt-typed", func(h *harness) { h.keys(":"); h.typeText("branches and a long text typed here") }, nil},
		{"search", func(h *harness) { h.keys("/") }, nil},
		{"yank", func(h *harness) { h.keys("y") }, nil},
		{"confirm", func(h *harness) {
			h.a.askConfirm("Discard a.go", []string{"3 changed lines", "second line of the box"}, "Discard", func() tea.Cmd { return nil })
		}, nil},
		{"textbox", func(h *harness) {
			h.a.openTextBox("Comment", "hello\nworld", func(string) tea.Cmd { return nil })
		}, nil},
		{"textbox-via-key", func(h *harness) { h.keys("j", "c") }, nil},
		{"drag", func(h *harness) {
			h.send(tea.MouseClickMsg(tea.Mouse{X: 60, Y: 12, Button: tea.MouseLeft}))
			h.send(tea.MouseMotionMsg(tea.Mouse{X: 70, Y: 15, Button: tea.MouseLeft}))
		}, nil},
		{"drag-tree", func(h *harness) {
			h.send(tea.MouseClickMsg(tea.Mouse{X: 3, Y: 8, Button: tea.MouseLeft}))
			h.send(tea.MouseMotionMsg(tea.Mouse{X: 10, Y: 14, Button: tea.MouseLeft}))
		}, nil},
	}
	sizes := [][2]int{
		{0, 0}, {1, 1}, {2, 2}, {5, 3}, {10, 6}, {19, 7}, {20, 8}, {30, 10}, {59, 20}, {60, 20},
		{61, 36}, {80, 24}, {120, 36}, {200, 60}, {300, 100},
	}
	repo := dirtyRepo(t)
	for _, st := range states {
		t.Run(st.name, func(t *testing.T) {
			t.Parallel()
			cfg := testConfig()
			if st.cfg != nil {
				st.cfg(&cfg)
			}
			h := newHarnessConfig(t, repo, 120, 36, cfg)
			st.setup(h)
			kind := fmt.Sprintf("%s|%T", h.top().name(), h.a.input)
			for _, sz := range sizes {
				h.width, h.height = sz[0], sz[1]
				h.send(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				probs := sweepProblems(h)
				sweepClicks(h)
				probs = append(probs, sweepProblems(h)...)
				for _, p := range probs {
					t.Errorf("%dx%d: %s", sz[0], sz[1], p)
				}
				h.width, h.height = 120, 36
				h.send(tea.WindowSizeMsg{Width: 120, Height: 36})
				if got := fmt.Sprintf("%s|%T", h.top().name(), h.a.input); got != kind {
					t.Errorf("%dx%d: the state changed from %s to %s", sz[0], sz[1], kind, got)
					kind = got
				}
			}
		})
	}
}
