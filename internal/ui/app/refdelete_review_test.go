package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

const (
	osc = "\x1b]0;PWNED\x07"
	c1  = "\u009b"
)

func wantNoControl(t *testing.T, h *harness, where string) {
	t.Helper()
	raw := h.raw()
	if strings.Contains(raw, "\x1b]") || strings.Contains(raw, "\x07") || strings.Contains(raw, c1) {
		t.Errorf("%s: a control sequence reaches the terminal", where)
	}
}

func outputContent(t *testing.T, h *harness) string {
	t.Helper()
	ts, ok := h.top().(*textScreen)
	if !ok {
		t.Fatalf("the top view is %s, want the output view:\n%s", h.top().name(), h.screen())
	}
	return ts.content
}

func TestDeleteDialogOpensWhenNoKeyCameBetween(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	h.run(h.heldKeys("<C-x>"))
	h.wantDialog("Delete the branch?")
}

func TestDeleteLateResultAfterTheDiffOpenedAndClosed(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	cmd := h.heldKeys("<C-x>")
	h.keys("<CR>")
	h.keys("<Esc>")
	h.run(cmd)
	if h.a.input != nil {
		t.Fatalf("a dialog opened late: %T", h.a.input)
	}
	h.wantExactMessage("Delete was cancelled: a key came before the confirmation.")
	h.keys("y")
	h.finishAllOps()
	if got := branchList(r); got != "fix-load main merged one-off" {
		t.Errorf("branches: %s", got)
	}
}

func TestDeleteResultAfterAMove(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 120, "")
	cmd := h.heldKeys("<C-x>")
	h.keys("j")
	h.run(cmd)
	h.wantIdle()
	h.wantExactMessage("Drop was cancelled: a key came before the confirmation.")
}

func TestDeleteResultAfterYankKey(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	cmd := h.heldKeys("<C-x>")
	h.keys("y")
	h.run(cmd)
	// The yank menu stays open and no dialog replaces it.
	if _, ok := h.a.input.(*confirmState); ok {
		t.Fatal("a dialog opened")
	}
	h.wantExactMessage("Delete was cancelled: a key came before the confirmation.")
	h.keys("<Esc>")
	h.finishAllOps()
	if got := branchList(r); got != "fix-load main merged one-off" {
		t.Errorf("branches: %s", got)
	}
}

func TestDeleteResultUnderTheHelpView(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	cmd := h.heldKeys("<C-x>")
	h.keys("?")
	h.run(cmd)
	h.wantExactMessage("Delete was cancelled: a key came before the confirmation.")
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

func TestDeleteResultForAViewThatIsNotOnTop(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	cmd := h.heldKeys("<C-x>")
	h.run(h.a.push(newTextScreen(h.a, "output", "other", "text")))
	h.run(cmd)
	h.wantExactMessage("Delete was cancelled: the view changed.")
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

func TestDeleteMessageUsesTheHashOfTheDialog(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	r.Git("config", "core.abbrev", "12")
	r.Git("tag", "light", "fix-load")
	r.Git("tag", "-a", "heavy", "-m", "heavy", "main")
	cases := []struct{ kind, row, ref, want string }{
		{"branches", "refs/heads/fix-load", "fix-load", "Deleted the branch fix-load (was %s)"},
		{"tags", "refs/tags/light", "light", "Deleted the tag light (was %s)"},
		{"tags", "refs/tags/heavy", "heavy", "Deleted the tag heavy (was %s)"},
	}
	for _, c := range cases {
		t.Run(c.ref, func(t *testing.T) {
			short := shortOf(r, c.ref)
			if len(short) != 12 {
				t.Fatalf("short hash %q", short)
			}
			h := tableAt(t, r, c.kind, 120, c.row)
			h.keys("<C-x>")
			if c.ref != "heavy" {
				h.has(short)
			}
			h.keys("y")
			h.finishOps()
			h.wantExactMessage(strings.Replace(c.want, "%s", short, 1))
		})
	}
}

func TestStashDropMessageNamesTheEntryAtTheTimeOfTheDrop(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("j", "<C-x>")
	h.wantDialog("stash@{1}")
	short := shortOf(r, "stash@{1}")
	r.Write("a.txt", "new\n")
	r.Git("stash", "push", "-q", "-m", "entry new")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Dropped stash@{2} (" + short + ")")
	if got := stashList(r); got != "stash@{0} On main: entry new\nstash@{1} On main: entry 3\nstash@{2} On main: entry 1" {
		t.Errorf("stash list:\n%s", got)
	}
}

func TestBranchDeleteOutputOfRemoteAndLocalHasTheRemoteRecoveryLine(t *testing.T) {
	t.Parallel()
	r, _ := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 140, "refs/heads/topic")
	h.keys("V", "j", "<C-x>", "y")
	h.finishOps()
	c := outputContent(t, h)
	for _, want := range []string{
		"To get a branch back: git branch <name> <hash>",
		"To get a branch back on the remote: git push <remote> <hash>:refs/heads/<branch>",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("the output view lacks %q:\n%s", want, c)
		}
	}
}

func TestRemoteBranchesOnlyHaveNoLocalRecoveryLine(t *testing.T) {
	t.Parallel()
	r, _ := remoteBranchRepo(t)
	r.Git("push", "-q", "origin", "main:extra")
	r.Git("branch", "-D", "topic")
	h := tableAt(t, r, "branches", 140, "refs/remotes/origin/topic")
	h.keys("V", "j", "<C-x>", "y")
	h.finishOps()
	c := outputContent(t, h)
	if strings.Contains(c, "git branch <name> <hash>") {
		t.Errorf("the output view has the local line:\n%s", c)
	}
	if !strings.Contains(c, "To get a branch back on the remote: git push <remote> <hash>:refs/heads/<branch>") {
		t.Errorf("the output view lacks the remote line:\n%s", c)
	}
}

func lockBranch(t *testing.T, r *testutil.Repo, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.Dir, ".git", "refs", "heads", name+".lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBranchDeletePushPassesAndTheLocalDeleteFails(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 140, "refs/heads/topic")
	h.keys("V", "j", "<C-x>")
	h.wantDialog("Delete 2 branches?")
	topic := rev(r, "origin/topic")
	lockBranch(t, r, "topic")
	h.keys("y")
	h.finishOps()
	if got := h.message(); !strings.HasPrefix(got, "Delete: ") {
		t.Errorf("message %q", got)
	}
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
	if got := branchList(r); got != "main topic" {
		t.Errorf("local branches: %s", got)
	}
	c := outputContent(t, h)
	if !strings.Contains(c, "Deleted before the failure:\norigin  topic  "+topic) {
		t.Errorf("the output view does not list the remote branch:\n%s", c)
	}
}

func TestBranchDeleteSecondRemoteFails(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	second := filepath.Join(t.TempDir(), "second.git")
	r.Git("init", "-q", "--bare", "-b", "main", second)
	r.Git("remote", "add", "upstream", second)
	r.Git("push", "-q", "upstream", "topic:topic2")
	h := tableAt(t, r, "branches", 140, "refs/remotes/origin/topic")
	h.keys("V", "j", "<C-x>")
	h.has("Delete 2 branches on the remote?", "This deletes 2 branches on the remotes origin, upstream.")
	r.Git("-C", second, "update-ref", "refs/heads/topic2", rev(r, "main"))
	topic := rev(r, "origin/topic")
	h.keys("y")
	h.finishOps()
	if got := h.message(); !strings.HasPrefix(got, "Delete: ") {
		t.Errorf("message %q", got)
	}
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the first remote has: %s", got)
	}
	if got := strings.TrimSpace(r.Git("-C", second, "branch", "--format=%(refname:short)")); got != "topic2" {
		t.Errorf("the second remote has: %q", got)
	}
	c := outputContent(t, h)
	if !strings.Contains(c, "Deleted before the failure:\norigin  topic  "+topic) {
		t.Errorf("the output view does not list the first remote branch:\n%s", c)
	}
}

func TestDeleteStopAfterThePushShowsTheRemoteDelete(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 140, "refs/heads/topic")
	h.keys("V", "j", "<C-x>")
	h.wantDialog("Delete 2 branches?")
	topic := rev(r, "origin/topic")
	lockBranch(t, r, "topic")
	h.keys("y")
	h.a.op.stopping = true
	h.finishOps()
	h.wantExactMessage("Delete: stopped")
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
	c := outputContent(t, h)
	if !strings.Contains(c, "Deleted before the stop:\norigin  topic  "+topic) {
		t.Errorf("the output view does not list the remote branch:\n%s", c)
	}
	if strings.Contains(c, "is not known") {
		t.Errorf("the push finished, but the view says that its result is not known:\n%s", c)
	}
}

// blockHook installs a hook that signals through the returned fifo that it started, and then blocks.
func blockHook(t *testing.T, r *testutil.Repo, name, guard string) string {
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
	body := "#!/bin/sh\n" + guard + "\ncat >/dev/null\necho go > \"" + sig + "\"\nread x < \"" + hold + "\"\n"
	if err := os.WriteFile(filepath.Join(hooks, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return sig
}

// stopWhenHookRuns stops the pending write action when the hook signals.
func stopWhenHookRuns(t *testing.T, h *harness, sig string) {
	t.Helper()
	ch := h.detachOp()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	h.a.op.stopping = true
	h.a.op.cancel()
	h.send(<-ch)
}

func TestDeleteStopDuringThePushSaysThatTheResultIsNotKnown(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 140, "refs/heads/topic")
	h.keys("V", "j", "<C-x>", "y")
	stopWhenHookRuns(t, h, blockHook(t, r, "pre-push", ""))
	h.wantExactMessage("Delete: stopped")
	c := outputContent(t, h)
	want := "The result of the push to origin is not known. Fetch to see the state of the remote."
	if !strings.Contains(c, want) {
		t.Errorf("the output view lacks %q:\n%s", want, c)
	}
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote has: %s", got)
	}
	if got := branchList(r); got != "main topic" {
		t.Errorf("local branches: %s", got)
	}
}

func TestDeleteStopBeforeThePushDoesNotSayThatTheResultIsNotKnown(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 140, "refs/heads/topic")
	h.keys("V", "j", "<C-x>", "y")
	h.a.op.stopping = true
	h.a.op.cancel()
	h.finishOps()
	h.wantExactMessage("Delete: stopped")
	if h.top().name() != "branches" {
		t.Errorf("the top view is %s", h.top().name())
	}
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote has: %s", got)
	}
}

func TestDeleteStopAfterGitDeletedTheBranchListsIt(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	h.keys("<C-x>")
	h.wantDialog("Delete the branch?")
	hash := rev(r, "merged")
	sig := blockHook(t, r, "reference-transaction", `[ "$1" = committed ] || exit 0`)
	h.keys("y")
	stopWhenHookRuns(t, h, sig)
	h.wantExactMessage("Delete: stopped")
	if got := outputContent(t, h); !strings.Contains(got, "Deleted before the stop:\nmerged  "+hash) {
		t.Errorf("the output view does not list the branch:\n%s", got)
	}
	if got := branchList(r); strings.Contains(got, "merged") {
		t.Errorf("local branches: %s", got)
	}
}

func TestDeleteStopWithNothingDeletedOpensNoView(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	h.keys("<C-x>", "y")
	h.a.op.stopping = true
	h.a.op.cancel()
	h.finishOps()
	h.wantExactMessage("Delete: stopped")
	if h.top().name() != "branches" {
		t.Errorf("the top view is %s", h.top().name())
	}
}

func TestDeleteControlSequencesDoNotReachTheScreen(t *testing.T) {
	t.Run("stash subject", func(t *testing.T) {
		t.Parallel()
		r := stashEntries(t, 2)
		r.Write("a.txt", "z\n")
		r.Git("stash", "push", "-q", "-m", "evil "+osc+c1+"31m")
		h := tableAt(t, r, "stash", 120, "")
		h.keys("V", "j", "<C-x>")
		wantNoControl(t, h, "dialog")
		h.keys("y")
		h.finishOps()
		wantNoControl(t, h, "result")
		if h.top().name() != "output" {
			t.Fatalf("the top view is %s", h.top().name())
		}
	})
	t.Run("branch name", func(t *testing.T) {
		t.Parallel()
		r := refRepo(t)
		name := "evil" + c1 + "31m"
		r.Git("branch", name, "fix-load")
		h := tableAt(t, r, "branches", 120, "refs/heads/"+name)
		h.keys("V", "j", "<C-x>")
		wantNoControl(t, h, "dialog")
		h.keys("y")
		h.finishOps()
		wantNoControl(t, h, "result")
		wantNoControl(t, h, "output view")
		h.keys("<Esc>")
		wantNoControl(t, h, "table")
	})
	t.Run("tag name", func(t *testing.T) {
		t.Parallel()
		r := tagRepo(t)
		name := "evil" + c1 + "31m"
		r.Git("tag", name, "v1")
		h := tableAt(t, r, "tags", 120, "refs/tags/"+name)
		h.keys("V", "j", "<C-x>")
		wantNoControl(t, h, "dialog")
		h.keys("y")
		h.finishOps()
		wantNoControl(t, h, "result")
	})
	t.Run("git error", func(t *testing.T) {
		t.Parallel()
		r, _ := remoteBranchRepo(t)
		hook := "#!/bin/sh\nprintf 'error: hook \\033]0;PWNED\\007 \\302\\233 failed\\n'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(r.Dir, ".git", "hooks", "pre-push"), []byte(hook), 0o755); err != nil {
			t.Fatal(err)
		}
		h := tableAt(t, r, "branches", 120, "refs/remotes/origin/topic")
		h.keys("<C-x>", "y")
		h.finishOps()
		if got := h.message(); !strings.HasPrefix(got, "Delete: ") {
			t.Errorf("message %q", got)
		}
		wantNoControl(t, h, "message row")
		outputContent(t, h)
		wantNoControl(t, h, "output view")
	})
}

const notKnownLine = "The result of the push to origin is not known. Fetch to see the state of the remote."

func remoteStopCheck() (deleteCheck, []deletedRef) {
	c := deleteCheck{kind: kindBranches, remote: []git.RemoteBranch{
		{Tracking: "refs/remotes/origin/x", Name: "origin/x", Remote: "origin", Ref: "refs/heads/x", Hash: "1"},
		{Tracking: "refs/remotes/origin/y", Name: "origin/y", Remote: "origin", Ref: "refs/heads/y", Hash: "2"},
		{Tracking: "refs/remotes/other/z", Name: "other/z", Remote: "other", Ref: "refs/heads/z", Hash: "3"},
	}}
	return c, deletedRemotes(c.remote)
}

func TestStopTextSaysNotKnownWhenOnlyPartOfTheRemoteIsDone(t *testing.T) {
	t.Parallel()
	c, all := remoteStopCheck()
	if got := c.stopText(all[:1], "origin"); !strings.Contains(got, notKnownLine) {
		t.Errorf("one of two branches is done, but the text is:\n%s", got)
	}
	if got := c.stopText(all[:2], "origin"); strings.Contains(got, "is not known") {
		t.Errorf("the whole remote is done, but the text is:\n%s", got)
	}
}

func TestStopTextAfterAnotherRemoteNamesNoInterruptedRemote(t *testing.T) {
	t.Parallel()
	c, all := remoteStopCheck()
	got := c.stopText(all[:2], "")
	if !strings.HasPrefix(got, "Deleted before the stop:\norigin  x  1\norigin  y  2") || strings.Contains(got, "is not known") {
		t.Errorf("text:\n%s", got)
	}
}

func TestDeleteStopShowsTheOutputOfGit(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 140, "refs/remotes/origin/topic")
	h.keys("<C-x>", "y")
	stopWhenHookRuns(t, h, blockHook(t, r, "pre-push", `printf '\033[31mhook says no\033[0m\n' >&2`))
	h.wantExactMessage("Delete: stopped")
	c := outputContent(t, h)
	i, j := strings.Index(c, notKnownLine), strings.Index(c, "hook says no")
	if i < 0 || j < i {
		t.Errorf("the output view must show the output of git after the line that says not known:\n%s", c)
	}
	if strings.Contains(c, "\x1b") {
		t.Errorf("the output view has a control sequence:\n%q", c)
	}
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote has: %s", got)
	}
}

func TestDeleteStopOutputOfGitWithNothingDeletedAndNoUnknownPush(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	h.keys("<C-x>", "y")
	stopWhenHookRuns(t, h, blockHook(t, r, "reference-transaction", `[ "$1" = prepared ] || exit 0
echo "ref hook says wait" >&2`))
	h.wantExactMessage("Delete: stopped")
	if c := outputContent(t, h); !strings.Contains(c, "ref hook says wait") || strings.Contains(c, "Deleted before") {
		t.Errorf("output view:\n%s", c)
	}
}

func TestDeleteStopInAtomicPushListsOnlyTheGoneBranchAndSaysNotKnown(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	r.Git("push", "-q", "origin", "topic:topic2")
	r.Git("fetch", "-q", "origin")
	h := tableAt(t, r, "branches", 140, "refs/remotes/origin/topic")
	h.keys("V", "j", "<C-x>")
	h.has("Delete 2 branches on the remote?")
	topic := rev(r, "origin/topic")
	h.keys("y")
	stopWhenHookRuns(t, h, blockHook(t, r, "reference-transaction", `[ "$1" = committed ] || exit 0`))
	h.wantExactMessage("Delete: stopped")
	c := outputContent(t, h)
	if !strings.Contains(c, "Deleted before the stop:\norigin  topic  "+topic+"\n") || strings.Contains(c, "origin  topic2  ") {
		t.Errorf("the output view must list only topic:\n%s", c)
	}
	if !strings.Contains(c, notKnownLine) {
		t.Errorf("the output view lacks the line that says not known:\n%s", c)
	}
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
}
