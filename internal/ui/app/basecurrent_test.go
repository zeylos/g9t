package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

// baseRepo has `main` with one commit after the fork, `feature` with two own commits, and the branches `old` (at the fork) and `topic`.
// The worktree has a staged file, an unstaged change and an untracked file.
func baseRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Write("w.txt", "work\n")
	r.Commit("root")
	r.Git("branch", "old")
	r.Git("tag", "v0")
	r.Git("checkout", "-q", "-b", "feature")
	r.Write("f1.txt", "f1 line\n")
	r.Commit("feature one")
	r.Write("f2.txt", "f2 line\n")
	r.Commit("feature two")
	r.Git("checkout", "-q", "-b", "topic", "old")
	r.Write("t.txt", "t line\n")
	r.Commit("topic one")
	r.Git("checkout", "-q", "main")
	r.Write("m.txt", "m line\n")
	r.Commit("main only")
	r.Write("w.txt", "work\nunstaged line\n")
	r.Write("s.txt", "staged line\n")
	r.Git("add", "s.txt")
	r.Write("u.txt", "untracked line\n")
	return r
}

func baseHarness(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	h := newTableHarness(t, r, 140, 30)
	h.command("branches")
	return h
}

func (h *harness) paneText() string {
	h.t.Helper()
	h.settle()
	var out []string
	for _, l := range h.bodyLines() {
		if _, right, ok := strings.Cut(l, "│"); ok {
			out = append(out, right)
		}
	}
	return squash(strings.Join(out, " "))
}

func (h *harness) wantPaths(want ...string) {
	h.t.Helper()
	got := h.diffPaths()
	if len(got) != len(want) {
		h.t.Fatalf("diff files %v, want %v", got, want)
	}
	for _, w := range want {
		if !has(got, w) {
			h.t.Errorf("diff files %v, want %v", got, want)
		}
	}
}

func (h *harness) wantNoMark() {
	h.t.Helper()
	if h.a.tables.mark.set() {
		h.t.Error("the mark stays after the open")
	}
	h.hasNot("(marked)")
}

func (h *harness) markRow(id string) {
	h.t.Helper()
	h.moveTo(id)
	h.keys("b")
}

func TestBaseCurrentOpensTheChangesOfTheBranch(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.moveTo("refs/heads/feature")
	h.legendHas("Base: main", "Compare: feature")
	pane := h.paneText()
	for _, want := range []string{"f1.txt A", "f2.txt A"} {
		if !strings.Contains(pane, want) {
			t.Errorf("preview has no %q: %s", want, pane)
		}
	}
	for _, bad := range []string{"m.txt", "w.txt", "s.txt", "u.txt"} {
		if strings.Contains(pane, bad) {
			t.Errorf("preview has %q: %s", bad, pane)
		}
	}
	h.keys("<CR>")
	h.legendHas("Base: main", "Compare: feature", "View: branches(")
	h.has("Base main", "+ f1 line")
	h.hasNot("(working tree)")
	h.wantPaths("f1.txt", "f2.txt")
	h.keys("<Esc>")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Fatal("<Esc> must go back to the table")
	}
	if h.cursorID() != "refs/heads/feature" {
		t.Errorf("cursor is on %q after <Esc>", h.cursorID())
	}
}

func TestBaseCurrentOnRemoteBranch(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	r.Git("update-ref", "refs/remotes/origin/feature", "feature")
	r.Git("config", "remote.origin.url", ".")
	r.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	h := baseHarness(t, r)
	h.moveTo("refs/remotes/origin/feature")
	h.legendHas("Base: main", "Compare: origin/feature")
	if pane := h.paneText(); !strings.Contains(pane, "f1.txt A") || strings.Contains(pane, "m.txt") {
		t.Errorf("preview: %s", pane)
	}
	h.keys("<CR>")
	h.legendHas("Base: main", "Compare: origin/feature")
	h.has("Base main", "+ f1 line")
	h.wantPaths("f1.txt", "f2.txt")
	h.keys("<Esc>")
	if h.cursorID() != "refs/remotes/origin/feature" {
		t.Errorf("cursor is on %q after <Esc>", h.cursorID())
	}
}

func TestBaseCurrentSameCommitWarns(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	r.Git("branch", "same")
	h := baseHarness(t, r)
	h.moveTo("refs/heads/same")
	h.keys("<CR>")
	h.wantExactMessage("same and main are at the same commit")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Error("the table is not the top view")
	}
}

func TestBaseCurrentBranchBehindOpensEmptyView(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.moveTo("refs/heads/old")
	h.legendHas("Base: main", "Compare: old")
	h.keys("<CR>")
	h.legendHas("Base: main", "Compare: old", "View: branches(")
	h.wantPaths()
	h.has("Base main", "No changes")
}

func TestBaseCurrentBranchRowWithNoMark(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.moveTo("refs/heads/main")
	h.legendHas("Base: main", "Compare: working tree (main)")
	h.keys("<CR>")
	h.legendHas("Base: main", "Compare: working tree (main)")
	h.wantPaths("w.txt", "s.txt", "u.txt")
	h.has("Base main")
	h.hasNot("f1.txt")
}

func TestBaseCurrentMarkOnABranch(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.markRow("refs/heads/feature")
	h.moveTo("refs/heads/topic")
	h.legendHas("Base: feature (marked)", "Compare: topic")
	h.keys("<CR>")
	h.legendHas("Base: feature", "Compare: topic")
	h.wantNoMark()
	h.wantPaths("t.txt")
	h.has("Base feature", "+ t line")
}

func TestBaseCurrentMarkAndCurrentBranch(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.markRow("refs/heads/old")
	h.moveTo("refs/heads/main")
	h.legendHas("Base: old (marked)", "Compare: main")
	h.hasNot("working tree (main)")
	h.keys("<CR>")
	h.legendHas("Base: old", "Compare: main")
	h.wantNoMark()
	h.wantPaths("m.txt")
	h.hasNot("+ unstaged line", "s.txt", "u.txt")
}

func TestBaseCurrentMarkAndStagedChanges(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.markRow("refs/heads/old")
	h.moveTo(idStaged)
	h.legendHas("Base: old (marked)", "Compare: index (main)")
	h.keys("<CR>")
	h.legendHas("Base: old", "Compare: index (main)")
	h.wantNoMark()
	h.wantPaths("m.txt", "s.txt")
	h.hasNot("w.txt", "u.txt")
}

func TestBaseCurrentMarkAndUnstagedChanges(t *testing.T) {
	slow(t)
	t.Parallel()
	h := baseHarness(t, baseRepo(t))
	h.markRow("refs/heads/old")
	h.moveTo(idUnstaged)
	h.legendHas("Base: old (marked)", "Compare: working tree (main)")
	h.keys("<CR>")
	h.legendHas("Base: old", "Compare: working tree (main)")
	h.wantNoMark()
	h.wantPaths("m.txt", "s.txt", "w.txt", "u.txt")
	h.has("Base old")
}

func TestBaseCurrentMarkOnATagThenUnstagedChanges(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, baseRepo(t), 140, 30)
	h.command("tags")
	h.keys("b")
	h.command("branches")
	h.moveTo(idUnstaged)
	h.legendHas("Base: v0 (marked)", "Compare: working tree (main)")
	h.keys("<CR>")
	h.legendHas("Base: v0", "Compare: working tree (main)")
	h.wantNoMark()
	h.wantPaths("m.txt", "s.txt", "w.txt", "u.txt")
}

func TestBaseCurrentDetachedHead(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	r.Git("checkout", "-q", "--detach")
	short := r.Git("rev-parse", "--short", "HEAD")
	h := baseHarness(t, r)
	h.legendHas("Base: index", "Compare: working tree ("+short+")")
	h.moveTo(idStaged)
	h.legendHas("Base: "+short, "Compare: index ("+short+")")
	h.moveTo("refs/heads/feature")
	h.legendHas("Base: "+short, "Compare: feature")
	h.keys("<CR>")
	h.legendHas("Base: "+short, "Compare: feature")
	h.wantPaths("f1.txt", "f2.txt")
}

func TestBaseCurrentTagsAndCommitsTablesDoNotChange(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	h := newTableHarness(t, r, 140, 30)
	h.command("tags")
	h.legendHas("Base: v0", "Compare: working tree (main)")
	h.keys("<CR>")
	h.legendHas("Base: v0", "Compare: working tree (main)")
	h.wantPaths("m.txt", "s.txt", "w.txt", "u.txt")
	h.command("commits")
	short := r.Git("rev-parse", "--short", "HEAD")
	h.legendHas("Compare: " + short + " main only")
	h.keys("<CR>")
	h.legendHas("Compare: " + short + " main only")
	h.wantPaths("m.txt")
}

func TestBaseCurrentStageKeyGivesItsWarning(t *testing.T) {
	slow(t)
	t.Parallel()
	const warning = "Stage works in the view of the unstaged changes (:diff)"
	r := baseRepo(t)
	before := r.Git("status", "--porcelain")
	h := baseHarness(t, r)
	h.moveTo("refs/heads/feature")
	h.keys("<CR>", "s")
	h.wantExactMessage(warning)
	h.noOp()
	h.keys("<Esc>")
	h.markRow("refs/heads/old")
	h.moveTo(idUnstaged)
	h.keys("<CR>", "s")
	h.wantExactMessage(warning)
	h.noOp()
	if after := r.Git("status", "--porcelain"); after != before {
		t.Errorf("the status changed:\n%s\nbefore:\n%s", after, before)
	}
}

func TestBaseCurrentCommentOnTheBranch(t *testing.T) {
	slow(t)
	t.Parallel()
	r := baseRepo(t)
	h := baseHarness(t, r)
	h.moveTo("refs/heads/feature")
	h.keys("<CR>")
	h.comment(diff.Added, "f1 line", "Check this line")
	cs := draftOf(t, r).Comments
	if len(cs) != 1 {
		t.Fatalf("%d comments", len(cs))
	}
	t.Logf("source of the comment: %+v", cs[0].Source)
	if cs[0].Source.Kind != review.SourceCommit || cs[0].Source.Ref != "refs/heads/feature" || cs[0].Path != "f1.txt" {
		t.Errorf("comment %+v", cs[0])
	}
	h.keys("<Esc>")
	h.moveTo("refs/heads/feature")
	h.keys("<CR>")
	h.has("Check this line")
}
