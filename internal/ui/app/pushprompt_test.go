package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/forge"
)

func TestKeptSubmitAfterMotionOrSubmitIsDropped(t *testing.T) {
	for _, kept := range [][]string{{"g", "g", "<C-s>", "a"}, {"<C-s>", "<C-s>"}, {"G", "<C-s>", "<C-x>", "y"}, {"<C-s>", "<Tab>", "c"}} {
		t.Run(strings.Join(kept, " "), func(t *testing.T) {
			h, e := keptAfterSave(t, kept...)
			if h.a.input != nil {
				t.Errorf("input = %T, want none", h.a.input)
			}
			h.wantDropNote()
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d", n)
			}
			h.keys("c")
			if _, menu := h.a.input.(*menuState); menu {
				t.Error("a real key after the dropped <C-s> landed in a menu")
			}
		})
	}
}

// Kept <C-s> c and text: the text goes into the main text box, and a real key after the replay goes there too.
func TestKeptCtrlSCTextThenRealKeyGoesToTheBox(t *testing.T) {
	h, e := keptAfterSave(t, "<C-s>", "c", "S", "a", "p")
	tb := h.a.textBox()
	if tb == nil {
		t.Fatalf("no box:\n%s", h.screen())
	}
	h.typeText("!")
	if !strings.Contains(h.screen(), "Sap!") {
		t.Errorf("the box does not have the kept and the real text:\n%s", h.screen())
	}
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d", n)
	}
}

// pushWithPrompt runs P, opens the : prompt, and then delivers the read result.
// realAfter makes a.after return a non-nil command, as in production: the harness default returns nil.
func pushWithPrompt(t *testing.T, detach, realAfter bool) *harness {
	t.Helper()
	r, _ := remoteRepo(t, true)
	if detach {
		r.Git("checkout", "-q", "--detach")
	}
	h := newHarness(t, r, 120, 36)
	if realAfter {
		h.a.after = func(_ time.Duration, msg tea.Msg) tea.Cmd {
			h.timers = append(h.timers, msg)
			return func() tea.Msg { return nil }
		}
	}
	start := h.heldKeys("P")
	h.keys(":")
	prompt := h.a.input
	if _, ok := prompt.(*promptState); !ok {
		t.Fatalf("no prompt: %T", prompt)
	}
	h.run(start)
	if h.a.input != prompt {
		t.Errorf("the result replaced the open input: %T", h.a.input)
	}
	return h
}

// A push refusal that the step finds (detached HEAD) while another input is open: the refusal text is lost.
func TestPushRefusalWhenAnInputIsOpen(t *testing.T) {
	h := pushWithPrompt(t, true, true)
	if got := h.a.msg.text; got != detachedText {
		t.Errorf("message = %q, want the refusal %q", got, detachedText)
	}
}

// With an upstream, the push step starts the push at once. With a prompt open, it must not start.
func TestPushDoesNotStartUnderAnInput(t *testing.T) {
	h := pushWithPrompt(t, false, true)
	if h.a.op != nil {
		t.Errorf("a push started while the prompt was open")
	}
	if got := h.a.msg.text; got != "Push was cancelled: "+textInputOpen {
		t.Errorf("message = %q", got)
	}
}

// The force push case of TestReadRefusalKeepsItsMessageWhenAnInputIsOpen, with a production a.after: the refusal text is lost.
func TestForcePushRefusalWithRealAfter(t *testing.T) {
	r, _ := remoteRepo(t, false)
	h := newHarness(t, r, 120, 36)
	h.a.after = func(_ time.Duration, msg tea.Msg) tea.Cmd {
		h.timers = append(h.timers, msg)
		return func() tea.Msg { return nil }
	}
	start := h.heldKeys("<C-p>")
	h.keys(":")
	h.run(start)
	if got := h.a.msg.text; strings.Contains(got, "another input was open") {
		t.Errorf("message = %q, want the refusal of the force push", got)
	}
}

func glOutcome(t *testing.T, err error) (*harness, *prEnv) {
	t.Helper()
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t, e.added())
	p := submitPlanned{pc: h.a.stackPR(), store: h.a.rv.store}
	h.run(h.a.submitResult(p, h.a.rv.epoch, submitDone{err: err}))
	h.send(tea.WindowSizeMsg{Width: h.a.width, Height: h.a.height})
	return h, e
}

// After a publish with no proof, all drafts deleted: the row and the view say "not known" and the comment stays a draft.
func TestGitLabUnsurePublishTexts(t *testing.T) {
	cases := []struct {
		name, row string
		err       error
		view      []string
	}{
		{"time limit", "The result is not known. Check the merge request on the forge before you submit again.",
			&forge.DraftsLeftError{Unsure: true, Err: &forge.UnknownResultError{Err: context.DeadlineExceeded}}, nil},
		{"502, gone", "glab: 502 Bad Gateway (HTTP 502). The result is not known. Check the merge request on the forge before you submit again.",
			&forge.DraftsLeftError{Unsure: true, Gone: 2, Err: &forge.APIError{Tool: "glab", Message: "502 Bad Gateway", Status: 502}},
			[]string{"The forge did not find the draft notes of g9t. The review is probably public."}},
		{"killed, one left", "The result is not known. Check the merge request on the forge before you submit again.",
			&forge.DraftsLeftError{Unsure: true, Left: 1, Unknown: true, Err: &forge.UnknownResultError{Err: context.Canceled}},
			[]string{"g9t could not delete 1 draft note. Check them on the forge."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, e := glOutcome(t, c.err)
			if got := h.a.msg.text; got != c.row {
				t.Errorf("row = %q, want %q", got, c.row)
			}
			s := squash(h.screen())
			for _, w := range append(c.view, "Result: the result is not known.", "Do not submit again before you check.") {
				if !strings.Contains(s, squash(w)) {
					t.Errorf("view has no %q:\n%s", w, h.screen())
				}
			}
			if strings.Contains(s, "Nothing was sent") || strings.Contains(s, "fix the cause and submit again") {
				t.Errorf("view says nothing was sent:\n%s", h.screen())
			}
			if got := e.prDraft().Comments[0].State; got != "draft" {
				t.Errorf("state = %q, want draft", got)
			}
		})
	}
}
