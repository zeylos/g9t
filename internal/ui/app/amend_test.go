package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

const (
	amendKey      = "<C-a>"
	upstreamTail  = ". The old commit is on the upstream: a normal push will fail."
	amendHintText = "<C-s> save   <C-a> amend   <Esc> cancel   <C-e> editor"
)

// amendRepo returns a repository whose last commit is local only, with a staged file.
func amendRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r, _ := remoteRepo(t, true)
	r.Write("local.txt", "local\n")
	r.Commit("Local subject")
	stageFile(r)
	return r
}

func commitCount(r *testutil.Repo) string { return r.Git("rev-list", "--count", "HEAD") }

func (h *harness) wantNoAmend(r *testutil.Repo, head string) {
	h.t.Helper()
	h.noOp()
	if got := rev(r, "HEAD"); got != head {
		h.t.Errorf("HEAD moved from %s to %s", head, got)
	}
	if _, ok := h.a.top().(*viewsScreen); ok {
		h.t.Error("the views table opened")
	}
}

func (h *harness) wantBoxText(want string) {
	h.t.Helper()
	tb := h.boxOpen()
	if tb == nil {
		h.t.Fatalf("no box open: %T", h.a.input)
	}
	if got := tb.box.Value(); got != want {
		h.t.Errorf("box text %q, want %q", got, want)
	}
}

func TestAmendFlow(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	oldHead, count := rev(r, "HEAD"), commitCount(r)
	h.keys("C")
	if !strings.Contains(h.screen(), amendHintText) {
		t.Fatalf("no amend hint:\n%s", h.screen())
	}
	h.typeText("kept draft")
	h.keys(amendKey)
	if h.a.input != nil {
		t.Fatalf("the box stays open: %T", h.a.input)
	}
	if len(h.ops) != 1 {
		t.Fatalf("ops = %d", len(h.ops))
	}
	h.finishOps()
	if got := rev(r, "HEAD"); got == oldHead {
		t.Error("HEAD did not change")
	}
	if got := commitCount(r); got != count {
		t.Errorf("commits %s, want %s", got, count)
	}
	if got := r.Git("log", "-1", "--format=%s"); got != "Local subject" {
		t.Errorf("subject %q", got)
	}
	if got := r.Git("show", "--name-only", "--format=", "HEAD"); !strings.Contains(got, "new.txt") {
		t.Errorf("the new commit lacks the staged file: %q", got)
	}
	short := r.Git("rev-parse", "--short", "HEAD")
	if want := "Amended " + short + " Local subject"; h.message() != want {
		t.Errorf("message %q, want %q", h.message(), want)
	}
	if h.a.commitDraft != "kept draft" {
		t.Errorf("draft %q", h.a.commitDraft)
	}
	h.keys("C")
	if h.boxOpen() != nil {
		t.Error("nothing is staged: C must refuse")
	}
}

func TestAmendWarnsWhenTheOldCommitIsOnTheUpstream(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("C", amendKey)
	h.finishOps()
	short := r.Git("rev-parse", "--short", "HEAD")
	want := "Amended " + short + " first" + upstreamTail
	if h.message() != want {
		t.Errorf("message %q, want %q", h.message(), want)
	}
	if h.a.msg.kind != chrome.Warning || !strings.Contains(h.a.msg.text, "normal push will fail") {
		t.Errorf("msg %+v", h.a.msg)
	}
}

func TestAmendOnDetachedHead(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	r.Git("checkout", "-q", "--detach")
	h := newHarness(t, r, 120, 36)
	h.keys("C", amendKey)
	h.finishOps()
	h.wantMessage("Amended ")
}

func TestAmendRefusalsKeepTheBox(t *testing.T) {
	merge := func(t *testing.T, r *testutil.Repo) {
		r.Git("checkout", "-q", "-b", "side", "HEAD~1")
		r.Write("side.txt", "s\n")
		r.Git("add", "side.txt")
		r.Git("commit", "-q", "-m", "side")
		r.Git("checkout", "-q", "main")
		r.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
		stageFile(r)
	}
	cases := []struct {
		name string
		prep func(t *testing.T, r *testutil.Repo)
		want string
	}{
		{"nothing staged", func(t *testing.T, r *testutil.Repo) { r.Git("reset", "-q") }, "Nothing staged"},
		{"merge commit", merge, "The last commit is a merge commit. g9t does not amend it."},
		{"merge in progress", func(t *testing.T, r *testutil.Repo) {
			if err := os.WriteFile(filepath.Join(r.Dir, ".git", "MERGE_HEAD"), []byte(rev(r, "HEAD")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "A rebase or a merge is in progress"},
		{"bisect in progress", func(t *testing.T, r *testutil.Repo) {
			if err := os.WriteFile(filepath.Join(r.Dir, ".git", "BISECT_LOG"), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "A rebase or a merge is in progress"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := amendRepo(t)
			h := newHarness(t, r, 120, 36)
			h.keys("C")
			h.typeText("my text")
			c.prep(t, r)
			head := rev(r, "HEAD")
			h.keys(amendKey)
			if got := h.message(); got != c.want {
				t.Errorf("message %q, want %q", got, c.want)
			}
			h.wantBoxText("my text")
			if h.boxOpen().saving {
				t.Error("the box still saves")
			}
			h.wantNoAmend(r, head)
		})
	}
}

func TestAmendRefusesWithNoCommit(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	configRepo(t, r)
	r.Write("a.txt", "a\n")
	r.Git("add", "a.txt")
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	h.typeText("text")
	h.keys(amendKey)
	if got := h.message(); got != "No commit to amend" {
		t.Errorf("message %q", got)
	}
	h.wantBoxText("text")
	h.noOp()
}

func TestAmendHookFailureShowsOutput(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	h.keys("C")
	h.typeText("draft")
	writeHook(t, r, hookFailing)
	h.keys(amendKey)
	h.finishOps()
	if got := rev(r, "HEAD"); got != head {
		t.Errorf("HEAD changed after a hook failure")
	}
	if h.a.commitDraft != "draft" {
		t.Errorf("draft %q", h.a.commitDraft)
	}
	if !strings.Contains(h.screen(), "hook line one") {
		t.Errorf("no hook output:\n%s", h.screen())
	}
}

func TestAmendRefusesWhenHeadChangedBeforeTheRun(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	h.keys("C", amendKey)
	if len(h.ops) != 1 {
		t.Fatalf("ops = %d", len(h.ops))
	}
	r.Git("commit", "-q", "-m", "other commit")
	other := rev(r, "HEAD")
	h.finishOps()
	if got := rev(r, "HEAD"); got != other {
		t.Errorf("HEAD moved from %s to %s", other, got)
	}
	if got := r.Git("log", "-1", "--format=%s"); got != "other commit" {
		t.Errorf("subject %q", got)
	}
	h.wantMessage("The history changed. Try again.")
}

func TestAmendRefusedWhileAnActionRuns(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	h.typeText("text")
	head := rev(r, "HEAD")
	h.a.startOp(okOp("Other"))
	if len(h.ops) != 1 {
		t.Fatalf("ops = %d", len(h.ops))
	}
	h.keys(amendKey)
	if got := h.message(); got != opBusyText {
		t.Errorf("message %q", got)
	}
	h.wantBoxText("text")
	if len(h.ops) != 1 || rev(r, "HEAD") != head {
		t.Errorf("ops %d, HEAD %s", len(h.ops), rev(r, "HEAD"))
	}
}

func TestCtrlAInOtherBoxesMovesTheCursor(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	if !h.a.openTextBox("Comment", "", nil) {
		t.Fatal("no box")
	}
	h.typeText("abc")
	h.keys(amendKey)
	h.keys("X")
	h.wantBoxText("Xabc")
	if strings.Contains(h.screen(), "amend") {
		t.Errorf("the hint row names the amend:\n%s", h.screen())
	}
	h.wantNoAmend(r, head)
}

func TestAmendKeyGrace(t *testing.T) {
	for _, c := range []struct {
		wait time.Duration
		runs bool
	}{{0, false}, {dialogGrace - time.Millisecond, false}, {dialogGrace, true}} {
		t.Run(c.wait.String(), func(t *testing.T) {
			t.Parallel()
			r := amendRepo(t)
			h, clock := graceHarness(t, r)
			head := rev(r, "HEAD")
			h.send(keyMsg("C"))
			if h.boxOpen() == nil {
				t.Fatalf("no box: %T", h.a.input)
			}
			*clock = clock.Add(c.wait)
			h.keysAtOnce("x")
			h.wantBoxText("x")
			h.keysAtOnce(amendKey)
			if c.runs {
				if len(h.ops) != 1 || h.a.input != nil {
					t.Fatalf("no amend: ops %d, input %T", len(h.ops), h.a.input)
				}
				return
			}
			if h.boxOpen() == nil || h.a.msg.text != "" {
				t.Errorf("input %T, message %q", h.a.input, h.a.msg.text)
			}
			h.wantNoAmend(r, head)
		})
	}
}

func TestAmendKeyDoesNothingWhileTheBoxSaves(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	oldHead, count := rev(r, "HEAD"), commitCount(r)
	h.keys("C")
	h.typeText("Normal commit")
	_, save := h.a.Update(keyMsg("<C-s>"))
	if h.a.savingBox() == nil {
		t.Fatal("the box does not save")
	}
	h.send(keyMsg(amendKey))
	h.run(save)
	if len(h.ops) != 1 {
		t.Fatalf("ops = %d, want the commit only", len(h.ops))
	}
	h.finishOps()
	if got := commitCount(r); got == count {
		t.Error("the commit was amended")
	}
	if rev(r, "HEAD~1") != oldHead {
		t.Error("the old commit is not the parent")
	}
	if _, ok := h.a.top().(*viewsScreen); ok {
		t.Error("the views table opened")
	}
}

func TestAmendKeyKeptWhileTheSaveFailsIsDropped(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	h.keys("C")
	h.typeText("text")
	r.Git("reset", "-q")
	_, save := h.a.Update(keyMsg("<C-s>"))
	h.send(keyMsg(amendKey))
	h.run(save)
	if h.boxOpen() == nil {
		t.Fatalf("the box closed: %T", h.a.input)
	}
	if !strings.Contains(h.a.msg.text, textTypedDropped) {
		t.Errorf("message %q", h.a.msg.text)
	}
	h.wantNoAmend(r, head)
}

func TestAmendKeyDoesNothingUnderAQuestion(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	h.keys("C")
	h.typeText("text")
	h.keys("<Esc>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("no question: %T", h.a.input)
	}
	h.keys(amendKey)
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Errorf("the question closed: %T", h.a.input)
	}
	h.wantNoAmend(r, head)
}

func TestAmendKeyDoesNothingUnderTheStopQuestion(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	h.keys("C")
	tb := h.boxOpen()
	h.a.startOp(okOp("Other"))
	tb.saving, tb.key = true, "act.test"
	h.keys("<C-c>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("no stop question: %T", h.a.input)
	}
	h.keys(amendKey)
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Errorf("the question closed: %T", h.a.input)
	}
	if len(h.ops) != 1 || rev(r, "HEAD") != head {
		t.Errorf("ops %d", len(h.ops))
	}
}

func TestAmendKeyDoesNothingWhenTheBoxDoesNotFit(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	h.keys("C")
	h.resize(40, 8)
	if h.a.boxFits(h.boxOpen()) {
		t.Fatal("the box fits")
	}
	h.keys(amendKey)
	if h.a.msg.text != tooSmallDialog {
		t.Errorf("message %q", h.a.msg.text)
	}
	h.resize(120, 36)
	h.wantNoAmend(r, head)
	if h.boxOpen() == nil {
		t.Error("the box closed")
	}
}

func TestCtrlAOutsideTheBoxOpensTheViewsAndNeverAmends(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	h.keys(amendKey)
	if _, ok := h.a.top().(*viewsScreen); !ok {
		t.Fatalf("top = %s", h.a.top().name())
	}
	h.noOp()
	if rev(r, "HEAD") != head {
		t.Error("HEAD moved")
	}
}

func TestCtrlAInTheCommitBoxNeverOpensTheViews(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	before := h.a.top()
	h.keys("C")
	h.keysAtOnce(amendKey)
	h.keys(amendKey)
	h.finishOps()
	if _, ok := h.a.top().(*viewsScreen); ok || h.a.top() != before {
		t.Errorf("top = %s", h.a.top().name())
	}
}

// The global <C-a> opens the views table. The commit box then opens over it. No amend runs.
func TestAmendKeyTypedBeforeTheBoxOpensDoesNotAmend(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	head := rev(r, "HEAD")
	_, check := h.a.Update(keyMsg("C"))
	h.send(keyMsg(amendKey))
	if _, ok := h.a.top().(*viewsScreen); !ok {
		t.Fatalf("the views table did not open: %s", h.a.top().name())
	}
	h.run(check)
	tb := h.boxOpen()
	if tb == nil {
		t.Fatalf("no commit box: %T", h.a.input)
	}
	if tb.saving || tb.box.Value() != "" {
		t.Errorf("saving %v, text %q", tb.saving, tb.box.Value())
	}
	if _, ok := h.a.top().(*viewsScreen); !ok {
		t.Errorf("the views table is not under the box: %s", h.a.top().name())
	}
	h.noOp()
	if rev(r, "HEAD") != head {
		t.Error("HEAD moved")
	}
}

func TestAmendKeyTwiceFast(t *testing.T) {
	t.Parallel()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	oldHead, count := rev(r, "HEAD"), commitCount(r)
	parent := rev(r, "HEAD~1")
	h.keys("C")
	h.pastGrace()
	_, check := h.a.Update(keyMsg(amendKey))
	if h.a.savingBox() == nil {
		t.Fatal("the first key did not start the check")
	}
	h.send(keyMsg(amendKey))
	if len(h.ops) != 0 {
		t.Fatalf("the second key started an action: %d", len(h.ops))
	}
	h.run(check)
	if len(h.ops) != 1 {
		t.Fatalf("ops = %d, want 1", len(h.ops))
	}
	if !strings.Contains(h.a.msg.text, textTypedDropped) {
		t.Errorf("message %q", h.a.msg.text)
	}
	if _, ok := h.a.top().(*viewsScreen); ok {
		t.Error("the kept key opened the views table")
	}
	h.finishOps()
	if rev(r, "HEAD") == oldHead || commitCount(r) != count || rev(r, "HEAD~1") != parent {
		t.Error("the commit is not amended exactly once")
	}
	h.keys(amendKey)
	if _, ok := h.a.top().(*viewsScreen); !ok {
		t.Errorf("after the box closed, <C-a> must open the views table: %s", h.a.top().name())
	}
	h.noOp()
}

func TestAmendResultHasNoWarningWithoutAnUpstream(t *testing.T) {
	cases := map[string]func(t *testing.T) *testutil.Repo{
		"no upstream": func(t *testing.T) *testutil.Repo { r, _ := remoteRepo(t, false); return r },
		"gone upstream": func(t *testing.T) *testutil.Repo {
			r, _ := remoteRepo(t, true)
			r.Git("update-ref", "-d", "refs/remotes/origin/main")
			return r
		},
		"detached": func(t *testing.T) *testutil.Repo {
			r, _ := remoteRepo(t, true)
			r.Git("checkout", "-q", "--detach")
			return r
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := mk(t)
			stageFile(r)
			h := newHarness(t, r, 120, 36)
			h.keys("C", amendKey)
			h.finishOps()
			want := "Amended " + r.Git("rev-parse", "--short", "HEAD") + " first"
			if h.message() != want || h.a.msg.kind == chrome.Warning {
				t.Errorf("message %q, kind %v", h.message(), h.a.msg.kind)
			}
		})
	}
}

func commitBoxHarness(t *testing.T) (*harness, *testutil.Repo, string) {
	t.Helper()
	r := amendRepo(t)
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	if h.boxOpen() == nil {
		t.Fatal("no box")
	}
	return h, r, rev(r, "HEAD")
}

func TestAmendKeyInTypedKeysIsDropped(t *testing.T) {
	for _, why := range []typedWhy{typedWait, typedSaving, typedReady} {
		t.Run(map[typedWhy]string{typedWait: "wait", typedSaving: "saving", typedReady: "ready"}[why], func(t *testing.T) {
			t.Parallel()
			h, r, head := commitBoxHarness(t)
			h.pastGrace()
			tb := h.boxOpen()
			typed := typedKeys{why: why, view: h.a.top(), msgs: []tea.Msg{keyMsg("a"), keyMsg(amendKey), keyMsg("b")}}
			h.run(h.a.deliverTyped(typed))
			if tb.box.Value() == "ab" || tb.box.Value() == "b" {
				t.Errorf("the key after the amend key went in: %q", tb.box.Value())
			}
			if h.boxOpen() == nil {
				t.Fatalf("the box closed: %T", h.a.input)
			}
			if !strings.Contains(h.a.msg.text, textTypedDropped) {
				t.Errorf("message %q", h.a.msg.text)
			}
			h.wantNoAmend(r, head)
		})
	}
}

func TestAmendKeyFirstInTypedKeysIsDropped(t *testing.T) {
	t.Parallel()
	h, r, head := commitBoxHarness(t)
	h.pastGrace()
	typed := typedKeys{why: typedWait, view: h.a.top(), msgs: []tea.Msg{keyMsg(amendKey)}}
	h.run(h.a.deliverTyped(typed))
	if h.boxOpen() == nil || !strings.Contains(h.a.msg.text, textTypedDropped) {
		t.Errorf("input %T, message %q", h.a.input, h.a.msg.text)
	}
	h.wantNoAmend(r, head)
}

func TestAmendKeyCutsTheKeysOfTheWait(t *testing.T) {
	t.Parallel()
	h, r, head := commitBoxHarness(t)
	h.pastGrace()
	box := h.a.input
	h.a.input = &checkWaitState{}
	h.keysAtOnce("a", amendKey, "b")
	if len(h.a.typed.msgs) != 1 || !h.a.typed.cut {
		t.Fatalf("typed %+v", h.a.typed)
	}
	h.a.input = box
	h.send(tea.WindowSizeMsg{Width: 120, Height: 36})
	h.wantBoxText("a")
	h.wantNoAmend(r, head)
}

func TestAmendKeyDroppedAfterTheSaveReplay(t *testing.T) {
	t.Parallel()
	h, r, _ := commitBoxHarness(t)
	count := commitCount(r)
	h.typeText("Plain commit")
	_, save := h.a.Update(keyMsg("<C-s>"))
	h.send(keyMsg("x"))
	h.send(keyMsg(amendKey))
	h.run(save)
	h.finishOps()
	if commitCount(r) == count {
		t.Error("the commit was amended")
	}
	if len(h.ops) != 0 || h.opBusy() {
		t.Error("another action started")
	}
}

func TestAmendKeyInTheDirectReplayIsDropped(t *testing.T) {
	t.Parallel()
	h, r, head := commitBoxHarness(t)
	h.pastGrace()
	h.a.replaying = true
	h.send(keyMsg(amendKey))
	h.a.replaying = false
	if !strings.Contains(h.a.msg.text, textTypedDropped) {
		t.Errorf("message %q", h.a.msg.text)
	}
	h.wantNoAmend(r, head)
}

func TestAmendRefusesAtTheRunWhenTheIndexOrTheBranchChanged(t *testing.T) {
	cases := []struct {
		name string
		prep func(r *testutil.Repo)
		want string
	}{
		{"index", func(r *testutil.Repo) { r.Git("reset", "-q") }, "Nothing staged"},
		{"branch", func(r *testutil.Repo) { r.Git("switch", "-q", "-c", "other") }, "The history changed. Try again."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := amendRepo(t)
			h := newHarness(t, r, 120, 36)
			head := rev(r, "HEAD")
			h.keys("C")
			h.typeText("my draft")
			h.keys(amendKey)
			if len(h.ops) != 1 {
				t.Fatalf("ops = %d", len(h.ops))
			}
			c.prep(r)
			h.finishOps()
			if rev(r, "HEAD") != head {
				t.Error("HEAD moved")
			}
			h.wantMessage(c.want)
			if h.a.commitDraft != "my draft" {
				t.Errorf("draft %q, want %q", h.a.commitDraft, "my draft")
			}
		})
	}
}
