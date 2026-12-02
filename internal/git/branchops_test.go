package git

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func pushedFixture(t *testing.T) *remoteFixture {
	t.Helper()
	f := newRemoteFixture(t)
	f.tr.Git("branch", "-M", "main")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	return f
}

func TestBranchOpsPullFastForward(t *testing.T) {
	ctx := context.Background()
	f := pushedFixture(t)
	o := f.other(t)
	o.Write("n.txt", "n\n")
	o.Commit("new")
	o.Git("push", "-q", "origin", "main")
	branch, err := f.r.PullCheck(ctx)
	if err != nil || branch != "main" {
		t.Fatalf("PullCheck = %q, %v", branch, err)
	}
	if out, err := f.r.Pull(ctx, branch); err != nil {
		t.Fatalf("Pull: %v: %s", err, out)
	}
	if got, want := f.tr.Git("rev-parse", "HEAD"), f.remoteHead(t); got != want {
		t.Errorf("HEAD = %s, want %s", got, want)
	}
}

func TestBranchOpsPullRefusals(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	if _, err := r.PullCheck(ctx); !errors.Is(err, ErrNoUpstream) {
		t.Errorf("no upstream: %v", err)
	}
	if _, err := r.Pull(ctx, "x"); !errors.Is(err, ErrNoUpstream) {
		t.Errorf("Pull no upstream: %v", err)
	}
	tr.Git("checkout", "-q", "--detach")
	if _, err := r.PullCheck(ctx); !errors.Is(err, ErrDetachedHead) {
		t.Errorf("detached: %v", err)
	}
}

func TestBranchOpsSwitchLocal(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	cur := tr.Git("branch", "--show-current")
	tr.Git("branch", "feat")
	if _, err := r.SwitchCheck(ctx, Branch{Name: cur, Ref: "refs/heads/" + cur, Current: true}); !errors.Is(err, ErrAlreadyOnBranch) {
		t.Errorf("current: %v", err)
	}
	b := Branch{Name: "feat", Ref: "refs/heads/feat"}
	if target, err := r.SwitchCheck(ctx, b); err != nil || target != "feat" {
		t.Fatalf("SwitchCheck = %q, %v", target, err)
	}
	out, err := r.Switch(ctx, b)
	mustOK(t, out, err)
	if got := tr.Git("branch", "--show-current"); got != "feat" {
		t.Errorf("branch = %q", got)
	}
}

func TestBranchOpsSwitchRemote(t *testing.T) {
	ctx := context.Background()
	f := pushedFixture(t)
	f.tr.Git("branch", "team/x")
	f.tr.Git("push", "-q", "origin", "team/x", "main:other")
	f.tr.Git("branch", "-D", "team/x")
	f.tr.Git("fetch", "-q", "origin")
	b := Branch{Name: "origin/team/x", Ref: "refs/remotes/origin/team/x", Remote: true}
	if target, err := f.r.SwitchCheck(ctx, b); err != nil || target != "team/x" {
		t.Fatalf("SwitchCheck = %q, %v", target, err)
	}
	out, err := f.r.Switch(ctx, b)
	mustOK(t, out, err)
	if got := f.tr.Git("branch", "--show-current"); got != "team/x" {
		t.Errorf("branch = %q", got)
	}
	if got := f.tr.Git("rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/team/x" {
		t.Errorf("upstream = %q", got)
	}
	if _, err := f.r.SwitchCheck(ctx, b); !errors.Is(err, ErrAlreadyOnBranch) {
		t.Errorf("current remote row: %v", err)
	}

	f.tr.Git("branch", "other", "main")
	o := Branch{Name: "origin/other", Ref: "refs/remotes/origin/other", Remote: true}
	out, err = f.r.Switch(ctx, o)
	mustOK(t, out, err)
	if got := f.tr.Git("branch", "--show-current"); got != "other" {
		t.Errorf("branch = %q", got)
	}
}

func TestBranchOpsRebaseOnto(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	base := tr.Git("branch", "--show-current")
	tr.Git("checkout", "-q", "-b", "feat")
	tr.Write("f.txt", "f\n")
	tr.Commit("feat")
	tr.Git("checkout", "-q", base)
	tr.Write("b.txt", "b\n")
	tr.Commit("base")
	tr.Git("checkout", "-q", "feat")
	target := Branch{Name: base, Ref: "refs/heads/" + base}
	if cur, err := r.RebaseOntoCheck(ctx, target); err != nil || cur != "feat" {
		t.Fatalf("check = %q, %v", cur, err)
	}
	out, err := r.RebaseOnto(ctx, target, "feat")
	mustOK(t, out, err)
	if _, err := tr.GitErr("merge-base", "--is-ancestor", base, "HEAD"); err != nil {
		t.Errorf("base is not an ancestor: %v", err)
	}
	if _, err := r.RebaseOntoCheck(ctx, Branch{Name: "feat", Ref: "refs/heads/feat"}); !errors.Is(err, ErrRebaseOntoSelf) {
		t.Errorf("self: %v", err)
	}
}

func TestBranchOpsRebaseConflictStays(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	base := tr.Git("branch", "--show-current")
	tr.Git("checkout", "-q", "-b", "feat")
	tr.Write("c.txt", "feat\n")
	tr.Commit("feat")
	tr.Git("checkout", "-q", base)
	tr.Write("c.txt", "base\n")
	tr.Commit("base")
	tr.Git("checkout", "-q", "feat")
	out, err := r.RebaseOnto(ctx, Branch{Name: base, Ref: "refs/heads/" + base}, "feat")
	if err == nil {
		t.Fatalf("no error: %s", out)
	}
	if !exists(t, filepath.Join(tr.Dir, ".git", "rebase-merge")) {
		t.Error("rebase-merge is missing")
	}
	if !strings.Contains(out, "CONFLICT") {
		t.Errorf("output = %q", out)
	}
	if _, err := r.PullCheck(ctx); !errors.Is(err, ErrOperationRunning) {
		t.Errorf("PullCheck: %v", err)
	}
	if _, err := r.SwitchCheck(ctx, Branch{Name: base, Ref: "refs/heads/" + base}); !errors.Is(err, ErrOperationRunning) {
		t.Errorf("SwitchCheck: %v", err)
	}
	if _, err := r.RebaseOntoCheck(ctx, Branch{Name: base, Ref: "refs/heads/" + base}); !errors.Is(err, ErrOperationRunning) {
		t.Errorf("RebaseOntoCheck: %v", err)
	}
}

func TestBranchOpsSwitchSlashRemoteAndTag(t *testing.T) {
	ctx := context.Background()
	f := pushedFixture(t)
	f.tr.Git("remote", "add", "a/b", f.bare)
	f.tr.Git("push", "-q", "a/b", "main:foo")
	f.tr.Git("fetch", "-q", "a/b")
	f.tr.Git("tag", "a/b/foo")
	b := Branch{Name: "a/b/foo", Ref: "refs/remotes/a/b/foo", Remote: true}
	out, err := f.r.Switch(ctx, b)
	mustOK(t, out, err)
	if got := f.tr.Git("branch", "--show-current"); got != "foo" {
		t.Errorf("branch = %q", got)
	}
	if got := f.tr.Git("rev-parse", "--symbolic-full-name", "@{upstream}"); got != "refs/remotes/a/b/foo" {
		t.Errorf("upstream = %q", got)
	}
}

func TestBranchOpsSwitchLocalStaleCurrent(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	cur := tr.Git("branch", "--show-current")
	tr.Git("branch", "feat")
	tr.Git("checkout", "-q", "feat")
	if _, err := r.SwitchCheck(ctx, Branch{Name: cur, Ref: "refs/heads/" + cur, Current: true}); err != nil {
		t.Errorf("stale current flag: %v", err)
	}
	if _, err := r.SwitchCheck(ctx, Branch{Name: "feat", Ref: "refs/heads/feat"}); !errors.Is(err, ErrAlreadyOnBranch) {
		t.Errorf("fresh current: %v", err)
	}
	var bad *InvalidBranchError
	if _, err := r.SwitchCheck(ctx, Branch{Name: "-x", Ref: "refs/heads/-x"}); !errors.As(err, &bad) {
		t.Errorf("invalid name: %v", err)
	}
}

func TestBranchOpsSwitchDeletedLocalDoesNotGuess(t *testing.T) {
	ctx := context.Background()
	f := pushedFixture(t)
	f.tr.Git("push", "-q", "origin", "main:gone")
	f.tr.Git("fetch", "-q", "origin")
	if _, err := f.r.Switch(ctx, Branch{Name: "gone", Ref: "refs/heads/gone"}); err == nil {
		t.Fatal("no error")
	}
	if got := f.tr.Git("branch", "--list", "gone"); got != "" {
		t.Errorf("branch created: %q", got)
	}
}

func TestBranchOpsPullInteractiveRefused(t *testing.T) {
	ctx := context.Background()
	f := pushedFixture(t)
	f.tr.Git("branch", "--set-upstream-to=origin/main")
	for _, c := range []struct{ key, val string }{
		{"pull.rebase", "interactive"},
		{"pull.rebase", "i"},
		{"branch.main.rebase", "interactive"},
	} {
		f.tr.Git("config", c.key, c.val)
		if _, err := f.r.PullCheck(ctx); !errors.Is(err, ErrInteractivePull) {
			t.Errorf("%s=%s PullCheck: %v", c.key, c.val, err)
		}
		if _, err := f.r.Pull(ctx, "main"); !errors.Is(err, ErrInteractivePull) {
			t.Errorf("%s=%s Pull: %v", c.key, c.val, err)
		}
		f.tr.Git("config", "--unset", c.key)
	}
	f.tr.Git("config", "pull.rebase", "interactive")
	f.tr.Git("config", "branch.main.rebase", "true")
	if _, err := f.r.PullCheck(ctx); err != nil {
		t.Errorf("branch override: %v", err)
	}
}

func TestBranchOpsPullBranchChanged(t *testing.T) {
	ctx := context.Background()
	f := pushedFixture(t)
	f.tr.Git("checkout", "-q", "-b", "other")
	f.tr.Git("push", "-q", "-u", "origin", "other")
	if _, err := f.r.Pull(ctx, "main"); !errors.Is(err, ErrHistoryChanged) {
		t.Errorf("Pull: %v", err)
	}
}

func TestBranchOpsRebaseBranchChanged(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	base := tr.Git("branch", "--show-current")
	tr.Git("checkout", "-q", "-b", "feat")
	tr.Git("checkout", "-q", "-b", "later")
	if _, err := r.RebaseOnto(ctx, Branch{Name: base, Ref: "refs/heads/" + base}, "feat"); !errors.Is(err, ErrHistoryChanged) {
		t.Errorf("RebaseOnto: %v", err)
	}
}

func TestBranchOpsRebaseDetachedRefused(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	base := tr.Git("branch", "--show-current")
	tr.Git("checkout", "-q", "--detach")
	b := Branch{Name: base, Ref: "refs/heads/" + base}
	if _, err := r.RebaseOntoCheck(ctx, b); !errors.Is(err, ErrDetachedHead) {
		t.Errorf("check: %v", err)
	}
	if _, err := r.RebaseOnto(ctx, b, base); !errors.Is(err, ErrDetachedHead) {
		t.Errorf("run: %v", err)
	}
}
