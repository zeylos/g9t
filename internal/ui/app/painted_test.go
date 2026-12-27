package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

type screenSize struct{ w, h int }

var paintSizes = []screenSize{{80, 24}, {120, 40}, {40, 10}}

func (h *harness) resizeTo(s screenSize) {
	h.t.Helper()
	h.width, h.height = s.w, s.h
	h.send(tea.WindowSizeMsg{Width: s.w, Height: s.h})
}

func (h *harness) paint(dark bool) {
	h.t.Helper()
	h.a.cfg.Theme.Mode = "light"
	if dark {
		h.a.cfg.Theme.Mode = "dark"
	}
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
}

// frame returns the raw view without the checks of raw, so that a test reports each fault.
func (h *harness) frame() (string, []string) {
	h.t.Helper()
	content := h.a.View().Content
	var faults []string
	lines := strings.Split(content, "\n")
	if len(lines) != h.height {
		faults = append(faults, fmt.Sprintf("view has %d lines, want %d", len(lines), h.height))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != h.width {
			faults = append(faults, fmt.Sprintf("line %d has width %d, want %d", i+1, w, h.width))
		}
	}
	return content, faults
}

type paintCase struct {
	name  string
	build func(t *testing.T) *harness
	sizes []screenSize
}

func longRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.go", goSource(60, "old"))
	r.Write("dir/b.go", goSource(10, "old"))
	r.Write("c.txt", "unchanged\n")
	r.Commit("first")
	r.Write("a.go", strings.ReplaceAll(goSource(60, "old"), `"old"`, `"new"`))
	r.Write("dir/b.go", strings.Replace(goSource(10, "old"), `"old", 3`, `"new", 3`, 1))
	return r
}

func stagedLongRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := longRepo(t)
	r.Git("add", "-A")
	return r
}

func shortRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := cleanRepo(t)
	r.Write("a.txt", "one\ntwo\n")
	return r
}

func diffHarness(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	h := newHarness(t, r, 120, 40)
	h.settle()
	return h
}

func prCaseHarness(t *testing.T) (*prEnv, *harness) {
	t.Helper()
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	return e, e.harness(120, 40)
}

func paintCases() []paintCase {
	diffCase := func(name string, r func(*testing.T) *testutil.Repo, act func(h *harness)) paintCase {
		return paintCase{name: name, build: func(t *testing.T) *harness {
			h := diffHarness(t, r(t))
			act(h)
			return h
		}}
	}
	tableCase := func(cmd string) paintCase {
		return paintCase{name: "table " + cmd, build: func(t *testing.T) *harness {
			r := branchRepo(t)
			r.Write("s.txt", "stash me\n")
			r.Git("add", "s.txt")
			r.Git("stash", "push", "-q")
			h := newTableHarness(t, r, 120, 40)
			h.command(cmd)
			return h
		}}
	}
	none := func(*harness) {}
	cases := []paintCase{
		{name: "first frame before any load", build: func(t *testing.T) *harness {
			h, _ := newHarnessLazy(t, shortRepo(t), 120, 40, testConfig())
			return h
		}},
		diffCase("diff short", shortRepo, none),
		diffCase("diff long with tree", longRepo, none),
		diffCase("diff long tree closed", longRepo, func(h *harness) { h.keys("t") }),
		diffCase("diff long tree focused", longRepo, func(h *harness) { h.keys("<Tab>") }),
		diffCase("staged pair view", stagedLongRepo, func(h *harness) { h.command("diff HEAD INDEX") }),
		diffCase("staged pair view tree focused", stagedLongRepo, func(h *harness) { h.command("diff HEAD INDEX"); h.keys("<Tab>") }),
		diffCase("diff selection", longRepo, func(h *harness) { h.keys("V", "jjj") }),
		diffCase("diff search matches", longRepo, func(h *harness) { h.keys("/"); h.typeText("func"); h.keys("<CR>") }),
		diffCase("search bar open", longRepo, func(h *harness) { h.keys("/"); h.typeText("fu") }),
		diffCase("prompt bar open", longRepo, func(h *harness) { h.keys(":"); h.typeText("br") }),
		diffCase("comment card", longRepo, func(h *harness) { h.comment(diff.Added, "new", "A note on this line") }),
		diffCase("comment text box", longRepo, func(h *harness) { h.keys("c"); h.typeText("A long note\nsecond row") }),
		diffCase("yank menu", longRepo, func(h *harness) { h.keys("y") }),
		diffCase("mouse selection", longRepo, func(h *harness) {
			h.send(tea.MouseClickMsg(tea.Mouse{X: 10, Y: 12, Button: tea.MouseLeft}))
			h.send(tea.MouseMotionMsg(tea.Mouse{X: 50, Y: 14, Button: tea.MouseLeft}))
		}),
		diffCase("keys view", longRepo, func(h *harness) { h.keys("?") }),
		diffCase("message", longRepo, func(h *harness) { h.run(h.a.info("A plain message")) }),
		diffCase("warning", longRepo, func(h *harness) { h.run(h.a.warn("A warning message")) }),
		diffCase("output text view", longRepo, func(h *harness) {
			h.startOp(failOp("Stage xy", "line one\nline two\n"))
			h.finishOps()
		}),
		diffCase("output text view search", longRepo, func(h *harness) {
			h.startOp(failOp("Stage xy", "line one\nline two\n"))
			h.finishOps()
			h.keys("/")
			h.typeText("line")
			h.keys("<CR>")
		}),
		diffCase("confirmation", longRepo, func(h *harness) {
			h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard"))
		}),
		diffCase("stop question", longRepo, func(h *harness) {
			h.a.op = &opRun{seq: 99, op: op{label: "Push"}, cancel: func() {}, done: make(chan struct{})}
			h.keys("<C-c>")
		}),
		diffCase("raw git window running", longRepo, func(h *harness) {
			h.rawGit("log")
			h.feedRaw("first line\nsecond line\n")
		}),
		diffCase("raw git window failed", longRepo, func(h *harness) {
			h.rawGit("log")
			h.feedRaw("fatal: bad\n")
			h.endRaw(exitError(h.t, "1"))
		}),
		{name: "commit text box", build: func(t *testing.T) *harness {
			r, _ := remoteRepo(t, true)
			stageFile(r)
			h := newHarness(t, r, 120, 40)
			h.keys("C")
			h.typeText("Subject line")
			return h
		}},
		{name: "review table", build: func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.comment(diff.Added, "new", "A note on this line")
			h.command("review")
			return h
		}},
		{name: "views table", build: func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.keys("<C-a>")
			return h
		}},
		{name: "pull request table", build: func(t *testing.T) *harness {
			_, h := prCaseHarness(t)
			h.command("pr")
			return h
		}},
		{name: "remotes table", build: func(t *testing.T) *harness {
			r := removeRepo(t)
			r.Git("remote", "set-url", "--push", "up", "ssh://git@example.invalid/u-push.git")
			h := newTableHarness(t, r, 120, 40)
			h.command("remotes")
			return h
		}},
		{name: "remove remote dialog", build: func(t *testing.T) *harness {
			h := newTableHarness(t, removeRepo(t), 120, 40)
			h.command("remotes")
			h.keys("V", "j", "<C-x>")
			return h
		}},
		{name: "pull request submit menu", build: func(t *testing.T) *harness {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			h := e.openSubmit(t)
			h.keys("<C-s>")
			return h
		}},
		{name: "pull request diff with thread cards", build: func(t *testing.T) *harness {
			e := newThreadEnv(t, prRemoteURL)
			e.reply = ghThreadsJSON(e.head,
				thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "single-added", hours(2)}}},
				thr{id: "T2", path: "lib.txt", line: 8, start: 6, cs: []thc{{"carol", "range-ctx", hours(3)}, {"alice", "range-reply", hours(1)}}},
				thr{id: "T3", path: "lib.txt", line: 5, old: true, cs: []thc{{"dave", "removed-old", hours(4)}}},
			)
			e.answer()
			h := e.harness(120, 40)
			e.open(h)
			h.openFile("lib.txt")
			return h
		}},
		{name: "thread text view", build: func(t *testing.T) *harness {
			e := newThreadEnv(t, prRemoteURL)
			e.reply = ghThreadsJSON(e.head, thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "single-added", hours(2)}}})
			e.answer()
			h := e.harness(120, 40)
			e.open(h)
			h.openFile("lib.txt")
			h.a.push(newTextScreen(h.a, "thread", "thread", "bob wrote\nsingle-added\n"))
			return h
		}},
		{name: "wrapped diff body", build: func(t *testing.T) *harness {
			h := newWrapHarness(t, wrapRepo(t), 120, 40)
			h.openBody("f.txt")
			h.goLine(diff.Added, "L4 ")
			return h
		}},
		{name: "wrapped diff selection and search", build: func(t *testing.T) *harness {
			h := newWrapHarness(t, wrapRepo(t), 120, 40)
			h.openBody("f.txt")
			h.keys("/")
			h.typeText("ijkl")
			h.keys("<CR>")
			h.keys("V", "j")
			return h
		}},
		{name: "wrapped text view", build: func(t *testing.T) *harness {
			h := newWrapHarness(t, xRepo(t), 120, 40)
			h.startOp(failOp("Stage xy", longText+"\nline two\n"))
			h.finishOps()
			return h
		}},
		{name: "wrapped message view", build: func(t *testing.T) *harness {
			h := newWrapHarness(t, wrapRepo(t), 120, 40)
			h.run(h.a.push(newTextScreen(h.a, "message", "message", longText+"\nline two\n")))
			return h
		}},
		{name: "too small terminal", sizes: []screenSize{{12, 3}, {20, 6}, {30, 7}, {10, 1}, {1, 1}}, build: func(t *testing.T) *harness {
			return diffHarness(t, longRepo(t))
		}},
		{name: "too small terminal with dialog", sizes: []screenSize{{12, 3}, {20, 6}, {30, 7}}, build: func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.rawGit("log")
			h.feedRaw("first line\n")
			return h
		}},
	}
	for _, c := range []string{"branches", "tags", "commits", "stash"} {
		cases = append(cases, tableCase(c))
	}
	for _, c := range xCases() {
		cases = append(cases, paintCase{name: "moved " + c.name, build: func(t *testing.T) *harness {
			h := c.build(t)
			h.keys("L", "L")
			return h
		}})
	}
	return cases
}

func TestScreenHasNoHole(t *testing.T) {
	t.Parallel()
	for _, c := range paintCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.build(t)
			for _, name := range theme.Names {
				h.a.cfg.Theme.Name = name
				sizes := c.sizes
				if sizes == nil {
					sizes = paintSizes
				}
				if name != theme.Names[0] {
					sizes = []screenSize{{80, 24}}
				}
				for _, dark := range []bool{true, false} {
					h.paint(dark)
					for _, s := range sizes {
						h.resizeTo(s)
						view, faults := h.frame()
						at := fmt.Sprintf("%s dark=%v %dx%d", name, dark, s.w, s.h)
						for _, f := range faults {
							t.Errorf("%s: %s", at, f)
						}
						for _, hole := range themetest.Unpainted(view) {
							t.Errorf("%s: unpainted row %s", at, hole)
						}
					}
				}
			}
		})
	}
}

func TestPaintedScreenHasNoDefaultForeground(t *testing.T) {
	t.Parallel()
	for _, c := range paintCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.build(t)
			for _, dark := range []bool{true, false} {
				h.paint(dark)
				for _, s := range paintSizes {
					h.resizeTo(s)
					view, _ := h.frame()
					for _, row := range themetest.NoForeground(view) {
						t.Errorf("dark=%v %dx%d: default foreground in %s", dark, s.w, s.h, row)
					}
				}
			}
		})
	}
}

func TestUnpaintedScreenHasNoBackground(t *testing.T) {
	t.Parallel()
	names := map[string]bool{"diff long with tree": true, "table branches": true, "confirmation": true, "raw git window running": true, "yank menu": true}
	for _, c := range paintCases() {
		if !names[c.name] {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.build(t)
			for _, dark := range []bool{true, false} {
				h.a.cfg.Theme.Mode = "light"
				if dark {
					h.a.cfg.Theme.Mode = "dark"
				}
				h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
				if h.a.th.Painted() {
					t.Fatal("a 16-colour profile gives a painted theme")
				}
				for _, s := range paintSizes {
					h.resizeTo(s)
					view, _ := h.frame()
					if found := themetest.BackgroundSequences(view); len(found) > 0 {
						t.Errorf("dark=%v %dx%d: background codes %v", dark, s.w, s.h, found[:min(3, len(found))])
					}
				}
			}
		})
	}
}

func TestPaintedThemeChangeReachesTheStackAndTheInput(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, longRepo(t))
	h.keys("?")
	h.rawGit("log")
	h.feedRaw("first line\n")
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if h.a.th.Painted() {
		t.Fatal("a 16-colour profile gives a painted theme")
	}
	view, _ := h.frame()
	if found := themetest.BackgroundSequences(view); len(found) > 0 {
		t.Errorf("background codes after the switch to 16 colours: %v", found[:min(3, len(found))])
	}
}
