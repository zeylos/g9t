package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func (h *harness) wantBranchRow(want string) {
	h.t.Helper()
	legend := squash(h.legend())
	if !strings.Contains(legend, "Branch: "+want) || strings.Contains(legend, "Review:") {
		h.t.Errorf("want the row Branch: %s and no row Review:\n%s", want, h.legend())
	}
}

func branchRowRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("f.txt", "one\n")
	r.Commit("first")
	return r
}

func conflictedRebase(t *testing.T, r *testutil.Repo) {
	t.Helper()
	r.Git("checkout", "-q", "-b", "side")
	r.Write("f.txt", "side\n")
	r.Commit("side")
	r.Git("checkout", "-q", "main")
	r.Write("f.txt", "main\n")
	r.Commit("main")
	r.Git("checkout", "-q", "side")
	if _, err := r.GitErr("rebase", "main"); err == nil {
		t.Fatal("the rebase did not conflict")
	}
}

func TestBranchRowShowsTheBranch(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRowRepo(t), 120, 30)
	h.wantBranchRow("main")
}

func TestBranchRowDetachedHead(t *testing.T) {
	t.Parallel()
	r := branchRowRepo(t)
	r.Git("checkout", "-q", "--detach")
	h := newHarness(t, r, 120, 30)
	h.wantBranchRow(shortOf(r, "HEAD") + " (detached)")
	r.Write("g.txt", "g\n")
	r.Commit("detached commit")
	h.keys("<C-l>")
	h.finishOps()
	h.wantBranchRow(shortOf(r, "HEAD") + " (detached)")
}

func TestBranchRowRebaseInProgress(t *testing.T) {
	t.Parallel()
	r := branchRowRepo(t)
	conflictedRebase(t, r)
	h := newHarness(t, r, 120, 30)
	h.wantBranchRow("side (rebase)")
	r.Git("rebase", "--abort")
	h.keys("<C-l>")
	h.finishOps()
	h.wantBranchRow("side")
	if strings.Contains(h.legend(), "(rebase)") {
		t.Errorf("the rebase marker stays:\n%s", h.legend())
	}
}

func TestBranchRowUnbornBranch(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Git("symbolic-ref", "HEAD", "refs/heads/trunk")
	h := newHarness(t, r, 120, 30)
	h.wantBranchRow("trunk")
}

func TestBranchRowFollowsABranchSwitch(t *testing.T) {
	t.Parallel()
	r := refRepo(t)
	h := branchTable(t, r, "fix-load")
	h.wantBranchRow("main")
	h.keys("s")
	h.finishOps()
	h.wantBranchRow("fix-load")
}

func TestBranchRowCutsALongName(t *testing.T) {
	t.Parallel()
	r := branchRowRepo(t)
	name := "feature/" + strings.Repeat("x", 52)
	r.Git("checkout", "-q", "-b", name)
	h := newHarness(t, r, 60, 30)
	legend := squash(h.legend())
	if !strings.Contains(legend, "Branch: feature/") || strings.Contains(legend, name) {
		t.Errorf("long name:\n%s", h.legend())
	}
	for _, l := range h.lines() {
		if w := len([]rune(l)); w > 60 {
			t.Errorf("line of %d cells: %q", w, l)
		}
	}
}

func TestBranchRowInAPullRequestShowsTheLocalBranch(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 34)
	openedPR(t, e, h)
	h.wantBranchRow("main")
	if strings.Contains(squash(h.legend()), "Branch: feat/login") {
		t.Errorf("the row shows the head of the pull request:\n%s", h.legend())
	}
}
