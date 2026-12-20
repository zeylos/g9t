package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
)

func (h *harness) wantRefusedByInput(start tea.Cmd, flow string) {
	h.t.Helper()
	h.keys(":")
	prompt := h.a.input
	if _, ok := prompt.(*promptState); !ok {
		h.t.Fatalf("no prompt: %T", prompt)
	}
	h.run(start)
	if h.a.input != prompt {
		h.t.Errorf("the result replaced the open input: %T", h.a.input)
	}
	if want := flow + " was cancelled: another input was open."; h.a.msg.text != want {
		h.t.Errorf("message = %q, want %q", h.a.msg.text, want)
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		h.t.Fatalf("the prompt did not close: %T", h.a.input)
	}
}

func TestRefusedFlowsWarnWhenAnInputIsOpen(t *testing.T) {
	remote := func(track bool) func(t *testing.T) *harness {
		return func(t *testing.T) *harness {
			r, _ := remoteRepo(t, track)
			return newHarness(t, r, 120, 36)
		}
	}
	history := func(t *testing.T) *harness { return historyHarness(t, historyRepo(t, 3)) }
	cases := []struct {
		name  string
		setup func(t *testing.T) *harness
		key   string
		flow  string
	}{
		{"commit", func(t *testing.T) *harness {
			r := stageRepo(t)
			r.Git("add", "f.txt")
			return newHarness(t, r, 120, 36)
		}, "C", "Commit"},
		{"push", remote(false), "P", "Push"},
		{"force push", remote(true), "<C-p>", "Force push"},
		{"reset authors", history, "R", "Reset authors"},
		{"reword", history, "r", "Reword"},
		{"discard", func(t *testing.T) *harness {
			h := newHarness(t, stageRepo(t), 120, 36)
			h.treeAt("f.txt")
			return h
		}, "<C-x>", "Discard"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := c.setup(t)
			h.wantRefusedByInput(h.heldKeys(c.key), c.flow)
			h.keys(c.key)
			if h.a.input == nil {
				t.Errorf("the next try opened nothing:\n%s", h.screen())
			}
		})
	}
}

func TestRefusedCommitKeepsTheOpenConfirmation(t *testing.T) {
	r, _ := remoteRepo(t, false)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	start := h.heldKeys("C")
	h.keys("P")
	ask, ok := h.a.input.(*confirmState)
	if !ok {
		t.Fatalf("no confirmation: %T", h.a.input)
	}
	h.run(start)
	if h.a.input != inputState(ask) {
		t.Errorf("the result replaced the confirmation: %T", h.a.input)
	}
	if want := "Commit was cancelled: another input was open."; h.a.msg.text != want {
		t.Errorf("message = %q, want %q", h.a.msg.text, want)
	}
}

func TestReadRefusalKeepsItsMessageWhenAnInputIsOpen(t *testing.T) {
	r, _ := remoteRepo(t, false)
	for _, c := range []struct {
		name, key, want string
	}{
		{"commit", "C", "Nothing staged"},
		{"force push", "<C-p>", "No upstream: the first push cannot use force"},
		{"force push, production after", "<C-p>", "No upstream: the first push cannot use force"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, r, 120, 36)
			h.command("diff")
			if strings.Contains(c.name, "production") {
				h.a.after = func(_ time.Duration, msg tea.Msg) tea.Cmd {
					h.timers = append(h.timers, msg)
					return func() tea.Msg { return nil }
				}
			}
			start := h.heldKeys(c.key)
			h.keys(":")
			prompt := h.a.input
			h.run(start)
			if h.a.input != prompt {
				t.Errorf("the result replaced the open input: %T", h.a.input)
			}
			got := h.a.msg.text
			if strings.Contains(got, "another input was open") || got == "" {
				t.Errorf("message = %q, want the refusal", got)
			}
			if c.want != "" && got != c.want {
				t.Errorf("message = %q, want %q", got, c.want)
			}
		})
	}
}

func TestKeptSubmitNeedsAVerdictKeyOrTheEnd(t *testing.T) {
	for _, c := range []struct {
		name     string
		kept     []string
		wantMenu bool
		wantDrop bool
	}{
		{"C-s a", []string{"<C-s>", "a"}, false, true},
		{"C-s esc", []string{"<C-s>", "<Esc>"}, false, true},
		{"C-s alone", []string{"<C-s>"}, true, false},
		{"C-s c text", []string{"<C-s>", "c", "t", "x"}, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, e := keptAfterSave(t, c.kept...)
			_, menu := h.a.input.(*menuState)
			if c.name == "C-s c text" {
				if h.a.textBox() == nil {
					t.Errorf("no box after <C-s> c:\n%s", h.screen())
				}
			} else if menu != c.wantMenu {
				t.Errorf("menu open = %v, want %v (input %T)", menu, c.wantMenu, h.a.input)
			}
			if got := strings.Contains(h.a.msg.text, textTypedDropped); got != c.wantDrop {
				t.Errorf("dropped note = %v, want %v (message %q)", got, c.wantDrop, h.a.msg.text)
			}
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d", n)
			}
		})
	}
}

func keptAfterSave(t *testing.T, kept ...string) (*harness, *prEnv) {
	t.Helper()
	e, h, pending := savingPRComment(t, kept...)
	h.run(pending)
	return h, e
}

func TestKeptLoneTopPrefixEndsTheReplay(t *testing.T) {
	h, e := keptAfterSave(t, "G", "g")
	if h.a.matcher.Pending() {
		t.Error("a prefix key is pending")
	}
	h.wantDropNote()
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
}

func TestKeptPrefixWithAnotherKeyIsDropped(t *testing.T) {
	h, _ := keptAfterSave(t, "G", "g", "k", "k")
	last, _ := h.diff().dv.CursorLine()
	if h.a.matcher.Pending() {
		t.Error("a prefix key is pending")
	}
	h.wantDropNote()
	if again, _ := h.diff().dv.CursorLine(); again != last {
		t.Errorf("cursor %d after the dropped keys, want %d", again, last)
	}
}

func TestKeptTopMotionThenKeyKeepsOrder(t *testing.T) {
	h, _ := keptAfterSave(t, "G", "g", "g", "j")
	if idx, _ := h.diff().dv.CursorLine(); idx == 0 {
		t.Errorf("j did not run after gg: cursor %d", idx)
	}
	if strings.Contains(h.a.msg.text, textTypedDropped) {
		t.Errorf("message = %q", h.a.msg.text)
	}
}

func TestReplayActionResolvesTwoKeyMotions(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Write("a.txt", "x\n")
	r.Commit("first")
	r.Write("a.txt", "y\n")
	h := newHarness(t, r, 120, 36)
	h.treeAt("a.txt")
	z, a, x := keyMsg("z"), keyMsg("a"), keyMsg("x")
	for _, c := range []struct {
		name         string
		m, next      tea.Msg
		wantOK, pair bool
	}{
		{"za", z, a, true, true},
		{"z then another key", z, x, false, true},
		{"lone z", z, nil, false, false},
		{"gg", keyMsg("g"), keyMsg("g"), true, true},
		{"g then a non-allowed key", keyMsg("g"), keyMsg("P"), false, true},
		{"j", keyMsg("j"), nil, true, false},
		{"y", keyMsg("y"), keyMsg("y"), false, false},
	} {
		ok, pair := h.a.replayAction(c.m, c.next)
		if ok != c.wantOK || pair != c.pair {
			t.Errorf("%s: ok=%v pair=%v, want ok=%v pair=%v", c.name, ok, pair, c.wantOK, c.pair)
		}
	}
}

func TestPushRefusalsKeepTheirTextWhenAnInputIsOpen(t *testing.T) {
	for _, c := range []struct {
		name, key, want string
		detach, track   bool
	}{
		{"push, detached", "P", detachedText, true, true},
		{"force push, detached", "<C-p>", detachedText, true, true},
		{"force push, no upstream", "<C-p>", "No upstream: the first push cannot use force", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := pushWithPromptOn(t, c.key, c.detach, c.track)
			if got := h.a.msg.text; got != c.want {
				t.Errorf("message = %q, want %q", got, c.want)
			}
		})
	}
}

func TestPushStepsDoNotOpenABoxOrStartUnderAnInput(t *testing.T) {
	for _, c := range []struct {
		name, key, want string
		track           bool
	}{
		{"push, set upstream box", "P", "Push was cancelled: " + textInputOpen, false},
		{"push, start", "P", "Push was cancelled: " + textInputOpen, true},
		{"force push, box", "<C-p>", "Force push was cancelled: " + textInputOpen, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := pushWithPromptOn(t, c.key, false, c.track)
			if h.a.op != nil {
				t.Error("an action started")
			}
			if got := h.a.msg.text; got != c.want {
				t.Errorf("message = %q, want %q", got, c.want)
			}
		})
	}
}

func pushWithPromptOn(t *testing.T, key string, detach, track bool) *harness {
	t.Helper()
	r, _ := remoteRepo(t, track)
	if detach {
		r.Git("checkout", "-q", "--detach")
	}
	h := newHarness(t, r, 120, 36)
	h.a.after = func(_ time.Duration, msg tea.Msg) tea.Cmd {
		h.timers = append(h.timers, msg)
		return func() tea.Msg { return nil }
	}
	start := h.heldKeys(key)
	h.keys(":")
	prompt := h.a.input
	h.run(start)
	if h.a.input != prompt {
		t.Errorf("the result replaced the open input: %T", h.a.input)
	}
	return h
}

func TestRewordDraftSurvivesAFlowThatAnInputStopped(t *testing.T) {
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	h.a.rewrites = rewriteState{drafts: map[string]string{head: "kept text"}}
	start := h.heldKeys("r")
	h.wantRefusedByInput(start, "Reword")
	if got := h.a.rewrites; got.drafts[head] != "kept text" {
		t.Fatalf("the draft was lost: %+v", got)
	}
	h.keys("r")
	h.run(nil)
	tb := h.a.textBox()
	if tb == nil {
		t.Fatalf("no box:\n%s", h.screen())
	}
	if got := tb.box.Value(); got != "kept text" {
		t.Errorf("box text = %q, want the kept draft", got)
	}
}
