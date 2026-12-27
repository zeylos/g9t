package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

func (h *harness) hold(msg tea.Msg) tea.Cmd {
	h.t.Helper()
	_, cmd := h.a.Update(msg)
	return cmd
}

// typedBeforeLoad opens the view with the command and presses the keys before the load result arrives.
func typedBeforeLoad(t *testing.T, r *testutil.Repo, command string, ks ...string) *harness {
	t.Helper()
	h := newHarness(t, r, 120, 36)
	h.keys(":")
	h.typeText(command)
	cmd := h.hold(keyMsg("<CR>"))
	h.keys(ks...)
	h.run(cmd)
	h.settle()
	return h
}

func typedAfterLoad(t *testing.T, r *testutil.Repo, command string, ks ...string) *harness {
	t.Helper()
	h := newHarness(t, r, 120, 36)
	h.command(command)
	h.keys(ks...)
	h.settle()
	return h
}

func checkTypeAhead(t *testing.T, r *testutil.Repo, command string, ks ...string) {
	t.Helper()
	got := typedBeforeLoad(t, r, command, ks...)
	want := typedAfterLoad(t, r, command, ks...)
	still := typedAfterLoad(t, r, command)
	if got.screen() != want.screen() {
		t.Errorf("keys before the load:\n%s\nkeys after the load:\n%s", got.screen(), want.screen())
	}
	if want.screen() == still.screen() {
		t.Errorf("the keys %v do not move anything in %q", ks, command)
	}
	if len(got.a.ahead) != 0 {
		t.Errorf("%d actions stay in the queue", len(got.a.ahead))
	}
}

func TestTypeAheadBranches(t *testing.T) {
	t.Parallel()
	checkTypeAhead(t, branchRepo(t), "branches", "j", "j", "j", "j")
}

func TestTypeAheadCommitsBottom(t *testing.T) {
	t.Parallel()
	checkTypeAhead(t, branchRepo(t), "commits", "G")
}

func TestTypeAheadDiffHunks(t *testing.T) {
	t.Parallel()
	checkTypeAhead(t, dirtyRepo(t), "diff", "J", "J", "J", "J", "J")
}

func TestTypeAheadWaitsForTheFileOfAHunkStep(t *testing.T) {
	t.Parallel()
	checkTypeAhead(t, dirtyRepo(t), "diff", "J", "J", "J")
}

func TestTypeAheadSkipsOpenAction(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	h.keys(":")
	h.typeText("branches")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("<CR>", "j")
	if len(h.a.ahead) != 1 {
		t.Errorf("queue %v, want one motion", h.a.ahead)
	}
	h.run(cmd)
	if len(h.a.stack) != 1 || h.top().name() != "branches" || h.a.opening != nil {
		t.Errorf("<CR> ran: view %q", h.a.viewPath())
	}
}

func TestTypeAheadStopsOnEscape(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	h.keys(":")
	h.typeText("branches")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("j", "j", "<Esc>")
	h.run(cmd)
	h.settle()
	still := typedAfterLoad(t, branchRepo(t), "branches")
	if h.screen() != still.screen() {
		t.Errorf("the queue ran after <Esc>:\n%s", h.screen())
	}
}

func TestTypeAheadHasALimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	h.keys(":")
	h.typeText("branches")
	cmd := h.hold(keyMsg("<CR>"))
	for i := 0; i < 100; i++ {
		h.keys("j")
	}
	if len(h.a.ahead) != aheadLimit {
		t.Errorf("queue has %d actions, want %d", len(h.a.ahead), aheadLimit)
	}
	h.run(cmd)
}

func TestTypeAheadIgnoresRefresh(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 36)
	h.command("branches")
	cmd := h.hold(keyMsg("R"))
	h.keys("j")
	if len(h.a.ahead) != 0 {
		t.Errorf("queue %v during a refresh", h.a.ahead)
	}
	h.run(cmd)
}

func TestFirstFrameShowsLoading(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	body := strings.Join(h.bodyLines(), "\n")
	if n := strings.Count(body, "Loading..."); n < 2 {
		t.Errorf("body and tree must show Loading...:\n%s", h.screen())
	}
	if h.message() != "Loading changes..." {
		t.Errorf("message %q", h.message())
	}
	h.legendHas("View: changes", "Base: HEAD")
	h.run(start)
	if h.message() != "" || strings.Contains(h.screen(), "Loading...") {
		t.Errorf("Loading... stays after the load:\n%s", h.screen())
	}
}

func TestFirstFrameKeepsAWarning(t *testing.T) {
	t.Parallel()
	h, start := newHarnessWarnings(t, dirtyRepo(t), 120, 36, testConfig(), []string{"config: bad key"})
	h.run(start)
	if h.message() != "config: bad key" {
		t.Errorf("message %q", h.message())
	}
}

func TestLoadingMessageShowsWhileTheFileListLoads(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, dirtyRepo(t), 120, 36, testConfig())
	var held tea.Msg
	queue := []tea.Cmd{start}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, m...)
		case loaded[git.Changes]:
			held = m
		default:
			_, next := h.a.Update(m)
			queue = append(queue, next)
		}
	}
	if held == nil {
		t.Fatal("no file list result")
	}
	if h.message() != "Loading changes..." {
		t.Errorf("message %q while the files load", h.message())
	}
	h.send(held)
	if h.message() != "" {
		t.Errorf("message %q after the load", h.message())
	}
}

func TestCardAgeFollowsTheClock(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.openFile("a.go")
	c := wt("a.go", 10, "Return the error.", a1Text)
	c.CreatedAt = fixedNow.Add(-12 * time.Minute)
	h.seed(c)
	if !strings.Contains(h.screen(), "draft · L10 · 12m") {
		t.Fatalf("no card with the age:\n%s", h.screen())
	}
	h.a.now = func() time.Time { return fixedNow.Add(3 * time.Minute) }
	h.poll()
	if !strings.Contains(h.screen(), "draft · L10 · 15m") {
		t.Errorf("the age did not change:\n%s", h.screen())
	}
}

func TestLegendCountsOfLowerViewsAreCurrent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.seed(wt("b.go", 6, "First.", b0Text))
	h.command("review")
	h.keys("<CR>")
	h.legendHas("review(1) > changes(")
	h.openFile("a.go")
	h.comment(diff.Added, `"new", 1`, "Second.")
	h.legendHas("review(2) > changes(")
	h.a.rv.rev.Comments = h.a.rv.rev.Comments[:1]
	h.legendHas("review(1) > changes(")
}

func TestOpenSelectsTheFirstFileWithAChange(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("0.txt", "keep\n")
	r.Write("b.txt", "one\n")
	r.Commit("first")
	r.Write("b.txt", "one\ntwo\n")
	c := wt("0.txt", 1, "Only a comment.", "keep")
	c.ID, c.State, c.CreatedAt = review.NewID(), review.Draft, fixedNow
	c.UpdatedAt = c.CreatedAt
	_, err := review.Open(draftPath(r)).Update(func(rv *review.Review) error {
		rv.Comments = append(rv.Comments, c)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, r, 120, 36)
	if got := h.diff().path; got != "b.txt" {
		t.Errorf("first file %q, want b.txt", got)
	}
	if !has(h.diff().extra, "0.txt") {
		t.Errorf("the comment file is not listed: %v", h.diff().extra)
	}
}

func TestOpenSelectsACommentFileWhenNothingChanged(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("0.txt", "keep\n")
	r.Commit("first")
	c := wt("0.txt", 1, "Only a comment.", "keep")
	c.ID, c.State, c.CreatedAt = review.NewID(), review.Draft, fixedNow
	c.UpdatedAt = c.CreatedAt
	if _, err := review.Open(draftPath(r)).Update(func(rv *review.Review) error {
		rv.Comments = append(rv.Comments, c)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, r, 120, 36)
	if got := h.diff().path; got != "0.txt" {
		t.Errorf("file %q, want 0.txt", got)
	}
}

func TestCommitRangeTreeTitle(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("V", "j", "<CR>")
	third := r.Git("rev-parse", "--short", "HEAD")
	first := r.Git("rev-parse", "--short", "HEAD~2")
	h.has("Commits " + first + ".." + third)
	h.hasNot("Commit " + third)
}

func TestCommitRangeFromRootTreeTitle(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("V", "G", "<CR>")
	h.has("Commits root.." + r.Git("rev-parse", "--short", "HEAD"))
}

func TestSingleCommitTreeTitle(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("<CR>")
	h.has("Commit " + r.Git("rev-parse", "--short", "HEAD"))
}

func TestModeChangeShowsAMessage(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("run.sh", "echo hi\n")
	r.Commit("first")
	if err := os.Chmod(filepath.Join(r.Dir, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, r, 120, 36)
	if h.diff().path != "run.sh" {
		t.Fatalf("file %q", h.diff().path)
	}
	h.has("Mode change: 100644 to 100755")
	h.hasNot("No changes")
}

func TestTypeAheadDiffFromATable(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	run := func(before bool) *harness {
		h := newHarness(t, r, 120, 36)
		h.command("branches")
		h.keys(":")
		h.typeText("diff")
		var cmd tea.Cmd
		if before {
			cmd = h.hold(keyMsg("<CR>"))
		} else {
			h.keys("<CR>")
		}
		h.keys("J", "J", "J")
		h.run(cmd)
		return h
	}
	got, want := run(true), run(false)
	if got.screen() != want.screen() {
		t.Errorf("keys before the load:\n%s\nkeys after the load:\n%s", got.screen(), want.screen())
	}
}
