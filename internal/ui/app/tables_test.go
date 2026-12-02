package app

import (
	"strings"
	"testing"
	"time"
)

func TestAge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		secs int64
		want string
	}{
		{0, "0s"}, {5, "5s"}, {59, "59s"}, {60, "1m"}, {5 * 60, "5m"}, {3599, "59m"},
		{3600, "1h"}, {5 * 3600, "5h"}, {86399, "23h"}, {86400, "1d"}, {13 * 86400, "13d"},
		{14 * 86400, "2w"}, {5 * 7 * 86400, "5w"}, {364 * 86400, "52w"}, {365 * 86400, "1y"}, {5 * 365 * 86400, "5y"},
		{-30, "0s"},
	}
	for _, c := range cases {
		if got := age(now, now.Add(-time.Duration(c.secs)*time.Second)); got != c.want {
			t.Errorf("age of %d s is %q, want %q", c.secs, got, c.want)
		}
	}
	if got := age(now, time.Time{}); got != "" {
		t.Errorf("age of a zero time is %q", got)
	}
}

func TestBranchTable(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Git("update-ref", "refs/remotes/origin/feature", "feature")
	r.Git("config", "remote.origin.url", ".")
	r.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	r.Git("branch", "-q", "--set-upstream-to=origin/main", "main")
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")

	ls := h.bodyLines()
	head := squash(ls[0])
	if !strings.HasPrefix(head, "BRANCH UPSTREAM AGE SUBJECT │ Preview") {
		t.Errorf("header is %q", head)
	}
	rows := []string{
		"Unstaged changes Working tree against the index",
		"Staged changes Index against HEAD",
		"* main origin/main 1h third commit",
		"feature 1h feature commit",
		"origin/main 1h third commit",
		"origin/feature 1h feature commit",
	}
	for i, want := range rows {
		got := squash(strings.SplitN(ls[i+1], "│", 2)[0])
		if got != want {
			t.Errorf("row %d is %q, want %q", i, got, want)
		}
	}
	h.legendHas("View: branches(6)", "Base: index", "Compare: working tree (main)")
	if id := h.cursorID(); id != idUnstaged {
		t.Errorf("cursor is on %q", id)
	}
}

func TestBranchPreviewFollowsCursor(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	pane := func() string {
		h.settle()
		var out []string
		for _, l := range h.bodyLines() {
			if _, right, ok := strings.Cut(l, "│"); ok {
				out = append(out, right)
			}
		}
		return squash(strings.Join(out, " "))
	}
	if got := pane(); !strings.Contains(got, "a.txt M") || strings.Contains(got, "s.txt") {
		t.Errorf("preview of Unstaged changes: %q", got)
	}
	h.keys("j")
	if got := pane(); !strings.Contains(got, "s.txt A") || strings.Contains(got, "a.txt") {
		t.Errorf("preview of Staged changes: %q", got)
	}
	h.keys("k")
	if got := pane(); !strings.Contains(got, "a.txt M") {
		t.Errorf("preview after going back: %q", got)
	}
	if n := len(h.table().pvCache); n != 2 {
		t.Errorf("the cache has %d previews, want 2", n)
	}
}

func TestPreviewLoadsOnlyWhenRowChanges(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	s := h.table()
	key := s.key("preview")
	before := h.a.seqs[key]
	h.keys("k")
	h.keys("<Esc>")
	if h.a.seqs[key] != before {
		t.Error("a key that does not change the row started a preview load")
	}
	h.keys("j")
	h.settle()
	if h.a.seqs[key] != before+1 {
		t.Error("a new row did not start one preview load")
	}
	h.keys("k")
	if got := h.a.seqs[key]; got != before+2 {
		t.Errorf("a cached row changed the sequence to %d, want %d (the bump drops older results)", got, before+2)
	}
}

func TestBranchOpenDiff(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.legendHas("Base: main", "Compare: feature")
	h.keys("<CR>")
	h.legendHas("Base: main", "Compare: feature", "View: branches(4) > diff(")
	if p := h.diffPaths(); len(p) != 1 || p[0] != "f.txt" {
		t.Errorf("diff files %v, want only the files of the branch", p)
	}
	if !h.a.geo.hasTree || !h.a.bodyFocus() {
		t.Fatal("the diff view must show the tree and focus the body")
	}
	h.keys("<Esc>")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Fatal("<Esc> in the diff body must pop the view")
	}
	if h.cursorID() != "refs/heads/feature" {
		t.Errorf("cursor is on %q after <Esc>", h.cursorID())
	}
	h.legendHas("View: branches(4)")
}

func TestCurrentBranchUsesHead(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/main")
	h.keys("<CR>")
	h.legendHas("Base: main", "Compare: working tree (main)")
	if p := h.diffPaths(); !has(p, "a.txt") || !has(p, "s.txt") {
		t.Errorf("HEAD against the working tree must list staged and unstaged files: %v", p)
	}
}

func TestPseudoRowsOpen(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.keys("<CR>")
	h.legendHas("Base: index", "Compare: working tree (main)", "View: branches(4) > diff(1)")
	if p := h.diffPaths(); len(p) != 1 || p[0] != "a.txt" {
		t.Errorf("unstaged files %v", p)
	}
	h.keys("<Esc>", "j", "<CR>")
	h.legendHas("Base: main", "Compare: index (main)", "View: branches(4) > diff(1)")
	if p := h.diffPaths(); len(p) != 1 || p[0] != "s.txt" {
		t.Errorf("staged files %v", p)
	}
}

func TestTagAndBranchWithTheSameName(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	second := r.Git("rev-parse", "main~1")
	r.Git("branch", "dup", "feature")
	r.Git("tag", "dup", second)
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/dup")
	h.keys("<CR>")
	branchFiles := h.diffPaths()
	h.command("tags")
	h.keys("<CR>")
	tagFiles := h.diffPaths()
	if len(branchFiles) != 1 || branchFiles[0] != "f.txt" {
		t.Errorf("branch dup files %v", branchFiles)
	}
	if has(tagFiles, "c2.txt") || !has(tagFiles, "a.txt") {
		t.Errorf("tag dup files %v", tagFiles)
	}
	h.legendHas("Base: dup")
}

func TestMarkTagThenBranch(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~2")
	h := newTableHarness(t, r, 120, 24)
	h.command("tags")
	h.keys("b")
	h.legendHas("Base: v1 (marked)")
	if !strings.Contains(h.screen(), "> v1") {
		t.Errorf("the marked row has no sign:\n%s", h.screen())
	}
	h.command("branches")
	h.legendHas("Base: v1 (marked)", "Compare: working tree (main)")
	h.moveTo("refs/heads/feature")
	h.legendHas("Base: v1 (marked)", "Compare: feature")
	h.keys("<CR>")
	h.legendHas("Base: v1", "Compare: feature", "View: branches(4) > diff(")
	h.hasNot("(marked)")
	if h.a.tables.mark.set() {
		t.Error("the mark stays after <CR>")
	}
	if p := h.diffPaths(); !has(p, "f.txt") {
		t.Errorf("v1 against feature lists %v", p)
	}
	h.keys("<Esc>", "<Esc>")
	h.legendHas("View: branches(4)", "Base: main", "Compare: feature")
	h.hasNot("(marked)")
}

func TestMarkToggleAndEscape(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~2")
	h := newTableHarness(t, r, 120, 24)
	h.command("tags")
	h.keys("b", "b")
	if h.a.tables.mark.set() {
		t.Error("b twice leaves the mark")
	}
	h.keys("b", "<Esc>")
	if h.a.tables.mark.set() {
		t.Error("b then <Esc> leaves the mark")
	}
	if _, ok := h.top().(*tableScreen); !ok || len(h.a.stack) != 1 {
		t.Error("<Esc> that removed the mark changed the stack")
	}
}

func TestMarkMoves(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/main")
	h.keys("b")
	h.moveTo("refs/heads/feature")
	h.keys("b")
	if got := h.a.tables.mark.id; got != "refs/heads/feature" {
		t.Errorf("mark is on %q", got)
	}
	h.legendHas("Base: feature (marked)")
}

func TestMarkOnPseudoRows(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.keys("b")
	if got := h.message(); got != "No ref on this row" {
		t.Errorf("message is %q", got)
	}
	if h.a.tables.mark.set() {
		t.Error("a pseudo row got the mark")
	}
	h.moveTo("refs/heads/feature")
	h.keys("b")
	h.moveTo(idUnstaged)
	h.keys("<CR>")
	h.legendHas("Base: feature", "Compare: working tree (main)")
	if h.a.tables.mark.set() {
		t.Error("the mark stays after <CR> on Unstaged changes")
	}
	if p := h.diffPaths(); !has(p, "a.txt") || !has(p, "s.txt") || has(p, "f.txt") {
		t.Errorf("feature against the working tree lists %v", p)
	}
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b")
	h.moveTo(idStaged)
	h.keys("<CR>")
	h.legendHas("Base: feature", "Compare: index (main)")
	if h.a.tables.mark.set() {
		t.Error("the mark stays after <CR> on Staged changes")
	}
	if p := h.diffPaths(); !has(p, "a.txt") || !has(p, "s.txt") || has(p, "f.txt") {
		t.Errorf("feature against the index lists %v", p)
	}
}

func TestMarkSameSide(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b", "<CR>")
	if got := h.message(); got != "Base and compare are the same side" {
		t.Errorf("message is %q", got)
	}
	if _, ok := h.top().(*tableScreen); !ok {
		t.Error("the table is not the top view")
	}
	if got := h.a.tables.mark.id; got != "refs/heads/feature" {
		t.Errorf("a failed <CR> changed the mark to %q", got)
	}
}

func TestMarkChangesPreview(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~2")
	h := newTableHarness(t, r, 120, 24)
	h.command("tags")
	h.keys("b")
	h.command("branches")
	h.moveTo("refs/heads/main")
	if got := squash(h.screen()); !strings.Contains(got, "c2.txt A") {
		t.Errorf("preview of the marked pair has no c2.txt:\n%s", h.screen())
	}
	h.keys("<Esc>")
	if got := squash(h.screen()); strings.Contains(got, "c2.txt") || !strings.Contains(got, "s.txt A") {
		t.Errorf("preview keeps the marked pair after <Esc>:\n%s", h.screen())
	}
}
