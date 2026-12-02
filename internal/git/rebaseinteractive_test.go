package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInteractiveRebaseArgsNormalCommit(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("first")
	first := tr.Git("rev-parse", "HEAD")
	tr.Write("b.txt", "b\n")
	tr.Commit("second")
	second := tr.Git("rev-parse", "HEAD")
	got, err := r.InteractiveRebaseArgs(ctx, second)
	if want := []string{"rebase", "-i", first}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
	got, err = r.InteractiveRebaseArgs(ctx, second[:8])
	if want := []string{"rebase", "-i", first}; err != nil || !slices.Equal(got, want) {
		t.Errorf("short hash: got %q, %v, want %q", got, err, want)
	}
}

func TestInteractiveRebaseArgsRootCommit(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	root := tr.Git("rev-list", "--max-parents=0", "HEAD")
	tr.Write("b.txt", "b\n")
	tr.Commit("second")
	got, err := r.InteractiveRebaseArgs(ctx, root)
	if want := []string{"rebase", "-i", "--root"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

func TestInteractiveRebaseArgsMergeCommit(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("root")
	main := tr.Git("branch", "--show-current")
	tr.Git("checkout", "-q", "-b", "side")
	tr.Write("s.txt", "s\n")
	tr.Commit("side")
	tr.Git("checkout", "-q", main)
	tr.Write("m.txt", "m\n")
	tr.Commit("main")
	firstParent := tr.Git("rev-parse", "HEAD")
	tr.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
	merge := tr.Git("rev-parse", "HEAD")
	got, err := r.InteractiveRebaseArgs(ctx, merge)
	if want := []string{"rebase", "-i", firstParent}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

func TestInteractiveRebaseArgsDetachedHead(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("first")
	first := tr.Git("rev-parse", "HEAD")
	tr.Write("b.txt", "b\n")
	tr.Commit("second")
	second := tr.Git("rev-parse", "HEAD")
	tr.Git("checkout", "-q", "--detach")
	got, err := r.InteractiveRebaseArgs(ctx, second)
	if want := []string{"rebase", "-i", first}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

func TestInteractiveRebaseArgsNotAncestor(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("root")
	main := tr.Git("branch", "--show-current")
	tr.Git("checkout", "-q", "-b", "side")
	tr.Write("s.txt", "s\n")
	tr.Commit("side")
	side := tr.Git("rev-parse", "HEAD")
	tr.Git("checkout", "-q", main)
	if _, err := r.InteractiveRebaseArgs(ctx, side); !errors.Is(err, ErrNotAncestor) {
		t.Errorf("err = %v, want ErrNotAncestor", err)
	}
}

func TestInteractiveRebaseArgsOperationRunning(t *testing.T) {
	for _, name := range []string{"rebase-merge", "MERGE_HEAD"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tr, r := newWriteRepo(t)
			tr.Write("a.txt", "a\n")
			tr.Commit("root")
			head := tr.Git("rev-parse", "HEAD")
			path := filepath.Join(tr.Dir, ".git", name)
			if name == "MERGE_HEAD" {
				if err := os.WriteFile(path, []byte(head+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := r.InteractiveRebaseArgs(ctx, head); !errors.Is(err, ErrOperationRunning) {
				t.Errorf("err = %v, want ErrOperationRunning", err)
			}
		})
	}
}

func TestInteractiveRebaseArgsInvalidHash(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("root")
	for _, h := range []string{"", "HEAD", "--root", "zz12", "abc", "HEAD~1", "0123456789abcdef0123456789abcdef01234567"} {
		if _, err := r.InteractiveRebaseArgs(ctx, h); !errors.Is(err, ErrUnknownCommit) {
			t.Errorf("hash %q: err = %v, want ErrUnknownCommit", h, err)
		}
	}
}

func TestRebaseInProgress(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("root")
	if r.RebaseInProgress() {
		t.Error("a rebase is in progress in a clean repository")
	}
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		dir := filepath.Join(tr.Dir, ".git", name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if !r.RebaseInProgress() {
			t.Errorf("%s: no rebase in progress", name)
		}
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTerminalEnvDropsTheRepositoryVariables(t *testing.T) {
	t.Setenv("GIT_DIR", "/elsewhere")
	t.Setenv("GIT_WORK_TREE", "/elsewhere")
	t.Setenv("GIT_INDEX_FILE", "/elsewhere/index")
	t.Setenv("GIT_ICASE_PATHSPECS", "1")
	t.Setenv("G9T_KEPT", "yes")
	env := TerminalEnv()
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		for _, e := range env {
			if strings.HasPrefix(e, name+"=") {
				t.Errorf("%s is in the environment", name)
			}
		}
	}
	for _, kept := range []string{"GIT_ICASE_PATHSPECS=1", "G9T_KEPT=yes"} {
		if !slices.Contains(env, kept) {
			t.Errorf("%s is missing", kept)
		}
	}
}
