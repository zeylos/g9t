package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

const hookFailing = "#!/bin/sh\necho 'hook line one'\necho 'hook line two' >&2\nexit 1\n"

func configRepo(t *testing.T, r *testutil.Repo) {
	t.Helper()
	r.Git("config", "commit.gpgsign", "false")
	r.Git("config", "user.name", "Test User")
	r.Git("config", "user.email", "test@example.invalid")
}

// remoteRepo returns a repository with one commit and a bare remote named origin. The branch main tracks it when track is set.
func remoteRepo(t *testing.T, track bool) (*testutil.Repo, string) {
	t.Helper()
	r := testutil.NewRepo(t)
	configRepo(t, r)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	bare := filepath.Join(t.TempDir(), "remote.git")
	r.Git("init", "-q", "--bare", "-b", "main", bare)
	r.Git("remote", "add", "origin", bare)
	if track {
		r.Git("push", "-q", "-u", "origin", "main")
	} else {
		r.Git("push", "-q", "origin", "main")
	}
	return r, bare
}

// otherCommit makes a commit in a second clone of the remote and pushes it.
func otherCommit(t *testing.T, r *testutil.Repo, bare, message string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	r.Git("clone", "-q", bare, dir)
	r.Git("-C", dir, "-c", "user.name=Other", "-c", "user.email=other@example.invalid", "-c", "commit.gpgsign=false",
		"commit", "-q", "--allow-empty", "-m", message)
	r.Git("-C", dir, "push", "-q", "origin", "main")
	return strings.TrimSpace(r.Git("-C", dir, "rev-parse", "HEAD"))
}

func rev(r *testutil.Repo, ref string) string {
	return strings.TrimSpace(r.Git("rev-parse", ref))
}

func stageFile(r *testutil.Repo) {
	r.Write("new.txt", "new\n")
	r.Git("add", "new.txt")
}

func writeHook(t *testing.T, r *testutil.Repo, body string) {
	t.Helper()
	p := filepath.Join(r.Dir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) boxOpen() *textBoxState {
	h.t.Helper()
	return h.a.textBox()
}

func (h *harness) wantMessage(prefix string) {
	h.t.Helper()
	if m := h.message(); !strings.HasPrefix(m, prefix) {
		h.t.Fatalf("message %q, want prefix %q", m, prefix)
	}
}

func TestCommitNothingStaged(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	h := newHarness(t, r, 120, 36)
	h.command("diff")
	h.keys("C")
	if h.a.input != nil || h.message() != "Nothing staged" {
		t.Errorf("input %T, message %q", h.a.input, h.message())
	}
}

func TestCommitNormal(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	if h.boxOpen() == nil || !strings.Contains(h.screen(), "Commit on main") {
		t.Fatalf("no commit box:\n%s", h.screen())
	}
	h.typeText("Add the file")
	h.keys("<C-s>")
	h.finishOps()
	subject := strings.TrimSpace(r.Git("log", "-1", "--format=%s"))
	if subject != "Add the file" {
		t.Errorf("subject %q", subject)
	}
	short := strings.TrimSpace(r.Git("rev-parse", "--short", "HEAD"))
	if want := "Committed " + short + " Add the file"; h.message() != want {
		t.Errorf("message %q, want %q", h.message(), want)
	}
	if h.a.input != nil || h.a.commitDraft != "" {
		t.Errorf("input %T, draft %q", h.a.input, h.a.commitDraft)
	}
}

func TestCommitSeveralLinesAndNonASCII(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("C", "<CR>", "<CR>")
	h.typeText("Ajoute le café")
	h.keys("<CR>", "<CR>")
	h.typeText("Corps: naïve ✓")
	h.keys("<CR>", "<CR>")
	h.keys("<C-s>")
	h.finishOps()
	if got := r.Git("log", "-1", "--format=%B"); strings.TrimSpace(got) != "Ajoute le café\n\nCorps: naïve ✓" {
		t.Errorf("message %q", got)
	}
	h.wantMessage("Committed ")
	if !strings.HasSuffix(h.message(), "Ajoute le café") {
		t.Errorf("message %q", h.message())
	}
}

func TestCommitEmptyTextKeepsBox(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("C", "<CR>", "<Space>", "<C-s>")
	if h.message() != "The commit text is empty" || h.boxOpen() == nil || len(h.ops) != 0 {
		t.Fatalf("message %q, box %v, ops %d", h.message(), h.boxOpen() != nil, len(h.ops))
	}
	h.typeText("ok")
	h.keys("<C-s>")
	h.finishOps()
	if got := strings.TrimSpace(r.Git("log", "-1", "--format=%s")); got != "ok" {
		t.Errorf("subject %q", got)
	}
}

func TestCommitEscKeepsDraft(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	h.typeText("my draft")
	h.keys("<Esc>")
	if !strings.Contains(h.screen(), "Close the box?") || !strings.Contains(h.screen(), "The text stays as a draft.") {
		t.Fatalf("no confirmation:\n%s", h.screen())
	}
	h.keys("y")
	if h.a.input != nil || h.a.commitDraft != "my draft" {
		t.Fatalf("input %T, draft %q", h.a.input, h.a.commitDraft)
	}
	h.keys("C")
	if !strings.Contains(h.screen(), "my draft") {
		t.Errorf("the box lost the draft:\n%s", h.screen())
	}
	h.keys("<Esc>")
	if h.a.input != nil || h.a.commitDraft != "my draft" {
		t.Errorf("input %T, draft %q", h.a.input, h.a.commitDraft)
	}
	h.keys("C", "<BS>", "<BS>", "<BS>", "<BS>", "<BS>", "<BS>", "<BS>", "<BS>", "<C-s>")
	if h.a.commitDraft != "" || h.message() != "The commit text is empty" {
		t.Errorf("draft %q, message %q", h.a.commitDraft, h.message())
	}
}

func TestCommitHookFailureKeepsText(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	writeHook(t, r, hookFailing)
	before := rev(r, "HEAD")
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	h.typeText("needs a hook")
	h.keys("<C-s>")
	h.finishOps()
	h.wantMessage("Commit: hook line one")
	if h.a.top().name() != "output" || !strings.Contains(h.screen(), "hook line two") {
		t.Fatalf("no output view:\n%s", h.screen())
	}
	if rev(r, "HEAD") != before {
		t.Error("a commit exists")
	}
	h.keys("<Esc>", "C")
	if !strings.Contains(h.screen(), "needs a hook") {
		t.Fatalf("the draft is gone:\n%s", h.screen())
	}
	writeHook(t, r, "#!/bin/sh\nexit 0\n")
	h.keys("<C-s>")
	h.finishOps()
	h.wantMessage("Committed ")
	if got := strings.TrimSpace(r.Git("log", "-1", "--format=%s")); got != "needs a hook" || h.a.commitDraft != "" {
		t.Errorf("subject %q, draft %q", got, h.a.commitDraft)
	}
}

func TestCommitBoxRefusedWhileFetchRuns(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("f")
	if !h.opBusy() {
		t.Fatal("the fetch does not run")
	}
	h.keys("C")
	if h.boxOpen() != nil || h.message() != opBusyText {
		t.Fatalf("box %v, message %q", h.boxOpen() != nil, h.message())
	}
	h.finishOps()
	h.keys("C")
	if h.boxOpen() == nil {
		t.Fatal("no box after the fetch")
	}
}

func TestCommitSaveChecksIndexAgain(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	h.typeText("late")
	r.Git("reset", "-q")
	h.keys("<C-s>")
	if h.message() != "Nothing staged" || h.boxOpen() == nil || len(h.ops) != 0 {
		t.Fatalf("message %q, box %v, ops %d", h.message(), h.boxOpen() != nil, len(h.ops))
	}
	if !strings.Contains(h.screen(), "late") {
		t.Errorf("the box lost its text:\n%s", h.screen())
	}
	stageFile(r)
	h.keys("<C-s>")
	h.finishOps()
	if got := strings.TrimSpace(r.Git("log", "-1", "--format=%s")); got != "late" {
		t.Errorf("subject %q", got)
	}
}

func TestPushWithUpstream(t *testing.T) {
	t.Parallel()
	r, bare := remoteRepo(t, true)
	r.Write("b.txt", "two\n")
	r.Commit("second")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	if h.message() != "Push..." {
		t.Errorf("message %q", h.message())
	}
	h.finishOps()
	if h.message() != "Pushed main to origin/main" {
		t.Errorf("message %q", h.message())
	}
	if got := strings.TrimSpace(r.Git("--git-dir", bare, "rev-parse", "main")); got != rev(r, "HEAD") {
		t.Errorf("remote %s, local %s", got, rev(r, "HEAD"))
	}
}

func TestPushRejected(t *testing.T) {
	t.Parallel()
	r, bare := remoteRepo(t, true)
	theirs := otherCommit(t, r, bare, "theirs")
	r.Write("b.txt", "two\n")
	r.Commit("mine")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	h.finishOps()
	h.wantMessage("Push: ")
	if h.a.top().name() != "output" || !strings.Contains(h.screen(), "rejected") {
		t.Errorf("no output view:\n%s", h.screen())
	}
	if got := strings.TrimSpace(r.Git("--git-dir", bare, "rev-parse", "main")); got != theirs {
		t.Errorf("the remote changed: %s", got)
	}
}

func TestPushFirstPushWithOneRemote(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, false)
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	if s := h.screen(); !strings.Contains(s, "Push main to origin and set the upstream?") {
		t.Fatalf("no confirmation:\n%s", s)
	}
	h.keys("n")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Fatalf("input %T, ops %d", h.a.input, len(h.ops))
	}
	if out, err := r.GitErr("rev-parse", "@{upstream}"); err == nil {
		t.Fatalf("the upstream exists: %s", out)
	}
	h.keys("P", "y")
	h.finishOps()
	if h.message() != "Pushed main to origin/main" {
		t.Errorf("message %q", h.message())
	}
	if got := strings.TrimSpace(r.Git("rev-parse", "--abbrev-ref", "@{upstream}")); got != "origin/main" {
		t.Errorf("upstream %q", got)
	}
}

func TestPushWithoutRemote(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	if h.message() != "No remote" || h.a.input != nil || len(h.ops) != 0 {
		t.Errorf("message %q", h.message())
	}
}

func TestPushWithTwoRemotes(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, false)
	r.Git("remote", "add", "backup", filepath.Join(t.TempDir(), "backup.git"))
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	if _, ok := h.a.input.(*remotePickState); !ok || len(h.ops) != 0 {
		t.Errorf("input %T, message %q", h.a.input, h.message())
	}
}

func TestPushAndForcePushOnDetachedHead(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	r.Git("checkout", "-q", "--detach")
	h := newHarness(t, r, 120, 36)
	for _, k := range []string{"P", "<C-p>"} {
		h.keys(k)
		if h.message() != "HEAD is detached: no branch to push" || h.a.input != nil || len(h.ops) != 0 {
			t.Errorf("key %s: message %q", k, h.message())
		}
	}
}

func TestForcePushConfirmation(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	h := newHarness(t, r, 120, 36)
	h.keys("<C-p>")
	s := h.confirmText()
	for _, want := range []string{
		"Force push?",
		"main to origin/main",
		"The remote branch gets the local commits.",
		"The push fails when the remote has commits that you did not fetch.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
	h.keys("x", "j", "<Space>")
	if h.a.input == nil {
		t.Error("another key than y, n, <Esc>, <CR> and the focus keys answered the confirmation")
	}
	h.keys("<CR>")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Errorf("<CR> at start: input %T, ops %d", h.a.input, len(h.ops))
	}
	h.keys("<C-p>", "n")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Errorf("input %T, ops %d", h.a.input, len(h.ops))
	}
}

func TestForcePushAfterAmend(t *testing.T) {
	t.Parallel()
	r, bare := remoteRepo(t, true)
	r.Git("commit", "-q", "--amend", "-m", "first, amended")
	h := newHarness(t, r, 120, 36)
	h.keys("<C-p>", "y")
	h.finishOps()
	if h.message() != "Force pushed main to origin/main" {
		t.Errorf("message %q", h.message())
	}
	if got := strings.TrimSpace(r.Git("--git-dir", bare, "rev-parse", "main")); got != rev(r, "HEAD") {
		t.Errorf("remote %s, local %s", got, rev(r, "HEAD"))
	}
}

func TestForcePushFailsWhenLeaseIsStale(t *testing.T) {
	t.Parallel()
	r, bare := remoteRepo(t, true)
	theirs := otherCommit(t, r, bare, "theirs")
	r.Git("commit", "-q", "--amend", "-m", "first, amended")
	h := newHarness(t, r, 120, 36)
	h.keys("<C-p>", "y")
	h.finishOps()
	h.wantMessage("Force push: ")
	if got := strings.TrimSpace(r.Git("--git-dir", bare, "rev-parse", "main")); got != theirs {
		t.Errorf("the remote changed: %s", got)
	}
}

func TestForcePushWithoutUpstream(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, false)
	h := newHarness(t, r, 120, 36)
	h.keys("<C-p>")
	if h.message() != "No upstream: the first push cannot use force" || h.a.input != nil {
		t.Errorf("message %q", h.message())
	}
}

func TestForcePushWithoutTrackingRefOpensNoConfirmation(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	fork := filepath.Join(t.TempDir(), "fork.git")
	r.Git("init", "-q", "--bare", "-b", "main", fork)
	r.Git("remote", "add", "fork", fork)
	r.Git("config", "remote.pushDefault", "fork")
	h := newHarness(t, r, 120, 36)
	h.keys("<C-p>")
	if got := h.remotePicker().p.Selected(); got != "fork" {
		t.Fatalf("start item %q", got)
	}
	h.keys("<CR>")
	if h.message() != "g9t does not know the state of fork/main. Fetch first." || len(h.ops) != 0 {
		t.Errorf("message %q", h.message())
	}
	if _, ok := h.a.input.(*confirmState); ok {
		t.Error("a confirmation opened")
	}
}

func TestFetchShowsNewRemoteCommit(t *testing.T) {
	t.Parallel()
	r, bare := remoteRepo(t, true)
	theirs := otherCommit(t, r, bare, "theirs")
	h := newHarness(t, r, 120, 36)
	h.keys("f")
	if h.message() != "Fetch..." {
		t.Errorf("message %q", h.message())
	}
	h.finishOps()
	h.wantMessage("Fetched: ")
	if strings.Contains(h.message(), "From ") {
		t.Errorf("message %q", h.message())
	}
	if got := rev(r, "origin/main"); got != theirs {
		t.Errorf("origin/main is %s, want %s", got, theirs)
	}
}

func TestFetchWithoutNewCommit(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	h := newHarness(t, r, 120, 36)
	h.keys("f")
	h.finishOps()
	if h.message() != "Fetch: done" {
		t.Errorf("message %q", h.message())
	}
}

func TestFetchWithoutRemote(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 36)
	h.keys("f")
	h.finishOps()
	if h.message() != "Fetch: done" {
		t.Errorf("message %q", h.message())
	}
}

func TestActionKeysInEveryView(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	views := []struct {
		name   string
		open   func()
		commit bool
		push   bool
	}{
		{"diff body", func() {}, true, true},
		{"file tree", func() { h.keys("<Tab>") }, true, true},
		{"table", func() { h.keys(":"); h.typeText("branches"); h.keys("<CR>") }, false, true},
		{"keys", func() { h.keys("?") }, false, false},
	}
	for _, v := range views {
		v.open()
		top := h.a.top().name()
		h.keys("f")
		if !h.opBusy() || h.message() != "Fetch..." {
			t.Errorf("%s (%s): fetch did not start, message %q", v.name, top, h.message())
		}
		h.finishOps()
		h.keys("P")
		if h.opBusy() != v.push {
			t.Errorf("%s (%s): push busy %v, want %v", v.name, top, h.opBusy(), v.push)
		}
		h.finishOps()
		h.keys("<C-p>")
		if _, ok := h.a.input.(*confirmState); ok != v.push {
			t.Errorf("%s (%s): force confirmation %v, want %v", v.name, top, ok, v.push)
		}
		h.keys("n", "C")
		switch {
		case v.commit && h.boxOpen() == nil:
			t.Errorf("%s (%s): no commit box", v.name, top)
		case !v.commit && (h.boxOpen() != nil || h.message() != commitViewText):
			t.Errorf("%s (%s): box %v, message %q", v.name, top, h.boxOpen() != nil, h.message())
		}
		h.keys("<Esc>")
	}
}

func TestActionKeysDoNothingInInputStates(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys(":", "f", "P", "C")
	if _, ok := h.a.input.(*promptState); !ok || len(h.ops) != 0 {
		t.Fatalf("prompt: input %T, ops %d", h.a.input, len(h.ops))
	}
	h.keys("<Esc>", ":")
	h.typeText("branches")
	h.keys("<CR>")
	for _, k := range []string{"f", "P", "C", "<C-p>"} {
		h.keys("y")
		if _, ok := h.a.input.(*menuState); !ok {
			t.Fatalf("no menu for %s", k)
		}
		h.keys(k)
		if h.boxOpen() != nil || len(h.ops) != 0 || h.opBusy() {
			t.Fatalf("menu and %s: input %T, ops %d", k, h.a.input, len(h.ops))
		}
		if h.a.input != nil {
			h.keys("<Esc>")
		}
	}
	h.keys("<C-p>", "f", "P", "C")
	if _, ok := h.a.input.(*confirmState); !ok || len(h.ops) != 0 {
		t.Fatalf("confirm: input %T, ops %d", h.a.input, len(h.ops))
	}
	h.keys("n")
	h.command("diff")
	h.keys("C")
	h.keys("f", "P")
	if tb := h.boxOpen(); tb == nil || len(h.ops) != 0 || tb.box.Value() != "fP" {
		t.Fatalf("box: value %q, ops %d", h.boxOpen().box.Value(), len(h.ops))
	}
}

func TestLegendShowsTheActionHintsWhereThereIsRoom(t *testing.T) {
	t.Parallel()
	h := newHarness(t, remoteDirty(t), 120, 36)
	h.keys(":")
	h.typeText("branches")
	h.keys("<CR>")
	for _, col := range h.a.legendColumns() {
		for _, hint := range col {
			if hint.Desc == "force push" {
				t.Error("the legend lists the force push")
			}
		}
	}
	legend := h.legend()
	for _, want := range []string{`<\?>\s+keys`, `<p>\s+pull`, `<s>\s+switch`, `<C-r>\s+rebase`} {
		if !regexp.MustCompile(want).MatchString(legend) {
			t.Errorf("legend lacks %q:\n%s", want, legend)
		}
	}
	if regexp.MustCompile(`<C>\s+commit`).MatchString(legend) {
		t.Errorf("the legend of the table lists the commit key:\n%s", legend)
	}
	h.keys("<Esc>")
	h.command("diff")
	legend = h.legend()
	for _, want := range []string{`<\?>\s+keys`, `<C>\s+commit`, `<P>\s+push`, `<s>\s+stage`, `<u>\s+unstage`} {
		if !regexp.MustCompile(want).MatchString(legend) {
			t.Errorf("legend of the changes view lacks %q:\n%s", want, legend)
		}
	}
	for _, gone := range []string{`<1>`, `<2>`} {
		if strings.Contains(legend, gone) {
			t.Errorf("the legend of the changes view has the removed key %s:\n%s", gone, legend)
		}
	}
}

func remoteDirty(t *testing.T) *testutil.Repo {
	r, _ := remoteRepo(t, true)
	r.Write("a.txt", "changed\n")
	return r
}

func TestKeysListTheActionKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 36)
	help := keysText(h)
	for _, want := range []string{"commit", "push", "force push", "fetch", "<C-p>"} {
		if !strings.Contains(help, want) {
			t.Errorf("the keys view lacks %q", want)
		}
	}
}

func TestSummaryTexts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ out, want string }{
		{"", "Fetch: done"},
		{"From /tmp/x\n * [new branch]      main       -> origin/main", "Fetched: * [new branch] main -> origin/main"},
		{"Depuis /tmp/x\n   abc..def  main -> origin/main", "Fetched: abc..def main -> origin/main"},
		{"remote: hello\n", "Fetch: done"},
	} {
		if got := fetchedText(c.out); got != c.want {
			t.Errorf("fetchedText(%q) = %q, want %q", c.out, got, c.want)
		}
	}
	if got := committedText("hook says hi\n[main (root-commit) abc1234] The subject\n 1 file changed", "x"); got != "Committed abc1234 The subject" {
		t.Errorf("committedText = %q", got)
	}
	if got := committedText("", "\nBody line\n"); got != "Committed Body line" {
		t.Errorf("committedText fallback = %q", got)
	}
}

func TestPushAutoSetupRemoteWithTwoRemotes(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, false)
	r.Git("remote", "add", "backup", filepath.Join(t.TempDir(), "backup.git"))
	r.Git("config", "push.autoSetupRemote", "true")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	if got := h.remotePicker().p.Selected(); got != "origin" {
		t.Fatalf("start item %q:\n%s", got, h.screen())
	}
	h.keys("<CR>")
	h.finishOps()
	if got := strings.TrimSpace(r.Git("rev-parse", "--abbrev-ref", "@{upstream}")); got != "origin/main" {
		t.Errorf("upstream %q", got)
	}
}

func TestPushAutoSetupRemoteUsesThePushDefault(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, false)
	bare := filepath.Join(t.TempDir(), "fork.git")
	r.Git("init", "-q", "--bare", "-b", "main", bare)
	r.Git("remote", "add", "fork", bare)
	r.Git("config", "push.autoSetupRemote", "true")
	r.Git("config", "remote.pushDefault", "fork")
	h := newHarness(t, r, 120, 36)
	h.keys("P")
	if got := h.remotePicker().p.Selected(); got != "fork" {
		t.Fatalf("start item %q:\n%s", got, h.screen())
	}
	h.keys("<CR>")
	h.finishOps()
	if got := strings.TrimSpace(r.Git("rev-parse", "--abbrev-ref", "@{upstream}")); got != "fork/main" {
		t.Errorf("upstream %q", got)
	}
}
