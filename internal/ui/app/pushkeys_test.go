package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// pushFixture is dirtyRepo with a bare remote that main tracks, a tag and a second branch.
func pushFixture(t *testing.T) *testutil.Repo {
	t.Helper()
	r := dirtyRepo(t)
	configRepo(t, r)
	bare := filepath.Join(t.TempDir(), "remote.git")
	r.Git("init", "-q", "--bare", "-b", "main", bare)
	r.Git("remote", "add", "origin", bare)
	r.Git("push", "-q", "-u", "origin", "main")
	r.Git("tag", "v1")
	r.Git("branch", "topic")
	return r
}

func stashFixture(t *testing.T) *testutil.Repo {
	t.Helper()
	r, _ := remoteRepo(t, true)
	r.Git("tag", "-a", "-m", "release", "v1")
	r.Write("a.txt", "changed\n")
	r.Git("stash", "push", "-q")
	return r
}

func (h *harness) wantPushKeys(where string, works bool) {
	h.t.Helper()
	h.keys("Z")
	base, reads := h.message(), len(h.a.inflight)
	h.keys("P")
	_, picks := h.a.input.(*remotePickState)
	if got := h.opBusy() || len(h.ops) > 0 || picks; got != works {
		h.t.Errorf("%s: P starts an operation or opens the picker %v, want %v", where, got, works)
	}
	if !works {
		if h.a.input != nil {
			h.t.Errorf("%s: P opens the input %T", where, h.a.input)
		}
		h.checkIdle(where+" P", base, reads)
	}
	h.finishOps()
	if h.a.input != nil {
		h.keys("<Esc>")
	}
	h.keys("Z")
	base = h.message()
	h.keys("<C-p>")
	_, confirm := h.a.input.(*confirmState)
	_, picks = h.a.input.(*remotePickState)
	if (confirm || picks) != works {
		h.t.Errorf("%s: <C-p> opens a confirmation or the picker %v, want %v", where, confirm || picks, works)
	}
	if works {
		if picks {
			h.keys("<Esc>")
			return
		}
		h.keys("n")
		return
	}
	if h.a.input != nil {
		h.t.Errorf("%s: <C-p> opens the input %T", where, h.a.input)
	}
	h.checkIdle(where+" <C-p>", base, reads)
	if h.a.input != nil {
		h.keys("<Esc>")
	}
}

func (h *harness) checkIdle(what, message string, reads int) {
	h.t.Helper()
	if h.opBusy() || len(h.ops) > 0 || h.a.input != nil {
		h.t.Errorf("%s: busy %v, ops %d, input %T", what, h.opBusy(), len(h.ops), h.a.input)
	}
	if h.message() != message {
		h.t.Errorf("%s: message %q, want %q", what, h.message(), message)
	}
	if len(h.a.inflight) != reads {
		h.t.Errorf("%s: %d pending reads, want %d", what, len(h.a.inflight), reads)
	}
}

func TestPushKeysWorkInTheDiffView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, pushFixture(t), 120, 36)
	h.wantPushKeys("diff body", true)
	h.keys("<Tab>")
	if h.diff().bodyFocused {
		t.Fatal("the tree has no focus")
	}
	h.wantPushKeys("diff tree", true)
	h.keys("<Tab>")
	h.comment(diff.Added, `"new", 1`, "Return the error.")
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on the card")
	}
	h.wantPushKeys("diff card", true)
}

func TestPushKeysWorkInTheStagedDiffAndTheBranchAndCommitTables(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, pushFixture(t), 120, 40)
	h.command("diff HEAD INDEX")
	if !h.diff().inStagedView() {
		t.Fatalf("the view is %s", h.diff().name())
	}
	h.wantPushKeys("staged diff", true)
	for _, kind := range []string{"branches", "commits"} {
		h.command(kind)
		h.table()
		h.wantPushKeys(kind+" body", true)
		h.keys("<Tab>")
		if h.table().bodyFocused {
			t.Fatalf("%s: the tree has no focus", kind)
		}
		h.wantPushKeys(kind+" tree", true)
		h.keys("<Tab>", "<Esc>")
	}
}

func TestPushKeysWorkInTheBranchesOfOneRemote(t *testing.T) {
	t.Parallel()
	r, _, _ := twoRemotes(t)
	h := remotesAt(t, r, 120)
	h.wantPushKeys("remotes table", false)
	h.keys("<CR>")
	if s := h.table(); s.kind != kindBranches || s.remote != "origin" {
		t.Fatalf("the view is %s of %q", s.kind, s.remote)
	}
	h.wantPushKeys("remote branches", true)
}

func TestPushKeysDoNothingInTheOtherTables(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, stashFixture(t), 120, 40)
	for _, name := range []string{"stash"} {
		h.command(name)
		h.table()
		h.wantPushKeys(name+" body", false)
		h.keys("<Tab>")
		if h.table().bodyFocused {
			t.Fatalf("%s: the tree has no focus", name)
		}
		h.wantPushKeys(name+" tree", false)
		h.keys("<Tab>", "<Esc>")
	}
}

func TestPushKeysDoNothingInTheViewsTheKeysAndTheTextView(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, stashFixture(t), 120, 40)
	h.keys("<C-a>")
	if h.top().name() != "views" {
		t.Fatalf("top screen is %s", h.top().name())
	}
	h.wantPushKeys("views", false)
	h.keys("<Esc>", "?")
	keysView(t, h)
	h.wantPushKeys("keys", false)
	h.keys("<Esc>")
	h.command("tags")
	h.keys("s")
	if _, ok := h.top().(*textScreen); !ok {
		t.Fatalf("top screen is %s", h.top().name())
	}
	h.wantPushKeys("text view", false)
}

func TestPushKeysDoNothingInTheReviewView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, pushFixture(t), 120, 36)
	h.comment(diff.Added, `"new", 1`, "Return the error.")
	h.command("review")
	if h.top().name() != "review" {
		t.Fatalf("top screen is %s", h.top().name())
	}
	h.wantPushKeys("review", false)
}

func TestPushKeysDoNothingInThePullRequestViews(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 40)
	h.command("pr")
	if h.top().name() != "pr" {
		t.Fatalf("top screen is %s", h.top().name())
	}
	h.wantPushKeys("pull request list", false)
	h.keys("<CR>")
	h.finishOps()
	d := h.diff()
	if h.a.stackPR() == nil {
		t.Fatal("no pull request diff")
	}
	h.wantPushKeys("pull request diff body", false)
	if !d.bodyFocused {
		t.Fatal("the body has no focus")
	}
	h.keys("<Tab>")
	h.wantPushKeys("pull request diff tree", false)
}

func TestPushKeysTypedDuringAResetStillPush(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, pushFixture(t), 120, 40)
	h.command("commits")
	cmd := h.a.showDiff(headWorktree(), "", "", modeReset)
	h.keys("P")
	if !h.opBusy() {
		t.Error("P does not start a push while a reset opens a diff view")
	}
	h.finishOps()
	h.run(cmd)
}

func TestKeysViewListsThePushKeysWhereTheyWork(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	rows := allKeys(keysView(t, h))
	for _, where := range []string{":diff", ":branches", ":tags", ":commits"} {
		if !hasRow(rows, "P", "push", where) || !hasRow(rows, "<C-p>", "force push", where) {
			t.Errorf("no push rows for %s", where)
		}
	}
	for _, where := range []string{"global", ":stash", ":pr", ":mr", ":review", ":remotes", ":views", ":keys", "text-view"} {
		if hasRow(rows, "P", "push", where) || hasRow(rows, "<C-p>", "force push", where) {
			t.Errorf("push rows for %s", where)
		}
	}
}

func openedPRCommits(t *testing.T) (*prEnv, *harness) {
	t.Helper()
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 40)
	h.command("pr")
	h.keys("c")
	h.finishOps()
	if !strings.Contains(squash(h.screen()), "pr(2) > commits(1) #7") || h.a.stackPR() == nil {
		t.Fatalf("no commit table of a pull request:\n%s", h.screen())
	}
	return e, h
}

func TestPushKeysDoNothingInTheCommitTableOfAPullRequestAndItsDiff(t *testing.T) {
	_, h := openedPRCommits(t)
	h.wantPushKeys("pull request commit table body", false)
	h.keys("<Tab>")
	if h.table().bodyFocused {
		t.Fatal("the tree has no focus")
	}
	h.wantPushKeys("pull request commit table tree", false)
	h.keys("<Tab>", "<CR>")
	h.finishOps()
	d := h.diff()
	if h.a.stackPR() == nil || !strings.Contains(squash(h.screen()), "commits(1) #7 > diff(") {
		t.Fatalf("no commit diff of a pull request:\n%s", h.screen())
	}
	h.wantPushKeys("pull request commit diff body", false)
	if !d.bodyFocused {
		t.Fatal("the body has no focus")
	}
	h.keys("<Tab>")
	h.wantPushKeys("pull request commit diff tree", false)
}

func TestPushKeysDoNothingOnACommentCardOfAPullRequestDiff(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.openSubmit(t)
	h.comment(diff.Added, "TWO", "Look here")
	h.finishOps()
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on the card")
	}
	h.wantPushKeys("pull request comment card", false)
}

func TestPushKeysDoNothingInTheMergeRequestList(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitLabList()
	h := e.harness(140, 40)
	h.command("mr")
	if h.top().name() != "mr" {
		t.Fatalf("top screen is %s", h.top().name())
	}
	h.wantPushKeys("merge request list", false)
}

func TestPushKeysDoNothingInTheReviewViewOfAPullRequest(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 40)
	openedPR(t, e, h)
	h.command("review")
	if h.top().name() != "review" || h.a.stackPR() == nil {
		t.Fatalf("top screen is %s", h.top().name())
	}
	h.wantPushKeys("pull request review", false)
}

func TestPushKeysTypedDuringAResetInTheTagsTableStartNothing(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, pushFixture(t), 120, 40)
	h.command("tags")
	cmd := h.a.showDiff(headWorktree(), "", "", modeReset)
	reads := len(h.a.inflight)
	for _, key := range []string{"P", "<C-p>"} {
		h.keys(key)
		h.checkIdle("tags table during a reset, "+key, viewLoadingText, reads)
	}
	h.finishOps()
	h.run(cmd)
}

func TestPushKeysWorkInTheDiffOfATagAndOfAStash(t *testing.T) {
	t.Parallel()
	r := pushFixture(t)
	r.Write("c.txt", "stashed\n")
	r.Git("stash", "push", "-q")
	h := newTableHarness(t, r, 120, 40)
	for _, name := range []string{"tags", "stash"} {
		h.command(name)
		h.table()
		h.keys("<CR>")
		h.finishOps()
		h.diff()
		h.wantPushKeys(name+" diff", true)
		h.keys("<Esc>")
	}
}

func TestKeysViewOverAPullRequestViewShowsNoPushRow(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 40)
	openedPR(t, e, h)
	h.keys("?")
	rows := allKeys(keysView(t, h))
	if hasRow(rows, "P", "push", ":diff") || hasRow(rows, "<C-p>", "force push", ":diff") {
		t.Errorf("push rows over a pull request diff:\n%s", linesOf(visibleKeys(keysView(t, h))))
	}
	if !hasRow(rows, "P", "push", ":branches") {
		t.Error("no push row for :branches")
	}
	h.keys("<Esc>", "<Esc>", "<Esc>")
	_, h = openedPRCommits(t)
	h.keys("?")
	rows = allKeys(keysView(t, h))
	if hasRow(rows, "P", "push", ":commits") || hasRow(rows, "<C-p>", "force push", ":commits") {
		t.Error("push rows over the commit table of a pull request")
	}
	h.keys("<Esc>", "<Esc>", "<CR>")
	h.finishOps()
	if _, ok := h.top().(*diffScreen); !ok {
		t.Fatalf("top screen is %s", h.top().name())
	}
	h.keys("?")
	if hasRow(allKeys(keysView(t, h)), "P", "push", ":diff") {
		t.Error("push row over a commit diff of a pull request")
	}
}

func TestKeysViewOverALocalViewShowsThePushRows(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, pushFixture(t), 120, 40)
	for _, where := range []string{"changes", "branches", "commits"} {
		if where != "changes" {
			h.command(where)
			h.table()
		}
		h.keys("?")
		s := keysView(t, h)
		if s.tb.Filter() != ":"+where {
			t.Fatalf("filter %q", s.tb.Filter())
		}
		rows := visibleKeys(s)
		if !hasRow(rows, "P", "push", ":"+where) || !hasRow(rows, "<C-p>", "force push", ":"+where) {
			t.Errorf("no push rows over %s:\n%s", where, linesOf(rows))
		}
		h.keys("<Esc>", "<Esc>")
	}
}
