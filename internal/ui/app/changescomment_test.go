package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

func (h *harness) openReviewComment(c review.Comment) {
	h.t.Helper()
	h.seed(c)
	h.command("review")
	h.keys("<CR>")
}

func (h *harness) wantCardOf(body string) {
	h.t.Helper()
	id, ok := h.diff().dv.CursorCard()
	if got, _ := h.a.rv.rev.Find(id); !ok || got.Body != body {
		h.t.Fatalf("the cursor is not on the card %q:\n%s", body, h.screen())
	}
}

func TestOpenCommentOfTheWorkingTreeOpensTheChangesScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openReviewComment(wt("f.txt", 25, "In the tree", "W25"))
	h.wantChangesScreen()
	if d := h.diff(); d.path != "f.txt" {
		t.Errorf("path %q", d.path)
	}
	h.wantCardOf("In the tree")
}

func TestOpenCommentOfTheIndexOpensTheChangesScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openReviewComment(review.Comment{Path: "f.txt", Source: review.Source{Kind: review.SourceIndex}, StartLine: 3, EndLine: 3, LineText: []string{"S3"}, Body: "In the index"})
	h.wantChangesScreen()
	if d := h.diff(); d.path != "f.txt" {
		t.Errorf("path %q", d.path)
	}
	h.wantCardOf("In the index")
}

func TestOpenCommentOfTheIndexWithAStaleCardGoesToTheIndexLine(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("f.txt", stageLines(100, nil))
	r.Commit("first")
	r.Write("f.txt", stageLines(100, map[int]string{98: "S98"}))
	r.Git("add", "f.txt")
	r.Write("f.txt", "u1\nu2\nu3\n"+stageLines(100, map[int]string{98: "S98"}))
	cfg := testConfig()
	cfg.Diff.FullFile = false
	h := newHarnessConfig(t, r, 140, 36, cfg)
	// The card has no row, as for a stale comment. The index line 50 is the line 53 of the working tree.
	h.run(h.a.showDiffAt(changesPair(), "", "", modePush, &diffWant{path: "f.txt", card: "gone", line: 50, index: true}))
	h.wantChangesScreen()
	h.wantCursor("f.txt  l50")
}

func TestOpenCommentOfAFileOnlyInTheIndexOpensTheChangesScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openReviewComment(review.Comment{Path: "s.txt", Source: review.Source{Kind: review.SourceIndex}, StartLine: 1, EndLine: 1, LineText: []string{"staged new"}, Body: "New file"})
	h.wantChangesScreen()
	h.wantCardOf("New file")
}

func TestOpenCommentOfACommitKeepsTheCommitPair(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	hash := r.Git("rev-parse", "HEAD")
	h.openReviewComment(review.Comment{Path: "f.txt", Source: review.Source{Kind: review.SourceCommit, Hash: hash}, StartLine: 1, EndLine: 1, LineText: []string{"l01"}, Body: "In a commit"})
	d := h.diff()
	if d.inChanges() || d.pair.Kind != git.PairCommit {
		t.Fatalf("view %q, want the commit pair", h.a.viewPath())
	}
}

func TestOpenCommentOfAFileWithNoChangeShowsItInTheChangesScreen(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	r.Write("quiet.txt", "q1\nq2\n")
	r.Git("add", "quiet.txt")
	r.Commit("quiet")
	r.Write("w.txt", "w one\nw three\n")
	h := newHarness(t, r, 140, 36)
	h.openReviewComment(wt("quiet.txt", 2, "On a quiet file", "q2"))
	h.wantChangesScreen()
	if d := h.diff(); d.path != "quiet.txt" {
		t.Errorf("path %q", d.path)
	}
}
