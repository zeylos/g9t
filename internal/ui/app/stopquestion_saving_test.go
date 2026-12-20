package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/testutil"
)

// heldSubmit starts a submit and stops it in the head check. The stop question is open when it returns.
func heldSubmit(t *testing.T) (e *prEnv, h *harness, done <-chan tea.Msg, release func()) {
	t.Helper()
	e = newPREnv(t, prRemoteURL)
	started, rel := make(chan struct{}), make(chan struct{})
	e.fr.OnFunc(func(r forge.Request) bool { return strings.HasSuffix(strings.Join(r.Args, " "), "--json headRefOid") }, func(forge.Request) forgetest.Reply {
		close(started)
		<-rel
		return forgetest.Out(`{"headRefOid":"` + e.head + `"}`)
	})
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h = e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	done = h.detachOp()
	<-started
	return e, h, done, func() { close(rel) }
}

func (h *harness) wantStopQuestion(want bool) {
	h.t.Helper()
	if got := strings.Contains(h.confirmText(), "Stop Submit review?"); got != want {
		h.t.Fatalf("stop question open = %v, want %v:\n%s", got, want, h.screen())
	}
}

func TestStopQuestionSurvivesLateTableOpen(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		t.Run(answer, func(t *testing.T) {
			e, h, done, release := heldSubmit(t)
			pending := h.heldKeys(":", "commits HEAD~0", "<CR>")
			h.keys("<C-c>")
			h.wantStopQuestion(true)
			release()
			h.run(pending)
			h.wantStopQuestion(true)
			if n := len(e.writes()); n != 0 {
				t.Fatalf("writes = %d with the question open", n)
			}
			h.keys(answer)
			h.send(<-done)
			want := 1
			if answer == "y" {
				want = 0
			}
			if n := len(e.writes()); n != want {
				t.Errorf("writes = %d after %s, want %d", n, answer, want)
			}
		})
	}
}

func TestStopQuestionClosedWithNoAnswerCancels(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.keys("<C-c>")
	h.wantStopQuestion(true)
	h.a.closeInput()
	h.send(tea.WindowSizeMsg{Width: h.a.width, Height: h.a.height})
	release()
	h.send(<-done)
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d, want 0", n)
	}
	if got := h.message(); !strings.Contains(got, textStopped) {
		t.Errorf("message = %q", got)
	}
}

func TestStopQuestionStaysOnStackChange(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.keys("<C-c>")
	h.a.stackChanged()
	h.send(tea.WindowSizeMsg{Width: h.a.width, Height: h.a.height})
	h.wantStopQuestion(true)
	release()
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d with the question open", n)
	}
	h.keys("y")
	h.send(<-done)
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d after y", n)
	}
}

func TestStopQuestionResizeKeepsGate(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.keys("<C-c>")
	h.resize(24, 12)
	h.wantStopQuestionOrSmall()
	release()
	h.keys("y")
	h.keys("n")
	h.resize(120, 36)
	if n := len(e.writes()); n != 0 {
		t.Errorf("writes = %d while the question is open", n)
	}
	h.keys("n")
	h.send(<-done)
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d after n, want 1", n)
	}
}

func (h *harness) wantStopQuestionOrSmall() {
	h.t.Helper()
	if _, ok := h.a.input.(*confirmState); !ok {
		h.t.Fatalf("input = %T, want the question", h.a.input)
	}
}

func TestStopQuestionOpEndsFirst(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	started, release := make(chan struct{}), make(chan struct{})
	e.fr.OnFunc(forgetest.Contains("gh", "POST", "/reviews"), func(forge.Request) forgetest.Reply {
		close(started)
		<-release
		return forgetest.Out(`{"html_url":"https://example.invalid/r"}`)
	})
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	done := h.detachOp()
	<-started
	h.keys("<C-c>")
	h.wantStopQuestion(true)
	close(release)
	h.send(<-done)
	if h.a.opBusy() {
		t.Error("action still runs")
	}
	if got := h.confirmText(); !strings.Contains(got, "Submit review: ended") || strings.Contains(got, "Stop Submit review?") {
		t.Errorf("dialog:\n%s", h.screen())
	}
	h.wantButtons("", "OK")
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d, want 1", n)
	}
}

func TestStopQuestionTooSmallHoldsNothing(t *testing.T) {
	e, h, done, release := heldSubmit(t)
	h.resize(16, 40)
	h.keys("<C-c>")
	if h.a.input != nil {
		t.Fatalf("input = %T, want none", h.a.input)
	}
	if got := h.a.msg.text; got != tooSmallDialog {
		t.Errorf("message = %q", got)
	}
	release()
	h.send(<-done)
	if n := len(e.writes()); n != 1 {
		t.Errorf("writes = %d, want 1 (no hold)", n)
	}
}

func TestCtrlCInSavingBoxAsksToStop(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look")
	cancelled := false
	h.a.op = &opRun{seq: 99, op: op{label: "Reset authors"}, cancel: func() { cancelled = true }, done: make(chan struct{})}
	_ = h.heldKeys("<C-s>")
	if h.a.savingBox() == nil {
		t.Fatal("not saving")
	}
	h.heldKeys("<C-c>")
	if cancelled || h.quitRequested() {
		t.Fatalf("cancelled=%v quit=%v: no question", cancelled, h.quitRequested())
	}
	if !strings.Contains(h.confirmText(), "Stop Reset authors?") {
		t.Fatalf("no stop question:\n%s", h.screen())
	}
	h.keys("n")
	if h.a.textBox() == nil {
		t.Fatal("the box is lost after n")
	}
	if cancelled {
		t.Error("cancelled after n")
	}
}

func TestCtrlCInSavingBoxQuitsWhenIdle(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look")
	_ = h.heldKeys("<C-s>")
	if h.a.savingBox() == nil {
		t.Fatal("not saving")
	}
	h.heldKeys("<C-c>")
	if !h.quitRequested() {
		t.Error("no quit")
	}
}

func (h *harness) wantDropNote() {
	h.t.Helper()
	if got := h.a.msg.text; !strings.Contains(got, textTypedDropped) {
		h.t.Errorf("message = %q, want the note %q", got, textTypedDropped)
	}
}

func (e *prEnv) breakDraft(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.prDraftPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.prDraftPath(), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// savingPRComment types a comment in the pull request diff and presses <C-s> and the kept keys, without running the commands.
func savingPRComment(t *testing.T, kept ...string) (*prEnv, *harness, tea.Cmd) {
	t.Helper()
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look here")
	return e, h, tea.Batch(h.heldKeys("<C-s>"), h.heldKeys(kept...))
}

func TestKeptDeleteKeyDoesNotConfirmItself(t *testing.T) {
	e, h, pending := savingPRComment(t, "<C-x>", "y")
	h.run(pending)
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
	if h.a.input != nil {
		t.Errorf("input = %T", h.a.input)
	}
	h.wantDropNote()
}

func TestKeptDiscardKeysDoNotDiscard(t *testing.T) {
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.goLine(diff.Added, "B15")
	h.keys("c")
	h.typeText("note")
	before := repoFile(t, r, "f.txt")
	pending := tea.Batch(h.heldKeys("<C-s>"), h.heldKeys("K", "<C-x>", "y"))
	h.run(pending)
	h.finishOps()
	if got := repoFile(t, r, "f.txt"); got != before {
		t.Errorf("the file changed:\n%s", got)
	}
	if _, ok := h.a.input.(*confirmState); ok {
		t.Error("a dialog is open")
	}
	h.wantDropNote()
}

func TestKeptPushKeysDoNotPush(t *testing.T) {
	for _, k := range []string{"P", "<C-p>", "C", "R", "r", "f", "s", "u", "!", ":", "<CR>", "<Esc>", "<C-s>", "y", "n", "<Tab>", "<S-Tab>", "<Left>", "<Right>", "h", "l"} {
		t.Run(k, func(t *testing.T) {
			_, h, pending := savingPRComment(t, k, "y")
			h.run(pending)
			h.finishOps()
			if h.a.input != nil || h.a.opBusy() || h.quitRequested() {
				t.Errorf("a kept key ran: input=%T busy=%v quit=%v", h.a.input, h.a.opBusy(), h.quitRequested())
			}
			h.wantDropNote()
		})
	}
}

// savingLocalComment starts a save in a local diff view, with kept keys after it.
// The branch is one commit ahead of its remote. The function returns the remote ref before the keys.
func savingLocalComment(t *testing.T, kept ...string) (*testutil.Repo, string, *harness, tea.Cmd) {
	t.Helper()
	r := pushFixture(t)
	r.Git("commit", "-q", "--allow-empty", "-m", "ahead")
	remote := r.Git("ls-remote", "origin", "main")
	h := newHarness(t, r, 120, 36)
	h.goLine(diff.Added, `"new", 1`)
	h.keys("c")
	h.typeText("Look here")
	return r, remote, h, tea.Batch(h.heldKeys("<C-s>"), h.heldKeys(kept...))
}

func (h *harness) wantNoPush(r *testutil.Repo, remote string) {
	h.t.Helper()
	h.finishAllOps()
	if h.a.input != nil || h.a.opBusy() {
		h.t.Errorf("a kept key ran: input=%T busy=%v", h.a.input, h.a.opBusy())
	}
	if got := r.Git("ls-remote", "origin", "main"); got != remote {
		h.t.Errorf("the remote changed: %q, want %q", got, remote)
	}
}

func TestKeptPushKeysDoNotPushFromALocalDiff(t *testing.T) {
	for _, k := range []string{"P", "<C-p>"} {
		t.Run(k, func(t *testing.T) {
			r, remote, h, pending := savingLocalComment(t, k, "y")
			h.run(pending)
			h.wantNoPush(r, remote)
			h.wantDropNote()
		})
	}
}

func TestFailedSaveDropsTheKeptKeys(t *testing.T) {
	for _, kept := range [][]string{{"<Esc>", "y"}, {"x", "y"}, {"<C-s>"}, {"j", "<C-s>"}} {
		t.Run(strings.Join(kept, " "), func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			h := e.openSubmit(t)
			h.goLine(diff.Added, "TWO")
			h.keys("c")
			h.typeText("A long comment")
			e.breakDraft(t)
			h.run(tea.Batch(h.heldKeys("<C-s>"), h.heldKeys(kept...)))
			tb := h.a.textBox()
			if tb == nil || tb.saving || tb.box.Value() != "A long comment" {
				t.Fatalf("the box must stay open with its text: %T", h.a.input)
			}
			if _, ok := h.a.input.(*textBoxState); !ok {
				t.Errorf("input = %T", h.a.input)
			}
			h.wantDropNote()
		})
	}
}

func TestSavedCommentReplaysOnlyTheAllowedKeys(t *testing.T) {
	_, h, pending := savingPRComment(t, "j", "k", "N", "G", "r", "j")
	h.run(pending)
	d := h.diff()
	if idx, ok := d.dv.CursorLine(); !ok || idx != len(d.dv.File().Lines)-1 {
		t.Errorf("the replay did not run G before r: %d", idx)
	}
	h.wantDropNote()
}

func TestSavedCommentReplaysTabNowhere(t *testing.T) {
	_, h, pending := savingPRComment(t, "<Tab>", "j")
	h.run(pending)
	h.wantDropNote()
}

func TestSavedCommentReplaysNotTheAgentCopy(t *testing.T) {
	e, h, pending := savingPRComment(t, "<C-s>", "a")
	h.run(pending)
	if len(h.copied()) != 0 {
		t.Errorf("copied = %v", h.copied())
	}
	if h.a.input != nil {
		t.Errorf("input = %T, want no input", h.a.input)
	}
	if got := e.prDraft().Comments[0].State; got != "draft" {
		t.Errorf("state = %q", got)
	}
	h.wantDropNote()
}

func TestSavedCommentTextAfterAReplayedOpenerGoesToTheBox(t *testing.T) {
	_, h, pending := savingPRComment(t, "j", "c", "Please check.")
	h.run(pending)
	tb := h.a.textBox()
	if tb == nil || tb.box.Value() != "Please check." {
		t.Fatalf("input = %T", h.a.input)
	}
}

func TestSavedCommentSaveKeyInReplayedBoxIsDropped(t *testing.T) {
	e, h, pending := savingPRComment(t, "j", "c", "Hi", "<C-s>")
	h.run(pending)
	tb := h.a.textBox()
	if tb == nil || tb.saving || tb.box.Value() != "Hi" {
		t.Fatalf("input = %T", h.a.input)
	}
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d", n)
	}
	h.wantDropNote()
}

func TestLoginCheckDropsTheSaveKey(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>")
	cmd := h.heldKeys("p", "Please", "<C-s>", "more")
	h.run(cmd)
	tb := h.mainBox()
	if got := tb.box.Value(); got != "Please" {
		t.Errorf("main text = %q", got)
	}
	if tb.saving {
		t.Error("the box saves")
	}
	h.wantDropNote()
}

func TestGitLabUnsureDraftsShowTheUnknownResult(t *testing.T) {
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t, e.added())
	before := readFile(t, e.prDraftPath())
	err := &forge.DraftsLeftError{Err: errors.New("glab: lost"), Left: 1, Unknown: true, Unsure: true, Gone: 2}
	p := submitPlanned{pc: h.a.stackPR(), store: h.a.rv.store}
	h.run(h.a.submitResult(p, h.a.rv.epoch, submitDone{err: err}))
	h.send(tea.WindowSizeMsg{Width: h.a.width, Height: h.a.height})
	if got := h.message(); got != unknownResText("merge request") {
		t.Errorf("message = %q", got)
	}
	s := h.screen()
	for _, want := range []string{"Result: the result is not known.", "probably public", "could not delete 1 draft note", "Do not submit again before you check."} {
		if !strings.Contains(s, want) {
			t.Errorf("the result view has no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "submit again.") && strings.Contains(s, "fix the cause") {
		t.Errorf("the view tells the user to submit again:\n%s", s)
	}
	if readFile(t, e.prDraftPath()) != before {
		t.Error("the draft file changed")
	}
}

func TestQueuedTabEndsTheReplay(t *testing.T) {
	r := twoTwo(t)
	h := newHarness(t, r, 120, 36)
	h.treeAt("a.txt")
	h.keys("s", "<Tab>", "s")
	h.finishAllOps()
	if got := r.Git("diff", "--cached", "--name-only"); strings.TrimSpace(got) != "a.txt" {
		t.Errorf("staged files = %q, want only a.txt", got)
	}
	if !strings.Contains(h.message(), keysDroppedText) {
		t.Errorf("message = %q", h.message())
	}
	if !h.diff().bodyFocused {
		t.Error("the pane did not switch")
	}
}

func TestShownOnForgeMatchesTheGitLabPrefix(t *testing.T) {
	sent := []sentComment{{id: "c1", path: "a.go", side: forge.SideNew, line: 9, bodies: []string{"Fix", "Lines 7-9:\n\nFix"}}}
	thread := func(body string) forge.Thread {
		return forge.Thread{Path: "a.go", Side: forge.SideNew, Line: 9, Comments: []forge.ThreadComment{{Body: body}}}
	}
	for body, want := range map[string]int{"Fix": 1, "Lines 7-9:\n\nFix\r\n": 1, "Lines 7-8:\n\nFix": 0, "Fix it": 0} {
		if got := shownOnForge(sent, []forge.Thread{thread(body)}); len(got) != want {
			t.Errorf("body %q: %d ids, want %d", body, len(got), want)
		}
	}
}
