package app

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

// fakeRaw stands in for a running command. It never blocks and never sends a message.
type fakeRaw struct {
	cmd       *exec.Cmd
	late      bool
	stops     int
	shutdowns int
}

func (f *fakeRaw) read() (string, bool, error) { return "", false, nil }
func (f *fakeRaw) stop() bool                  { f.stops++; return !f.late }
func (f *fakeRaw) shutdown()                   { f.shutdowns++ }

func (h *harness) win() *rawWinState {
	h.t.Helper()
	s, ok := h.a.input.(*rawWinState)
	if !ok {
		h.t.Fatalf("input state is %T", h.a.input)
	}
	return s
}

func (h *harness) feedRaw(data string) {
	h.t.Helper()
	h.send(rawOut{id: h.win().id, data: data})
}

func (h *harness) endRaw(err error) {
	h.t.Helper()
	h.send(rawEnd{id: h.win().id, err: err})
}

func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	return b.String()
}

func newRawHarness(t *testing.T, w, hgt int) *harness {
	t.Helper()
	return newHarness(t, dirtyRepo(t), w, hgt)
}

func contains(h *harness, s string) bool { return strings.Contains(h.screen(), s) }

func TestRawWindowOpensWithTitleAndFooter(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log --oneline")
	if len(h.raws) != 1 || len(h.execs) != 0 {
		t.Fatalf("raws %d, execs %d", len(h.raws), len(h.execs))
	}
	if got := h.raws[0].cmd.Args[len(h.raws[0].cmd.Args)-1]; got != "git log --oneline" {
		t.Errorf("command is %q", got)
	}
	s := h.screen()
	for _, want := range []string{"╭─ git log --oneline ", "running", "<C-c> stop"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	if !strings.Contains(s, "Base:") {
		t.Error("the legend is not visible around the window")
	}
}

func TestRawWindowStreamsLines(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.feedRaw("alpha\nbe")
	if !contains(h, "alpha") || !contains(h, "be") {
		t.Errorf("no streamed text:\n%s", h.screen())
	}
	h.feedRaw("ta\ngamma\n")
	if !contains(h, "beta") || !contains(h, "gamma") {
		t.Errorf("no streamed text:\n%s", h.screen())
	}
	if got := h.win().output(); got != "alpha\nbeta\ngamma\n" {
		t.Errorf("output %q", got)
	}
	h.feedRaw("one\r\ntwo\rthree\n")
	if got := h.win().output(); !strings.HasSuffix(got, "one\nthree\n") {
		t.Errorf("output %q", got)
	}
}

func TestRawWindowFollowsTheEnd(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.feedRaw(numbered(100))
	if !contains(h, "line 100") || contains(h, "line 1\n") {
		t.Errorf("the window does not show the end:\n%s", h.screen())
	}
	h.keys("k", "k", "k")
	if contains(h, "line 100") {
		t.Error("the window did not scroll up")
	}
	h.feedRaw("line 101\n")
	if contains(h, "line 101") {
		t.Error("the window followed after a scroll up")
	}
	h.keys("G")
	if !contains(h, "line 101") {
		t.Error("G does not go to the end")
	}
	h.feedRaw("line 102\n")
	if !contains(h, "line 102") {
		t.Error("the window does not follow again after G")
	}
}

func TestRawWindowScrollKeys(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.feedRaw(numbered(200))
	tv := h.win().tv
	h.keys("g", "g")
	if !tv.AtBottom() && !contains(h, "line 1 ") {
		t.Errorf("gg does not go to the start:\n%s", h.screen())
	}
	if h.win().follow || !contains(h, "line 1 ") {
		t.Fatalf("gg: follow %v:\n%s", h.win().follow, h.screen())
	}
	h.keys("j")
	if contains(h, "line 1 ") || !contains(h, "line 2 ") {
		t.Errorf("j does not scroll one line:\n%s", h.screen())
	}
	h.keys("<Down>", "<Up>", "<Up>")
	if !contains(h, "line 1 ") {
		t.Error("<Up> does not scroll back")
	}
	h.keys("<C-d>")
	if contains(h, "line 2 ") || !contains(h, "line 10 ") {
		t.Errorf("<C-d> does not scroll half a page:\n%s", h.screen())
	}
	h.keys("<C-u>")
	if !contains(h, "line 1 ") {
		t.Error("<C-u> does not scroll back")
	}
	h.keys("G")
	if !contains(h, "line 200") || !h.win().follow {
		t.Error("G does not go to the end")
	}
}

func TestRawWindowKeepsKeysAway(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	before := h.a.viewPath()
	h.rawGit("log")
	h.keys("?", ":", "!", "t", "<Tab>", "<C-l>")
	if _, ok := h.a.input.(*rawWinState); !ok || h.a.viewPath() != before {
		t.Errorf("a key reached the view below: %T", h.a.input)
	}
}

func TestRawWindowCutsTheStart(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.feedRaw(numbered(rawMaxLines + 500))
	s := h.win()
	if len(s.kept) != rawMaxLines {
		t.Fatalf("kept %d lines", len(s.kept))
	}
	if s.kept[0] != "line 501" || s.kept[len(s.kept)-1] != "line "+strconv.Itoa(rawMaxLines+500) {
		t.Errorf("kept %q ... %q", s.kept[0], s.kept[len(s.kept)-1])
	}
	h.keys("g", "g")
	ls := h.lines()
	var found bool
	for i, l := range ls {
		if strings.Contains(l, rawCutNotice) {
			found = strings.Contains(ls[i+1], "line 501")
		}
	}
	if !found {
		t.Errorf("no cut notice before line 501:\n%s", h.screen())
	}
	if strings.Contains(s.output(), rawCutNotice) {
		t.Error("the copy has the notice")
	}
}

func TestRawWindowCutsBytes(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	line := strings.Repeat("x", 1000) + "\n"
	for range 30 {
		h.feedRaw(strings.Repeat(line, 100))
	}
	s := h.win()
	if s.bytes > rawMaxBytes || len(s.kept) > rawMaxLines || len(s.kept) < 1000 {
		t.Errorf("bytes %d, lines %d", s.bytes, len(s.kept))
	}
	if !contains(h, rawCutNotice) && !h.win().tv.AtBottom() {
		t.Error("window is not at the end")
	}
}

func TestRawWindowCleansControlSequences(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.feedRaw("red \x1b[31mtext\x1b[0m\x1b]0;title\x07 and\ttab\n")
	if out := h.win().output(); strings.Contains(out, "\x1b") || strings.Contains(out, "\x07") || strings.Contains(out, "title") {
		t.Errorf("control sequence in the view: %q", out)
	}
	if !contains(h, "red text and") {
		t.Errorf("screen:\n%s", h.screen())
	}
	if strings.Contains(h.win().output(), "\x1b") {
		t.Error("the copy has an escape")
	}
}

func TestRawWindowCopy(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.keys("y")
	if len(h.copied()) != 0 || !strings.Contains(h.message(), "No output") {
		t.Errorf("copied %q, message %q", h.copied(), h.message())
	}
	h.feedRaw("a\nb\n")
	h.endRaw(nil)
	h.keys("y")
	if got := h.copied(); len(got) != 1 || got[0] != "a\nb\n" {
		t.Errorf("copied %q", got)
	}
	if got := h.message(); !strings.HasPrefix(got, "Copied a") {
		t.Errorf("message %q", got)
	}
}

func TestRawWindowStop(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.keys("<C-c>")
	if h.quitRequested() {
		t.Fatal("<C-c> quit g9t")
	}
	if h.raws[0].stops != 1 || !contains(h, "stopping") {
		t.Errorf("stops %d:\n%s", h.raws[0].stops, h.screen())
	}
	h.keys("<C-c>")
	if h.raws[0].stops != 1 {
		t.Error("a second <C-c> stopped again")
	}
	h.endRaw(exitError(t, "143"))
	s := h.screen()
	if !strings.Contains(s, "stopped") || !strings.Contains(s, "<Esc> close   <y> copy") || h.message() != "git log: stopped" {
		t.Errorf("message %q:\n%s", h.message(), s)
	}
	h.keys("<C-c>")
	if h.quitRequested() || h.a.input == nil {
		t.Error("<C-c> acts after the end")
	}
}

func TestRawWindowEscapeRules(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	for _, k := range []string{"<Esc>", "q"} {
		h.keys(k)
		if _, ok := h.a.input.(*rawWinState); !ok || h.message() != "The command still runs. <C-c> stops it." {
			t.Fatalf("%s: input %T, message %q", k, h.a.input, h.message())
		}
	}
	h.endRaw(nil)
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Error("<Esc> does not close after the end")
	}
	h.rawGit("log")
	h.endRaw(nil)
	h.keys("q")
	if h.a.input != nil {
		t.Error("q does not close after the end")
	}
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("g9t does not quit after the window closes")
	}
}

func TestRawWindowEndShowsCodeAndRefreshes(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("status")
	h.feedRaw("ok\n")
	before := h.loads["refs.names"]
	h.endRaw(nil)
	if !contains(h, "exit code 0") || h.message() != "git status: exit code 0" || h.a.msg.kind != chrome.Info {
		t.Errorf("message %q:\n%s", h.message(), h.screen())
	}
	if h.loads["refs.names"] <= before {
		t.Error("no refresh at the end")
	}
	if _, ok := h.a.input.(*rawWinState); !ok {
		t.Error("the window closed")
	}
	h.keys("<Esc>")
	h.rawGit("fail")
	h.endRaw(exitError(t, "3"))
	if !contains(h, "exit code 3") || h.message() != "git fail: exit code 3" || h.a.msg.kind != chrome.Warning {
		t.Errorf("message %q:\n%s", h.message(), h.screen())
	}
	if contains(h, rawNeedsTerm) {
		t.Error("a hint shows for a plain failure")
	}
}

func TestRawWindowTerminalHint(t *testing.T) {
	t.Parallel()
	for _, out := range []string{
		"fatal: could not read Username for 'https://x': terminal prompts disabled\n",
		"error: There was a problem with the editor 'false'.\n",
		"fatal: not a terminal\n",
		"gpg: signing failed: Inappropriate ioctl for device\n",
		"error: gpg failed to sign the data\n",
		"Host key verification failed.\n",
		"git@host: Permission denied (publickey).\n",
		"fatal: could not read Password for 'https://x'\n",
	} {
		h := newRawHarness(t, 120, 36)
		h.rawGit("commit")
		h.feedRaw(out)
		h.endRaw(exitError(t, "128"))
		if !contains(h, rawNeedsTerm) {
			t.Errorf("no hint for %q:\n%s", out, h.screen())
		}
		if strings.Contains(h.win().output(), "Run it with") {
			t.Error("the hint is in the copy")
		}
	}
	h := newRawHarness(t, 120, 36)
	h.rawGit("commit")
	h.feedRaw("terminal prompts disabled\n")
	h.endRaw(nil)
	if contains(h, rawNeedsTerm) {
		t.Error("hint after success")
	}
}

func TestRawWindowStartError(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.a.rawStart = func(*exec.Cmd) (rawProc, error) { return nil, errors.New("no shell") }
	h.rawGit("log")
	if h.win().running || !contains(h, "failed: no shell") {
		t.Errorf("window:\n%s", h.screen())
	}
}

func TestRawWindowLateStartAfterStop(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	var held *fakeRaw
	h.a.rawStart = func(c *exec.Cmd) (rawProc, error) { held = &fakeRaw{cmd: c}; return held, nil }
	_, cmd := h.a.Update(keyMsg("!"))
	h.run(cmd)
	h.typeText("log")
	_, cmd = h.a.Update(keyMsg("<CR>"))
	h.keys("<C-c>")
	h.run(cmd)
	if held == nil || held.stops != 1 {
		t.Errorf("a command that starts after <C-c> must stop at once: %+v", held)
	}
}

func TestRawWindowStaleMessagesAreIgnored(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	id := h.win().id
	h.endRaw(nil)
	h.keys("<Esc>")
	h.send(rawOut{id: id, data: "late\n"})
	h.send(rawEnd{id: id})
	if h.a.input != nil {
		t.Error("a late message opened or changed a window")
	}
	g := &fakeRaw{}
	h.send(rawStarted{id: id, proc: g})
	h.send(rawStarted{id: id + 5, proc: g})
}

func TestRawWindowSizes(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{60, 16}, {200, 50}, {100, 24}, {40, 10}, {20, 5}, {10, 3}} {
		h := newRawHarness(t, sz[0], sz[1])
		h.rawGit("log")
		h.feedRaw(numbered(50))
		h.raw()
		h.send(tea.WindowSizeMsg{Width: sz[0] + 10, Height: sz[1] + 3})
		h.width, h.height = sz[0]+10, sz[1]+3
		h.raw()
	}
	h := newRawHarness(t, 60, 16)
	h.rawGit("log")
	x, y, w, hh := h.a.rawRect()
	if x != 0 || w != 60 || y != h.a.geo.bodyY || hh != h.a.geo.bodyH {
		t.Errorf("small window %d %d %d %d", x, y, w, hh)
	}
	h = newRawHarness(t, 200, 50)
	x, y, w, hh = h.a.rawRect()
	if w != 160 || x != 20 || hh != 29 || y <= h.a.geo.bodyY {
		t.Errorf("large window %d %d %d %d", x, y, w, hh)
	}
}

func TestRawWindowWheel(t *testing.T) {
	t.Parallel()
	h := newMouseHarness(t, dirtyRepo(t), 120, 36)
	h.rawGit("log")
	h.feedRaw(numbered(200))
	h.screen()
	h.wheel(60, 20, false)
	if contains(h.harness, "line 200") || h.win().follow {
		t.Error("the wheel does not scroll up")
	}
	h.wheel(60, 20, true)
	h.wheel(60, 20, true)
	if !h.win().follow {
		t.Error("the wheel to the end does not follow")
	}
}

func TestRawWindowPollAndFocusWork(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	before := h.loadCount("")
	h.poll()
	h.focus(false)
	h.focus(true)
	if h.loadCount("") <= before {
		t.Error("no load runs under the window")
	}
	if _, ok := h.a.input.(*rawWinState); !ok {
		t.Error("the window closed")
	}
}

func TestRawWindowHistoryKeepsTheSecondBang(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("!commit")
	h.rawGit("status")
	h.endRaw(nil)
	h.keys("<Esc>", "!", "<Up>")
	if v := h.a.input.(*promptState).in.Value(); v != "status" {
		t.Errorf("history gives %q", v)
	}
	h.keys("<Up>")
	if v := h.a.input.(*promptState).in.Value(); v != "!commit" {
		t.Errorf("history gives %q", v)
	}
}

func TestRawDoubleBangTakesTheTerminal(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("!status")
	if len(h.execs) != 1 || len(h.raws) != 0 || h.a.input != nil {
		t.Fatalf("execs %d, raws %d", len(h.execs), len(h.raws))
	}
	if got := h.execs[0].Args; got[len(got)-3] != "status" {
		t.Errorf("args %q", got)
	}
	h.rawGit("!  ")
	h.rawGit("!")
	if len(h.execs) != 1 {
		t.Error("an empty !! ran")
	}
}

func TestRawWindowMissingVariable(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log $REF")
	if len(h.raws) != 0 || h.a.input != nil || h.message() != "No value for $REF in this view" {
		t.Errorf("input %T, message %q", h.a.input, h.message())
	}
}

func TestExitStopsTheRunningCommand(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	h.a.Shutdown()
	if h.raws[0].shutdowns != 1 {
		t.Error("Shutdown does not stop the command")
	}
	h.endRaw(nil)
	h.a.Shutdown()
	if h.raws[0].shutdowns != 1 {
		t.Error("Shutdown stops an ended command")
	}
}

func TestRawWindowEnvironment(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	c := rawBackgroundCommand("/bin/sh", "git", r.Dir, "status", []string{"GIT_PAGER=less", "KEEP=1", "HASH=old"}, map[string]string{"REF": "main"})
	env := strings.Join(c.Env, "\n")
	for _, want := range []string{"KEEP=1", "REF=main", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "PAGER=cat", "TERM=dumb", "GIT_EDITOR=false", "GIT_SEQUENCE_EDITOR=false"} {
		if !strings.Contains("\n"+env+"\n", "\n"+want+"\n") {
			t.Errorf("env lacks %s", want)
		}
	}
	for _, bad := range []string{"GIT_PAGER=less", "HASH=old", "LC_ALL"} {
		if strings.Contains(env, bad) {
			t.Errorf("env has %s", bad)
		}
	}
	if c.Dir != r.Dir || c.Args[len(c.Args)-1] != "git status" {
		t.Errorf("dir %q args %q", c.Dir, c.Args)
	}
}

func TestRawWindowCutMeasuresNoWidth(t *testing.T) {
	t.Parallel()
	h := newRawHarness(t, 120, 36)
	h.rawGit("log")
	tv := h.win().tv
	h.feedRaw(numbered(rawMaxLines + 500))
	for i := range 5 {
		h.feedRaw(numbered(300) + "partial " + strconv.Itoa(i))
		if tv.WidthMeasured() {
			t.Fatalf("chunk %d: the text view measured the width at offset 0", i)
		}
	}
	h.keys("<Right>", "L", "0")
	if tv.X() != 0 || tv.WidthMeasured() {
		t.Errorf("the raw window moved or measured: x=%d", tv.X())
	}
}

func TestRawResultCleansTheError(t *testing.T) {
	_, got := rawResult(errors.New("bad\x1b[31m\x07 start"), false)
	if strings.ContainsAny(got, "\x1b\x07") || !strings.HasPrefix(got, "failed: bad") {
		t.Errorf("text %q", got)
	}
}
