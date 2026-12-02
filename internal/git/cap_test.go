package git

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFileDiffOutputCap(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("big.txt", strings.Repeat("0123456789\n", 500))
	tr.Write("small.txt", "x\n")
	r.diffCap = 1000
	rp := resolve(t, r, sides(Index(), Worktree()))
	ctx := context.Background()
	if _, err := r.FileDiff(ctx, rp, FileChange{Path: "big.txt", Status: '?'}, -1); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	out, err := r.FileDiff(ctx, rp, FileChange{Path: "small.txt", Status: '?'}, -1)
	if err != nil || !strings.Contains(string(out), "+x") {
		t.Fatalf("out %q, err %v", out, err)
	}
}

func TestOutputCapStopsGit(t *testing.T) {
	isolate(t)
	ctx := withOutputCap(context.Background(), 5)
	start := time.Now()
	_, err := runGit(ctx, t.TempDir(), []string{"--version"})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("the stop took %v", time.Since(start))
	}
	res, err := runGit(withOutputCap(context.Background(), 1000), t.TempDir(), []string{"--version"})
	if err != nil || !strings.HasPrefix(string(res.Stdout), "git version") {
		t.Fatalf("res %q, err %v", res.Stdout, err)
	}
}

func TestBlobCap(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("big.txt", strings.Repeat("0123456789\n", 500))
	tr.Git("add", "big.txt")
	tr.Commit("big")
	r.blobCap = 1000
	ctx := context.Background()
	if _, err := r.Blob(ctx, Worktree(), "", "big.txt"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("worktree: err = %v", err)
	}
	if _, err := r.Blob(ctx, Side{Kind: SideRef}, "HEAD", "big.txt"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("commit: err = %v", err)
	}
	if _, err := r.Blob(ctx, Worktree(), "", "seed.txt"); err != nil {
		t.Errorf("small file: err = %v", err)
	}
}
