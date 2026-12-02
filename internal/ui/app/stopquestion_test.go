package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
)

func TestStopQuestionSurvivesAsyncMessages(t *testing.T) {
	events := map[string]func(h *harness){
		"focus":        func(h *harness) { h.focus(true) },
		"blur":         func(h *harness) { h.focus(false) },
		"poll":         func(h *harness) { h.poll() },
		"resize-small": func(h *harness) { h.resize(30, 10); h.resize(150, 40) },
		"stack":        func(h *harness) { h.a.stackChanged() },
		"bg-color":     func(h *harness) { h.send(tea.BackgroundColorMsg{}) },
		"threads":      func(h *harness) { h.run(h.a.refreshThreads()) },
		"refresh":      func(h *harness) { h.run(h.a.refreshAll(refreshManual)) },
	}
	for name, ev := range events {
		t.Run(name, func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			h.keys("<C-c>")
			h.wantStopQuestion(true)
			ev(h)
			release()
			if _, ok := h.a.input.(*confirmState); !ok {
				t.Fatalf("the question closed after %s: %T", name, h.a.input)
			}
			if n := len(e.writes()); n != 0 {
				t.Fatalf("writes = %d with the question open", n)
			}
			h.keys("y")
			h.send(<-done)
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d after y", n)
			}
		})
	}
}

func TestStopQuestionIgnoresOtherKeys(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.keys("<C-c>")
	h.wantStopQuestion(true)
	h.keys("q", "<C-c>", "j", ":", "<Space>", "Y", "N", "<Up>", "<Down>", "H", "L", "<C-s>", "<Esc>")
	h.wantStopQuestion(true)
	if h.quitRequested() {
		t.Fatal("quit")
	}
	release()
	if n := len(e.writes()); n != 0 {
		t.Fatalf("writes = %d with the question open", n)
	}
	h.keys("y")
	h.send(<-done)
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d after y", n)
	}
}

func TestStopQuestionEscDoesNothing(t *testing.T) {
	for _, answer := range []string{"n", "y"} {
		t.Run(answer, func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			h.keys("<C-c>")
			h.keys("<Esc>")
			h.wantStopQuestion(true)
			release()
			if n := len(e.writes()); n != 0 {
				t.Fatalf("writes = %d after <Esc>, want 0", n)
			}
			h.keys(answer)
			h.send(<-done)
			want := 1
			if answer == "y" {
				want = 0
			}
			if n := len(e.writes()); n != want {
				t.Errorf("writes = %d after <Esc> then %s, want %d", n, answer, want)
			}
		})
	}
}

func TestStopQuestionShowsButtons(t *testing.T) {
	_, h, _, release := heldSubmit(t)
	defer release()
	h.keys("<C-c>")
	h.wantButtons("Continue", "Stop")
}

func TestStopQuestionEnterAtStartStops(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.keys("<C-c>", "<CR>")
	if h.a.input != nil {
		t.Fatalf("input = %T after <CR>", h.a.input)
	}
	release()
	h.send(<-done)
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d after <CR> on Stop, want 0", n)
	}
}

func TestStopQuestionFocusKeyThenEnterContinues(t *testing.T) {
	for _, focus := range []string{"<Tab>", "<S-Tab>", "<Left>", "<Right>", "h", "l"} {
		t.Run(focus, func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			h.keys("<C-c>", focus)
			h.wantStopQuestion(true)
			release()
			if n := len(e.writes()); n != 0 {
				t.Fatalf("writes = %d after the focus key", n)
			}
			h.keys("<CR>")
			if h.a.input != nil {
				t.Fatalf("input = %T after <CR> on Continue", h.a.input)
			}
			h.send(<-done)
			if n := len(e.writes()); n != 1 {
				t.Errorf("writes = %d after <CR> on Continue, want 1", n)
			}
		})
	}
}

func TestStopQuestionFocusBackThenEnterStops(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.keys("<C-c>", "<Tab>", "<Tab>", "<CR>")
	release()
	h.send(<-done)
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d after two focus keys and <CR>, want 0", n)
	}
}

func TestQuitQuestionButtons(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.command("q")
	if !strings.Contains(h.confirmText(), "Stop Submit review and quit?") {
		t.Fatalf("no quit question:\n%s", h.screen())
	}
	h.wantButtons("Continue", "Stop and quit")
	h.keys("<CR>")
	if h.quitRequested() || h.a.input != nil {
		t.Fatalf("quit=%v input=%T after <CR> on Continue", h.quitRequested(), h.a.input)
	}
	release()
	h.send(<-done)
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d, want 1", n)
	}
}

func TestStopQuestionAskAgainAfterNo(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.keys("<C-c>", "n", "<C-c>")
	h.wantStopQuestion(true)
	release()
	if n := len(e.writes()); n != 0 {
		t.Fatalf("writes = %d with the second question open", n)
	}
	h.keys("y")
	h.send(<-done)
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d after y on the second question", n)
	}
}

// savingWithOp opens a draft comment box, starts a held action, and presses <C-s>. The save command is not run.
func savingWithOp(t *testing.T) (*prEnv, *harness, tea.Cmd, *bool) {
	t.Helper()
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look")
	cancelled := false
	h.a.op = &opRun{seq: 99, op: op{label: "Push"}, cancel: func() { cancelled = true }, done: make(chan struct{})}
	pending := h.heldKeys("<C-s>")
	if h.a.savingBox() == nil {
		t.Fatal("not saving")
	}
	return e, h, pending, &cancelled
}

func TestStopYesAfterSaveDoesNotReopenTheBox(t *testing.T) {
	e, h, pending, cancelled := savingWithOp(t)
	h.heldKeys("<C-c>")
	if !strings.Contains(h.confirmText(), "Stop Push?") {
		t.Fatalf("no stop question:\n%s", h.screen())
	}
	h.run(pending)
	if n := len(e.prDraft().Comments); n != 1 {
		t.Fatalf("comments = %d after the save", n)
	}
	h.keys("y")
	if !*cancelled {
		t.Error("y did not stop the action")
	}
	if tb := h.a.textBox(); tb != nil {
		t.Errorf("the saved box opens again after y: text %q, saving %v", tb.box.Value(), tb.saving)
		h.keys("<C-s>")
		h.run(nil)
		if n := len(e.prDraft().Comments); n != 1 {
			t.Errorf("comments = %d: the reopened box saved the comment again", n)
		}
	}
}

func TestStopNoAfterSaveLeavesNoBox(t *testing.T) {
	_, h, pending, cancelled := savingWithOp(t)
	h.heldKeys("<C-c>")
	h.run(pending)
	h.keys("n")
	if *cancelled {
		t.Error("n stopped the action")
	}
	if h.a.input != nil {
		t.Errorf("input = %T after n", h.a.input)
	}
}

func TestStopQuestionOverFailedSave(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		t.Run(answer, func(t *testing.T) {
			e, h, pending, cancelled := savingWithOp(t)
			e.breakDraft(t)
			h.heldKeys("<C-c>")
			h.run(pending)
			h.keys(answer)
			tb, ok := h.a.input.(*textBoxState)
			if !ok || tb.saving || tb.box.Value() != "Look" {
				t.Fatalf("input = %T, want the box with its text", h.a.input)
			}
			if *cancelled != (answer == "y") {
				t.Errorf("cancelled = %v", *cancelled)
			}
		})
	}
}

// A real action that ends while the question is open over a saving box gives the box back.
func TestStopQuestionOverSavingBoxOpEnds(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look")
	h.startOp(op{label: "Push", run: func(context.Context) (string, error) { return "", errors.New("boom") }})
	pending := h.heldKeys("<C-s>")
	h.heldKeys("<C-c>")
	if !strings.Contains(h.confirmText(), "Stop Push?") {
		t.Fatalf("no stop question:\n%s", h.screen())
	}
	h.finishOps()
	h.run(pending)
	if h.a.input != nil {
		t.Errorf("input = %T after the save and the end of the action", h.a.input)
	}
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d", n)
	}
}
