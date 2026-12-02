package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

const (
	removeAddHint = "To add a remote again: git remote add <name> <url>"
	removeLast    = "The repository at the URL does not change."
)

// removeRepo has the remotes fork (two URLs, one branch), origin (two branches, and the local branch topic that follows it) and up (no branch).
func removeRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git", "main", "topic")
	r.Git("branch", "topic")
	r.Git("config", "branch.topic.remote", "origin")
	r.Git("config", "branch.topic.merge", "refs/heads/topic")
	fakeRemote(r, "fork", "https://example.invalid/f.git", "main")
	r.Git("config", "--add", "remote.fork.url", "https://example.invalid/f2.git")
	fakeRemote(r, "up", "https://example.invalid/u.git")
	return r
}

// removeState is the part of the repository that a remove changes.
func removeState(r *testutil.Repo) string {
	cfg, _ := r.GitErr("config", "--get-regexp", `^(remote|branch)\.`)
	return cfg + "\n" + refsOf(r, "refs/remotes")
}

func removeAt(t *testing.T, r *testutil.Repo, row string) *harness {
	t.Helper()
	h := remotesAt(t, r, 120)
	if row != "" {
		h.keys("gg")
		for n := 0; h.remoteCursor() != row; n++ {
			if n > 20 {
				t.Fatalf("no row %q", row)
			}
			h.keys("j")
		}
	}
	return h
}

func TestRemoveDialogLines(t *testing.T) {
	cases := []struct {
		name  string
		row   string
		title string
		body  []string
	}{
		{"no branch", "up", "Remove the remote?", []string{
			"up https://example.invalid/u.git",
			removeLast,
		}},
		{"one branch and more than one URL", "fork", "Remove the remote?", []string{
			"fork https://example.invalid/f.git (+1)",
			"Git also removes 1 remote branch from this repository.",
			removeLast,
		}},
		{"two branches and a local branch, origin", "origin", "Remove the remote?", []string{
			"origin https://example.invalid/o.git",
			"Git also removes 2 remote branches from this repository.",
			"The local branch topic loses its upstream.",
			removeLast,
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := removeAt(t, removeRepo(t), c.row)
			h.keys("<C-x>")
			h.wantDialogLines(c.title, c.body, "Cancel", "Remove")
		})
	}
}

func TestRemoveDialogOfASelection(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	r.Git("branch", "other")
	r.Git("config", "branch.other.remote", "fork")
	r.Git("config", "branch.other.merge", "refs/heads/other")
	h := removeAt(t, r, "")
	h.keys("V", "j", "j", "<C-x>")
	h.wantDialogLines("Remove 3 remotes?", []string{
		"fork https://example.invalid/f.git (+1)",
		"origin https://example.invalid/o.git",
		"up https://example.invalid/u.git",
		"Git also removes 3 remote branches from this repository.",
		"2 local branches lose their upstream.",
		removeLast,
	}, "Cancel", "Remove")
}

func TestRemoveDialogListsFiveRemotesAtMost(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	for i := 1; i <= 7; i++ {
		fakeRemote(r, fmt.Sprintf("r%d", i), fmt.Sprintf("https://example.invalid/r%d.git", i))
	}
	h := removeAt(t, r, "")
	h.keys("V", "G", "<C-x>")
	h.wantDialogLines("Remove 7 remotes?", []string{
		"r1 https://example.invalid/r1.git",
		"r2 https://example.invalid/r2.git",
		"r3 https://example.invalid/r3.git",
		"r4 https://example.invalid/r4.git",
		"r5 https://example.invalid/r5.git",
		"and 2 more",
		removeLast,
	}, "Cancel", "Remove")
}

func TestRemoveDialogOfARemoteWithNoURL(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "zero", "")
	h := removeAt(t, r, "")
	h.keys("<C-x>")
	h.wantDialogLines("Remove the remote?", []string{"zero", removeLast}, "Cancel", "Remove")
}

func TestRemoveCancel(t *testing.T) {
	for _, k := range [][]string{{"n"}, {"<Esc>"}, {"<CR>"}, {"<Tab>", "<Tab>", "<CR>"}} {
		t.Run(strings.Join(k, " "), func(t *testing.T) {
			t.Parallel()
			r := removeRepo(t)
			before := removeState(r)
			h := removeAt(t, r, "origin")
			h.keys("<C-x>")
			h.wantDialog("Remove the remote?")
			h.keys(k...)
			h.wantIdle()
			if got := removeState(r); got != before {
				t.Errorf("the repository changed:\n%s\nbefore:\n%s", got, before)
			}
			if got := remoteNames(r); got != "fork origin up" {
				t.Errorf("remotes: %s", got)
			}
		})
	}
}

func TestRemoveOneRemoteWithYes(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "up")
	h.seedClients()
	h.keys("<C-x>", "y")
	if got := h.a.opProgress(); got != "Remove..." {
		t.Errorf("progress %q", got)
	}
	h.finishAllOps()
	h.wantExactMessage("Removed the remote up (was https://example.invalid/u.git)")
	if got := remoteNames(r); got != "fork origin" {
		t.Errorf("remotes: %s", got)
	}
	if h.top().name() != "remotes" {
		t.Errorf("the top view is %s, want the table: one URL gives no output view", h.top().name())
	}
	if got := h.remoteRowIDs(); strings.Join(got, " ") != "fork origin" {
		t.Errorf("rows %v", got)
	}
	if h.hasClients() {
		t.Error("the program keeps the forge that it found")
	}
	if got := h.a.viewPath(); got != "remotes(2)" {
		t.Errorf("view path %q", got)
	}
}

func TestRemoveWithEnterOnTheActionButton(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "up")
	h.keys("<C-x>", "<Tab>", "<CR>")
	h.finishAllOps()
	h.wantExactMessage("Removed the remote up (was https://example.invalid/u.git)")
}

func TestRemoveOfOriginHasNoAddedLine(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "origin")
	h.keys("<C-x>")
	got := h.dialogTexts()
	for _, l := range got {
		if strings.Contains(strings.ToLower(l), "origin") && !strings.HasPrefix(l, "origin ") {
			t.Errorf("the dialog has a special line for origin: %q", l)
		}
	}
	want := "Remove the remote? esc origin https://example.invalid/o.git Git also removes 2 remote branches from this repository. " +
		"The local branch topic loses its upstream. " + removeLast + " Cancel Remove"
	if strings.Join(got, " ") != want {
		t.Errorf("dialog %q, want %q", strings.Join(got, " "), want)
	}
	h.keys("y")
	h.finishAllOps()
	h.wantExactMessage("Removed the remote origin (was https://example.invalid/o.git)")
	if got := refsOf(r, "refs/remotes/origin"); got != "" {
		t.Errorf("the remote branches stay: %s", got)
	}
	if out, err := r.GitErr("config", "branch.topic.remote"); err == nil {
		t.Errorf("the local branch keeps its remote: %q", out)
	}
	if h.top().name() != "remotes" {
		t.Errorf("the top view is %s", h.top().name())
	}
}

func TestRemoveOfARemoteWithTwoURLsOpensTheOutputView(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "fork")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	h.wantExactMessage("Removed the remote fork (was https://example.invalid/f.git)")
	want := "Removed:\nfork  https://example.invalid/f.git\nfork  https://example.invalid/f2.git\n\n" + removeAddHint
	if got := outputContent(t, h); got != want {
		t.Errorf("output view:\n%s\nwant:\n%s", got, want)
	}
	h.keys("<Esc>")
	if h.top().name() != "remotes" {
		t.Errorf("<Esc> gave %s", h.top().name())
	}
}

func TestRemoveOfARemoteWithAPushURLOpensTheOutputView(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	r.Git("remote", "set-url", "--push", "up", "ssh://git@example.invalid/u-push.git")
	h := removeAt(t, r, "up")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	h.wantExactMessage("Removed the remote up (was https://example.invalid/u.git)")
	want := "Removed:\nup  https://example.invalid/u.git\nup  push  ssh://git@example.invalid/u-push.git\n\n" + removeAddHint
	if got := outputContent(t, h); got != want {
		t.Errorf("output view:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemoveOfTwoRemotes(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "")
	h.seedClients()
	h.keys("V", "j", "<C-x>", "y")
	h.finishAllOps()
	h.wantExactMessage("Removed 2 remotes")
	if got := remoteNames(r); got != "up" {
		t.Errorf("remotes: %s", got)
	}
	want := "Removed:\nfork  https://example.invalid/f.git\nfork  https://example.invalid/f2.git\norigin  https://example.invalid/o.git\n\n" + removeAddHint
	if got := outputContent(t, h); got != want {
		t.Errorf("output view:\n%s\nwant:\n%s", got, want)
	}
	h.keys("<Esc>")
	s := h.remotes()
	if s.tb.HasSelection() || strings.Join(h.remoteRowIDs(), " ") != "up" {
		t.Errorf("selection %v, rows %v", s.tb.HasSelection(), h.remoteRowIDs())
	}
	if h.hasClients() {
		t.Error("the program keeps the forge that it found")
	}
}

func TestRemoveOfARemoteWithNoURL(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "zero", "")
	h := removeAt(t, r, "")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	h.wantExactMessage("Removed the remote zero")
	if h.top().name() != "remotes" || remoteNames(r) != "" {
		t.Errorf("top %s, remotes %q", h.top().name(), remoteNames(r))
	}
}

func TestRemoveTwoRemotesWithNoURLNamesBoth(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "za", "")
	fakeRemote(r, "zb", "")
	h := removeAt(t, r, "")
	h.keys("V", "j", "<C-x>", "y")
	h.finishAllOps()
	h.wantExactMessage("Removed 2 remotes")
	if got := outputContent(t, h); got != "Removed:\nza\nzb\n\n"+removeAddHint {
		t.Errorf("output view:\n%s", got)
	}
}

func TestRemoveWithAFilterRemovesTheVisibleRow(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "")
	h.keys("/")
	h.typeText("u.git")
	h.keys("<CR>")
	h.keys("<C-x>")
	h.wantDialogLines("Remove the remote?", []string{"up https://example.invalid/u.git", removeLast}, "Cancel", "Remove")
	h.keys("y")
	h.finishAllOps()
	if got := remoteNames(r); got != "fork origin" {
		t.Errorf("remotes: %s", got)
	}
}

func TestRemoveCursorKeepsItsIndex(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "origin")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	if got := h.remoteCursor(); got != "up" {
		t.Errorf("the cursor is on %q, want up", got)
	}
}

func TestRemoveRefusesAtOnce(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	before := removeState(r)
	h := removeAt(t, r, "up")
	h.startOp(okOp("Push"))
	h.keys("<C-x>")
	h.wantExactMessage("A git command runs")
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
	h.finishAllOps()
	h.keys("gg", "/")
	h.typeText("nothing-matches")
	h.keys("<CR>")
	h.keys("<C-x>")
	h.wantExactMessage("No remote under the cursor")
	h.wantIdle()
	if removeState(r) != before {
		t.Error("the repository changed")
	}
}

func TestRemoveCancelTexts(t *testing.T) {
	t.Parallel()
	t.Run("a key came before", func(t *testing.T) {
		t.Parallel()
		h := removeAt(t, removeRepo(t), "up")
		cmd := h.heldKeys("<C-x>")
		h.keys("j")
		h.run(cmd)
		h.wantExactMessage("Remove was cancelled: a key came before the confirmation.")
		if h.a.input != nil {
			t.Errorf("input %T", h.a.input)
		}
	})
	t.Run("the view changed", func(t *testing.T) {
		t.Parallel()
		h := removeAt(t, removeRepo(t), "up")
		cmd := h.heldKeys("<C-x>")
		h.run(h.a.push(newTextScreen(h.a, "output", "other", "text")))
		h.run(cmd)
		h.wantExactMessage("Remove was cancelled: the view changed.")
		if h.a.input != nil {
			t.Errorf("input %T", h.a.input)
		}
	})
	t.Run("another input was open", func(t *testing.T) {
		t.Parallel()
		h := removeAt(t, removeRepo(t), "up")
		cmd := h.heldKeys("<C-x>")
		h.run(h.a.openGitPrompt())
		h.run(cmd)
		if _, ok := h.a.input.(*promptState); !ok {
			t.Errorf("input %T", h.a.input)
		}
		h.wantExactMessage("Remove was cancelled: another input was open.")
	})
}

func TestRemoveDialogOpensWhenNoKeyCameBetween(t *testing.T) {
	t.Parallel()
	h := removeAt(t, removeRepo(t), "up")
	h.run(h.heldKeys("<C-x>"))
	h.wantDialog("Remove the remote?")
}

func TestRemoveGraceTimeOfTheDialogIsTheGeneralOne(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h, clock := graceHarness(t, r)
	h.command("remotes")
	h.run(h.hold(keyMsg("<C-x>")))
	cs, ok := h.a.input.(*confirmState)
	if !ok {
		t.Fatalf("input = %T", h.a.input)
	}
	h.keysAtOnce("<Tab>", "<CR>")
	if h.a.input != inputState(cs) {
		t.Fatalf("a key in the grace time changed the input: %T", h.a.input)
	}
	h.noOp()
	*clock = clock.Add(dialogGrace)
	h.keysAtOnce("<Tab>", "<CR>")
	if h.a.input != nil || (len(h.ops) == 0 && !h.opBusy()) {
		t.Errorf("after the grace: input %T, ops %d", h.a.input, len(h.ops))
	}
}

func TestRemoveWhenTheRemoteChangedBeforeYes(t *testing.T) {
	changes := map[string]func(r *testutil.Repo){
		"URL":          func(r *testutil.Repo) { r.Git("remote", "set-url", "up", "https://example.invalid/changed.git") },
		"push URL":     func(r *testutil.Repo) { r.Git("remote", "set-url", "--push", "up", "https://example.invalid/push.git") },
		"fetch rule":   func(r *testutil.Repo) { r.Git("config", "--add", "remote.up.fetch", "+refs/tags/*:refs/tags/*") },
		"remote gone":  func(r *testutil.Repo) { r.Git("remote", "remove", "up") },
		"count":        func(r *testutil.Repo) { r.Git("update-ref", "refs/remotes/up/new", "HEAD") },
		"local branch": func(r *testutil.Repo) { r.Git("config", "branch.topic.remote", "up") },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := removeRepo(t)
			h := removeAt(t, r, "up")
			h.seedClients()
			h.keys("<C-x>")
			h.wantDialog("Remove the remote?")
			change(r)
			before := removeState(r)
			h.keys("y")
			h.finishAllOps()
			h.wantExactMessage("The remotes changed. Try again.")
			if got := removeState(r); got != before {
				t.Errorf("the run changed the repository:\n%s\nbefore:\n%s", got, before)
			}
			if h.top().name() != "remotes" {
				t.Errorf("a refusal opened the view %s", h.top().name())
			}
			if h.hasClients() {
				t.Error("the run was reached, but the program keeps the forge that it found")
			}
		})
	}
}

func TestRemoveWhenTheRemoteChangedBeforeTheCheck(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "up")
	r.Git("remote", "set-url", "up", "https://example.invalid/changed.git")
	h.keys("<C-x>")
	h.wantExactMessage("The remotes changed. Try again.")
	h.wantIdle()
}

func TestRemoveWhenTheSecretOfTheURLChanged(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "up", "https://user:one@example.invalid/u.git")
	h := removeAt(t, r, "up")
	h.keys("<C-x>")
	h.wantDialog("Remove the remote?")
	r.Git("remote", "set-url", "up", "https://user:two@example.invalid/u.git")
	h.keys("y")
	h.finishAllOps()
	h.wantExactMessage("The remotes changed. Try again.")
	if got := remoteNames(r); got != "up" {
		t.Errorf("remotes: %s", got)
	}
}

func TestRemoveClearsTheMarkOfARemoteBranchOfTheRemovedRemote(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := newTableHarness(t, r, 120, 40)
	h.command("branches")
	h.moveTo("refs/remotes/origin/topic")
	h.keys("b")
	if !h.a.tables.mark.set() {
		t.Fatal("no mark")
	}
	h.command("remotes")
	h.keys("gg", "j")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	if h.a.tables.mark.set() {
		t.Errorf("the mark stays: %+v", h.a.tables.mark)
	}
}

func TestRemoveKeepsTheMarkOfAnotherRemote(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := newTableHarness(t, r, 120, 40)
	h.command("branches")
	h.moveTo("refs/remotes/fork/main")
	h.keys("b")
	h.command("remotes")
	h.keys("gg", "j")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	if got := h.a.tables.mark.ref; got != "refs/remotes/fork/main" {
		t.Errorf("the mark is %+v", h.a.tables.mark)
	}
}

func TestRemoveRefreshesTheUpstreamOfTheCurrentBranch(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	h := remotesAt(t, r, 120)
	h.settle()
	if h.a.upstream.name != "origin/main" {
		t.Fatalf("upstream %q", h.a.upstream.name)
	}
	h.keys("<C-x>", "y")
	h.finishAllOps()
	if h.a.upstream.name != "" || h.a.upstream.remote != "" {
		t.Errorf("the upstream stays: %+v", h.a.upstream)
	}
}

func TestRemoveControlSequencesDoNotReachTheScreen(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "up", "https://example.invalid/\x1b]0;title\x07u\x1b[31m.git")
	h := removeAt(t, r, "up")
	wantNoControl(t, h, "the table")
	h.keys("<C-x>")
	wantNoControl(t, h, "the dialog")
	h.keys("y")
	h.finishAllOps()
	wantNoControl(t, h, "the message")
	if strings.ContainsAny(h.message(), "\x1b\x07") {
		t.Errorf("message %q", h.message())
	}
}

func TestRemoveTheLastRemoteLeavesNoRow(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "only", "https://example.invalid/o.git")
	h := removeAt(t, r, "")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	h.has("No remotes")
	h.keys("<C-x>")
	h.wantExactMessage("No remote under the cursor")
}

// holdRemoteHook installs a reference-transaction hook that blocks when the transaction touches the remote.
func holdRemoteHook(t *testing.T, r *testutil.Repo, remote string) string {
	t.Helper()
	dir := t.TempDir()
	sig, hold := filepath.Join(dir, "sig"), filepath.Join(dir, "hold")
	for _, p := range []string{sig, hold} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hooks := filepath.Join(r.Dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/sh\n[ \"$1\" = prepared ] || exit 0\n[ -e \"" + filepath.Join(dir, "done") + "\" ] && exit 0\ninput=$(cat)\ncase \"$input\" in\n*refs/remotes/" + remote +
		"/*) touch \"" + filepath.Join(dir, "done") + "\"; echo go > \"" + sig + "\"; read x < \"" + hold + "\";;\nesac\n"
	if err := os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return sig
}

func TestRemoveStopBeforeAnyRemoteIsGone(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "origin")
	h.keys("<C-x>", "y")
	h.seedClients()
	stopWhenHookRuns(t, h, holdRemoteHook(t, r, "origin"))
	h.wantExactMessage("Remove: stopped")
	if got := remoteNames(r); got != "fork origin up" {
		t.Errorf("remotes: %s", got)
	}
	want := "The remove of origin was stopped.\n" + failedNote
	if got := outputContent(t, h); got != want {
		t.Errorf("output view:\n%s\nwant:\n%s", got, want)
	}
	if h.a.stack[0].scr.(*remotesScreen).tb.HasSelection() {
		t.Error("selection")
	}
	if h.hasClients() {
		t.Error("the run was reached, but the program keeps the forge that it found")
	}
}

func TestRemoveStopAfterOneRemoteIsGone(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "")
	h.keys("V", "j", "<C-x>", "y")
	h.seedClients()
	stopWhenHookRuns(t, h, holdRemoteHook(t, r, "origin"))
	h.wantExactMessage("Remove: stopped")
	got := outputContent(t, h)
	if !strings.HasPrefix(got, "Removed before the stop:\nfork  https://example.invalid/f.git\nfork  https://example.invalid/f2.git\n") ||
		!strings.Contains(got, removeAddHint) {
		t.Errorf("output view:\n%s", got)
	}
	if strings.Contains(remoteNames(r), "fork") {
		t.Errorf("fork stays: %s", remoteNames(r))
	}
	if !strings.HasSuffix(got, "\n\nThe remove of origin was stopped.\n"+failedNote) {
		t.Errorf("the view does not end with the lines of the stopped remote:\n%s", got)
	}
	if h.hasClients() {
		t.Error("the program keeps the forge that it found")
	}
	h.keys("<Esc>")
	if h.remotes().tb.HasSelection() || strings.Contains(strings.Join(h.remoteRowIDs(), " "), "fork") {
		t.Errorf("rows %v", h.remoteRowIDs())
	}
}

func TestRemoveFailureAfterOneRemoteIsGone(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	if err := os.WriteFile(filepath.Join(r.Dir, ".git", "refs", "remotes", "origin", "topic.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := removeAt(t, r, "")
	h.seedClients()
	h.keys("V", "j", "<C-x>", "y")
	h.finishAllOps()
	if got := h.message(); !strings.HasPrefix(got, "Remove: ") {
		t.Errorf("message %q", got)
	}
	got := outputContent(t, h)
	if !strings.HasPrefix(got, "Removed before the failure:\nfork  https://example.invalid/f.git\nfork  https://example.invalid/f2.git") {
		t.Errorf("output view:\n%s", got)
	}
	if !strings.Contains(got, "topic") {
		t.Errorf("the output view lacks the output of git:\n%s", got)
	}
	if strings.Contains(remoteNames(r), "fork") {
		t.Errorf("fork stays: %s", remoteNames(r))
	}
	if h.hasClients() {
		t.Error("the program keeps the forge that it found")
	}
}

func TestRemoveFailureWithNothingRemovedForgetsTheForge(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	if err := os.WriteFile(filepath.Join(r.Dir, ".git", "config.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := removeAt(t, r, "up")
	h.seedClients()
	h.keys("<C-x>", "y")
	h.finishAllOps()
	if got := h.message(); !strings.HasPrefix(got, "Remove: ") {
		t.Errorf("message %q", got)
	}
	if h.hasClients() {
		t.Error("the run was reached, but the program keeps the forge that it found")
	}
	if h.a.stack[0].scr.(*remotesScreen).tb.HasSelection() {
		t.Error("selection")
	}
}

func TestRemoveOfOriginThenPR(t *testing.T) {
	t.Parallel()
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 30)
	h.command("pr")
	if !h.hasClients() {
		t.Fatal("the table did not keep the forge")
	}
	h.command("remotes")
	h.keys("<C-x>", "y")
	h.finishAllOps()
	if h.hasClients() {
		t.Fatal("the program keeps the forge that it found")
	}
	h.command("pr")
	h.settle()
	t.Logf("message %q\n%s", h.message(), h.screen())
	got := h.message()
	if got != "No remote named origin" {
		t.Errorf("message after :pr %q", got)
	}
	if h.top().name() != "pr" {
		t.Errorf("top view %s", h.top().name())
	}
}

func TestRemoveStopQuestion(t *testing.T) {
	t.Parallel()
	h := removeAt(t, removeRepo(t), "up")
	h.keys("<C-x>", "y")
	h.keys("<C-c>")
	h.wantDialog("Stop Remove?")
}

func TestFetchRefusesANameThatGitDoesNotTake(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	r.Git("config", "remote.a b.url", "https://example.invalid/x.git")
	fakeRemote(r, "zz", "https://example.invalid/z.git")
	if !strings.Contains(r.Git("remote"), "a b") {
		t.Fatal("git does not list the remote with a space")
	}
	h := remotesAt(t, r, 120)
	depth := len(h.a.stack)
	for _, keys := range [][]string{{"f"}, {"V", "j", "f"}} {
		h.keys("gg")
		h.keys(keys...)
		h.wantExactMessage(`The remote name "a b" is not valid. g9t does not fetch it.`)
		h.noOp()
		if h.top().name() != "remotes" || len(h.a.stack) != depth || h.a.input != nil {
			t.Errorf("the refusal changed the view: top %s", h.top().name())
		}
		h.keys("<Esc>")
	}
	h.keys("gg", "<C-x>")
	h.wantExactMessage(`The remote name "a b" is not valid. g9t does not remove it.`)
	h.wantIdle()
}

func TestFetchRefusalsAreWarningsOfTheOperation(t *testing.T) {
	t.Parallel()
	for _, err := range []error{git.ErrNoRemoteSelected, &git.BadFetchRemoteNameError{Name: "a b"}} {
		if got := refusalOf(err); got != err.Error() {
			t.Errorf("refusalOf(%v) = %q", err, got)
		}
		if got := refusalOf(fmt.Errorf("wrapped: %w", err)); got == "" {
			t.Errorf("a wrapped %v is not a refusal", err)
		}
	}
}

func TestRemoveRefusesARemoteWithAPartOutsideTheRepositoryFile(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	extra := filepath.Join(r.Dir, ".git", "extra.cfg")
	if err := os.WriteFile(extra, []byte("[remote \"inc\"]\n\turl = https://example.invalid/i.git\n\tfetch = +refs/heads/*:refs/remotes/inc/*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.Git("config", "include.path", "extra.cfg")
	before := removeState(r)
	h := removeAt(t, r, "inc")
	h.seedClients()
	h.keys("<C-x>")
	h.wantExactMessage("A part of the remote inc is not in the configuration file of the repository. g9t does not remove it.")
	h.wantIdle()
	if removeState(r) != before || !h.hasClients() {
		t.Error("a refusal changed something")
	}
	h.keys("V", "G", "<C-x>")
	h.wantExactMessage("A part of the remote inc is not in the configuration file of the repository. g9t does not remove it.")
	h.wantIdle()
}

const (
	failedLine = "The remove of origin failed."
	failedNote = "Git can already have removed its remote branches and the upstream of local branches. Fetch to get the remote branches back."
)

func lockOriginRef(t *testing.T, r *testutil.Repo) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.Dir, ".git", "refs", "remotes", "origin", "topic.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveFailureOfTheFirstRemoveViewEndsWithTheTwoLines(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	lockOriginRef(t, r)
	h := removeAt(t, r, "origin")
	h.seedClients()
	h.keys("<C-x>", "y")
	h.finishAllOps()
	got := outputContent(t, h)
	t.Logf("output view:\n%s", got)
	if !strings.HasSuffix(got, "\n"+failedLine+"\n"+failedNote) {
		t.Errorf("the view does not end with the two lines:\n%s", got)
	}
	if !strings.HasPrefix(h.message(), "Remove: ") {
		t.Errorf("message %q", h.message())
	}
	gone := !strings.Contains(remoteNames(r), "origin")
	if strings.HasPrefix(got, removedBefore) != gone {
		t.Errorf("the view and git disagree about origin (gone %v):\n%s", gone, got)
	}
	if gone && !strings.Contains(got, removeAddHint) {
		t.Errorf("the list of removed remotes lacks the line to add a remote again:\n%s", got)
	}
	if h.hasClients() {
		t.Errorf("gone %v, but the program keeps the forge that it found", gone)
	}
}

func TestRemoveFailureAfterOneGoodRemoveViewText(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	lockOriginRef(t, r)
	h := removeAt(t, r, "")
	h.keys("V", "j", "<C-x>", "y")
	h.finishAllOps()
	got := outputContent(t, h)
	t.Logf("output view:\n%s", got)
	head := "Removed before the failure:\nfork  https://example.invalid/f.git\nfork  https://example.invalid/f2.git\n\n" + removeAddHint + "\n\n"
	if !strings.HasPrefix(got, head) || !strings.HasSuffix(got, "\n\n"+failedLine+"\n"+failedNote) {
		t.Errorf("output view:\n%s", got)
	}
}

func TestRemoveStopViewHasNoFailureLines(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	h := removeAt(t, r, "")
	h.keys("V", "j", "<C-x>", "y")
	stopWhenHookRuns(t, h, holdRemoteHook(t, r, "origin"))
	got := outputContent(t, h)
	if strings.Contains(got, "failed.") || strings.Contains(got, "Removed before the failure") {
		t.Errorf("a stop shows the lines of a failure:\n%s", got)
	}
	if !strings.Contains(got, "The remove of origin was stopped.\n"+failedNote) {
		t.Errorf("a stop lacks the lines of the stopped remote:\n%s", got)
	}
}

func TestRemoveChangeAfterOneGoodRemoveIsAFailure(t *testing.T) {
	t.Parallel()
	r := removeRepo(t)
	sig := holdRemoteHook(t, r, "fork")
	h := removeAt(t, r, "")
	h.seedClients()
	h.keys("V", "j", "j", "<C-x>", "y")
	ch := h.detachOp()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	r.Git("remote", "set-url", "origin", "https://example.invalid/changed.git")
	if err := os.WriteFile(filepath.Join(filepath.Dir(sig), "hold"), []byte("go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.send(<-ch)
	got := outputContent(t, h)
	t.Logf("output view:\n%s", got)
	want := "Removed before the failure:\nfork  https://example.invalid/f.git\nfork  https://example.invalid/f2.git\n\n" + removeAddHint +
		"\nThe remotes changed. Try again."
	if got != want {
		t.Errorf("output view:\n%s\nwant:\n%s", got, want)
	}
	if h.message() != "Remove: The remotes changed. Try again." {
		t.Errorf("message %q", h.message())
	}
	if h.hasClients() {
		t.Error("the program keeps the forge that it found")
	}
	if got := remoteNames(r); got != "origin up" {
		t.Errorf("remotes: %s", got)
	}
	h.keys("<Esc>")
	if strings.Join(h.remoteRowIDs(), " ") != "origin up" || h.remotes().tb.HasSelection() {
		t.Errorf("rows %v", h.remoteRowIDs())
	}
}

func TestRemoveRemoteStillThereTexts(t *testing.T) {
	t.Parallel()
	err := &git.RemoteRemoveError{Name: "up", Err: git.ErrRemoteStillThere}
	done := []git.RemoteItem{{RemoteInfo: git.RemoteInfo{Name: "fork", URLs: []string{"https://example.invalid/f.git"}}}}
	view := removeFailureText(done, "", err)
	want := "Removed before the failure:\nfork  https://example.invalid/f.git\n\n" + removeAddHint + "\n\n" +
		git.ErrRemoteStillThere.Error() + "\n\nThe remove of up failed.\n" + failedNote
	if view != want {
		t.Errorf("view:\n%s\nwant:\n%s", view, want)
	}
	f := prepareFailure(op{summary: removeSummary}, view, err)
	if f.summary != "The remote up is still there." {
		t.Errorf("summary %q", f.summary)
	}
	if f.view != view {
		t.Errorf("the failure view changes the text:\n%s", f.view)
	}
	if refusalOf(err) != "" || errors.Is(err, context.Canceled) {
		t.Error("the error must be a failure")
	}
}
