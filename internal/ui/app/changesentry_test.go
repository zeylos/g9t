package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

func (h *harness) wantChangesScreen() {
	h.t.Helper()
	d, ok := h.top().(*diffScreen)
	if !ok || !d.inChanges() || d.name() != changesName {
		h.t.Fatalf("view %q, want the changes screen", h.a.viewPath())
	}
}

func (h *harness) wantOrdinaryPair(base, compare git.Side) *diffScreen {
	h.t.Helper()
	d, ok := h.top().(*diffScreen)
	if !ok || d.inChanges() || d.pair.Kind != git.PairSides || d.pair.Base != base || d.pair.Compare != compare {
		h.t.Fatalf("view %q, want an ordinary diff of %v against %v", h.a.viewPath(), base, compare)
	}
	return d
}

func TestDiffWithNoArgumentOpensTheChangesScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("tags")
	h.command("diff")
	h.wantChangesScreen()
	if len(h.a.stack) != 1 {
		t.Errorf("the stack holds %d views, want 1", len(h.a.stack))
	}
	h.has("f.txt M ◐", "s.txt A ●", "w.txt M ○")
}

func TestChangesCommandOpensTheChangesScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("branches")
	h.command("changes")
	h.wantChangesScreen()
}

func TestDiffHeadIndexIsAnOrdinaryPair(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("diff HEAD INDEX")
	h.wantOrdinaryPair(git.Ref("HEAD"), git.Index())
	h.legendHas("Compare: index (main)")
	h.has("f.txt M", "s.txt A")
	h.hasNot("w.txt")
	if strings.Contains(h.screen(), "●") || strings.Contains(h.screen(), "○") {
		t.Errorf("an ordinary pair shows marks:\n%s", h.screen())
	}
}

func TestDiffIndexWorktreeIsAnOrdinaryPair(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("diff INDEX WORKTREE")
	h.wantOrdinaryPair(git.Index(), git.Worktree())
	h.legendHas("Base: index", "Compare: working tree (main)")
	h.has("f.txt M", "w.txt M")
	h.hasNot("s.txt")
}

func TestDiffWithOneRefKeepsItsPair(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("diff HEAD")
	h.wantOrdinaryPair(git.Ref("HEAD"), git.Worktree())
	h.legendHas("Base: HEAD", "Compare: working tree (main)")
}

func TestChangesScreenTexts(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("diff")
	h.legendHas("Base: HEAD", "Compare: working tree (main)", "<C> commit", "<P> push", "<s> stage", "<u> unstage")
	if got := h.treeTitle(); !strings.HasPrefix(strings.TrimSpace(got), "Changes") || strings.Contains(got, "Unstaged") {
		t.Errorf("tree title %q, want Changes", got)
	}
	h.hasNot("Unstaged - 1", "Staged - 2", "<1>", "<2>")
	l := squash(h.legend())
	for _, no := range []string{"<S>", "<U>", "<C-x>"} {
		if strings.Contains(l, no) {
			t.Errorf("the legend shows %s: %s", no, l)
		}
	}
}

func TestChangesScreenLegendHidesStageKeysOnACard(t *testing.T) {
	t.Parallel()
	h := changesView(t, changesRepo(t))
	h.openBody("f.txt")
	h.keys("c")
	h.typeText("note")
	h.keys("<C-s>")
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on the card")
	}
	l := squash(h.legend())
	if !strings.Contains(l, "<C> commit") || strings.Contains(l, "<s> stage") || strings.Contains(l, "<u> unstage") {
		t.Errorf("legend on a card: %s", l)
	}
}

func TestChangesScreenEmptyState(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 140, 36)
	h.command("diff")
	h.wantChangesScreen()
	h.has("No changes")
	if got := h.message(); got != "Working tree is clean" {
		t.Errorf("message %q", got)
	}
}

func TestChangesScreenEmptiesWhenTheLastChangeGoes(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := changesView(t, r)
	r.Git("add", "-A")
	r.Commit("all")
	h.keys("<C-l>")
	h.settle()
	h.wantChangesScreen()
	h.has("No changes")
	if got := h.diff().tr.Len(); got != 0 {
		t.Errorf("the tree lists %d files", got)
	}
}

func TestOrdinaryPairsHaveNoChangesTexts(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("diff HEAD INDEX")
	if got := h.treeTitle(); strings.HasPrefix(strings.TrimSpace(got), "Changes") {
		t.Errorf("tree title %q", got)
	}
	l := squash(h.legend())
	if strings.Contains(l, "<s> stage") || strings.Contains(l, "<u> unstage") {
		t.Errorf("legend of an ordinary pair: %s", l)
	}
	if !strings.Contains(l, "<C> commit") {
		t.Errorf("legend of HEAD INDEX has no commit: %s", l)
	}
}

func TestKeysOneAndTwoDoNothing(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.wantChangesScreen()
	before := h.screen()
	for _, k := range []string{"1", "2"} {
		h.keys(k)
		h.wantChangesScreen()
		h.wantNoWarning()
		if got := h.screen(); got != before {
			t.Errorf("key %s changed the screen:\n%s", k, got)
		}
	}
	h.command("diff HEAD INDEX")
	for _, k := range []string{"1", "2"} {
		h.keys(k)
		h.wantOrdinaryPair(git.Ref("HEAD"), git.Index())
		h.wantNoWarning()
	}
	h.command("branches")
	for _, k := range []string{"1", "2"} {
		h.keys(k)
		h.wantNoWarning()
		if _, ok := h.top().(*tableScreen); !ok {
			t.Fatalf("view %q after %s", h.a.viewPath(), k)
		}
	}
	if _, bound := h.binding(nil, "show-unstaged"); bound {
		t.Error("the action show-unstaged exists")
	}
}

// refusalCheck checks that s, S, u, U and <C-x> refuse in the open screen, in the body and in the tree, and change nothing in git.
func refusalCheck(t *testing.T, h *harness, r *testutil.Repo) {
	t.Helper()
	index, status := r.Git("diff", "--cached"), r.Git("status", "--porcelain")
	want := map[string]string{
		"s":     "Stage works in the changes view (:diff)",
		"S":     "Stage works in the changes view (:diff)",
		"u":     "Unstage works in the changes view (:diff)",
		"U":     "Unstage works in the changes view (:diff)",
		"<C-x>": "Discard works in the changes view (:diff)",
	}
	for _, focusTree := range []bool{false, true} {
		if focusTree != !h.diff().bodyFocused {
			h.keys("<Tab>")
		}
		for _, k := range []string{"s", "S", "u", "U", "<C-x>"} {
			if focusTree && (k == "S" || k == "U") {
				continue
			}
			h.keys(k)
			if got := h.message(); got != want[k] {
				t.Errorf("tree=%v key %s: message %q, want %q", focusTree, k, got, want[k])
			}
			h.noOp()
		}
	}
	if r.Git("diff", "--cached") != index || r.Git("status", "--porcelain") != status {
		t.Error("a refused key changed the repository")
	}
}

func TestStageKeysRefuseInOrdinaryPairs(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"diff HEAD", "diff HEAD INDEX", "diff INDEX WORKTREE", "diff HEAD~1 HEAD"} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			r := changesRepo(t)
			r.Git("commit", "-q", "-m", "second", "--", "s.txt")
			r.Write("s.txt", "staged new\nmore\n")
			r.Git("add", "s.txt")
			h := newHarness(t, r, 140, 36)
			h.command(line)
			if h.diff().inChanges() {
				t.Fatalf("%s opened the changes screen", line)
			}
			refusalCheck(t, h, r)
		})
	}
}

func TestStageKeysRefuseInACommitDiff(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 140, 30)
	h.command("commits")
	h.keys("<CR>")
	if d := h.diff(); d.inChanges() || d.pair.Kind != git.PairCommit {
		t.Fatalf("view %q", h.a.viewPath())
	}
	refusalCheck(t, h, r)
}

func TestStageKeysRefuseInARangeDiff(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 140, 30)
	h.command("commits")
	h.keys("V", "j", "<CR>")
	if d := h.diff(); d.inChanges() || d.pair.Kind != git.PairCommit || d.pair.Base.Ref == "" {
		t.Fatalf("view %q", h.a.viewPath())
	}
	refusalCheck(t, h, r)
}

func TestStageKeysRefuseInAStashDiff(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Write("a.txt", "one\ntwo\n")
	r.Git("stash", "push", "-q")
	r.Write("b.txt", "work\n")
	h := newTableHarness(t, r, 140, 30)
	h.command("stash")
	h.keys("<CR>")
	if d := h.diff(); d.inChanges() || d.pair.Kind != git.PairStash {
		t.Fatalf("view %q", h.a.viewPath())
	}
	refusalCheck(t, h, r)
}

func TestStageKeysRefuseInAPullRequestDiff(t *testing.T) {
	e := newPREnv(t, prRemoteURL)
	e.answerGitHub(e.head)
	h := e.harness(140, 30)
	openedPR(t, e, h)
	if h.diff().inChanges() {
		t.Fatal("a pull request opened the changes screen")
	}
	refusalCheck(t, h, e.repo)
}

func TestStageKeysRefuseOnAPlainFileTreeRow(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.command("diff HEAD")
	h.keys("<Tab>")
	h.keys("s")
	h.wantExactMessage("Stage works in the changes view (:diff)")
	h.noOp()
}

func TestCommitKeyInTheChangesScreenAndHeadIndex(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"diff", "diff HEAD INDEX"} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, changesRepo(t), 140, 36)
			h.command(line)
			h.keys("C")
			if h.boxOpen() == nil {
				t.Fatalf("no commit box after C in %q:\n%s", line, h.screen())
			}
			h.hasNot("Commit works in the changes view")
		})
	}
}

func TestCommitKeyRefusesInOtherViews(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"diff HEAD", "diff INDEX WORKTREE", "branches", "commits"} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, changesRepo(t), 140, 36)
			h.command(line)
			h.keys("C")
			h.wantExactMessage("Commit works in the changes view (:diff)")
			if h.boxOpen() != nil {
				t.Error("a commit box opened")
			}
		})
	}
}

func TestPushKeyWorksInTheChangesScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.keys("P")
	if got := h.message(); strings.Contains(got, "works in the changes view") {
		t.Errorf("message %q", got)
	}
}
