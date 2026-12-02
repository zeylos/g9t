package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
)

var graceSequences = [][]string{
	{"<CR>"},
	{"l", "<CR>"},
	{"<Tab>", "<CR>"},
	{"<Right>", "<CR>"},
	{"<Left>", "<CR>"},
	{"<S-Tab>", "<CR>"},
	{"h", "<CR>"},
}

// graceHarness gives the harness a clock that the test moves.
func graceHarness(t *testing.T, r *testutil.Repo) (*harness, *time.Time) {
	t.Helper()
	h := newHarness(t, r, 120, 36)
	clock := fixedNow
	h.a.now = func() time.Time { return clock }
	return h, &clock
}

type graceDialog struct {
	name string
	repo func(t *testing.T) *testutil.Repo
	key  string
	prep func(h *harness)
}

var graceDialogs = []graceDialog{
	{"discard", stageRepo, "<C-x>", func(h *harness) { h.treeAt("sub") }},
	{"drop stash", func(t *testing.T) *testutil.Repo { return stashEntries(t, 2) }, "<C-x>", func(h *harness) { h.command("stash") }},
	{"delete branch", refRepo, "<C-x>", func(h *harness) { h.command("branches"); h.moveTo("refs/heads/merged") }},
	{"delete tag", tagRepo, "<C-x>", func(h *harness) { h.command("tags"); h.moveTo("refs/tags/v1") }},
	{"remove remote", removeRepo, "<C-x>", func(h *harness) { h.command("remotes") }},
	{"force push", func(t *testing.T) *testutil.Repo { r, _ := remoteRepo(t, true); return r }, "<C-p>", func(*harness) {}},
}

func (d graceDialog) open(t *testing.T) (*testutil.Repo, *harness, *time.Time, *confirmState) {
	r := d.repo(t)
	h, clock := graceHarness(t, r)
	d.prep(h)
	h.run(h.hold(keyMsg(d.key)))
	cs, ok := h.a.input.(*confirmState)
	if !ok {
		t.Fatalf("input = %T", h.a.input)
	}
	return r, h, clock, cs
}

// <CR> and the focus keys do nothing in the first 300 ms. From 300 ms the same keys work.
func TestDialogGraceIgnoresEnterAndFocusKeys(t *testing.T) {
	for _, d := range graceDialogs {
		for _, seq := range graceSequences {
			name := d.name + " " + strings.Join(seq, " ")
			for _, wait := range []time.Duration{0, dialogGrace - time.Millisecond} {
				t.Run(name+" at "+wait.String(), func(t *testing.T) {
					t.Parallel()
					r, h, clock, cs := d.open(t)
					before := r.Git("status", "--porcelain")
					*clock = clock.Add(wait)
					h.keysAtOnce(seq...)
					if h.a.input != inputState(cs) {
						t.Fatalf("the keys changed the input state: %T", h.a.input)
					}
					h.noOp()
					if got := r.Git("status", "--porcelain"); got != before {
						t.Errorf("a file changed:\n%s", got)
					}
					*clock = clock.Add(time.Second)
					h.keysAtOnce("<CR>")
					if h.a.input != nil {
						t.Errorf("the focus did not stay on Cancel: %T", h.a.input)
					}
					h.noOp()
				})
			}
			t.Run(name+" at the end of the grace", func(t *testing.T) {
				t.Parallel()
				_, h, clock, cs := d.open(t)
				*clock = clock.Add(dialogGrace)
				h.keysAtOnce(seq...)
				if h.a.input == inputState(cs) {
					t.Fatalf("the dialog stays open after the keys")
				}
				if acts := len(h.ops) > 0 || h.opBusy(); acts != (seq[0] != "<CR>") {
					t.Errorf("action started = %v", acts)
				}
			})
		}
	}
}

// y, n and <Esc> answer at once.
func TestDialogGraceKeepsTheLetterKeys(t *testing.T) {
	for _, d := range graceDialogs {
		for _, k := range []string{"y", "n", "<Esc>"} {
			t.Run(d.name+" "+k, func(t *testing.T) {
				t.Parallel()
				_, h, _, _ := d.open(t)
				h.keysAtOnce(k)
				if h.a.input != nil {
					t.Fatalf("%s did not answer: %T", k, h.a.input)
				}
				if acts := len(h.ops) > 0 || h.opBusy(); acts != (k == "y") {
					t.Errorf("action started = %v", acts)
				}
			})
		}
	}
}

func TestDialogThatReplacesAnotherHasItsOwnGrace(t *testing.T) {
	t.Parallel()
	h, clock := graceHarness(t, stageRepo(t))
	h.a.confirmOp("Discard a?", []string{"Discard"}, "Discard", okOp("Discard"))
	*clock = clock.Add(time.Second)
	if !h.a.askConfirmOver(h.a.input, "Discard b?", []string{"Discard"}, "Discard", func() tea.Cmd { return h.a.startOp(okOp("Discard")) }) {
		t.Fatal("no replacement")
	}
	second := h.a.input.(*confirmState)
	h.keysAtOnce("<Tab>", "<CR>")
	if h.a.input != inputState(second) {
		t.Fatalf("the new dialog took a key in its grace time: %T", h.a.input)
	}
	h.noOp()
	*clock = clock.Add(dialogGrace)
	h.keysAtOnce("<Tab>", "<CR>")
	if h.a.input != nil || (len(h.ops) == 0 && !h.opBusy()) {
		t.Errorf("after the grace: input %T, ops %d", h.a.input, len(h.ops))
	}
}

var graceKeys = []string{"<CR>", "<Tab>", "<S-Tab>", "<Left>", "<Right>", "h", "l"}

// A grace key in the grace time changes nothing, so the focus still starts on the start button.
func TestStopQuestionIgnoresGraceKeys(t *testing.T) {
	for _, k := range graceKeys {
		t.Run(k, func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			h.run(h.hold(keyMsg("<C-c>")))
			cs, ok := h.a.input.(*confirmState)
			if !ok {
				t.Fatalf("input = %T", h.a.input)
			}
			h.keysAtOnce(k)
			if h.a.input != inputState(cs) {
				t.Fatalf("the question took %s in its grace time: %T", k, h.a.input)
			}
			h.keys("<CR>")
			release()
			h.send(<-done)
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d, want 0: the focus must stay on Stop", n)
			}
		})
	}
}

func TestQuitQuestionIgnoresGraceKeys(t *testing.T) {
	for _, seq := range [][]string{{"<CR>"}, {"<Tab>", "<CR>"}, {"<S-Tab>", "<CR>"}, {"<Left>", "<CR>"}, {"<Right>", "<CR>"}, {"h", "<CR>"}, {"l", "<CR>"}} {
		t.Run(strings.Join(seq, " "), func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			h.command("q")
			cs, ok := h.a.input.(*confirmState)
			if !ok {
				t.Fatalf("input = %T", h.a.input)
			}
			h.keysAtOnce(seq...)
			if h.a.input != inputState(cs) || h.quitRequested() {
				t.Fatalf("the question took keys in its grace time: %T, quit %v", h.a.input, h.quitRequested())
			}
			h.keys("<CR>")
			if h.quitRequested() || h.a.input != nil {
				t.Errorf("the focus must stay on Continue: quit %v, input %T", h.quitRequested(), h.a.input)
			}
			release()
			h.send(<-done)
			if n := len(e.writes()); n != 1 {
				t.Errorf("writes = %d, want 1", n)
			}
		})
	}
}

func TestQuitQuestionEscDoesNothing(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprint(late), func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			h.command("q")
			if late {
				h.pastGrace()
			}
			h.keysAtOnce("<Esc>")
			if _, ok := h.a.input.(*confirmState); !ok || h.quitRequested() {
				t.Fatalf("<Esc> changed the quit question: %T, quit %v", h.a.input, h.quitRequested())
			}
			release()
			h.keys("n")
			h.send(<-done)
			if n := len(e.writes()); n != 1 {
				t.Errorf("writes = %d, want 1", n)
			}
		})
	}
}

func TestFocusKeysDoNotMoveAnUnfitConfirmation(t *testing.T) {
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.resize(40, 8)
	for _, k := range []string{"l", "<Tab>", "<Right>", "h"} {
		h.a.msg = message{id: h.a.msg.id}
		h.keys(k)
		if h.a.msg.text != tooSmallDialog {
			t.Errorf("%s: message %q", k, h.a.msg.text)
		}
	}
	h.resize(120, 36)
	h.keys("<CR>")
	if h.a.input != nil {
		t.Errorf("the focus moved: <CR> did not cancel (%T)", h.a.input)
	}
	h.noOp()
}

func TestResizeKeepsAMessageOverTheHiddenPickerWarning(t *testing.T) {
	t.Parallel()
	h, _ := pickerHarness(t)
	h.a.msg = message{kind: h.a.msg.kind, text: "Other message", id: h.a.msg.id + 1}
	h.resize(60, 7)
	if h.a.msg.text != "Other message" {
		t.Errorf("the resize replaced the message: %q", h.a.msg.text)
	}
	h.keys("j")
	if h.a.msg.text != tooSmallDialog {
		t.Errorf("an ignored key shows %q", h.a.msg.text)
	}
	h.resize(120, 40)
	h.a.msg = message{id: h.a.msg.id}
	h.resize(60, 7)
	if h.a.msg.text != tooSmallDialog {
		t.Errorf("the resize shows %q with no other message", h.a.msg.text)
	}
}

func TestQuitQuestionStartsOnContinue(t *testing.T) {
	t.Run("enter continues", func(t *testing.T) {
		e, h, done, release := heldSubmit(t)
		h.command("q")
		h.keys("<CR>")
		if h.quitRequested() || h.a.input != nil {
			t.Fatalf("quit=%v input=%T after <CR> at the start", h.quitRequested(), h.a.input)
		}
		release()
		h.send(<-done)
		if n := len(e.writes()); n != 1 {
			t.Errorf("writes = %d, want 1", n)
		}
	})
	for _, k := range []string{"<Tab>", "<S-Tab>", "<Left>", "<Right>", "h", "l"} {
		t.Run(k+" enter stops and quits", func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			h.command("q")
			h.keys(k, "<CR>")
			if !h.quitRequested() {
				t.Fatalf("no quit after %s <CR>", k)
			}
			release()
			h.send(<-done)
			if n := len(e.writes()); n != 0 {
				t.Errorf("writes = %d, want 0", n)
			}
		})
	}
	t.Run("y stops and quits", func(t *testing.T) {
		e, h, done, release := heldSubmit(t)
		h.command("q")
		h.keys("y")
		if !h.quitRequested() {
			t.Fatal("no quit after y")
		}
		release()
		h.send(<-done)
		if n := len(e.writes()); n != 0 {
			t.Errorf("writes = %d, want 0", n)
		}
	})
	t.Run("plain stop question keeps the focus on Stop", func(t *testing.T) {
		e, h, done, release := heldSubmit(t)
		h.keys("<C-c>", "<CR>")
		release()
		h.send(<-done)
		if n := len(e.writes()); n != 0 {
			t.Errorf("writes = %d, want 0", n)
		}
	})
}
