package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

func okOp(label string) op {
	return op{label: label, refresh: refreshStatus, run: func(context.Context) (string, error) { return "", nil }}
}

func failOp(label, out string) op {
	return op{label: label, refresh: refreshStatus, run: func(context.Context) (string, error) {
		return out, errors.New("exit status 1")
	}}
}

func gitOp(r *testutil.Repo, label string, args ...string) op {
	return op{label: label, refresh: refreshStatus, run: func(ctx context.Context) (string, error) {
		c := exec.CommandContext(ctx, "git", args...)
		c.Dir = r.Dir
		c.Env = r.Env()
		out, err := c.CombinedOutput()
		return string(out), err
	}}
}

func (h *harness) startOp(o op) {
	h.t.Helper()
	h.run(h.a.startOp(o))
}

func TestOpShowsProgressAndKeepsIt(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(okOp("Stage"))
	if !h.opBusy() || h.message() != "Stage..." {
		t.Fatalf("busy %v, message %q", h.opBusy(), h.message())
	}
	for _, m := range h.timers {
		if _, ok := m.(messageExpired); ok {
			h.send(m)
		}
	}
	h.keys("j", "k", "<Tab>")
	if h.message() != "Stage..." {
		t.Errorf("message after the timer and the keys is %q", h.message())
	}
	h.finishOps()
	if h.opBusy() || h.message() != "Stage: done" {
		t.Errorf("busy %v, message %q", h.opBusy(), h.message())
	}
}

func TestOpRefusesSecondOp(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	ran := 0
	second := op{label: "Other", run: func(context.Context) (string, error) { ran++; return "", nil }}
	h.startOp(okOp("Stage"))
	h.startOp(second)
	if h.message() != "A git command runs" || len(h.ops) != 1 {
		t.Errorf("message %q, pending %d", h.message(), len(h.ops))
	}
	h.keys("j")
	if h.message() != "Stage..." {
		t.Errorf("progress is gone: %q", h.message())
	}
	h.finishOps()
	if ran != 0 {
		t.Error("the second op ran")
	}
	h.startOp(second)
	h.finishOps()
	if ran != 1 {
		t.Error("an op does not run after the first one ended")
	}
}

func TestOpKeepsUIUsable(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("j")
	before := mustLine(t, h)
	h.startOp(okOp("Stage"))
	h.keys("j")
	if got := mustLine(t, h); got == before {
		t.Errorf("the cursor did not move from %d", got)
	}
	h.keys("?")
	if h.top().name() != "help" {
		t.Errorf("top view is %s", h.top().name())
	}
	h.keys("<Esc>")
	loads := h.loadCount("")
	h.poll()
	if h.loadCount("") == loads {
		t.Error("the poll does not run")
	}
	h.finishOps()
}

func TestOpCustomSuccess(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	var got string
	o := okOp("Commit")
	o.run = func(context.Context) (string, error) { return "abc123", nil }
	o.success = func(a *Model, out string) tea.Cmd { got = out; return a.info("Committed " + out) }
	h.startOp(o)
	h.finishOps()
	if got != "abc123" || h.message() != "Committed abc123" {
		t.Errorf("out %q, message %q", got, h.message())
	}
}

func TestOpFailureOpensOutput(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	called := false
	o := failOp("Push", "\n\x1b[31mrejected\x1b[0m: stale\nhint one\nhint two\n")
	o.failure = func(a *Model, out string, err error) tea.Cmd { called = true; return nil }
	h.startOp(o)
	h.finishOps()
	if h.message() != "Push: rejected: stale" {
		t.Errorf("message %q", h.message())
	}
	ts, ok := h.top().(*textScreen)
	if !ok || ts.title() != "Push: failed" {
		t.Fatalf("top view is %s", h.top().name())
	}
	for _, want := range []string{"rejected: stale", "hint one", "hint two"} {
		if !strings.Contains(ts.content, want) {
			t.Errorf("output has no %q", want)
		}
	}
	if !called || h.opBusy() {
		t.Error("the failure hook or the busy state is wrong")
	}
	h.keys("<Esc>")
	if h.top().name() == "output" {
		t.Error("<Esc> did not close the output")
	}
}

func TestOpFailureOneLineOpensNoView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	depth := len(h.a.stack)
	h.startOp(failOp("Push", "fatal: no remote\n"))
	h.finishOps()
	if len(h.a.stack) != depth || h.message() != "Push: fatal: no remote" {
		t.Errorf("depth %d, message %q", len(h.a.stack), h.message())
	}
}

func TestOpFailureWithNoOutputUsesError(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(failOp("Push", ""))
	h.finishOps()
	if h.message() != "Push: exit status 1" {
		t.Errorf("message %q", h.message())
	}
}

func TestOpFailureUnderInputWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(failOp("Commit", "line one\nline two\n"))
	h.a.openTextBox("Commit", "my text", nil)
	depth := len(h.a.stack)
	h.finishOps()
	if len(h.a.stack) != depth || h.a.textBox() == nil {
		t.Fatal("the output view went under the text box")
	}
	if h.message() != "Commit: line one" {
		t.Errorf("message %q", h.message())
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		h.keys("y")
	}
	if ts, ok := h.top().(*textScreen); !ok || ts.title() != "Commit: failed" || !strings.Contains(ts.content, "line two") {
		t.Errorf("top view is %s", h.top().name())
	}
}

func TestOpRefreshesAfterSuccessAndFailure(t *testing.T) {
	slow(t)
	t.Parallel()
	r := cleanRepo(t)
	r.Write("b.txt", "two\n")
	r.Write("c.txt", "three\n")
	h := newHarness(t, r, 120, 36)
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	h.keys("<CR>")
	if strings.Contains(h.screen(), "b.txt") {
		t.Fatal("b.txt is staged at the start")
	}
	h.startOp(gitOp(r, "Stage", "add", "b.txt"))
	h.finishOps()
	if !strings.Contains(h.screen(), "b.txt") {
		t.Errorf("the staged view misses b.txt after success:\n%s", h.screen())
	}
	bad := gitOp(r, "Stage", "add", "c.txt", "nosuch.txt")
	run := bad.run
	bad.run = func(ctx context.Context) (string, error) {
		_, _ = gitOp(r, "Stage", "add", "c.txt").run(ctx)
		return run(ctx)
	}
	h.startOp(bad)
	h.finishOps()
	if !strings.Contains(h.screen(), "c.txt") || !strings.HasPrefix(h.message(), "Stage: ") {
		t.Errorf("the staged view misses c.txt after failure:\n%s", h.screen())
	}
}

func TestOpQuitCancelsContext(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	started := make(chan struct{})
	o := op{label: "Push", run: func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}}
	h.startOp(o)
	res := h.detachOp()
	<-started
	h.keys(":")
	h.typeText("q")
	h.keys("<CR>")
	if h.quitRequested() || !strings.Contains(h.screen(), "Stop Push and quit?") {
		t.Fatalf("no question:\n%s", h.screen())
	}
	h.keys("n")
	if h.quitRequested() || h.a.input != nil {
		t.Fatal("n did not close the question")
	}
	h.command("q")
	h.keys("y")
	if !h.quitRequested() {
		t.Fatal("quit did not run")
	}
	var m tea.Msg
	select {
	case m = <-res:
	case <-time.After(10 * time.Second):
		t.Fatal("the context is not cancelled")
	}
	h.a.Shutdown()
	h.send(m)
	if h.message() == "Push: done" || strings.Contains(h.message(), "Push:") {
		t.Errorf("a result after quit shows: %q", h.message())
	}
}

func TestOpShutdownWaitsForTheOp(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	started, finished := make(chan struct{}), make(chan struct{})
	h.startOp(op{label: "Push", run: func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		close(finished)
		return "", ctx.Err()
	}})
	h.detachOp()
	<-started
	h.a.Shutdown()
	select {
	case <-finished:
	default:
		t.Error("Shutdown did not wait for the op")
	}
}

func TestOpStaleResultIsIgnored(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.send(opDone{seq: 1})
	if h.message() == "Stage: done" {
		t.Error("a result with no op shows")
	}
	h.startOp(okOp("Stage"))
	h.send(opDone{seq: h.a.op.seq + 5})
	if !h.opBusy() || h.message() != "Stage..." {
		t.Errorf("a foreign result ended the op: %q", h.message())
	}
	h.finishOps()
	h.send(opDone{seq: 1})
	if h.opBusy() {
		t.Error("busy after the end")
	}
}

func TestConfirmOp(t *testing.T) {
	t.Parallel()
	for _, no := range []string{"n", "<Esc>"} {
		h := newHarness(t, dirtyRepo(t), 120, 36)
		h.a.confirmOp("Discard?", []string{"a.go"}, "Discard", okOp("Discard"))
		if _, ok := h.a.input.(*confirmState); !ok {
			t.Fatalf("input state is %T", h.a.input)
		}
		h.keys(no)
		if len(h.ops) != 0 || h.opBusy() || h.a.input != nil {
			t.Errorf("%s started the op", no)
		}
	}
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.a.confirmOp("Discard?", []string{"a.go"}, "Discard", okOp("Discard"))
	h.keys("y")
	if len(h.ops) != 1 || !h.opBusy() || h.message() != "Discard..." {
		t.Errorf("pending %d, message %q", len(h.ops), h.message())
	}
	h.finishOps()
}

func TestOpAndRawWindowExclude(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("!")
	h.typeText("status")
	h.keys("<CR>")
	if _, ok := h.a.input.(*rawWinState); !ok || !h.opBusy() {
		t.Fatal("the raw window does not run")
	}
	h.run(h.a.startOp(okOp("Stage")))
	if len(h.ops) != 0 || h.a.op != nil {
		t.Error("an op started under a running raw command")
	}
	if got := h.message(); got != "A git command runs" {
		t.Errorf("message %q", got)
	}
	h.endRaw(nil)
	if h.opBusy() {
		t.Error("busy after the raw command ended")
	}
	h.keys("<Esc>")
	h.startOp(okOp("Stage"))
	h.keys("!")
	if _, ok := h.a.input.(*promptState); !ok {
		t.Errorf("! did not open under an op: input %T", h.a.input)
	}
	h.typeText("status")
	h.keys("<CR>")
	if _, ok := h.a.input.(*promptState); !ok || h.message() != "A git command runs" || h.a.input.(*promptState).in.Value() != "status" {
		t.Errorf("the prompt closed or lost its text: input %T, message %q", h.a.input, h.message())
	}
	h.keys("<Esc>")
	h.finishOps()
	h.keys("!")
	if h.a.input == nil {
		t.Error("! does not open after the op")
	}
}

func TestOpRefusesSubmittedGitLine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("!")
	h.typeText("status")
	h.startOp(okOp("Stage"))
	h.keys("<CR>")
	if len(h.raws) != 0 || h.message() != "A git command runs" {
		t.Errorf("raws %d, message %q", len(h.raws), h.message())
	}
}

func TestFirstTextLine(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                  "failed",
		"\n  \n":            "failed",
		"\n a \nb":          "a",
		"a   b":             "a b",
		"x\x1b[31my\x1b[0m": "xy",
	} {
		if got := firstTextLine(in); got != want {
			t.Errorf("firstTextLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func blockingOp(label string) (op, chan struct{}) {
	started := make(chan struct{})
	o := op{label: label, refresh: refreshStatus, run: func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		return "partial output\nmore\n", ctx.Err()
	}}
	return o, started
}

func TestOpCtrlCAsksToStop(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	o, started := blockingOp("Push")
	failed := false
	o.failure = func(*Model, string, error) tea.Cmd { failed = true; return nil }
	h.startOp(o)
	res := h.detachOp()
	<-started
	h.keys("<C-c>")
	if h.quitRequested() {
		t.Fatal("<C-c> quit while an op runs")
	}
	if !strings.Contains(h.screen(), "Stop Push?") {
		t.Fatalf("no confirmation:\n%s", h.screen())
	}
	h.keys("n")
	if h.a.input != nil || !h.opBusy() || h.message() != "Push..." {
		t.Fatalf("input %T, busy %v, message %q", h.a.input, h.opBusy(), h.message())
	}
	select {
	case <-res:
		t.Fatal("the op ended after n")
	default:
	}
	h.keys("<C-c>", "y")
	if h.quitRequested() || !h.opBusy() || h.message() != "Push: stopping..." {
		t.Fatalf("quit %v, busy %v, message %q", h.quitRequested(), h.opBusy(), h.message())
	}
	h.startOp(okOp("Stage"))
	if len(h.ops) != 0 {
		t.Error("another op started while the first one stops")
	}
	loads := h.loadCount("")
	depth := len(h.a.stack)
	var m tea.Msg
	select {
	case m = <-res:
	case <-time.After(10 * time.Second):
		t.Fatal("the context is not cancelled")
	}
	h.send(m)
	if h.opBusy() || h.message() != "Push: stopped" || h.a.msg.kind != chrome.Warning {
		t.Errorf("busy %v, message %q, kind %v", h.opBusy(), h.message(), h.a.msg.kind)
	}
	if len(h.a.stack) != depth || len(h.a.held) != 0 || failed {
		t.Errorf("a stopped op opened an output or ran the failure hook: depth %d, held %d", len(h.a.stack), len(h.a.held))
	}
	if h.loadCount("") == loads {
		t.Error("no refresh after the stop")
	}
}

func TestOpSecondCtrlCWhileStoppingQuits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	o, started := blockingOp("Push")
	h.startOp(o)
	res := h.detachOp()
	<-started
	h.keys("<C-c>", "y", "<C-c>")
	if !h.quitRequested() {
		t.Error("<C-c> does not quit while the op stops")
	}
	<-res
}

func TestOpCtrlCQuitsWhenIdle(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("<C-c> does not quit")
	}
}

func TestOpStopConfirmClosesWhenTheOpEnds(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(okOp("Stage"))
	h.keys("<C-c>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input %T", h.a.input)
	}
	h.finishOps()
	if h.a.input != nil || h.message() != "Stage: done" {
		t.Errorf("input %T, message %q", h.a.input, h.message())
	}
	h.keys("y")
	if h.quitRequested() {
		t.Error("a late y quit")
	}
}

func TestOpStopThatComesTooLateKeepsTheResult(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(okOp("Stage"))
	h.keys("<C-c>", "y")
	h.finishOps()
	if h.message() != "Stage: done" {
		t.Errorf("message %q", h.message())
	}
}

func TestHelpListsTheCtrlCRule(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	if !strings.Contains(h.a.helpText(), "While a write action runs, ask to stop it. Else quit g9t.") {
		t.Error("the help has no <C-c> rule")
	}
}

func TestSavingStateLetsCtrlCQuit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.a.openTextBox("Comment", "text", nil)
	h.a.textBox().saving = true
	h.keys("x", "<Esc>")
	if h.quitRequested() {
		t.Fatal("another key quit")
	}
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("<C-c> does not quit from a saving text box")
	}
}

func TestOpLabelEscapesAreStripped(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	label := "Stage\x1b]0;PWN\x07 x\x1b[31my"
	h.startOp(failOp(label, "line one\nline two\n"))
	if got := h.message(); got != "Stage xy..." {
		t.Errorf("progress %q", got)
	}
	h.finishOps()
	if got := h.message(); got != "Stage xy: line one" {
		t.Errorf("message %q", got)
	}
	if got := h.top().title(); got != "Stage xy: failed" {
		t.Errorf("title %q", got)
	}
	if v := h.a.View().Content; strings.Contains(v, "PWN") || strings.Contains(v, "]0;") {
		t.Error("an escape sequence reaches the screen")
	}
	h.finishOps()
	h.a.confirmOp(label+"?", []string{label}, "Discard", okOp("X"))
	if v := h.a.View().Content; strings.Contains(v, "PWN") {
		t.Error("an escape sequence reaches the confirmation")
	}
}

func TestOpFailureUsesTheFailureKind(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(failOp("Push", "fatal: no remote\n"))
	h.finishOps()
	if h.a.msg.kind != chrome.Failure {
		t.Errorf("kind %v", h.a.msg.kind)
	}
}

func TestOpProgressStaysWithLoadingText(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(okOp("Push"))
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	_, held := h.a.Update(keyMsg("<CR>"))
	if got := h.message(); !strings.HasPrefix(got, "Push...") || !strings.Contains(got, "Loading") {
		t.Errorf("message %q", got)
	}
	h.run(held)
	if got := h.message(); got != "Push..." {
		t.Errorf("message after the load %q", got)
	}
	h.finishOps()
}

func TestOpConfirmOpWarnsAtOnceWhenBusy(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(okOp("Stage"))
	h.a.confirmOp("Discard?", []string{"a.go"}, "Discard", okOp("Discard"))
	if h.a.input != nil || h.message() != "A git command runs" {
		t.Errorf("input %T, message %q", h.a.input, h.message())
	}
	h.finishOps()
	h.a.confirmOp("Discard?", []string{"a.go"}, "Discard", okOp("Discard"))
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Errorf("no confirmation after the op: %T", h.a.input)
	}
}

func TestOpFailureOutputIsCutInTheGoroutine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	line := strings.Repeat("x", 99) + "\n"
	big := strings.Repeat(line, 500_000)
	h.startOp(failOp("Hook", big+"last line\n"))
	m := <-h.detachOp()
	d, ok := m.(opDone)
	if !ok || d.fail == nil {
		t.Fatalf("result %T has no prepared failure", m)
	}
	if len(d.out) > rawMaxBytes+1024 || !strings.HasPrefix(d.out, rawCutNotice+"\n") || !strings.HasSuffix(d.out, "last line") {
		t.Errorf("output: %d bytes, starts %q, ends %q", len(d.out), d.out[:40], d.out[len(d.out)-20:])
	}
	if n := strings.Count(d.out, "\n"); n > rawMaxLines {
		t.Errorf("%d lines", n)
	}
	start := time.Now()
	_, next := h.a.Update(m)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("Update took %v", took)
	}
	h.run(next)
	ts, ok := h.top().(*textScreen)
	if !ok || len(ts.content) > rawMaxBytes+1024 {
		t.Fatalf("top view %s", h.top().name())
	}
	if h.message() != "Hook: xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" && !strings.HasPrefix(h.message(), "Hook: xxx") {
		t.Errorf("message %q", h.message())
	}
}

func TestOutputLines(t *testing.T) {
	t.Parallel()
	join := func(ls []outLine) string {
		var out []string
		for _, l := range ls {
			out = append(out, l.text)
		}
		return strings.Join(out, "\n")
	}
	for name, c := range map[string]struct {
		in   string
		want string
		cut  bool
	}{
		"escapes":    {"\x1b[31mred\x1b[0m\n\x1b]52;c;aGVsbG8=\x07osc\n\x1bPdcs\x1b\\\nend", "red\nosc\n\nend", false},
		"carriage":   {"prog 1%\rprog 2%\nnext", "prog 2%\nnext", false},
		"crlf":       {"one\r\ntwo\r\n", "one\ntwo", false},
		"blank ends": {"\n\n a\n\n", " a", false},
		"control":    {"a\x01b\x00c", "a?b?c", false},
	} {
		got, cut := outputLines(c.in)
		if join(got) != c.want || cut != c.cut {
			t.Errorf("%s: got %q cut %v, want %q cut %v", name, join(got), cut, c.want, c.cut)
		}
	}
	var b strings.Builder
	for i := 1; i <= rawMaxLines+50; i++ {
		b.WriteString("l" + strconv.Itoa(i) + "\n")
	}
	got, cut := outputLines(b.String())
	if !cut || len(got) != rawMaxLines || got[len(got)-1].text != "l"+strconv.Itoa(rawMaxLines+50) || got[0].text != "l51" {
		t.Errorf("line limit: %d lines, cut %v, first %q", len(got), cut, got[0].text)
	}
	long := strings.Repeat("y", 1000) + "\n"
	got, cut = outputLines(strings.Repeat(long, 5000))
	size := 0
	for _, l := range got {
		size += len(l.text) + 1
	}
	if !cut || size > rawMaxBytes {
		t.Errorf("byte limit: %d bytes, cut %v", size, cut)
	}
}

func TestOpSummaryOfRealOutputs(t *testing.T) {
	t.Parallel()
	bare := errors.New("exit status 1")
	cases := []struct {
		name, out string
		err       error
		want      string
	}{
		{"rejected push", "To /tmp/remote.git\n ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs to '/tmp/remote.git'\nhint: Updates were rejected because the remote contains work that you do not\nhint: have locally.\n", bare, "! [rejected] main -> main (fetch first)"},
		{"rejected push french", "Vers /tmp/remote.git\n ! [rejeté]          main -> main (récupération d'abord)\nerreur : impossible de pousser des références vers '/tmp/remote.git'\nastuce : Les mises à jour ont été rejetées car la branche distante contient du travail\n", bare, "! [rejeté] main -> main (récupération d'abord)"},
		{"failed lease", "To /tmp/remote.git\n ! [rejected]        main -> main (stale info)\nerror: failed to push some refs to '/tmp/remote.git'\n", bare, "! [rejected] main -> main (stale info)"},
		{"failed lease french", "Vers /tmp/remote.git\n ! [rejeté]          main -> main (information périmée)\nerreur : impossible de pousser des références vers '/tmp/remote.git'\n", bare, "! [rejeté] main -> main (information périmée)"},
		{"hook failure", "lint failed: bad style\n", bare, "lint failed: bad style"},
		{"hook failure with a banner", "Running checks\nlint failed: bad style\nfatal: hook failed\n", bare, "fatal: hook failed"},
		{"rebase conflict", "Rebasing (1/1)\rAuto-merging f\nCONFLICT (content): Merge conflict in f\nerror: could not apply 291d0c2... b\nhint: Resolve all conflicts manually, mark them as resolved with\nhint: \"git add/rm <conflicted_files>\", then run \"git rebase --continue\".\nCould not apply 291d0c2... # b\n", bare, "error: could not apply 291d0c2... b"},
		{"rebase conflict french", "Rebasage (1/1)\rFusion automatique de f\nCONFLIT (contenu) : Conflit de fusion dans f\nerreur : impossible d'appliquer 291d0c2... b\nastuce : Resolve all conflicts manually\n", bare, "erreur : impossible d'appliquer 291d0c2... b"},
		{"rebase cause", "Rebasing (1/2)\rAuto-merging f\n", &causeErr{"rebase cancelled: context canceled"}, "rebase cancelled: context canceled"},
		{"nothing to commit", "On branch main\nYour branch and 'origin/main' have diverged,\nand have 1 and 1 different commits each, respectively.\n\nnothing to commit, working tree clean\n", bare, "nothing to commit, working tree clean"},
		{"nothing to commit french", "Sur la branche main\nVotre branche est à jour avec 'origin/main'.\n\nrien à valider, la copie de travail est propre\n", bare, "rien à valider, la copie de travail est propre"},
		{"patch does not apply", "error: patch failed: f:1\nerror: f: patch does not apply\n", bare, "error: patch failed: f:1"},
		{"patch does not apply french", "erreur : le patch a échoué : f:1\nerreur : f : le patch ne s'applique pas\n", bare, "erreur : le patch a échoué : f:1"},
		{"fatal french", "fatal : pas un dépôt git\n", bare, "fatal : pas un dépôt git"},
		{"only hints", "hint: one\nhint: two\n", bare, "hint: one"},
		{"no output", "", bare, "exit status 1"},
		{"git error", "", &git.Error{Args: []string{"push"}, ExitCode: 1}, "git push: exit code 1"},
	}
	for _, c := range cases {
		f := prepareFailure(op{}, c.out, c.err)
		if f.summary != c.want {
			t.Errorf("%s: summary %q, want %q", c.name, f.summary, c.want)
		}
	}
}

type causeErr struct{ s string }

func (e *causeErr) Error() string { return e.s }

func TestOpCustomSummary(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	var gotOut string
	o := failOp("Push", "To /x\nline two\n")
	o.summary = func(out string, err error) string { gotOut = out; return "The remote refused\x1b[31m the push" }
	h.startOp(o)
	h.finishOps()
	if h.message() != "Push: The remote refused the push" || gotOut != "To /x\nline two" {
		t.Errorf("message %q, out %q", h.message(), gotOut)
	}
	o.summary = func(string, error) string { return "  " }
	h.startOp(o)
	h.finishOps()
	if h.message() != "Push: line two" {
		t.Errorf("empty summary: message %q", h.message())
	}
}

func TestOpFailureViewHasTheCause(t *testing.T) {
	t.Parallel()
	f := prepareFailure(op{}, "one\ntwo\n", &causeErr{"the cause"})
	if f.view != "one\ntwo\nthe cause" || f.out != "one\ntwo" {
		t.Errorf("view %q, out %q", f.view, f.out)
	}
}

func TestOpFailureKeepsAnOpenPending(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	_, pending := h.a.Update(keyMsg("<CR>"))
	h.startOp(failOp("Push", "a\nb\n"))
	h.finishOps()
	if h.message() != "Push: a" || h.top().name() == "output" {
		t.Fatalf("message %q, top %s", h.message(), h.top().name())
	}
	h.run(pending)
	if len(h.a.stack) != 2 || h.a.stack[0].scr.name() == "output" || h.top().name() != "output" {
		t.Fatalf("stack of %d, top %s", len(h.a.stack), h.top().name())
	}
	if d, ok := h.a.stack[0].scr.(*diffScreen); !ok || d.pair.Base.Kind == git.Index().Kind && d.pair.Compare.Kind == git.Worktree().Kind {
		t.Errorf("the :diff HEAD INDEX was dropped")
	}
}

func TestOpFailureKeepsAKeySequence(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("j", "j")
	h.keys("g")
	if !h.a.matcher.Pending() {
		t.Fatal("g is not pending")
	}
	h.startOp(failOp("Push", "a\nb\n"))
	h.finishOps()
	if h.top().name() == "output" || !h.a.matcher.Pending() {
		t.Fatalf("top %s, pending %v", h.top().name(), h.a.matcher.Pending())
	}
	h.keys("g")
	if h.top().name() != "output" {
		t.Errorf("the output did not open after the sequence: %s", h.top().name())
	}
}

func TestOpFailureKeepsATableOpenPending(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 36)
	h.keys(":")
	h.typeText("commits HEAD~0")
	_, pending := h.a.Update(keyMsg("<CR>"))
	h.startOp(failOp("Push", "a\nb\n"))
	h.finishOps()
	if h.top().name() == "output" {
		t.Fatal("the output view opened while the table open is pending")
	}
	h.run(pending)
	if h.top().name() != "output" || h.a.stack[0].scr.name() == "output" || h.a.stack[0].scr.name() == "diff" {
		t.Errorf("stack of %d, bottom %s, top %s", len(h.a.stack), h.a.stack[0].scr.name(), h.top().name())
	}
}

func TestOpHeldOutputsKeepOrderAndLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.a.openTextBox("Commit", "text", nil)
	for i := 1; i <= 7; i++ {
		h.startOp(failOp("Op"+strconv.Itoa(i), "first\nsecond\n"))
		h.finishOps()
	}
	if len(h.a.held) != heldMax {
		t.Fatalf("held %d", len(h.a.held))
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		h.keys("y")
	}
	var titles []string
	for _, f := range h.a.stack[1:] {
		titles = append(titles, f.scr.title())
	}
	want := "Op3: failed Op4: failed Op5: failed Op6: failed Op7: failed"
	if strings.Join(titles, " ") != want || len(h.a.held) != 0 {
		t.Errorf("stack %v, held %d", titles, len(h.a.held))
	}
	if h.top().title() != "Op7: failed" {
		t.Errorf("top %s", h.top().title())
	}
}

func TestOpSuccessDropsHeldOutputsOfTheSameLabel(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.a.openTextBox("Commit", "text", nil)
	h.startOp(failOp("Push", "first\nsecond\n"))
	h.finishOps()
	h.startOp(failOp("Stage", "third\nfourth\n"))
	h.finishOps()
	h.startOp(okOp("Push"))
	h.finishOps()
	if len(h.a.held) != 1 || h.a.held[0].label != "Stage" {
		t.Fatalf("held %+v", h.a.held)
	}
	h.startOp(failOp("Stage", "x\ny\n"))
	h.finishOps()
	if len(h.a.held) != 2 {
		t.Errorf("a failure does not drop an older output: %d held", len(h.a.held))
	}
}

func TestOpShutdownKillsAHookThatIgnoresTerm(t *testing.T) {
	slow(t)
	for _, kv := range [][2]string{{"GIT_CONFIG_GLOBAL", "/dev/null"}, {"GIT_CONFIG_NOSYSTEM", "1"}, {"GIT_AUTHOR_NAME", "T"}, {"GIT_AUTHOR_EMAIL", "t@e.invalid"}, {"GIT_COMMITTER_NAME", "T"}, {"GIT_COMMITTER_EMAIL", "t@e.invalid"}} {
		t.Setenv(kv[0], kv[1])
	}
	repo := cleanRepo(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	hook := "#!/bin/sh\ntrap '' TERM\necho $$ > " + pidFile + "\nsleep 30\n"
	hooks := filepath.Join(repo.Dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	repo.Write("b.txt", "x\n")
	repo.Git("add", "b.txt")
	r, err := git.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, repo, 120, 36)
	h.startOp(op{label: "Commit", run: func(ctx context.Context) (string, error) { return r.Commit(ctx, "msg") }})
	res := h.detachOp()
	var pid int
	for i := 0; i < 200 && pid == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("the hook did not start")
	}
	h.a.Shutdown()
	for end := time.Now().Add(5 * time.Second); alive(pid) && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
	}
	if alive(pid) {
		t.Error("the hook still lives after Shutdown")
	}
	select {
	case <-res:
	default:
		t.Error("the op did not end before Shutdown returned")
	}
}

// alive reports whether the process runs. A zombie that nobody reaped yet counts as dead.
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}
	_, rest, _ := strings.Cut(string(b), ") ")
	return !strings.HasPrefix(rest, "Z")
}

// opProbe starts an op from inside Update, as a key handler does.
type opStart struct{ o op }

type opProbe struct {
	probe
}

func (p opProbe) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if z, ok := msg.(opStart); ok {
		m := p.Model.(*Model)
		cmd := m.startOp(z.o)
		_, c2 := m.Update(nil)
		return p, tea.Batch(cmd, c2)
	}
	_, cmd := p.Model.Update(msg)
	return p, cmd
}

func TestOpRunsThroughARealProgram(t *testing.T) {
	slow(t)
	t.Parallel()
	repo := dirtyRepo(t)
	r, err := git.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Options{Dir: repo.Dir, Repo: r, Config: testConfig(), Getenv: func(string) string { return "" }}).(*Model)
	m.requestBG = nil
	m.native = func(string) tea.Cmd { return nil }
	s := &scenario{t: t, repo: repo}
	s.tm = teatest.NewTestModel(t, opProbe{probe{m, s}}, teatest.WithInitialTermSize(scenarioWidth, scenarioHeight))
	t.Cleanup(func() {
		s.tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		s.tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		s.tm.WaitFinished(t, teatest.WithFinalTimeout(scenarioWait))
	})
	s.see("a.go")
	gate := make(chan struct{})
	s.tm.Send(opStart{op{label: "Stage", refresh: refreshStatus, run: func(context.Context) (string, error) { <-gate; return "", nil }}})
	s.see("Stage...")
	s.keys("?")
	s.see("Keys of the view")
	s.keys("<Esc>")
	close(gate)
	s.see("Stage: done")
	s.gone("Stage...")

	started := make(chan struct{})
	s.tm.Send(opStart{op{label: "Push", refresh: refreshStatus, run: func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}}})
	s.see("Push...")
	<-started
	s.keys("<C-c>")
	s.see("Stop Push?")
	s.keys("y")
	s.see("Push: stopped")

	s.tm.Send(opStart{failOp("Hook", "line one\nline two\n")})
	s.see("Hook: failed", "line two")
}
