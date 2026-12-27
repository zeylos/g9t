package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

func stagedOnlyRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := cleanRepo(t)
	r.Write("a.txt", "two\n")
	r.Git("add", "a.txt")
	return r
}

func (h *harness) wantCommitsStart() {
	h.t.Helper()
	if _, ok := h.top().(*tableScreen); !ok || len(h.a.stack) != 1 || h.top().name() != kindCommits {
		h.t.Fatalf("view %q, want the commits view", h.a.viewPath())
	}
}

// The start view is the changes view, also when only staged changes exist.
func TestStartShowsStagedViewWhenOnlyStagedChanges(t *testing.T) {
	t.Parallel()
	h := newHarness(t, stagedOnlyRepo(t), 120, 36)
	h.wantView(false)
	if h.message() != "" {
		t.Errorf("message %q", h.message())
	}
	h.has("a.txt")
	h.keys("1")
	h.wantView(false)
	if h.message() != "" {
		t.Errorf("message after 1: %q", h.message())
	}
}

// The start view is the changes view when the repository has no commit.
func TestStartShowsStagedViewWithoutCommit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, newEmptyRepo(t), 120, 36)
	h.wantView(false)
	h.has("staged.txt")
}

func TestStartShowsCommitsViewWhenClean(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 36)
	h.wantCommitsStart()
	h.has("first")
	if h.message() != "Working tree is clean" {
		t.Errorf("message %q", h.message())
	}
}

func TestStartShowsNoCommitsWhenClean(t *testing.T) {
	t.Parallel()
	h := newHarness(t, testutil.NewRepo(t), 120, 36)
	h.wantCommitsStart()
	h.has("No commits")
	if h.message() != "Working tree is clean" {
		t.Errorf("message %q", h.message())
	}
}

// The start view is the changes view for an untracked file.
func TestStartShowsUnstagedViewForUntrackedFile(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Write("new.txt", "new\n")
	h := newHarness(t, r, 120, 36)
	h.wantView(false)
	h.has("new.txt")
}

// The start view is the changes view for staged and unstaged changes. The key 2 does nothing.
func TestStartShowsUnstagedViewForStagedAndUnstagedChanges(t *testing.T) {
	t.Parallel()
	r := stagedOnlyRepo(t)
	r.Write("b.txt", "b\n")
	r.Write("a.txt", "three\n")
	h := newHarness(t, r, 120, 36)
	h.wantView(false)
	h.has("a.txt", "b.txt")
	h.keys("2")
	h.wantView(false)
	h.has("a.txt", "b.txt")
}

// The start view is the changes view for a merge conflict.
func TestStartShowsUnstagedViewForConflict(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Git("checkout", "-q", "-b", "other")
	r.Write("a.txt", "other\n")
	r.Commit("other")
	r.Git("checkout", "-q", "main")
	r.Write("a.txt", "main\n")
	r.Commit("main")
	if _, err := r.GitErr("merge", "other"); err == nil {
		t.Fatal("the merge did not conflict")
	}
	h := newHarness(t, r, 120, 36)
	h.wantView(false)
}

// :diff opens the changes view, with `No changes`, in a clean repository.
func TestDiffCommandShowsEmptyUnstagedViewInCleanRepository(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 36)
	h.command("diff")
	h.wantView(false)
	h.has("No changes")
}

func TestStartKeepsPlaceholderUntilCommitsViewIsReady(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, cleanRepo(t), 120, 36, testConfig())
	h.has(loadingText)
	h.run(start)
	h.hasNot(loadingText, "No changes")
	h.wantCommitsStart()
}

func TestStartViewShowsOverCommitsView(t *testing.T) {
	t.Parallel()
	h, start := newHarnessDetail(t, cleanRepo(t), 120, 36, testConfig(), nil, "Configuration error\n\nCause: x")
	h.run(start)
	if h.top().name() != "configuration" || len(h.a.stack) != 2 {
		t.Fatalf("view %q", h.a.viewPath())
	}
	if _, ok := h.a.stack[0].scr.(*tableScreen); !ok {
		t.Errorf("the commits view is not under the start view: %q", h.a.viewPath())
	}
}

func TestStartCommitsViewKeepsTheViewsAbove(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, cleanRepo(t), 120, 36, testConfig())
	h.keys("?")
	h.run(start)
	if len(h.a.stack) != 2 || h.top().name() != "keys" {
		t.Fatalf("view %q", h.a.viewPath())
	}
	if _, ok := h.a.stack[0].scr.(*tableScreen); !ok {
		t.Errorf("the commits view is not under the keys view: %q", h.a.viewPath())
	}
}

func TestCdToCleanRepositoryShowsCommitsView(t *testing.T) {
	t.Parallel()
	clean := cleanRepo(t)
	h := newHarness(t, shortRepo(t), 100, 30)
	h.command("cd " + clean.Dir)
	h.wantCommitsStart()
	if !strings.Contains(h.screen(), "first") {
		t.Errorf("the commits do not show:\n%s", h.screen())
	}
}

func TestStartCleanKeepsConfigWarning(t *testing.T) {
	t.Parallel()
	h, start := newHarnessWarnings(t, cleanRepo(t), 120, 36, testConfig(), []string{"Unknown key foo"})
	h.run(start)
	h.wantCommitsStart()
	if h.message() != "Unknown key foo" {
		t.Errorf("message %q", h.message())
	}
}

func TestCdToCleanRepositoryKeepsRepositoryMessage(t *testing.T) {
	t.Parallel()
	clean := cleanRepo(t)
	h := newHarness(t, shortRepo(t), 100, 30)
	h.command("cd " + clean.Dir)
	h.wantCommitsStart()
	if want := "Repository: " + rootOf(t, clean.Dir); h.message() != want {
		t.Errorf("message %q, want %q", h.message(), want)
	}
}

func TestStartCleanLoadsReviewForAgentPrompt(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 120, 36)
	h.wantCommitsStart()
	h.seed(wt("a.txt", 1, "Check this."))
	h.command("review")
	h.keys("yt")
	if got := h.copied(); len(got) != 1 || !strings.Contains(got[0], "Check this.") {
		t.Errorf("copied %q, message %q", got, h.message())
	}
}

func draftComment(t *testing.T, r *testutil.Repo, c review.Comment) {
	t.Helper()
	c.ID, c.State, c.CreatedAt = review.NewID(), review.Draft, fixedNow
	c.UpdatedAt = c.CreatedAt
	if _, err := review.Open(draftPath(r)).Update(func(rv *review.Review) error {
		rv.Comments = append(rv.Comments, c)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The start view is the changes view for a clean tree with a comment.
func TestStartShowsUnstagedViewForCleanTreeWithComment(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	draftComment(t, r, wt("a.txt", 1, "Only a comment."))
	h := newHarness(t, r, 120, 36)
	h.wantView(false)
	h.has("a.txt")
	h.hasNot("Working tree is clean")
}

func TestStartShowsCommitsViewForCleanTreeWithHiddenComment(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	c := wt("a.txt", 1, "Other pair.")
	c.Source = review.Source{Kind: review.SourceCommit, Hash: "0123456789abcdef0123456789abcdef01234567"}
	draftComment(t, r, c)
	h := newHarness(t, r, 120, 36)
	h.wantCommitsStart()
	if h.message() != "Working tree is clean" {
		t.Errorf("message %q", h.message())
	}
}

// The start view is the changes view for a staged change with a comment.
func TestStartShowsStagedViewForStagedChangeWithComment(t *testing.T) {
	t.Parallel()
	r := stagedOnlyRepo(t)
	draftComment(t, r, wt("other.txt", 1, "A comment."))
	h := newHarness(t, r, 120, 36)
	h.wantView(false)
}

// :cd opens the changes view for a clean repository with a comment.
func TestCdShowsUnstagedViewForCleanRepositoryWithComment(t *testing.T) {
	t.Parallel()
	first, second := cleanRepo(t), cleanRepo(t)
	draftComment(t, second, wt("a.txt", 1, "Only a comment."))
	h := newHarness(t, first, 120, 36)
	h.wantCommitsStart()
	h.command("cd " + rootOf(t, second.Dir))
	h.wantView(false)
	h.has("a.txt")
	h.hasNot("Working tree is clean")
}
