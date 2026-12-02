//go:build unix

package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func withTimeout(t *testing.T, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("call blocks on a FIFO")
	}
}

func TestBlobFIFODoesNotBlock(t *testing.T) {
	tr, r := newRepo(t)
	if err := syscall.Mkfifo(filepath.Join(tr.Dir, "pipe"), 0o600); err != nil {
		t.Skipf("no FIFO support: %v", err)
	}
	withTimeout(t, func() {
		if _, err := r.Blob(context.Background(), Worktree(), "", "pipe"); !errors.Is(err, ErrNotRegular) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestUntrackedDiffFIFODoesNotBlock(t *testing.T) {
	f := newFixture(t)
	if err := syscall.Mkfifo(filepath.Join(f.tr.Dir, "pipe"), 0o600); err != nil {
		t.Skipf("no FIFO support: %v", err)
	}
	rp := resolve(t, f.r, sides(Index(), Worktree()))
	withTimeout(t, func() {
		if _, err := f.r.FileDiff(context.Background(), rp, FileChange{Path: "pipe", Status: '?'}, -1); !errors.Is(err, ErrNotRegular) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestRebaseRunDirectoryMode(t *testing.T) {
	f := newRebaseFixture(t, 3)
	if _, _, err := checkAndRun(t, f, RebaseResetAuthors, []string{f.hashes[1]}, "", copyEditor); err != nil {
		t.Fatal(err)
	}
	gitDir := f.tr.Git("rev-parse", "--absolute-git-dir")
	fi, err := os.Stat(filepath.Join(gitDir, "g9t"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("mode %o", fi.Mode().Perm())
	}
}
