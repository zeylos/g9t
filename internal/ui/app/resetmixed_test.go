package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResetMixedDialogAndRun(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	h := historyHarness(t, r)
	h.legendHas("<C-x> reset --mixed")
	h.keys("j", "<C-x>")
	h.has("Reset 2 commits?", "Branch: main", "commit 3", "commit 2", "The changes go to the unstaged changes.")
	h.hasNot("upstream", "will mix", "no commit")
	h.keys("y")
	h.finishOps()
	want := r.Git("rev-parse", "--short", "HEAD")
	h.wantExactMessage("Reset main to " + want)
	if got := r.Git("log", "--format=%s"); got != "commit 1\ncommit 0" {
		t.Errorf("log is %q", got)
	}
	if got := r.Git("diff", "--cached", "--name-only"); got != "" {
		t.Errorf("index has %q", got)
	}
	if got := h.cursorIndex(); got != 0 {
		t.Errorf("cursor is on row %d", got)
	}
}

func TestResetMixedOneCommitDirtyUpstream(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Write("f0.txt", "dirty\n")
	h := historyHarness(t, r)
	h.keys("<C-x>")
	h.has("Reset 1 commit?", "Some of these commits are on the upstream. A normal push will fail.", "Your current changes will mix with the changes of these commits.")
	h.keys("n")
	h.finishOps()
	if len(h.ops) != 0 || r.Git("log", "--format=%s") != "commit 2\ncommit 1\ncommit 0" {
		t.Error("the cancel changed something")
	}
}

func TestResetMixedRoot(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	headShort := r.Git("rev-parse", "--short", "HEAD")
	h := historyHarness(t, r)
	h.keys("G", "<C-x>")
	h.has("Reset 3 commits?", "The branch will have no commit.")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Reset main to no commit (was " + headShort + ")")
	if _, err := r.GitErr("rev-parse", "--verify", "-q", "HEAD"); err == nil {
		t.Error("the branch has a commit")
	}
}

func TestResetMixedWarnings(t *testing.T) {
	t.Parallel()
	t.Run("selection", func(t *testing.T) {
		h := historyHarness(t, historyRepo(t, 3))
		h.keys("V", "j", "<C-x>")
		h.wantExactMessage("Reset works on one commit")
		h.wantIdle()
	})
	t.Run("other ref", func(t *testing.T) {
		h := newTableHarness(t, branchRepo(t), 120, 36)
		h.command("commits feature")
		h.keys("<C-x>")
		h.wantExactMessage("Reset works in the commit table of the current branch (:commits)")
	})
	t.Run("detached", func(t *testing.T) {
		r := historyRepo(t, 2)
		h := historyHarness(t, r)
		r.Git("checkout", "-q", "--detach")
		h.keys("<C-x>")
		if got := h.message(); !strings.Contains(got, "detached") {
			t.Errorf("message is %q", got)
		}
	})
}

func TestResetMixedMergeUnderCursor(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	r.Git("checkout", "-q", "-b", "side")
	r.Write("s1.txt", "1\n")
	r.Commit("side1")
	r.Write("s2.txt", "2\n")
	r.Commit("side2")
	r.Git("checkout", "-q", "main")
	r.Write("m.txt", "m\n")
	r.Commit("main1")
	r.Git("merge", "-q", "--no-ff", "-m", "the merge", "side")
	r.Write("top.txt", "t\n")
	r.Commit("top")
	h := historyHarness(t, r)
	h.keys("j", "<C-x>")
	h.has("Reset 4 commits?", "the merge", "top", "side1", "side2")
	h.keys("y")
	h.finishOps()
	if got := r.Git("log", "-1", "--format=%s"); got != "main1" {
		t.Errorf("HEAD is %q", got)
	}
}

func TestResetMixedLabelsBeyondLoadedRows(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.table().data.commits = h.table().data.commits[:1]
	h.keys("<C-x>")
	h.has("commit 2")
	h.keys("n")
}

func TestResetMixedRefusals(t *testing.T) {
	t.Parallel()
	t.Run("operation", func(t *testing.T) {
		r := historyRepo(t, 2)
		h := historyHarness(t, r)
		if err := os.WriteFile(filepath.Join(r.Dir, ".git", "MERGE_HEAD"), []byte(r.Git("rev-parse", "HEAD")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		h.keys("<C-x>")
		h.wantExactMessage("A rebase or a merge is in progress")
	})
	t.Run("staged differs", func(t *testing.T) {
		r := historyRepo(t, 2)
		r.Write("f0.txt", "staged\n")
		r.Git("add", "f0.txt")
		r.Write("f0.txt", "worktree\n")
		h := historyHarness(t, r)
		h.keys("<C-x>")
		h.wantExactMessage("Some staged changes differ from the working tree. Commit or unstage them first.")
	})
	t.Run("head changed", func(t *testing.T) {
		r := historyRepo(t, 3)
		h := historyHarness(t, r)
		h.keys("<C-x>")
		h.has("Reset 1 commit?")
		r.Write("late.txt", "late\n")
		r.Commit("late")
		h.keys("y")
		h.finishOps()
		h.wantExactMessage("The history changed. Try again.")
		if got := r.Git("log", "-1", "--format=%s"); got != "late" {
			t.Errorf("HEAD is %q", got)
		}
	})
}
