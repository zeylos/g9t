package app

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/config"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

type harness struct {
	t      *testing.T
	a      *Model
	width  int
	height int

	copiedTexts []string
	quit        bool
	execs       []*exec.Cmd
	editorDone  []tea.ExecCallback
	timers      []tea.Msg
	loads       map[string]int
	raws        []*fakeRaw
	ops         []tea.Cmd
	bg          []tea.Cmd
}

var fixedNow = time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC)

func newHarness(t *testing.T, repo *testutil.Repo, width, height int) *harness {
	t.Helper()
	return newHarnessConfig(t, repo, width, height, testConfig())
}

func newHarnessConfig(t *testing.T, repo *testutil.Repo, width, height int, cfg config.Config) *harness {
	t.Helper()
	h, start := newHarnessLazy(t, repo, width, height, cfg)
	h.run(start)
	return h
}

// newHarnessLazy returns the harness and the Init command, which it does not run.
// harnessRequestBG is the background request that a new harness gives to Init. The harness starts with none.
var harnessRequestBG tea.Cmd

func newHarnessLazy(t *testing.T, repo *testutil.Repo, width, height int, cfg config.Config) (*harness, tea.Cmd) {
	t.Helper()
	return newHarnessWarnings(t, repo, width, height, cfg, nil)
}

func newHarnessWarnings(t *testing.T, repo *testutil.Repo, width, height int, cfg config.Config, warnings []string) (*harness, tea.Cmd) {
	t.Helper()
	return newHarnessDetail(t, repo, width, height, cfg, warnings, "")
}

func newHarnessDetail(t *testing.T, repo *testutil.Repo, width, height int, cfg config.Config, warnings []string, detail string) (*harness, tea.Cmd) {
	t.Helper()
	r, err := git.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Options{Dir: repo.Dir, Repo: r, Config: cfg, ConfigWarnings: warnings, ConfigDetail: detail, Getenv: func(string) string { return "" }})
	h := &harness{t: t, a: m.(*Model), width: width, height: height}
	a := h.a
	a.after = func(_ time.Duration, msg tea.Msg) tea.Cmd {
		h.timers = append(h.timers, msg)
		return nil
	}
	h.loads = map[string]int{}
	a.onPath = toolsOnPath("gh", "glab")
	a.trace = func(key string) { h.loads[key]++ }
	a.now = func() time.Time { return fixedNow }
	a.requestBG = harnessRequestBG
	a.clip = func(s string) tea.Cmd { h.copiedTexts = append(h.copiedTexts, s); return nil }
	a.native = func(string) tea.Cmd { return nil }
	a.quit = func() tea.Cmd { h.quit = true; return nil }
	a.exec = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		h.execs = append(h.execs, c)
		h.editorDone = append(h.editorDone, fn)
		return nil
	}
	a.opSpawn = func(c tea.Cmd) tea.Cmd { h.ops = append(h.ops, c); return nil }
	a.entryReadOff = true
	a.rawStart = func(c *exec.Cmd) (rawProc, error) {
		f := &fakeRaw{cmd: c}
		h.raws = append(h.raws, f)
		return f, nil
	}
	h.send(tea.WindowSizeMsg{Width: width, Height: height})
	return h, a.Init()
}

func toolsOnPath(tools ...string) func(string) bool {
	return func(tool string) bool { return slices.Contains(tools, tool) }
}

func (h *harness) run(cmd tea.Cmd) {
	h.t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 5000 {
			h.t.Fatal("the command loop does not end")
		}
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, m...)
		default:
			next, cmd := h.a.Update(m)
			h.a = next.(*Model)
			queue = append(queue, cmd)
		}
	}
}

// settle fires the timers of the preview that the model started.
func (h *harness) settle() {
	h.t.Helper()
	timers := h.timers
	h.timers = nil
	for _, m := range timers {
		if _, ok := m.(previewTick); ok {
			h.send(m)
		}
	}
}

// loadCount returns the number of loads that started for the keys with the prefix.
func (h *harness) loadCount(prefix string) int {
	n := 0
	for k, v := range h.loads {
		if strings.HasPrefix(k, prefix) {
			n += v
		}
	}
	return n
}

func (h *harness) send(msg tea.Msg) {
	h.t.Helper()
	next, cmd := h.a.Update(msg)
	h.a = next.(*Model)
	h.run(cmd)
}

func keyMsg(name string) tea.KeyPressMsg {
	special := map[string]tea.Key{
		"<CR>":       {Code: tea.KeyEnter},
		"<Esc>":      {Code: tea.KeyEscape},
		"<Tab>":      {Code: tea.KeyTab},
		"<S-Tab>":    {Code: tea.KeyTab, Mod: tea.ModShift},
		"<Up>":       {Code: tea.KeyUp},
		"<Down>":     {Code: tea.KeyDown},
		"<Left>":     {Code: tea.KeyLeft},
		"<Right>":    {Code: tea.KeyRight},
		"<Home>":     {Code: tea.KeyHome},
		"<End>":      {Code: tea.KeyEnd},
		"<PageUp>":   {Code: tea.KeyPgUp},
		"<PageDown>": {Code: tea.KeyPgDown},
		"<BS>":       {Code: tea.KeyBackspace},
		"<Space>":    {Code: tea.KeySpace, Text: " "},
	}
	if k, ok := special[name]; ok {
		return tea.KeyPressMsg(k)
	}
	if strings.HasPrefix(name, "<C-") && strings.HasSuffix(name, ">") {
		r := []rune(name[3 : len(name)-1])
		return tea.KeyPressMsg(tea.Key{Code: r[0], Mod: tea.ModCtrl})
	}
	r := []rune(name)[0]
	if r >= 'A' && r <= 'Z' {
		return tea.KeyPressMsg(tea.Key{Code: r + 'a' - 'A', ShiftedCode: r, Text: name, Mod: tea.ModShift})
	}
	return tea.KeyPressMsg(tea.Key{Code: r, Text: name})
}

// pastGrace ends the grace time of an open confirmation, text box or remote picker. It moves the opening time back, so it does not touch a clock that a test set.
func (h *harness) pastGrace() {
	switch in := h.a.input.(type) {
	case *confirmState:
		in.opened = in.opened.Add(-dialogGrace)
	case *textBoxState:
		in.opened = in.opened.Add(-dialogGrace)
	case *remotePickState:
		in.opened = in.opened.Add(-dialogGrace)
		in.moved = in.moved.Add(-pickMoveGrace)
	}
}

// sendKey delivers a key after the grace time of an open confirmation.
func (h *harness) sendKey(msg tea.Msg) {
	h.t.Helper()
	h.pastGrace()
	h.send(msg)
}

func (h *harness) keys(names ...string) {
	h.t.Helper()
	h.eachKey(h.sendKey, names)
}

// keysAtOnce delivers the keys with no clock move.
func (h *harness) keysAtOnce(names ...string) {
	h.t.Helper()
	h.eachKey(h.send, names)
}

func (h *harness) eachKey(send func(tea.Msg), names []string) {
	h.t.Helper()
	for _, n := range names {
		if strings.HasPrefix(n, "<") && len(n) > 1 {
			send(keyMsg(n))
			continue
		}
		for _, r := range n {
			send(keyMsg(string(r)))
		}
	}
}

func (h *harness) typeText(s string) {
	h.t.Helper()
	for _, r := range s {
		h.sendKey(tea.KeyPressMsg(tea.Key{Code: r, Text: string(r)}))
	}
}

func (h *harness) poll() {
	h.t.Helper()
	h.send(statusTick{gen: h.a.pollGen})
	h.send(refsTick{gen: h.a.pollGen})
}

func (h *harness) focus(on bool) {
	h.t.Helper()
	if on {
		h.send(tea.FocusMsg{})
	} else {
		h.send(tea.BlurMsg{})
	}
}

func (h *harness) raw() string {
	h.t.Helper()
	content := h.a.View().Content
	if h.width <= 0 || h.height <= 0 {
		if content != "" {
			h.t.Fatalf("view of an empty terminal is %q", content)
		}
		return content
	}
	lines := strings.Split(content, "\n")
	if len(lines) != h.height {
		h.t.Fatalf("view has %d lines, want %d", len(lines), h.height)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != h.width {
			h.t.Fatalf("line %d has width %d, want %d: %q", i, w, h.width, ansi.Strip(l))
		}
	}
	return content
}

func (h *harness) screen() string { h.t.Helper(); return ansi.Strip(h.raw()) }

func (h *harness) lines() []string {
	h.t.Helper()
	s := h.screen()
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func (h *harness) message() string {
	h.t.Helper()
	ls := h.lines()
	if len(ls) < 7 {
		return ""
	}
	return strings.TrimSpace(ls[len(ls)-1])
}

func (h *harness) legend() string {
	h.t.Helper()
	ls := h.lines()
	return strings.Join(ls[:min(4, len(ls))], "\n")
}

func (h *harness) copied() []string { return h.copiedTexts }

func (h *harness) quitRequested() bool { return h.quit }

func (h *harness) top() screen { return h.a.top() }

func (h *harness) diff() *diffScreen {
	h.t.Helper()
	d, ok := h.a.top().(*diffScreen)
	if !ok {
		h.t.Fatalf("top screen is %s", h.a.top().name())
	}
	return d
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// finishOps runs each pending write action in the test goroutine and delivers its result.
func (h *harness) finishOps() {
	h.t.Helper()
	pending := h.ops
	h.ops = nil
	for _, c := range pending {
		h.send(c())
	}
}

// detachOp runs the oldest pending write action in a goroutine and returns the channel of its result.
func (h *harness) detachOp() <-chan tea.Msg {
	h.t.Helper()
	if len(h.ops) == 0 {
		h.t.Fatal("no pending write action")
	}
	c := h.ops[0]
	h.ops = h.ops[1:]
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	return ch
}

func (h *harness) opBusy() bool { return h.a.opBusy() }

// testConfig fixes the github theme and the auto mode so that the tests do not depend on the default theme.
// It turns wrap off, so that a long line is cut as in the tests that were written before the wrap mode.
func testConfig() config.Config {
	cfg := config.Default()
	cfg.Theme.Name, cfg.Theme.Mode = "github", "auto"
	cfg.Diff.Wrap = false
	return cfg
}

func wrapConfig() config.Config {
	cfg := testConfig()
	cfg.Diff.Wrap = true
	return cfg
}
