package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

const (
	onlyHere  = "No other branch or tag has the commits that are only here."
	localOnly = "g9t deletes the local tag only. A tag on a remote stays."
)

func commitsOn(r *testutil.Repo, prefix string, n int) {
	for i := 1; i <= n; i++ {
		r.Write(fmt.Sprintf("%s%d.txt", prefix, i), "x\n")
		r.Commit(fmt.Sprintf("%s work %d", prefix, i))
	}
}

// refRepo has main (the current branch), merged (same commit as main), fix-load (3 own commits) and one-off (1 own commit).
func refRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	r.Write("b.txt", "two\n")
	r.Commit("second")
	r.Git("branch", "merged")
	r.Git("checkout", "-q", "-b", "fix-load")
	commitsOn(r, "fix", 3)
	r.Git("checkout", "-q", "main")
	r.Git("checkout", "-q", "-b", "one-off")
	commitsOn(r, "one", 1)
	r.Git("checkout", "-q", "main")
	return r
}

func branchList(r *testutil.Repo) string {
	return strings.ReplaceAll(r.Git("branch", "--format=%(refname:short)"), "\n", " ")
}

func branchTable(t *testing.T, r *testutil.Repo, id string) *harness {
	t.Helper()
	return tableAt(t, r, "branches", 120, "refs/heads/"+id)
}

func TestBranchDeleteCursorRowWithCount(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	short, hash := shortOf(r, "fix-load"), rev(r, "fix-load")
	h := branchTable(t, r, "fix-load")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the branch?", []string{"fix-load " + short + " 3 commits only here", onlyHere}, "Cancel", "Delete")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted the branch fix-load (was " + short + ")")
	if got := branchList(r); got != "main merged one-off" {
		t.Errorf("branches: %s", got)
	}
	if h.top().name() != "branches" {
		t.Errorf("the top view is %s (one branch: no output view)", h.top().name())
	}
	if _, err := r.GitErr("cat-file", "-e", hash); err != nil {
		t.Errorf("git removed the objects: %v", err)
	}
	for _, row := range h.table().rows {
		if row.id == "refs/heads/fix-load" {
			t.Error("the row stays")
		}
	}
}

func TestBranchDeleteOneCommitText(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "one-off")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the branch?", []string{"one-off " + shortOf(r, "one-off") + " 1 commit only here", onlyHere}, "Cancel", "Delete")
}

func TestBranchDeleteMergedHasNoCountAndNoTail(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	short := shortOf(r, "merged")
	h := branchTable(t, r, "merged")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the branch?", []string{"merged " + short}, "Cancel", "Delete")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted the branch merged (was " + short + ")")
	if got := branchList(r); got != "fix-load main one-off" {
		t.Errorf("branches: %s", got)
	}
}

func TestBranchDeleteSelectionOfThree(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "one-off")
	h.keys("V", "j", "j")
	h.keys("<C-x>")
	h.wantDialogLines("Delete 3 branches?", []string{
		"one-off " + shortOf(r, "one-off") + " 1 commit only here",
		"fix-load " + shortOf(r, "fix-load") + " 3 commits only here",
		"merged " + shortOf(r, "merged"),
		onlyHere,
	}, "Cancel", "Delete")
	oneOff, fix := rev(r, "one-off"), rev(r, "fix-load")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted 3 branches")
	if got := branchList(r); got != "main" {
		t.Errorf("branches: %s", got)
	}
	if h.top().name() != "output" {
		t.Fatalf("the top view is %s, want the output view", h.top().name())
	}
	h.has("one-off "+oneOff, "fix-load "+fix, "To get a branch back: git branch <name> <hash>")
}

func TestBranchDeleteMergedOnlyHasNoOutputView(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	r.Git("branch", "merged2", "main")
	h := branchTable(t, r, "merged")
	h.keys("V", "j", "<C-x>", "y")
	h.finishOps()
	h.wantExactMessage("Deleted 2 branches")
	if h.top().name() != "branches" {
		t.Errorf("the top view is %s, want the table", h.top().name())
	}
}

func TestBranchDeleteCancel(t *testing.T) {
	t.Parallel()
	for _, k := range [][]string{{"n"}, {"<Esc>"}, {"<CR>"}} {
		t.Run(strings.Join(k, " "), func(t *testing.T) {
			t.Parallel()
			r := refRepo(t)
			h := branchTable(t, r, "merged")
			h.keys("<C-x>")
			h.keys(k...)
			h.wantIdle()
			if got := branchList(r); got != "fix-load main merged one-off" {
				t.Errorf("branches: %s", got)
			}
		})
	}
}

func TestBranchDeleteActionButtonWithEnter(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	h.keys("<C-x>", "<Tab>", "<CR>")
	h.finishOps()
	if got := branchList(r); got != "fix-load main one-off" {
		t.Errorf("branches: %s", got)
	}
}

func TestBranchDeleteRefusesTheCurrentBranch(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "main")
	h.keys("<C-x>")
	h.wantExactMessage("main is the current branch. g9t does not delete it.")
	h.wantIdle()
}

func TestBranchDeleteRefusesAWorktreeBranch(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	r.Git("worktree", "add", "-q", filepath.Join(t.TempDir(), "wt"), "merged")
	h := branchTable(t, r, "merged")
	h.keys("<C-x>")
	h.wantExactMessage("A worktree uses the branch merged. g9t does not delete it.")
	h.wantIdle()
}

func TestBranchDeleteRefusesThePseudoRows(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := tableAt(t, r, "branches", 120, "")
	h.keys("<C-x>")
	h.wantExactMessage("Unstaged changes is not a branch. g9t does not delete it.")
	h.keys("j", "<C-x>")
	h.wantExactMessage("Staged changes is not a branch. g9t does not delete it.")
	h.keys("V", "j", "j", "<C-x>")
	h.wantExactMessage("Staged changes is not a branch. g9t does not delete it.")
	h.wantIdle()
	if got := branchList(r); got != "fix-load main merged one-off" {
		t.Errorf("branches: %s", got)
	}
}

func TestBranchDeleteMovedBetweenDialogAndYes(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "one-off")
	h.keys("V", "j", "<C-x>")
	h.wantDialog("Delete 2 branches?")
	r.Git("branch", "-f", "fix-load", "main")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("The branches changed. Try again.")
	if got := branchList(r); got != "fix-load main merged one-off" {
		t.Errorf("a branch was deleted: %s", got)
	}
}

func TestBranchDeleteClearsBaseMarkOfDeletedRow(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	h.keys("b")
	if h.a.tables.mark.id != "refs/heads/merged" {
		t.Fatalf("mark %+v", h.a.tables.mark)
	}
	h.keys("<C-x>", "y")
	h.finishOps()
	if h.a.tables.mark.set() {
		t.Errorf("the mark stays: %+v", h.a.tables.mark)
	}
}

func TestBranchDeleteCursorKeepsItsIndex(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "one-off")
	before := h.cursorIndex()
	h.keys("<C-x>", "y")
	h.finishOps()
	if got := h.cursorIndex(); got != before {
		t.Errorf("cursor is on row %d, want %d", got, before)
	}
	if got := h.cursorID(); got != "refs/heads/fix-load" {
		t.Errorf("cursor is on %s", got)
	}
}

func TestBranchDeleteWhileACommitViewOfItOpens(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "merged")
	h.keys("<C-x>", "y")
	h.keys("c")
	h.finishOps()
	if got := branchList(r); got != "fix-load main one-off" {
		t.Errorf("branches: %s", got)
	}
	h.screen()
	h.keys("<Esc>")
	h.screen()
}

// remoteBranchRepo has main and topic on the remote origin, and a local branch topic with one own commit.
func remoteBranchRepo(t *testing.T) (*testutil.Repo, string) {
	t.Helper()
	r, bare := remoteRepo(t, true)
	r.Git("checkout", "-q", "-b", "topic")
	commitsOn(r, "topic", 1)
	r.Git("push", "-q", "-u", "origin", "topic")
	r.Git("checkout", "-q", "main")
	return r, bare
}

func bareBranches(r *testutil.Repo, bare string) string {
	return strings.ReplaceAll(r.Git("-C", bare, "branch", "--format=%(refname:short)"), "\n", " ")
}

func remoteTable(t *testing.T, r *testutil.Repo, name string) *harness {
	t.Helper()
	return tableAt(t, r, "branches", 120, "refs/remotes/origin/"+name)
}

func TestRemoteBranchDeleteWithTheLocalBranchKept(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	short := shortOf(r, "origin/topic")
	h := remoteTable(t, r, "topic")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the branch on the remote?", []string{
		"This deletes origin/topic on the remote origin.",
		"origin/topic " + short,
	}, "Cancel", "Delete")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted the branch origin/topic on the remote (was " + short + ")")
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
	if got := branchList(r); got != "main topic" {
		t.Errorf("local branches: %s", got)
	}
	for _, row := range h.table().rows {
		if row.id == "refs/remotes/origin/topic" {
			t.Error("the row stays")
		}
	}
}

func TestRemoteBranchDeleteOfALoneBranchShowsTheCount(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	r.Git("branch", "-D", "topic")
	short := shortOf(r, "origin/topic")
	h := remoteTable(t, r, "topic")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the branch on the remote?", []string{
		"This deletes origin/topic on the remote origin.",
		"origin/topic " + short + " 1 commit only here",
		onlyHere,
	}, "Cancel", "Delete")
	h.keys("y")
	h.finishOps()
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
}

func TestBranchDeleteLocalAndRemoteTogether(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 120, "refs/heads/topic")
	h.keys("V", "j")
	h.keys("<C-x>")
	short := shortOf(r, "topic")
	h.wantDialogLines("Delete 2 branches?", []string{
		"This deletes origin/topic on the remote origin.",
		"topic " + short + " 1 commit only here",
		"origin/topic " + short + " 1 commit only here",
		onlyHere,
	}, "Cancel", "Delete")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted 2 branches")
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
	if got := branchList(r); got != "main" {
		t.Errorf("local branches: %s", got)
	}
	if h.top().name() != "output" {
		t.Errorf("the top view is %s, want the output view", h.top().name())
	}
}

func TestRemoteBranchMovedOnTheRemoteAfterTheFetch(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 120, "refs/heads/topic")
	h.keys("V", "j", "<C-x>")
	h.wantDialog("Delete 2 branches?")
	otherPush(t, r, bare, "topic")
	h.keys("y")
	h.finishOps()
	if got := h.message(); !strings.HasPrefix(got, "Delete: ") || !strings.Contains(got, "stale info") {
		t.Errorf("message %q", got)
	}
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote has: %s", got)
	}
	if got := branchList(r); got != "main topic" {
		t.Errorf("a local branch was deleted: %s", got)
	}
	if h.top().name() != "output" {
		t.Fatalf("the top view is %s, want the output view", h.top().name())
	}
	const note = `When git reports "stale info", the branch changed on the remote. Fetch, then try again.`
	if view := h.top().(*textScreen); !strings.HasSuffix(strings.TrimSpace(view.content), note) {
		t.Errorf("the output view does not end with the note:\n%s", view.content)
	}
	if got, want := h.message(), "Delete: ! [rejected] (delete) -> topic (stale info)"; got != want {
		t.Errorf("message %q, want the rejection line %q", got, want)
	}
}

func TestOriginHeadHasNoRowInTheBranchTable(t *testing.T) {
	t.Parallel()
	r, _ := remoteBranchRepo(t)
	r.Git("remote", "set-head", "origin", "main")
	h := tableAt(t, r, "branches", 120, "")
	for _, row := range h.table().rows {
		if strings.Contains(row.id, "HEAD") {
			t.Errorf("the table shows the row %q", row.id)
		}
	}
}

// otherPush adds a commit to the branch on the remote from a second clone.
func otherPush(t *testing.T, r *testutil.Repo, bare, branch string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	r.Git("clone", "-q", bare, dir)
	r.Git("-C", dir, "checkout", "-q", branch)
	r.Git("-C", dir, "-c", "user.name=Other", "-c", "user.email=other@example.invalid", "-c", "commit.gpgsign=false",
		"commit", "-q", "--allow-empty", "-m", "moved on the remote")
	r.Git("-C", dir, "push", "-q", "origin", branch)
}

func TestRemoteBranchDeleteRefusesTheDefaultBranch(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	r.Git("remote", "set-head", "origin", "main")
	h := remoteTable(t, r, "main")
	h.keys("<C-x>")
	h.wantExactMessage("origin/main is the default branch of the remote. g9t does not delete it.")
	h.wantIdle()
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote has: %s", got)
	}
}

func TestRemoteBranchMovedBetweenDialogAndYes(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := remoteTable(t, r, "topic")
	h.keys("<C-x>")
	h.wantDialog("Delete the branch on the remote?")
	r.Git("update-ref", "refs/remotes/origin/topic", rev(r, "main"))
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("The branches changed. Try again.")
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote has: %s", got)
	}
}

func TestBranchDeleteMixedChangeStopsBeforeThePush(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	h := tableAt(t, r, "branches", 120, "refs/heads/topic")
	h.keys("V", "j", "<C-x>")
	h.wantDialog("Delete 2 branches?")
	r.Git("branch", "-f", "topic", "main")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("The branches changed. Try again.")
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote branch was deleted: %s", got)
	}
}

func TestBranchDeleteTwoRemoteBranchesOnOneRemote(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	r.Git("push", "-q", "origin", "main:extra")
	r.Git("fetch", "-q", "origin")
	r.Git("branch", "-D", "topic")
	h := remoteTable(t, r, "topic")
	h.keys("V", "j", "<C-x>")
	h.has("Delete 2 branches on the remote?", "This deletes 2 branches on the remote origin.")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted 2 branches")
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
}

func TestRemoteBranchDeleteRefusesARemoteWithNoURL(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	r.Git("config", "--unset", "remote.origin.url")
	h := remoteTable(t, r, "topic")
	h.keys("<C-x>")
	h.wantExactMessage("The remote origin has no URL. g9t does not delete a branch on it.")
	h.wantIdle()
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the remote has: %s", got)
	}
}

func TestRemoteBranchDeleteRefusesMoreThanOnePushURL(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	r.Git("config", "--add", "remote.origin.pushurl", bare)
	r.Git("config", "--add", "remote.origin.pushurl", bare)
	h := remoteTable(t, r, "topic")
	h.keys("<C-x>")
	h.wantExactMessage("The remote origin has more than one push URL. g9t does not delete a branch on it.")
	h.wantIdle()
}

func TestRemoteBranchDeleteShowsAndUsesThePushURL(t *testing.T) {
	t.Parallel()
	r, bare := remoteBranchRepo(t)
	second := filepath.Join(t.TempDir(), "a-long-directory-name-for-the-second-remote", "second.git")
	r.Git("init", "-q", "--bare", "-b", "main", second)
	r.Git("push", "-q", second, "topic")
	r.Git("config", "remote.origin.pushurl", second)
	h := remoteTable(t, r, "topic")
	h.keys("<C-x>")
	h.wantDialog("Delete the branch on the remote?")
	flat := strings.Join(strings.Fields(strings.Join(dialogRows(t, h), "")), "")
	if want := "ThepushURLoforiginis" + second + "."; !strings.Contains(flat, want) {
		t.Errorf("the dialog lacks the full push URL line %q:\n%s", want, h.screen())
	}
	h.keys("y")
	h.finishOps()
	if got := strings.ReplaceAll(r.Git("-C", second, "branch", "--format=%(refname:short)"), "\n", " "); got != "" {
		t.Errorf("the push URL remote has: %s", got)
	}
	if got := bareBranches(r, bare); got != "main topic" {
		t.Errorf("the fetch URL remote changed: %s", got)
	}
}

func TestDeleteStopClearsTheSelection(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("b", "V", "j", "<C-x>", "y")
	h.keys("<C-c>")
	h.wantDialog("Stop Drop?")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Drop: stopped")
	if h.table().tb.HasSelection() {
		t.Error("the selection stays after the stop")
	}
	if got := stashList(r); !strings.Contains(got, "entry 3") {
		t.Errorf("stash list:\n%s", got)
	}
}
