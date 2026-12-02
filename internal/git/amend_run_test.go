package git

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func amendReady(t *testing.T) (*testutil.Repo, *Repo, AmendInfo) {
	t.Helper()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("first")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	info, err := r.AmendCheck(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return tr, r, info
}

func TestAmendCheckNamesTheBranch(t *testing.T) {
	tr, r, info := amendReady(t)
	if info.Branch != "refs/heads/main" {
		t.Errorf("branch = %q", info.Branch)
	}
	tr.Git("checkout", "-q", "--detach")
	info, err := r.AmendCheck(context.Background())
	if err != nil || info.Branch != "" {
		t.Errorf("detached: branch = %q, err = %v", info.Branch, err)
	}
}

func TestAmendRunBranchChanged(t *testing.T) {
	ctx := context.Background()
	tr, r, info := amendReady(t)
	tr.Git("switch", "-q", "-c", "other")
	head := tr.Git("rev-parse", "HEAD")
	if head != info.Head {
		t.Fatalf("the test needs the same commit: %s %s", head, info.Head)
	}
	if _, err := r.AmendRun(ctx, info); !errors.Is(err, ErrHistoryChanged) {
		t.Fatalf("err = %v", err)
	}
	if got := tr.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD changed to %s", got)
	}
	if got := tr.Git("diff", "--cached", "--name-only"); got != "b.txt" {
		t.Errorf("index = %q", got)
	}
}

func TestAmendRunDetachedAfterTheCheck(t *testing.T) {
	ctx := context.Background()
	tr, r, info := amendReady(t)
	tr.Git("checkout", "-q", "--detach")
	if _, err := r.AmendRun(ctx, info); !errors.Is(err, ErrHistoryChanged) {
		t.Fatalf("err = %v", err)
	}
}

func TestAmendRunIndexEmptied(t *testing.T) {
	ctx := context.Background()
	tr, r, info := amendReady(t)
	tr.Git("reset", "-q")
	head := tr.Git("rev-parse", "HEAD")
	if _, err := r.AmendRun(ctx, info); !errors.Is(err, ErrNothingStaged) {
		t.Fatalf("err = %v", err)
	}
	if got := tr.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD changed to %s", got)
	}
}

func TestAmendUpstreamFlagIsFalseWithoutAnUpstream(t *testing.T) {
	ctx := context.Background()
	bare := func(t *testing.T, tr *testutil.Repo) {
		b := filepath.Join(t.TempDir(), "remote.git")
		tr.Git("init", "-q", "--bare", "-b", "main", b)
		tr.Git("remote", "add", "origin", b)
		tr.Git("push", "-q", "-u", "origin", "main")
	}
	cases := map[string]func(t *testing.T, tr *testutil.Repo){
		"no upstream": func(t *testing.T, tr *testutil.Repo) {},
		"gone upstream": func(t *testing.T, tr *testutil.Repo) {
			bare(t, tr)
			tr.Git("update-ref", "-d", "refs/remotes/origin/main")
		},
		"detached": func(t *testing.T, tr *testutil.Repo) {
			bare(t, tr)
			tr.Git("checkout", "-q", "--detach")
		},
	}
	for name, prep := range cases {
		t.Run(name, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Write("a.txt", "a\n")
			tr.Commit("first")
			prep(t, tr)
			tr.Write("b.txt", "b\n")
			tr.Git("add", "b.txt")
			info, err := r.AmendCheck(ctx)
			if err != nil || info.OnUpstream {
				t.Fatalf("info = %+v, err = %v", info, err)
			}
			out, err := r.AmendRun(ctx, info)
			mustOK(t, out, err)
		})
	}
}

// A commit-msg hook can change the message of an amend, as it does for a commit.
func TestAmendCommitMsgHookChangesTheMessage(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	commitVerbatim(t, tr, "Subject\n")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	hook(t, tr, "commit-msg", `echo "Added by hook" >> "$1"`)
	out, err := r.Amend(ctx)
	mustOK(t, out, err)
	if got := rawMessage(t, tr); got != "Subject\nAdded by hook\n" {
		t.Errorf("message = %q", got)
	}
}

// Git drops the blank lines at the start of a reused message, also with --cleanup=verbatim.
func TestAmendDropsLeadingBlankLines(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	commitVerbatim(t, tr, "\n\nSubject after blank lines\n")
	if got := rawMessage(t, tr); got != "\n\nSubject after blank lines\n" {
		t.Fatalf("setup message = %q", got)
	}
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	out, err := r.Amend(ctx)
	mustOK(t, out, err)
	if got := rawMessage(t, tr); got != "Subject after blank lines\n" {
		t.Errorf("message = %q", got)
	}
}
