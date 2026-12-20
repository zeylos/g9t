package git

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func divergedRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	tr := testutil.NewRepo(t)
	tr.Write("f.txt", "one\n")
	tr.Commit("first")
	tr.Git("checkout", "-q", "-b", "side")
	tr.Write("f.txt", "side\n")
	tr.Commit("side")
	tr.Git("checkout", "-q", "main")
	tr.Write("f.txt", "main\n")
	tr.Commit("main")
	return tr
}

func openRepo(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func wantConflict(t *testing.T, tr *testutil.Repo, args ...string) {
	t.Helper()
	if _, err := tr.GitErr(args...); err == nil {
		t.Fatal("the rebase did not conflict")
	}
}

func TestRebaseBranchNoRebase(t *testing.T) {
	t.Parallel()
	tr := divergedRepo(t)
	if got := openRepo(t, tr.Dir).RebaseBranch(); got != "" {
		t.Errorf("RebaseBranch = %q", got)
	}
}

func TestRebaseBranchMergeBackend(t *testing.T) {
	t.Parallel()
	tr := divergedRepo(t)
	tr.Git("checkout", "-q", "side")
	wantConflict(t, tr, "rebase", "main")
	if got := openRepo(t, tr.Dir).RebaseBranch(); got != "side" {
		t.Errorf("RebaseBranch = %q", got)
	}
}

func TestRebaseBranchApplyBackend(t *testing.T) {
	t.Parallel()
	tr := divergedRepo(t)
	tr.Git("checkout", "-q", "side")
	wantConflict(t, tr, "rebase", "--apply", "main")
	if got := openRepo(t, tr.Dir).RebaseBranch(); got != "side" {
		t.Errorf("RebaseBranch = %q", got)
	}
}

func TestRebaseBranchDetachedHead(t *testing.T) {
	t.Parallel()
	tr := divergedRepo(t)
	tr.Git("checkout", "-q", "--detach", "side")
	wantConflict(t, tr, "rebase", "main")
	if got := openRepo(t, tr.Dir).RebaseBranch(); got != "" {
		t.Errorf("RebaseBranch = %q", got)
	}
}

func TestRebaseBranchLinkedWorktree(t *testing.T) {
	t.Parallel()
	tr := divergedRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	tr.Git("worktree", "add", "-q", wt, "side")
	wantConflict(t, tr, "-C", wt, "rebase", "main")
	if got := openRepo(t, wt).RebaseBranch(); got != "side" {
		t.Errorf("in the worktree RebaseBranch = %q", got)
	}
	if got := openRepo(t, tr.Dir).RebaseBranch(); got != "" {
		t.Errorf("in the main checkout RebaseBranch = %q", got)
	}
}
