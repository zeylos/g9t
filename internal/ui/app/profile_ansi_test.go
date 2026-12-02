package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func profileSceneRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.go", goSource(60, "old"))
	r.Write("dir/b.go", goSource(10, "old"))
	r.Write("w.txt", "wide 漢字 é́ tab\there\n")
	r.Commit("first")
	r.Write("a.go", strings.ReplaceAll(goSource(60, "old"), `"old"`, `"new"`))
	r.Write("dir/b.go", strings.Replace(goSource(10, "old"), `"old", 3`, `"new", 3`, 1))
	r.Write("w.txt", "wide 漢字漢字 é́ tab\there\n")
	return r
}

type profileScene struct {
	name string
	act  func(h *harness)
}

func profileScenes() []profileScene {
	return []profileScene{
		{"diff", func(h *harness) {}},
		{"cursor down", func(h *harness) { h.keys("j", "j", "j", "j", "j", "j") }},
		{"tree focus idle", func(h *harness) { h.keys("<Tab>") }},
		{"tree closed", func(h *harness) { h.keys("t") }},
		{"selection", func(h *harness) { h.keys("V", "jjj") }},
		{"search", func(h *harness) { h.keys("/"); h.typeText("func"); h.keys("<CR>") }},
		{"search bar", func(h *harness) { h.keys("/"); h.typeText("fu") }},
		{"prompt bar", func(h *harness) { h.keys(":"); h.typeText("br") }},
		{"comment card", func(h *harness) { h.comment(diff.Added, "new", "A note") }},
		{"text box", func(h *harness) { h.keys("c"); h.typeText("A long note\nsecond row") }},
		{"yank menu", func(h *harness) { h.keys("y") }},
		{"help", func(h *harness) { h.keys("?") }},
		{"warning", func(h *harness) { h.run(h.a.warn("A warning message")) }},
		{"confirm", func(h *harness) { h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard")) }},
		{"output view", func(h *harness) { h.startOp(failOp("Stage xy", "line one\nline two\n")); h.finishOps() }},
		{"raw window", func(h *harness) { h.rawGit("log"); h.feedRaw("first line\nsecond line\n") }},
		{"raw failed", func(h *harness) { h.rawGit("log"); h.feedRaw("fatal: bad\n"); h.endRaw(exitError(h.t, "1")) }},
		{"wide file", func(h *harness) { h.openFile("w.txt") }},
		{"branches", func(h *harness) { h.command("branches") }},
		{"commits", func(h *harness) { h.command("commits") }},
		{"focus lost", func(h *harness) { h.focus(false) }},
	}
}

var paletteColour = regexp.MustCompile(`(?:^|[;:])[34]8[;:](?:2|5[;:](?:1[6-9]|[2-9]\d|\d{3}))`)

func TestSixteenColourProfilesKeepNoBackgroundAndNoPalette(t *testing.T) {
	t.Parallel()
	for _, sc := range profileScenes() {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, profileSceneRepo(t), 120, 40)
			h.settle()
			sc.act(h)
			for _, prof := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII} {
				for _, dark := range []bool{true, false} {
					h.a.cfg.Theme.Mode = "light"
					if dark {
						h.a.cfg.Theme.Mode = "dark"
					}
					h.send(tea.ColorProfileMsg{Profile: prof})
					for _, s := range []screenSize{{120, 40}, {40, 10}} {
						h.resizeTo(s)
						view := h.a.View().Content
						at := fmt.Sprintf("%v dark=%v %dx%d", prof, dark, s.w, s.h)
						if found := themetest.BackgroundSequences(view); len(found) > 0 {
							t.Errorf("%s: background codes %v", at, found[:min(3, len(found))])
						}
						for _, m := range escapeSGR.FindAllString(view, -1) {
							if paletteColour.MatchString(m[2 : len(m)-1]) {
								t.Errorf("%s: palette colour %q", at, m)
								break
							}
						}
					}
				}
			}
		})
	}
}

var escapeSGR = regexp.MustCompile("\x1b\\[[0-9;:]*m")
