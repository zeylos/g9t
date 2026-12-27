package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

func TestStartRuleOpensTheChangesScreenForEachKindOfChange(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		repo   func(t *testing.T) *testutil.Repo
		listed string
	}{
		{"staged change", stagedOnlyRepo, "a.txt M ●"},
		{"unstaged change", func(t *testing.T) *testutil.Repo {
			r := cleanRepo(t)
			r.Write("a.txt", "two\n")
			return r
		}, "a.txt M ○"},
		{"untracked file", func(t *testing.T) *testutil.Repo {
			r := cleanRepo(t)
			r.Write("new.txt", "new\n")
			return r
		}, "new.txt ? ○"},
		{"staged then changed", func(t *testing.T) *testutil.Repo {
			r := stagedOnlyRepo(t)
			r.Write("a.txt", "three\n")
			return r
		}, "a.txt M ◐"},
		{"staged file with no commit", newEmptyRepo, "staged.txt A ●"},
		{"merge conflict", func(t *testing.T) *testutil.Repo {
			r, _ := mergeConflictRepo(t)
			return r
		}, "c.txt U ○"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, c.repo(t), 120, 36)
			h.wantChangesScreen()
			if len(h.a.stack) != 1 {
				t.Errorf("the stack holds %d views", len(h.a.stack))
			}
			h.has(c.listed)
			h.hasNot("Working tree is clean")
		})
	}
}

func TestStartRuleOpensTheCommitTableWhenTheRepositoryIsClean(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]*testutil.Repo{"commits": cleanRepo(t), "no commit": testutil.NewRepo(t)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, r, 120, 36)
			h.wantCommitsStart()
			if got := h.message(); got != "Working tree is clean" {
				t.Errorf("message %q", got)
			}
		})
	}
}

func TestStartRuleKeepsTheCommentRuleInTheChangesScreen(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	draftComment(t, r, wt("a.txt", 1, "Only a comment."))
	h := newHarness(t, r, 120, 36)
	h.wantChangesScreen()
	h.has("a.txt")
	h.hasNot("Working tree is clean")

	hidden := cleanRepo(t)
	c := wt("a.txt", 1, "Other pair.")
	c.Source = review.Source{Kind: review.SourceCommit, Hash: "0123456789abcdef0123456789abcdef01234567"}
	draftComment(t, hidden, c)
	h = newHarness(t, hidden, 120, 36)
	h.wantCommitsStart()
}

func TestStartRuleShowsTheChangesScreenAfterCd(t *testing.T) {
	t.Parallel()
	dirty, clean := cleanRepo(t), cleanRepo(t)
	dirty.Write("a.txt", "changed\n")
	h := newHarness(t, clean, 120, 36)
	h.wantCommitsStart()
	h.command("cd " + rootOf(t, dirty.Dir))
	h.wantChangesScreen()
	h.has("a.txt M ○")
}

func TestStartPlaceholderIsTheChangesScreen(t *testing.T) {
	t.Parallel()
	h, start := newHarnessLazy(t, changesRepo(t), 120, 36, testConfig())
	h.has(loadingText)
	if d, ok := h.top().(*diffScreen); !ok || !d.inChanges() {
		t.Fatalf("view %q", h.a.viewPath())
	}
	h.run(start)
	h.wantChangesScreen()
	h.hasNot(loadingText)
}
