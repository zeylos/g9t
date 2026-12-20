package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/review"
)

// heldKeys sends the keys to the model and returns the commands that it asked for, without running them.
func (h *harness) heldKeys(names ...string) tea.Cmd {
	h.t.Helper()
	var cmds []tea.Cmd
	for _, n := range names {
		if strings.HasPrefix(n, "<") && len(n) > 1 {
			_, c := h.a.Update(keyMsg(n))
			cmds = append(cmds, c)
			continue
		}
		for _, r := range n {
			_, c := h.a.Update(tea.KeyPressMsg(tea.Key{Code: r, Text: string(r)}))
			cmds = append(cmds, c)
		}
	}
	return tea.Batch(cmds...)
}

func (h *harness) mainBox() *textBoxState {
	h.t.Helper()
	tb := h.a.textBox()
	if tb == nil || !strings.Contains(h.screen(), "Review of #7") {
		h.t.Fatalf("no main text box:\n%s", h.screen())
	}
	return tb
}

func TestSavingBoxKeepsTheNextKeys(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look here")
	pending := h.heldKeys("<C-s>")
	if tb := h.a.savingBox(); tb == nil {
		t.Fatal("the box must be saving")
	}
	pending = tea.Batch(pending, h.heldKeys("<C-s>", "c", "Please check."))
	if h.a.savingBox() == nil {
		t.Fatal("the keys must not end the saving state")
	}
	h.run(pending)
	tb := h.mainBox()
	if got := tb.box.Value(); got != "Please check." {
		t.Errorf("main text = %q", got)
	}
	if n := len(e.prDraft().Comments); n != 1 || e.prDraft().Comments[0].Body != "Look here" {
		t.Errorf("the comment was not saved: %+v", e.prDraft().Comments)
	}
}

func TestSavingBoxLimitsTheKeys(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look")
	pending := h.heldKeys("<C-s>")
	for i := 0; i < typedKeyLimit+10; i++ {
		pending = tea.Batch(pending, h.heldKeys("j"))
	}
	if n := len(h.a.typed.msgs); n != typedKeyLimit {
		t.Errorf("kept %d keys, want %d", n, typedKeyLimit)
	}
	h.run(pending)
	if !strings.Contains(h.message(), textTypedDropped) {
		t.Errorf("message = %q", h.message())
	}
}

func TestLoginCheckKeepsTheTypedKeys(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>")
	cmd := h.heldKeys("p", "Please check.")
	if h.a.checkWait() == nil {
		t.Fatalf("no waiting state: %T", h.a.input)
	}
	if got := h.message(); got != textChecking {
		t.Errorf("message = %q", got)
	}
	before := e.prDraft()
	h.run(cmd)
	tb := h.mainBox()
	if got := tb.box.Value(); got != "Please check." {
		t.Errorf("main text = %q", got)
	}
	if got := e.prDraft(); len(got.Comments) != len(before.Comments) {
		t.Error("a typed key ran as a command")
	}
}

func TestLoginCheckEscDropsTheKeys(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>")
	cmd := h.heldKeys("p", "abc", "<Esc>")
	if h.a.input != nil || len(h.a.typed.msgs) != 0 {
		t.Fatalf("the check must end: %T, %d keys", h.a.input, len(h.a.typed.msgs))
	}
	if got := h.message(); got != "The login check was cancelled. The typed keys were dropped." {
		t.Errorf("message = %q", got)
	}
	h.run(cmd)
	if h.a.input != nil || h.a.textBox() != nil {
		t.Errorf("the late login result opened an input: %T", h.a.input)
	}
	h.keys("<C-s>")
	h.heldKeys("p")
	if h.a.checkWait() == nil {
		t.Error("a new check must start")
	}
	h.keys("<C-c>")
	if h.quitRequested() || h.a.input != nil {
		t.Errorf("C-c must cancel the check and not quit: %v %T", h.quitRequested(), h.a.input)
	}
}

func TestLoginCheckRefusalDropsTheKeys(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("alice")
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>")
	cmd := h.heldKeys("p", "abc")
	h.run(cmd)
	if got := h.message(); got != "You cannot approve your own pull request. The typed keys were dropped." {
		t.Errorf("message = %q", got)
	}
	if h.a.input != nil || len(h.a.typed.msgs) != 0 {
		t.Errorf("state after the refusal: %T, %d keys", h.a.input, len(h.a.typed.msgs))
	}
}

func TestLoginCheckFailureDropsTheKeys(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.fr.On(forgetest.Contains("gh", "api", "user", "--jq"), forgetest.Fail(1, "gh: boom"))
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>")
	cmd := h.heldKeys("p", "abc")
	h.run(cmd)
	if got := h.message(); !strings.HasSuffix(got, "The typed keys were dropped.") {
		t.Errorf("message = %q", got)
	}
	if h.a.input != nil {
		t.Errorf("input = %T", h.a.input)
	}
}

func TestLoginCheckLimitsTheBytes(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>")
	cmd := h.heldKeys("p")
	h.heldKeys(strings.Repeat("a", typedByteLimit+20))
	if h.a.typed.size != typedByteLimit || !h.a.typed.over {
		t.Errorf("size %d over %v", h.a.typed.size, h.a.typed.over)
	}
	h.run(cmd)
	if got := len(h.mainBox().box.Value()); got != typedByteLimit {
		t.Errorf("box has %d bytes", got)
	}
	if !strings.Contains(h.message(), textTypedDropped) {
		t.Errorf("message = %q", h.message())
	}
}

func TestSubmitCommentOpensTheBoxInTheSameUpdate(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	h.heldKeys("<C-s>", "c")
	h.mainBox()
	h.heldKeys("x")
	if got := h.a.textBox().box.Value(); got != "x" {
		t.Errorf("text = %q", got)
	}
}

// openPRPartway opens pull request 7 and stops when the diff view is on the stack and its data is not loaded.
func (e *prEnv) openPRPartway(t *testing.T) (*harness, tea.Cmd) {
	t.Helper()
	h := e.harness(150, 40)
	h.command(e.cmd)
	h.keys("<CR>")
	if len(h.ops) != 1 {
		t.Fatalf("no fetch: %d actions", len(h.ops))
	}
	var rest []tea.Cmd
	var open tea.Msg
	_, next := h.a.Update(h.ops[0]())
	h.ops = nil
	queue := []tea.Cmd{next}
	for len(queue) > 0 && open == nil {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, m...)
		case loaded[diffResolved]:
			open = m
		default:
			_, n := h.a.Update(m)
			queue = append(queue, n)
		}
	}
	rest = append(rest, queue...)
	if open == nil {
		t.Fatal("no diff open result")
	}
	_, cmd := h.a.Update(open)
	rest = append(rest, cmd)
	d, ok := h.a.top().(*diffScreen)
	if !ok || !d.firstLoading {
		t.Fatalf("the diff view must be on the stack and loading: %T", h.a.top())
	}
	return h, tea.Batch(rest...)
}

func TestReviewKeysWaitForTheOpenedView(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerViewer("carol")
	h, rest := e.openPRPartway(t)
	if !strings.Contains(h.legend(), "#7") {
		t.Fatalf("the legend must already show the pull request:\n%s", h.legend())
	}
	h.heldKeys("<C-s>", "c", "Please check.")
	if h.a.textBox() != nil || len(h.a.typed.msgs) == 0 {
		t.Fatalf("the keys must wait: box %v, kept %d", h.a.textBox(), len(h.a.typed.msgs))
	}
	h.run(rest)
	if got := h.mainBox().box.Value(); got != "Please check." {
		t.Errorf("main text = %q", got)
	}
}

func TestMotionKeyBeforeTheBoxIsNotDeliveredIntoIt(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h, rest := e.openPRPartway(t)
	h.heldKeys("j", "<C-s>", "c", "Please check.")
	h.run(rest)
	if got := h.mainBox().box.Value(); got != "Please check." {
		t.Errorf("main text = %q", got)
	}
}

func TestSavedCommentThenMotionKeysRunOnTheView(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look")
	pending := tea.Batch(h.heldKeys("<C-s>"), h.heldKeys("G"))
	h.run(pending)
	if h.a.textBox() != nil {
		t.Fatalf("a box is open: %T", h.a.input)
	}
	d := h.diff()
	if idx, ok := d.dv.CursorLine(); !ok || idx != len(d.dv.File().Lines)-1 {
		t.Errorf("the key G did not run on the view: %d", idx)
	}
}

func TestRefusedOpenerDropsTheRest(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.goLine(diff.Added, "TWO")
	h.keys("c")
	h.typeText("Look")
	pending := h.heldKeys("<C-s>")
	pending = tea.Batch(pending, h.heldKeys("<C-s>", "c", "e", "r", "x"))
	h.a.op = &opRun{seq: 99, cancel: func() {}, done: make(chan struct{})}
	h.run(pending)
	h.a.op = nil
	if h.a.input != nil {
		t.Errorf("a typed key ran as a command: %T", h.a.input)
	}
	if got := h.message(); got != opBusyText+". "+textTypedDropped {
		t.Errorf("message = %q", got)
	}
	if n := len(e.prDraft().Comments); n != 1 {
		t.Errorf("comments = %d", n)
	}
}

func TestStopQuestionHoldsTheWrite(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		t.Run(answer, func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			started, release := make(chan struct{}), make(chan struct{})
			e.fr.OnFunc(func(r forge.Request) bool { return strings.HasSuffix(strings.Join(r.Args, " "), "--json headRefOid") }, func(forge.Request) forgetest.Reply {
				close(started)
				<-release
				return forgetest.Out(`{"headRefOid":"` + e.head + `"}`)
			})
			e.answerGitHub(e.head)
			e.answerReviewOK()
			h := e.openSubmit(t, e.added())
			h.confirmed("c", "Text")
			done := h.detachOp()
			<-started
			h.keys("<C-c>")
			if !strings.Contains(h.confirmText(), "Stop Submit review?") {
				t.Fatalf("no stop question:\n%s", h.screen())
			}
			close(release)
			h.keys(answer)
			h.send(<-done)
			switch answer {
			case "y":
				if n := len(e.writes()); n != 0 {
					t.Errorf("writes = %d after y, want 0", n)
				}
				if !strings.Contains(h.message(), textStopped) {
					t.Errorf("message = %q", h.message())
				}
				if !strings.Contains(h.screen(), "Result: stopped. Nothing was sent.") {
					t.Errorf("no result view:\n%s", h.screen())
				}
			case "n":
				if n := len(e.writes()); n != 1 {
					t.Errorf("writes = %d after n, want 1", n)
				}
				if !strings.HasPrefix(h.message(), "Review sent: #7 comment") {
					t.Errorf("message = %q", h.message())
				}
			}
		})
	}
}

func isNotes(r forge.Request) bool {
	return strings.HasSuffix(strings.Join(r.Args, " "), "/notes --input -")
}

func isApprove(r forge.Request) bool {
	return strings.HasSuffix(strings.Join(r.Args, " "), "/approve --input -")
}

func TestGitLabApprovedTextFailedThenOnlyTheText(t *testing.T) {
	e := newMREnv(t, glHost)
	failNotes := true
	e.fr.OnFunc(isNotes, func(forge.Request) forgetest.Reply {
		if failNotes {
			return forgetest.FailWith(1, `{"message":"403 Forbidden"}`, "glab: 403 Forbidden (HTTP 403)\n")
		}
		return forgetest.Out("{}")
	})
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t)
	h.confirmed("p", "Great")
	h.finishOps()
	if got := h.message(); !strings.HasPrefix(got, "The merge request is approved. The text was not posted: ") {
		t.Fatalf("message = %q", got)
	}
	h.keys("<Esc>")
	failNotes = false
	h.keys("<C-s>", "p")
	h.keys("<C-s>")
	s := h.confirmText()
	for _, want := range []string{"Verdict: comment", textAlreadyApprovedOnlyText} {
		if !strings.Contains(s, want) {
			t.Errorf("confirmation lacks %q:\n%s", want, h.screen())
		}
	}
	h.keys("y")
	h.finishOps()
	if n := e.count(isApprove); n != 1 {
		t.Errorf("approve requests = %d, want 1", n)
	}
	if n := e.count(isNotes); n != 2 {
		t.Errorf("note requests = %d, want 2", n)
	}
	if !strings.HasPrefix(h.message(), "Review sent: !7 comment") {
		t.Errorf("message = %q", h.message())
	}
	h.keys("<C-s>", "p")
	h.keys("<C-s>")
	if got := h.message(); got != "The merge request is already approved." {
		t.Errorf("message = %q", got)
	}
	if h.a.input == nil || h.a.textBox() == nil || h.a.textBox().saving {
		t.Errorf("the box must stay open after the refusal: %T", h.a.input)
	}
	if n := e.count(isApprove) + e.count(isNotes); n != 3 {
		t.Errorf("requests = %d, want 3", n)
	}
}

func TestGitLabApproveFailureShowsAResultView(t *testing.T) {
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{failApprove: true})
	h := e.openSubmit(t, e.added())
	h.confirmed("p", "")
	h.finishOps()
	if h.a.top().name() != "output" {
		t.Fatalf("no result view: %s", h.a.top().name())
	}
	s := squash(h.screen())
	for _, want := range []string{"Submit review", "Merge request: !7 Add login", "Verdict: approve", "Inline comments: 1", "Failed: the approval.", "What to do:", "Approve on the web page."} {
		if !strings.Contains(s, want) {
			t.Errorf("the view lacks %q:\n%s", want, h.screen())
		}
	}
	if !strings.HasPrefix(h.message(), "The comments are published. The approval failed: ") {
		t.Errorf("message = %q", h.message())
	}
}

func TestSubmitSuccessMessageStaysUntilAKey(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	h.finishOps()
	want := "Review sent: #7 comment, 1 inline comment " + ghReviewURL
	if got := h.message(); got != want {
		t.Fatalf("message = %q", got)
	}
	if h.a.top().name() != "diff" {
		t.Errorf("a plain success opens no view: %s", h.a.top().name())
	}
	for _, m := range h.timers {
		if x, ok := m.(messageExpired); ok && x.id == h.a.msg.id {
			t.Error("the success message has a timer")
		}
	}
	h.send(messageExpired{id: h.a.msg.id - 1})
	if got := h.message(); got != want {
		t.Errorf("message after another timer = %q", got)
	}
	h.keys("j")
	if got := h.message(); got == want {
		t.Error("a key must clear the message")
	}
}

func TestSubmitURLIsYankable(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	e.answerReviewOK()
	h := e.openSubmit(t, e.added())
	h.keys("y")
	if strings.Contains(h.legend(), "<u>") {
		t.Error("no URL yet, no entry u")
	}
	h.keys("<Esc>")
	h.confirmed("c", "Text")
	h.finishOps()
	h.keys("y")
	if !strings.Contains(h.legend(), "<u>") {
		t.Fatalf("no entry u:\n%s", h.legend())
	}
	h.keys("u")
	if got := h.copied(); len(got) != 1 || got[0] != ghReviewURL {
		t.Errorf("copied = %q", got)
	}
}

func TestSubmitResultWaitsForAnOpenInput(t *testing.T) {
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{failApprove: true})
	h := e.openSubmit(t, e.added())
	h.confirmed("p", "")
	done := h.detachOp()
	h.keys(":")
	h.send(<-done)
	if h.a.input == nil {
		t.Fatal("the prompt must stay open")
	}
	if h.a.top().name() == "output" || h.message() != "" {
		t.Errorf("the result showed over an open input: top %s message %q", h.a.top().name(), h.message())
	}
	h.keys("<Esc>")
	if !strings.HasPrefix(h.message(), "The comments are published.") {
		t.Errorf("message = %q", h.message())
	}
	if h.a.top().name() != "output" || !strings.Contains(h.screen(), "What to do") {
		t.Errorf("no result view after the input closed:\n%s", h.screen())
	}
}

func TestSubmitResultOverTheStopQuestionStaysReadable(t *testing.T) {
	for _, how := range []string{"ctrl-c", "quit"} {
		t.Run(how, func(t *testing.T) {
			e := newPREnv(t, prRemoteURL)
			e.answerGitHub(e.head)
			started, release := make(chan struct{}), make(chan struct{})
			e.fr.OnFunc(forgetest.Contains("gh", "POST", "/reviews"), func(forge.Request) forgetest.Reply {
				close(started)
				<-release
				return forgetest.Out(`{"id":1,"html_url":"` + ghReviewURL + `"}`)
			})
			h := e.openSubmit(t, e.added())
			h.confirmed("c", "Text")
			done := h.detachOp()
			<-started
			if how == "ctrl-c" {
				h.keys("<C-c>")
			} else {
				h.command("q")
			}
			if h.a.input == nil {
				t.Fatal("no question")
			}
			close(release)
			h.send(<-done)
			if !strings.Contains(h.confirmText(), "Submit review: ended") {
				t.Fatalf("the question must turn into a notice:\n%s", h.screen())
			}
			h.keys("y")
			if h.quitRequested() {
				t.Error("the key of the notice quit the program")
			}
			if got := h.message(); !strings.HasPrefix(got, "Review sent: #7 comment") {
				t.Errorf("message = %q", got)
			}
		})
	}
}

func TestSubmitStoppedButDoneShowsTheSuccess(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	started, release := make(chan struct{}), make(chan struct{})
	e.fr.OnFunc(forgetest.Contains("gh", "POST", "/reviews"), func(forge.Request) forgetest.Reply {
		close(started)
		<-release
		return forgetest.Out(`{"id":1,"html_url":"` + ghReviewURL + `"}`)
	})
	h := e.openSubmit(t, e.added())
	h.confirmed("c", "Text")
	done := h.detachOp()
	<-started
	h.keys("<C-c>")
	h.keys("y")
	close(release)
	h.send(<-done)
	if got := h.message(); !strings.HasPrefix(got, "Review sent: #7 comment") {
		t.Errorf("message = %q", got)
	}
}

func TestPlanRefusedByTheForgeKeepsTheBoxOpen(t *testing.T) {
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t, e.added())
	h.submitKeys("c", "ok\n/merge")
	tb := h.a.textBox()
	if tb == nil || tb.saving {
		t.Fatalf("the box must stay open: %T", h.a.input)
	}
	if got := h.message(); !strings.Contains(got, `starts with "/"`) {
		t.Errorf("message = %q", got)
	}
	if strings.Contains(h.confirmText(), "Submit the review?") || len(e.writes()) != 0 {
		t.Error("a confirmation or a write after the refusal")
	}
	tb.box.SetValue("fine")
	h.keys("<C-s>")
	if !strings.Contains(h.confirmText(), "Submit the review?") {
		t.Errorf("no confirmation after the valid text:\n%s", h.screen())
	}
}

func TestEscQuestionOfTheMainTextBox(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>", "c")
	h.typeText("abc")
	h.keys("<Esc>")
	s := h.confirmText()
	if !strings.Contains(s, "Close the box?") || !strings.Contains(s, "The text stays for the next submit.") || strings.Contains(s, "not saved") {
		t.Errorf("question:\n%s", h.screen())
	}
	h.keys("y")
	h.keys("<C-s>", "c")
	if got := h.a.textBox().box.Value(); got != "abc" {
		t.Errorf("text = %q", got)
	}
}

func TestDraftCardsOnOneLineKeepTheCreationOrder(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	first := prComment("a.txt", "first comment", 2, 2, e.onHead(), "TWO")
	first.ID = "zz"
	second := prComment("a.txt", "second comment", 2, 2, e.onHead(), "TWO")
	second.ID = "aa"
	h := e.openSubmit(t, first, second)
	s := h.screen()
	i, j := strings.Index(s, "first comment"), strings.Index(s, "second comment")
	if i < 0 || j < 0 || i > j {
		t.Errorf("order wrong (%d, %d):\n%s", i, j, s)
	}
}

func TestPRTableColumnsAtNarrowWidths(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(80, 24)
	h.command("pr")
	s := squash(h.screen())
	for _, want := range []string{"NUMBER", "TITLE", "AUTHOR", "BRANCH", "STATE", "AGE", "feat/login"} {
		if !strings.Contains(s, want) {
			t.Errorf("80 columns: no %q:\n%s", want, h.screen())
		}
	}
	h2 := e.harness(60, 24)
	h2.command("pr")
	s = squash(h2.screen())
	for _, want := range []string{"NUMBER", "TITLE", "STATE", "AGE"} {
		if !strings.Contains(s, want) {
			t.Errorf("60 columns: no %q:\n%s", want, h2.screen())
		}
	}
	for _, no := range []string{"AUTHOR", "BRANCH"} {
		if strings.Contains(s, no) {
			t.Errorf("60 columns: %q must hide:\n%s", no, h2.screen())
		}
	}
}

func TestGitLabHeadMovedShowsAMessage(t *testing.T) {
	e := newMREnv(t, glHost)
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t)
	pc := h.a.stackPR()
	m := loaded[threadsResult]{key: keyPRThreads, seq: h.a.seqs[keyPRThreads], value: threadsResult{pc: pc, epoch: h.a.rv.epoch, head: strings.Repeat("9", 40)}}
	h.run(func() tea.Msg { return m })
	want := "The merge request has new commits. Press <CR> on it in the table to fetch it again."
	if got := h.message(); got != want {
		t.Errorf("message = %q", got)
	}
}

func TestThreadReloadFailureKeepsTheThreads(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head, thr{id: "T1", path: "lib.txt", line: 5, cs: []thc{{"bob", "old thread", hours(1)}}})
	fail := ""
	e.fr.OnFunc(forgetest.Cmd("gh", "api", "graphql"), func(forge.Request) forgetest.Reply {
		switch fail {
		case "http":
			return forgetest.FailWith(1, `{"message":"Server Error"}`, "gh: Server Error (HTTP 500)\n")
		case "graphql":
			return forgetest.Out(`{"errors":[{"message":"boom one"},{"message":"boom two"}]}`)
		}
		return forgetest.Out(e.reply)
	})
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	if !strings.Contains(h.legend(), "#7: 1 thread") || strings.Contains(h.legend(), "not current") {
		t.Fatalf("legend:\n%s", h.legend())
	}
	for _, kind := range []string{"http", "graphql"} {
		fail = kind
		h.keys("<C-l>")
		if h.a.top().name() != "diff" {
			t.Errorf("%s: a failed load opened a view: %s", kind, h.a.top().name())
		}
		if got := h.message(); got == "" {
			t.Errorf("%s: no warning", kind)
		}
		if !strings.Contains(h.legend(), "#7: 1 thread (not current)") {
			t.Errorf("%s: legend:\n%s", kind, h.legend())
		}
		if len(h.a.stackPR().th.list) != 1 {
			t.Errorf("%s: the earlier threads must stay", kind)
		}
	}
	fail = ""
	h.keys("<C-l>")
	if strings.Contains(h.legend(), "not current") {
		t.Errorf("a good load must clear the mark:\n%s", h.legend())
	}
}

func TestOpenThreadOfAFileOutsideTheDiffShowsText(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.reply = ghThreadsJSON(e.head, thr{id: "T9", path: "gone.go", line: 3, cs: []thc{{"bob", "a note on another file", hours(1)}}})
	e.answer()
	h := e.openSubmit(t)
	h.command("review")
	h.keys("<CR>")
	if h.a.top().name() != "thread" {
		t.Fatalf("top = %s:\n%s", h.a.top().name(), h.screen())
	}
	if s := h.screen(); !strings.Contains(s, "gone.go") || !strings.Contains(s, "a note on another file") {
		t.Errorf("thread view:\n%s", s)
	}
}

func TestSentInlineCommentsStayWhenTheReloadFails(t *testing.T) {
	slow(t)
	e := newThreadEnv(t, prRemoteURL)
	e.answerViewer("me")
	e.answerReviewOK()
	fail := false
	e.fr.OnFunc(forgetest.Cmd("gh", "api", "graphql"), func(forge.Request) forgetest.Reply {
		if fail {
			return forgetest.Fail(1, "gh: line one\nline two")
		}
		return forgetest.Out(e.reply)
	})
	e.answerGitHub(e.head)
	h := e.openSubmit(t, libComment(e, "inside", 4, 4, false))
	kept := libComment(e, "by agent", 4, 4, false)
	kept.ID, kept.State = "agent", review.Sent
	h.seed(kept)
	fail = true
	h.confirmed("c", "Text")
	h.finishOps()
	states := map[string]review.State{}
	for _, c := range e.prDraft().Comments {
		states[c.ID] = c.State
	}
	if states["inside"] != review.Sent || states["agent"] != review.Sent {
		t.Fatalf("states after a failed reload: %v", states)
	}
	if !h.a.stackPR().th.failed {
		t.Error("the failed reload must be marked")
	}
	fail = false
	e.reply = ghThreadsJSON(e.head, thr{id: "T1", path: "lib.txt", line: 4, cs: []thc{{"me", "inside", hours(1)}}})
	h.keys("<C-l>")
	states = map[string]review.State{}
	for _, c := range e.prDraft().Comments {
		states[c.ID] = c.State
	}
	if _, ok := states["inside"]; ok {
		t.Errorf("the sent inline comment must go after a good reload: %v", states)
	}
	if states["agent"] != review.Sent {
		t.Errorf("a comment that <C-s>a marked is not touched: %v", states)
	}
}

func TestScenarioBurstAfterTheSave(t *testing.T) {
	slow(t)
	e := newPREnv(t, prRemoteURL)
	gh := forgetest.NewFakeTool(t, "gh").UsePATH()
	e.answerToolThreads(gh)
	gh.Reply("*auth token*", "token\n")
	gh.Reply("*pr list*", e.ghList(e.head))
	gh.Reply("*headRefOid*", `{"headRefOid":"`+e.head+`"}`+"\n")
	gh.Reply("*user*", "carol\n")
	gh.Reply("*POST*", `{"id":1,"html_url":"`+ghReviewURL+`"}`+"\n")
	s := startScenario(t, e.repo)
	s.see("Working tree is clean")
	s.command("pr")
	s.see("#7 Add login")
	s.keys("<CR>")
	s.see("View: pr(2) > diff(2)", "TWO")
	s.keys("gg", "c")
	s.typeText("Looks fine")
	// One burst: the save, the submit menu, the verdict, the text. The user looks at the box before the second save.
	s.keys("<C-s>", "<C-s>", "c")
	s.typeText("Please check.")
	s.see("Please check.")
	s.keys("<C-s>")
	s.see("Submit the review?", "Verdict: comment", "1 inline comment")
	s.keys("y")
	s.see("Review sent: #7 comment, 1 inline comment")
	// Second burst: the verdict key and the text at once, while the login is read. A kept <C-s> is dropped.
	s.keys("<C-s>", "p")
	s.typeText("Second text.")
	s.see("Second text.")
	s.keys("<C-s>")
	s.see("Submit the review?", "Verdict: approve")
	s.keys("y")
	s.see("Review sent: #7 approve")
	var bodies []string
	for _, c := range gh.Calls() {
		for _, a := range c.Args {
			if a == "POST" {
				bodies = append(bodies, string(c.Stdin))
			}
		}
	}
	want := []string{
		`{"commit_id":"` + e.head + `","event":"COMMENT","body":"Please check.","comments":[{"path":"a.txt","body":"Looks fine","line":1,"side":"RIGHT"}]}`,
		`{"commit_id":"` + e.head + `","event":"APPROVE","body":"Second text."}`,
	}
	if len(bodies) != 2 || bodies[0] != want[0] || bodies[1] != want[1] {
		t.Errorf("bodies\n got %q\nwant %q", bodies, want)
	}
}

func TestGitLabTextsSayMergeRequest(t *testing.T) {
	e := newMREnv(t, glHost)
	e.fr.On(func(r forge.Request) bool {
		return r.Tool == "glab" && strings.HasSuffix(strings.Join(r.Args, " "), " user")
	},
		forgetest.Out(`{"username":"alice"}`))
	e.answerGitLab(&glServer{})
	h := e.openSubmit(t, e.added())
	h.keys("<C-s>", "p")
	if got := h.message(); got != "You cannot approve your own merge request" {
		t.Errorf("message = %q", got)
	}
	h.keys("<C-s>", "x")
	if got := h.message(); got != "You cannot request changes on your own merge request" {
		t.Errorf("message = %q", got)
	}
	if got := retargetedText("merge request"); !strings.Contains(got, "merge request") || strings.Contains(got, "pull") {
		t.Errorf("text = %q", got)
	}
	if got := threadNewHeadText("merge request"); strings.Contains(got, "pull") {
		t.Errorf("text = %q", got)
	}
	if got := unknownResText("merge request"); strings.Contains(got, "pull") {
		t.Errorf("text = %q", got)
	}
}
