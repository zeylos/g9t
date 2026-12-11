package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResetNormal(t *testing.T) {
	f := newRebaseFixture(t, 4)
	ctx := context.Background()
	info, err := f.r.ResetCheck(ctx, f.hashes[2])
	if err != nil {
		t.Fatal(err)
	}
	if info.Root || info.Parent != f.hashes[1] || info.Dirty || info.OnUpstream {
		t.Errorf("info is %+v", info)
	}
	if got := strings.Join(info.Removed, ","); got != f.hashes[3]+","+f.hashes[2] {
		t.Errorf("removed is %q", got)
	}
	short, err := f.r.ResetRun(ctx, info)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.tr.Git("rev-parse", "HEAD"); got != f.hashes[1] || !strings.HasPrefix(got, short) {
		t.Errorf("HEAD is %q, short %q", got, short)
	}
	if got := f.tr.Git("status", "--porcelain"); got != " M shared.txt\n?? f2.txt\n?? f3.txt" && got != "M shared.txt\n?? f2.txt\n?? f3.txt" {
		t.Errorf("status is %q", got)
	}
	if got := f.tr.Git("diff", "--cached", "--name-only"); got != "" {
		t.Errorf("index has %q", got)
	}
}

func TestResetRoot(t *testing.T) {
	f := newRebaseFixture(t, 3)
	ctx := context.Background()
	info, err := f.r.ResetCheck(ctx, f.hashes[0])
	if err != nil {
		t.Fatal(err)
	}
	if !info.Root || info.Parent != "" || len(info.Removed) != 3 {
		t.Errorf("info is %+v", info)
	}
	short, err := f.r.ResetRun(ctx, info)
	if err != nil || short != "" {
		t.Fatalf("run: %q, %v", short, err)
	}
	if _, err := f.tr.GitErr("rev-parse", "--verify", "-q", "HEAD"); err == nil {
		t.Error("the branch has a commit")
	}
	if got := f.tr.Git("ls-files"); got != "" {
		t.Errorf("index has %q", got)
	}
	if got := f.tr.Git("status", "--porcelain"); !strings.Contains(got, "?? f0.txt") {
		t.Errorf("status is %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.tr.Dir, "f2.txt")); err != nil {
		t.Error(err)
	}
}

func TestResetMergeInRange(t *testing.T) {
	f := newRebaseFixture(t, 2)
	f.tr.Git("checkout", "-q", "-b", "side")
	f.tr.Write("side.txt", "side\n")
	f.tr.Commit("side")
	f.tr.Git("checkout", "-q", "main")
	f.tr.Write("main.txt", "main\n")
	f.tr.Commit("main")
	f.tr.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
	ctx := context.Background()
	info, err := f.r.ResetCheck(ctx, f.hashes[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Removed) != 4 {
		t.Errorf("removed is %v", info.Removed)
	}
	if _, err := f.r.ResetRun(ctx, info); err != nil {
		t.Fatal(err)
	}
	if got := f.tr.Git("rev-parse", "HEAD"); got != f.hashes[0] {
		t.Errorf("HEAD is %q", got)
	}
}

func TestResetRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("operation", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		if err := os.Mkdir(filepath.Join(f.r.GitDir(), "rebase-merge"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := f.r.ResetCheck(ctx, f.hashes[0]); !errors.Is(err, ErrOperationRunning) {
			t.Errorf("error is %v", err)
		}
		if _, err := f.r.ResetRun(ctx, ResetInfo{}); !errors.Is(err, ErrOperationRunning) {
			t.Errorf("error is %v", err)
		}
	})
	t.Run("detached", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		f.tr.Git("checkout", "-q", "--detach")
		if _, err := f.r.ResetCheck(ctx, f.hashes[0]); !errors.Is(err, ErrDetachedHead) {
			t.Errorf("error is %v", err)
		}
	})
	t.Run("not in history", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		f.tr.Git("checkout", "-q", "-b", "side", f.hashes[0])
		f.tr.Write("side.txt", "side\n")
		side := f.tr.Commit("side")
		f.tr.Git("checkout", "-q", "main")
		if _, err := f.r.ResetCheck(ctx, side); !errors.Is(err, ErrNotAncestor) {
			t.Errorf("error is %v", err)
		}
		if _, err := f.r.ResetCheck(ctx, "zzzz"); !errors.Is(err, ErrUnknownCommit) {
			t.Errorf("error is %v", err)
		}
	})
	t.Run("head changed", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		info, err := f.r.ResetCheck(ctx, f.hashes[1])
		if err != nil {
			t.Fatal(err)
		}
		f.tr.Write("later.txt", "later\n")
		f.tr.Commit("later")
		if _, err := f.r.ResetRun(ctx, info); !errors.Is(err, ErrHistoryChanged) {
			t.Errorf("error is %v", err)
		}
	})
	t.Run("branch changed", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		info, err := f.r.ResetCheck(ctx, f.hashes[1])
		if err != nil {
			t.Fatal(err)
		}
		f.tr.Git("checkout", "-q", "-b", "other")
		if _, err := f.r.ResetRun(ctx, info); !errors.Is(err, ErrHistoryChanged) {
			t.Errorf("error is %v", err)
		}
	})
}

func TestResetFlags(t *testing.T) {
	ctx := context.Background()
	f := newRebaseFixture(t, 3)
	bare := t.TempDir()
	if out, err := f.tr.GitErr("init", "-q", "--bare", bare); err != nil {
		t.Fatal(out, err)
	}
	f.tr.Git("remote", "add", "origin", bare)
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Write("new.txt", "new\n")
	local := f.tr.Commit("local only")
	info, err := f.r.ResetCheck(ctx, local)
	if err != nil {
		t.Fatal(err)
	}
	if info.OnUpstream || info.Dirty {
		t.Errorf("info is %+v", info)
	}
	info, err = f.r.ResetCheck(ctx, f.hashes[1])
	if err != nil {
		t.Fatal(err)
	}
	if !info.OnUpstream {
		t.Errorf("info is %+v", info)
	}
	f.tr.Write("f0.txt", "changed\n")
	if info, _ = f.r.ResetCheck(ctx, f.hashes[1]); !info.Dirty {
		t.Error("unstaged change is not dirty")
	}
	f.tr.Git("checkout", "--", "f0.txt")
	f.tr.Write("f0.txt", "staged\n")
	f.tr.Git("add", "f0.txt")
	if info, _ = f.r.ResetCheck(ctx, f.hashes[1]); !info.Dirty {
		t.Error("staged change is not dirty")
	}
	f.tr.Git("reset", "-q", "--hard")
	f.tr.Write("untracked.txt", "u\n")
	if info, _ = f.r.ResetCheck(ctx, f.hashes[1]); info.Dirty {
		t.Error("untracked file is dirty")
	}
}

func TestResetStagedDiffers(t *testing.T) {
	ctx := context.Background()
	prep := map[string]func(f *rebaseFixture){
		"MM": func(f *rebaseFixture) {
			f.tr.Write("f0.txt", "staged\n")
			f.tr.Git("add", "f0.txt")
			f.tr.Write("f0.txt", "worktree\n")
		},
		"AD": func(f *rebaseFixture) {
			f.tr.Write("n.txt", "new\n")
			f.tr.Git("add", "n.txt")
			if err := os.Remove(filepath.Join(f.tr.Dir, "n.txt")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range prep {
		for _, root := range []bool{false, true} {
			f := newRebaseFixture(t, 3)
			target := f.hashes[1]
			if root {
				target = f.hashes[0]
			}
			clean, err := f.r.ResetCheck(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			setup(f)
			if _, err := f.r.ResetCheck(ctx, target); !errors.Is(err, ErrStagedDiffers) {
				t.Errorf("%s root=%v: check error is %v", name, root, err)
			}
			if _, err := f.r.ResetRun(ctx, clean); !errors.Is(err, ErrStagedDiffers) {
				t.Errorf("%s root=%v: run error is %v", name, root, err)
			}
		}
	}
}

func TestResetStagedOnlySurvives(t *testing.T) {
	f := newRebaseFixture(t, 3)
	ctx := context.Background()
	f.tr.Write("n.txt", "new\n")
	f.tr.Git("add", "n.txt")
	info, err := f.r.ResetCheck(ctx, f.hashes[2])
	if err != nil {
		t.Fatal(err)
	}
	if !info.Dirty {
		t.Error("staged-only change is not dirty")
	}
	if _, err := f.r.ResetRun(ctx, info); err != nil {
		t.Fatal(err)
	}
	if got := f.tr.Git("status", "--porcelain"); !strings.Contains(got, "?? n.txt") {
		t.Errorf("status is %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(f.tr.Dir, "n.txt")); err != nil || string(b) != "new\n" {
		t.Errorf("n.txt is %q, %v", b, err)
	}
}

func TestResetMergeUnderCursor(t *testing.T) {
	f := newRebaseFixture(t, 2)
	f.tr.Git("checkout", "-q", "-b", "side")
	f.tr.Write("s1.txt", "1\n")
	f.tr.Commit("side1")
	f.tr.Write("s2.txt", "2\n")
	f.tr.Commit("side2")
	f.tr.Git("checkout", "-q", "main")
	f.tr.Write("m.txt", "m\n")
	main1 := f.tr.Commit("main1")
	f.tr.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
	merge := f.tr.Git("rev-parse", "HEAD")
	f.tr.Write("top.txt", "t\n")
	f.tr.Commit("top")
	ctx := context.Background()
	info, err := f.r.ResetCheck(ctx, merge)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Removed) != 4 || len(info.Labels) != 4 || !strings.HasSuffix(info.Labels[1], " merge") || info.Parent != main1 {
		t.Errorf("info is %+v", info)
	}
	if _, err := f.r.ResetRun(ctx, info); err != nil {
		t.Fatal(err)
	}
	if got := f.tr.Git("rev-parse", "HEAD"); got != main1 {
		t.Errorf("HEAD is %q", got)
	}
}

func TestResetLabelsAndSparse(t *testing.T) {
	f := newRebaseFixture(t, 3)
	ctx := context.Background()
	info, err := f.r.ResetCheck(ctx, f.hashes[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Labels) != 2 || !strings.HasSuffix(info.Labels[0], " commit 2") || !strings.HasPrefix(f.hashes[2], strings.Fields(info.Labels[0])[0]) || !strings.HasPrefix(info.Head, info.HeadShort) {
		t.Errorf("labels are %q", info.Labels)
	}
	f.tr.Git("config", "core.sparseCheckout", "true")
	if _, err := f.r.ResetCheck(ctx, f.hashes[1]); !errors.Is(err, ErrSparse) {
		t.Errorf("check error is %v", err)
	}
	if _, err := f.r.ResetRun(ctx, info); !errors.Is(err, ErrSparse) {
		t.Errorf("run error is %v", err)
	}
}
