package git

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestCommitBodyHasNoHeader(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("a.txt", "a\n")
	hash := tr.Commit("subject line\n\nbody line one\nbody line two")
	got, err := r.CommitBody(context.Background(), hash)
	if err != nil {
		t.Fatal(err)
	}
	if want := "subject line\n\nbody line one\nbody line two"; got != want {
		t.Errorf("body is %q, want %q", got, want)
	}
}

func TestPairPatchAppliesToTheParent(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("a.txt", "one\ntwo\n")
	tr.Write("bin.dat", "\x00\x01\x02binary")
	parent := tr.Commit("add files")
	tr.Write("a.txt", "one\nthree\n")
	tr.Write("b.txt", "new file\n")
	tr.Remove("bin.dat")
	hash := tr.Commit("change files")

	rp, err := r.Resolve(context.Background(), Pair{Kind: PairCommit, Compare: Ref(hash)})
	if err != nil {
		t.Fatal(err)
	}
	patch, err := r.PairPatch(context.Background(), rp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch, "+three") || !strings.Contains(patch, "b.txt") {
		t.Fatalf("patch is incomplete:\n%s", patch)
	}

	checkout := t.TempDir()
	tr.Git("worktree", "add", "--detach", checkout, parent)
	cmd := exec.Command("git", "apply", "--check", "-")
	cmd.Dir = checkout
	cmd.Env = tr.Env()
	cmd.Stdin = strings.NewReader(patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("git apply --check: %v\n%s", err, out)
	}
}

func TestPairPatchOfRootCommit(t *testing.T) {
	tr, r := newRepo(t)
	root := tr.Git("rev-list", "--max-parents=0", "HEAD")
	rp, err := r.Resolve(context.Background(), Pair{Kind: PairCommit, Compare: Ref(root)})
	if err != nil {
		t.Fatal(err)
	}
	patch, err := r.PairPatch(context.Background(), rp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch, "new file mode") || !strings.Contains(patch, "+seed") {
		t.Errorf("patch of the root commit:\n%s", patch)
	}
}
