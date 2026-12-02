package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

func (h *harness) wantWarning(want string) {
	h.t.Helper()
	h.wantExactMessage(want)
	if h.a.msg.kind != chrome.Warning {
		h.t.Errorf("message kind %v, want a warning", h.a.msg.kind)
	}
	if h.top().name() == "output" {
		h.t.Error("a refusal opened the output view")
	}
}

func TestBranchPullKey(t *testing.T) {
	t.Parallel()
	r, bare := remoteRepo(t, true)
	theirs := otherCommit(t, r, bare, "theirs")
	h := tableAt(t, r, "branches", 120, "refs/heads/main")
	h.keys("p")
	h.finishOps()
	h.wantExactMessage("Pulled main")
	if got := rev(r, "HEAD"); got != theirs {
		t.Errorf("HEAD %s, want %s", got, theirs)
	}
}

func TestBranchPullWithoutUpstream(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "main")
	h.keys("p")
	h.finishOps()
	h.wantExactMessage("The branch has no upstream")
}

func TestBranchSwitchKey(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "fix-load")
	h.keys("s")
	h.finishOps()
	h.wantExactMessage("Switched to fix-load")
	if got := strings.TrimSpace(r.Git("branch", "--show-current")); got != "fix-load" {
		t.Errorf("current branch %q", got)
	}
}

func TestBranchSwitchToCurrentWarns(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "main")
	h.keys("s")
	h.finishOps()
	h.wantExactMessage("The branch is already the current branch.")
	h.wantIdle()
}

func TestBranchRebaseAsksThenRebases(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	r.Git("checkout", "-q", "one-off")
	h := branchTable(t, r, "main")
	h.keys("<C-r>")
	h.finishOps()
	h.wantDialogLines("Rebase one-off onto main?", nil, "Cancel", "Rebase")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Rebased one-off onto main")
	if _, err := r.GitErr("merge-base", "--is-ancestor", "main", "one-off"); err != nil {
		t.Errorf("main is not an ancestor of one-off: %v", err)
	}
}

func TestBranchRebaseConflictShowsOutput(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	r := refRepo(t)
	r.Write("c.txt", "main\n")
	r.Commit("main c")
	r.Git("checkout", "-q", "-b", "side", "HEAD~1")
	r.Write("c.txt", "side\n")
	r.Commit("side c")
	h := branchTable(t, r, "main")
	h.keys("<C-r>")
	h.finishOps()
	h.keys("y")
	h.finishOps()
	h.wantMessage("Rebase: ")
	if h.a.top().name() != "output" {
		t.Fatalf("no output view:\n%s", h.screen())
	}
	if !strings.Contains(h.screen(), "CONFLICT") {
		t.Errorf("no CONFLICT line:\n%s", h.screen())
	}
	if !rebaseStopped(r) {
		t.Error("the rebase is not stopped")
	}
}

func rebaseStopped(r *testutil.Repo) bool {
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(r.Dir, ".git", d)); err == nil {
			return true
		}
	}
	return false
}

func TestBranchRebaseCancelChangesNothing(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	r.Git("checkout", "-q", "one-off")
	before := rev(r, "one-off")
	h := branchTable(t, r, "main")
	h.keys("<C-r>")
	h.finishOps()
	h.wantDialogLines("Rebase one-off onto main?", nil, "Cancel", "Rebase")
	h.keys("n")
	h.finishOps()
	h.wantIdle()
	if got := rev(r, "one-off"); got != before {
		t.Errorf("one-off moved: %s, want %s", got, before)
	}
	if rebaseStopped(r) {
		t.Error("a rebase runs")
	}
}

func TestBranchSwitchFromRemoteRowCreatesTrackingBranch(t *testing.T) {
	t.Parallel()
	r, _ := remoteBranchRepo(t)
	h := remoteTable(t, r, "topic")
	h.keys("s")
	h.finishOps()
	h.wantExactMessage("Switched to topic")
	if got := strings.TrimSpace(r.Git("branch", "--show-current")); got != "topic" {
		t.Errorf("current branch %q", got)
	}
	if got := strings.TrimSpace(r.Git("rev-parse", "--abbrev-ref", "topic@{upstream}")); got != "origin/topic" {
		t.Errorf("upstream %q", got)
	}
}

func TestBranchOpsIgnoredInThePreviewTree(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"p", "s", "<C-r>"} {
		t.Run(k, func(t *testing.T) {
			t.Parallel()
			r := refRepo(t)
			r.Git("checkout", "-q", "one-off")
			before := rev(r, "HEAD")
			h := branchTable(t, r, "fix-load")
			h.keys("<Tab>", k)
			h.finishOps()
			h.wantIdle()
			if got := strings.TrimSpace(r.Git("branch", "--show-current")); got != "one-off" {
				t.Errorf("current branch %q", got)
			}
			if got := rev(r, "HEAD"); got != before {
				t.Errorf("HEAD moved to %s", got)
			}
		})
	}
}

func TestBranchRunTimeRefusalIsAWarning(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	r.Write("c.txt", "main\n")
	r.Commit("main c")
	r.Git("checkout", "-q", "-b", "side", "HEAD~1")
	r.Write("c.txt", "side\n")
	r.Commit("side c")
	h := branchTable(t, r, "main")
	h.keys("<C-r>")
	h.finishOps()
	h.wantDialogLines("Rebase side onto main?", nil, "Cancel", "Rebase")
	if _, err := r.GitErr("rebase", "main"); err == nil {
		t.Fatal("the rebase did not conflict")
	}
	h.keys("y")
	h.finishOps()
	h.wantWarning("A rebase or a merge is in progress")
}

func TestBranchSwitchInvalidRemoteRefWarns(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	r.Git("update-ref", "refs/remotes/foo/x", "HEAD")
	h := tableAt(t, r, "branches", 120, "refs/remotes/foo/x")
	h.keys("s")
	h.finishOps()
	h.wantWarning("refs/remotes/foo/x is not a valid branch.")
}

func TestBranchRebaseOntoCurrentWarns(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "main")
	h.keys("<C-r>")
	h.finishOps()
	h.wantExactMessage("g9t does not rebase a branch onto itself.")
	h.wantIdle()
}

func TestRefreshKeyIsCtrlL(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "main")
	r.Git("branch", "late")
	h.keys("<C-l>")
	h.finishOps()
	if !strings.Contains(h.screen(), "late") {
		t.Errorf("no refresh:\n%s", h.screen())
	}
}

func TestCtrlRDoesNotRefreshOutsideBranches(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	r.Write("xx.txt", "x\n")
	h.keys("<C-r>")
	if strings.Contains(h.screen(), "xx.txt") {
		t.Error("<C-r> refreshed the diff view")
	}
}
