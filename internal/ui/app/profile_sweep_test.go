package app

import (
	"errors"
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

var oddSizes = []screenSize{{41, 10}, {61, 15}, {83, 24}, {121, 40}, {60, 12}, {25, 5}}

func wideDiffRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var b strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "%02d\tx漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字 é́ ok‍\n", i)
	}
	r.Write("w.txt", b.String())
	r.Write("long.txt", strings.Repeat("abc ", 900)+"\n")
	r.Commit("first 漢字 commit with a long subject " + strings.Repeat("y", 200))
	r.Write("w.txt", strings.ReplaceAll(b.String(), "ok", "OK"))
	r.Write("long.txt", strings.Repeat("abd ", 900)+"\n")
	r.Git("branch", "feature-漢字-"+strings.Repeat("z", 80))
	return r
}

// checkNoHoles reports every hole and every line with a wrong width, dark and light, at each size.
func checkNoHoles(t *testing.T, h *harness, profile colorprofile.Profile, sizes []screenSize) {
	t.Helper()
	for _, dark := range []bool{true, false} {
		h.a.cfg.Theme.Mode = "light"
		if dark {
			h.a.cfg.Theme.Mode = "dark"
		}
		h.send(tea.ColorProfileMsg{Profile: profile})
		for _, s := range sizes {
			h.resizeTo(s)
			view, faults := h.frame()
			at := fmt.Sprintf("dark=%v %dx%d", dark, s.w, s.h)
			for _, f := range faults {
				t.Errorf("%s: %s", at, f)
			}
			for _, hole := range themetest.Unpainted(view) {
				t.Errorf("%s: unpainted row %s", at, hole)
			}
		}
	}
}

func TestProfileSweepHasNoHoles(t *testing.T) {
	cases := []struct {
		name  string
		build func(t *testing.T) *harness
		sizes []screenSize
	}{
		{"wide file", func(t *testing.T) *harness {
			h := diffHarness(t, wideDiffRepo(t))
			h.openFile("w.txt")
			return h
		}, nil},
		{"wide file cursor and selection", func(t *testing.T) *harness {
			h := diffHarness(t, wideDiffRepo(t))
			h.openFile("w.txt")
			h.keys("j", "j", "V", "j", "j")
			return h
		}, nil},
		{"wide file search", func(t *testing.T) *harness {
			h := diffHarness(t, wideDiffRepo(t))
			h.openFile("w.txt")
			h.keys("/")
			h.typeText("字漢")
			h.keys("<CR>")
			return h
		}, nil},
		{"wide file idle", func(t *testing.T) *harness {
			h := diffHarness(t, wideDiffRepo(t))
			h.openFile("w.txt")
			h.keys("j", "j", "<Tab>")
			h.focus(false)
			return h
		}, nil},
		{"long line", func(t *testing.T) *harness {
			h := diffHarness(t, wideDiffRepo(t))
			h.openFile("long.txt")
			return h
		}, nil},
		{"focus lost", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.keys("j", "j")
			h.focus(false)
			return h
		}, nil},
		{"empty repository", func(t *testing.T) *harness {
			r := testutil.NewRepo(t)
			r.Write("new.txt", "a\n")
			return diffHarness(t, r)
		}, nil},
		{"clean repository", func(t *testing.T) *harness { return diffHarness(t, cleanRepo(t)) }, nil},
		{"loading, no settle", func(t *testing.T) *harness { return newHarness(t, longRepo(t), 120, 40) }, nil},
		{"failure message", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.run(h.a.fail("Stage", errors.New("boom 漢字 "+strings.Repeat("x", 300))))
			return h
		}, nil},
		{"config warnings", func(t *testing.T) *harness {
			h, start := newHarnessWarnings(t, longRepo(t), 120, 40, testConfig(), []string{"theme.mode must be \"auto\", \"dark\" or \"light\"", "unknown key \"x\""})
			h.run(start)
			h.settle()
			return h
		}, nil},
		{"prompt small", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.keys(":")
			h.typeText("漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字")
			return h
		}, []screenSize{{12, 3}, {20, 6}, {2, 3}, {3, 3}, {41, 10}}},
		{"confirmation small", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.a.confirmOp("Discard 漢字 "+strings.Repeat("a", 200)+"?", []string{"Discard", strings.Repeat("line ", 60)}, "Discard", okOp("Discard"))
			return h
		}, []screenSize{{12, 3}, {20, 6}, {30, 7}, {41, 10}, {80, 24}}},
		{"text box small", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.keys("c")
			h.typeText("漢字漢字 note\nsecond")
			return h
		}, []screenSize{{12, 3}, {20, 6}, {30, 7}, {41, 10}, {80, 24}}},
		{"empty commit box", func(t *testing.T) *harness {
			r, _ := remoteRepo(t, true)
			stageFile(r)
			h := newHarness(t, r, 120, 40)
			h.keys("C")
			return h
		}, nil},
		{"help search small", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.keys("?")
			h.keys("/")
			h.typeText("e")
			h.keys("<CR>")
			return h
		}, nil},
		{"raw window wide output", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.rawGit("log")
			h.feedRaw("漢字漢字\ttab\x1b[31mred\x1b[0m " + strings.Repeat("w", 300) + "\nsecond\n")
			return h
		}, nil},
		{"branches wide", func(t *testing.T) *harness {
			h := newTableHarness(t, wideDiffRepo(t), 120, 40)
			h.command("branches")
			return h
		}, nil},
		{"commits wide", func(t *testing.T) *harness {
			h := newTableHarness(t, wideDiffRepo(t), 120, 40)
			h.command("commits")
			h.keys("j")
			h.focus(false)
			return h
		}, nil},
	}
	for _, c := range cases {
		for _, prof := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			t.Run(c.name+" "+prof.String(), func(t *testing.T) {
				h := c.build(t)
				sizes := c.sizes
				if sizes == nil {
					sizes = oddSizes
				}
				checkNoHoles(t, h, prof, sizes)
			})
		}
	}
}

// TestThemeSwitchLeavesNoStaleColour builds a scene in dark, switches to light with a terminal answer, and checks that no dark background stays.
func TestThemeSwitchLeavesNoStaleColour(t *testing.T) {
	scenes := []struct {
		name  string
		build func(t *testing.T) *harness
	}{
		{"diff tree cursor", func(t *testing.T) *harness { h := diffHarness(t, longRepo(t)); h.keys("j", "j"); return h }},
		{"diff idle", func(t *testing.T) *harness { h := diffHarness(t, longRepo(t)); h.keys("<Tab>"); return h }},
		{"search", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.keys("/")
			h.typeText("func")
			h.keys("<CR>")
			return h
		}},
		{"help", func(t *testing.T) *harness { h := diffHarness(t, longRepo(t)); h.keys("?"); return h }},
		{"text box", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.keys("c")
			h.typeText("abc")
			return h
		}},
		{"confirm", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard"))
			return h
		}},
		{"raw", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.rawGit("log")
			h.feedRaw("one\n")
			return h
		}},
		{"branches", func(t *testing.T) *harness {
			h := newTableHarness(t, branchRepo(t), 120, 40)
			h.command("branches")
			return h
		}},
		{"commits", func(t *testing.T) *harness {
			h := newTableHarness(t, branchRepo(t), 120, 40)
			h.command("commits")
			return h
		}},
	}
	set := func(view string) map[string]bool {
		m := map[string]bool{}
		for _, b := range themetest.Backgrounds(view) {
			m[b] = true
		}
		return m
	}
	for _, sc := range scenes {
		t.Run(sc.name, func(t *testing.T) {
			h := sc.build(t)
			h.send(tea.BackgroundColorMsg{Color: color.Black})
			dark := set(h.a.View().Content)
			h.send(tea.BackgroundColorMsg{Color: color.White})
			light := h.a.View().Content
			for b := range set(light) {
				if dark[b] && b != "none" {
					t.Errorf("background %s of the dark theme stays after the switch to light", b)
				}
			}
			h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
			h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			if again := h.a.View().Content; again != light {
				t.Errorf("a round trip through 256 colours changes the view")
			}
		})
	}
}

// TestFixedModeIgnoresTerminal checks the three modes against a terminal answer.
func TestFixedModeIgnoresTerminal(t *testing.T) {
	for _, tc := range []struct {
		mode     string
		answer   color.Color
		wantDark bool
	}{
		{"dark", color.White, true}, {"light", color.Black, false}, {"auto", color.White, false}, {"auto", color.Black, true}, {"auto", nil, true}, {"bogus", color.White, false},
	} {
		cfg := testConfig()
		cfg.Theme.Mode = tc.mode
		h, start := newHarnessLazy(t, cleanRepo(t), 80, 24, cfg)
		h.run(start)
		if tc.answer != nil {
			h.send(tea.BackgroundColorMsg{Color: tc.answer})
		}
		bodyBg := themetest.Backgrounds(h.a.View().Content)
		darkBody := strings.Contains(strings.Join(bodyBg, ","), "2;13;17;23")
		if darkBody != tc.wantDark {
			t.Errorf("mode %q answer %v: dark body %v, want %v (%v)", tc.mode, tc.answer, darkBody, tc.wantDark, bodyBg)
		}
	}
}

// TestFixedModeSendsNoQuery checks that Init asks the terminal only in auto.
func TestFixedModeSendsNoQuery(t *testing.T) {
	for _, mode := range []string{"auto", "dark", "light"} {
		cfg := testConfig()
		cfg.Theme.Mode = mode
		h, _ := newHarnessLazy(t, cleanRepo(t), 80, 24, cfg)
		asked := false
		h.a.requestBG = func() tea.Msg { asked = true; return nil }
		h.run(h.a.Init())
		if asked != (mode == "auto") {
			t.Errorf("mode %s: asked %v", mode, asked)
		}
	}
}
