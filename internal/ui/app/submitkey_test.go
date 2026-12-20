package app

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func TestCtrlSOpensTheSubmitMenuAndSDoesNot(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	if act, _ := h.a.matcher.Lookup(h.a.keyContexts(), "<C-s>"); act != keys.Submit {
		t.Errorf("<C-s> gives %q, want %q", act, keys.Submit)
	}
	if act, _ := h.a.matcher.Lookup(h.a.keyContexts(), "S"); act == keys.Submit {
		t.Errorf("S still gives %q", act)
	}
	h.keys("S")
	if h.a.input != nil {
		t.Errorf("S opened %T", h.a.input)
	}
	h.keys("<C-s>")
	if ms, ok := h.a.input.(*menuState); !ok || !ms.submit {
		t.Errorf("<C-s> opened %T, want the submit menu", h.a.input)
	}
}

func (h *harness) wantSubmitMenu() {
	h.t.Helper()
	if ms, ok := h.a.input.(*menuState); !ok || !ms.submit {
		h.t.Errorf("input = %T, want the submit menu", h.a.input)
	}
}

func (h *harness) wantNoKeptKeys() {
	h.t.Helper()
	if n := len(h.a.typed.msgs); n != 0 {
		h.t.Errorf("typed keys left: %d", n)
	}
}

func TestCtrlSTwiceInTheCommentBox(t *testing.T) {
	e, h, pending := savingPRComment(t, "<C-s>")
	h.run(pending)
	h.finishAllOps()
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes to the forge = %d, want 0", n)
	}
	h.wantSubmitMenu()
	h.wantNoKeptKeys()
}

func TestCtrlSTwiceThenVerdictKeyOpensTheReviewBox(t *testing.T) {
	e, h, pending := savingPRComment(t, "<C-s>", "c", "a", "b")
	h.run(pending)
	h.finishAllOps()
	if got := h.mainBox().box.Value(); got != "ab" {
		t.Errorf("main text = %q, want %q", got, "ab")
	}
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes to the forge = %d, want 0", n)
	}
}

func TestCtrlSThreeTimesInTheCommentBox(t *testing.T) {
	e, h, pending := savingPRComment(t, "<C-s>", "<C-s>")
	h.run(pending)
	h.finishAllOps()
	if h.a.input != nil {
		t.Errorf("input = %T, want none", h.a.input)
	}
	h.wantDropNote()
	h.wantNoKeptKeys()
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes to the forge = %d, want 0", n)
	}
}

func TestThirdCtrlSInTheOpenSubmitMenuSendsNothing(t *testing.T) {
	e, h, pending := savingPRComment(t, "<C-s>")
	h.run(pending)
	h.finishAllOps()
	h.wantSubmitMenu()
	h.keys("<C-s>")
	if _, ok := h.a.input.(*confirmState); ok {
		t.Error("a dialog is open")
	}
	if h.a.textBox() != nil {
		t.Error("a text box is open")
	}
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes to the forge = %d, want 0", n)
	}
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
	if h.a.input != nil {
		t.Errorf("input = %T, want the menu closed", h.a.input)
	}
}

func typedCommitBox(t *testing.T) (*harness, *testutil.Repo, string, int) {
	t.Helper()
	r, bare := remoteRepo(t, true)
	stageFile(r)
	before, _ := strconv.Atoi(strings.TrimSpace(commitCount(r)))
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	if h.boxOpen() == nil {
		t.Fatalf("no commit box:\n%s", h.screen())
	}
	h.typeText("Add the file")
	return h, r, bare, before
}

func wantOneCommitNothingPushed(h *harness, r *testutil.Repo, bare string, before int) {
	h.t.Helper()
	if got, want := strings.TrimSpace(commitCount(r)), strconv.Itoa(before+1); got != want {
		h.t.Errorf("commit count = %s, want %s", got, want)
	}
	if got := strings.TrimSpace(r.Git("--git-dir", bare, "rev-list", "--count", "main")); got != strconv.Itoa(before) {
		h.t.Errorf("remote commit count = %s, want %d: something was pushed", got, before)
	}
	if h.a.textBox() != nil {
		h.t.Error("a text box is open over the commit")
	}
	h.wantNoKeptKeys()
}

func TestCtrlSTwiceInTheCommitBox(t *testing.T) {
	h, r, bare, before := typedCommitBox(t)
	h.run(tea.Batch(h.heldKeys("<C-s>"), h.heldKeys("<C-s>")))
	h.finishAllOps()
	h.wantSubmitMenu()
	wantOneCommitNothingPushed(h, r, bare, before)
}

func TestCtrlSTwiceThenVerdictKeyInTheCommitBox(t *testing.T) {
	h, r, bare, before := typedCommitBox(t)
	h.run(tea.Batch(h.heldKeys("<C-s>"), h.heldKeys("<C-s>", "c")))
	h.finishAllOps()
	h.wantSubmitMenu()
	wantOneCommitNothingPushed(h, r, bare, before)
}

func TestSlowSecondCtrlSOpensTheSubmitMenu(t *testing.T) {
	e, h, pending := savingPRComment(t)
	h.run(pending)
	h.finishAllOps()
	if h.a.input != nil {
		t.Fatalf("input = %T, want none", h.a.input)
	}
	h.keys("<C-s>")
	if ms, ok := h.a.input.(*menuState); !ok || !ms.submit {
		t.Errorf("input = %T, want the submit menu", h.a.input)
	}
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
}
