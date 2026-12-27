package app

import (
	"strings"
	"testing"
)

func TestCommitTable(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	ls := h.bodyLines()
	if got := squash(strings.SplitN(ls[0], "│", 2)[0]); got != "HASH AUTHOR AGE SUBJECT" {
		t.Errorf("header is %q", got)
	}
	third := r.Git("rev-parse", "--short", "HEAD")
	if got := squash(strings.SplitN(ls[1], "│", 2)[0]); got != third+" Test User 1h third commit" {
		t.Errorf("first row is %q", got)
	}
	h.legendHas("View: commits(3)")
	h.hasNot("commits(3) main")
}

func TestCommitPages(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	many(t, r, 247)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	if n := h.table().tb.Total(); n != 100 {
		t.Fatalf("first page has %d rows", n)
	}
	h.legendHas("View: commits(100)")
	h.keys("G")
	if n := h.table().tb.Total(); n != 200 {
		t.Fatalf("second page: %d rows", n)
	}
	if !strings.Contains(h.screen(), "commits(200)") {
		t.Error("legend does not show 200 rows")
	}
	h.keys("G")
	if n := h.table().tb.Total(); n != 250 {
		t.Fatalf("third page: %d rows", n)
	}
	h.keys("G")
	if n := h.table().tb.Total(); n != 250 || h.table().more {
		t.Errorf("after the last page: %d rows, more %v", n, h.table().more)
	}
	seen := map[string]bool{}
	for _, c := range h.table().data.commits {
		if seen[c.Hash] {
			t.Fatalf("duplicate commit %s", c.Hash)
		}
		seen[c.Hash] = true
	}
}

func TestCommitPageNotFullStops(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("commits")
	if h.table().more {
		t.Error("a short first page allows more")
	}
	before := h.a.seqs[h.table().key("more")]
	h.keys("G")
	if h.a.seqs[h.table().key("more")] != before {
		t.Error("a load started with no more commits")
	}
}

func TestCommitOpen(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	third := r.Git("rev-parse", "--short", "HEAD")
	second := r.Git("rev-parse", "--short", "HEAD~1")
	h.keys("<CR>")
	h.legendHas("Base: "+second, "Compare: "+third+" third commit", "View: commits(3) > diff(1)")
	if p := h.diffPaths(); len(p) != 1 || p[0] != "a.txt" {
		t.Errorf("files %v", p)
	}
	h.keys("<Esc>", "<Esc>")
	if h.cursorID() != r.Git("rev-parse", "HEAD") {
		t.Error("the cursor moved")
	}
}

func TestCommitOpenRoot(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("G", "<CR>")
	first := r.Git("rev-parse", "--short", "main~2")
	h.legendHas("Base: root", "Compare: "+first+" first commit")
	if p := h.diffPaths(); !has(p, "a.txt") || !has(p, "dir/b.txt") {
		t.Errorf("files %v", p)
	}
}

func TestCommitMessageView(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("s")
	h.legendHas("View: commits(3) > message")
	h.has("commit "+r.Git("rev-parse", "HEAD"), "third commit", "a.txt")
	h.keys("<Esc>")
	h.legendHas("View: commits(3)")
	if h.top().title() != "commits(3)" {
		t.Errorf("top view is %q", h.top().title())
	}
}

func TestCommitRange(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("V", "j", "<CR>")
	third := r.Git("rev-parse", "--short", "HEAD")
	first := r.Git("rev-parse", "--short", "HEAD~2")
	h.legendHas("Base: "+first, "Compare: "+third+" third commit")
	if p := h.diffPaths(); !has(p, "a.txt") || !has(p, "c2.txt") || has(p, "dir/b.txt") {
		t.Errorf("range files %v", p)
	}
}

func TestCommitRangeFromRoot(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("V", "G", "<CR>")
	h.legendHas("Base: root")
	if p := h.diffPaths(); !has(p, "dir/b.txt") || !has(p, "c2.txt") {
		t.Errorf("range files %v", p)
	}
}

func TestRangeHasPriorityOverMark(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~2")
	h := newTableHarness(t, r, 120, 24)
	h.command("tags")
	h.keys("b")
	h.command("commits")
	h.keys("V", "j", "<CR>")
	h.legendHas("Base: " + r.Git("rev-parse", "--short", "HEAD~2"))
	if !h.a.tables.mark.set() {
		t.Error("the range removed the mark")
	}
}

func TestCommitsOfRef(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("commits feature")
	h.legendHas("View: commits(3) feature")
	h.has("feature commit")
	h.hasNot("third commit")
}

func TestCommitsOfMissingRef(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("commits nosuch")
	if got := h.message(); got != "Not found: nosuch" {
		t.Errorf("message is %q", got)
	}
	if _, ok := h.top().(*diffScreen); !ok || len(h.a.stack) != 1 {
		t.Error("the present screen did not stay")
	}
}

func TestShowCommitsFromBranchAndTag(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~1")
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("c")
	h.legendHas("View: branches(3) > commits(3) feature")
	h.keys("j", "j")
	h.keys("<Esc>")
	h.legendHas("View: branches(3)")
	if h.cursorID() != "refs/heads/feature" {
		t.Errorf("cursor is on %q", h.cursorID())
	}
	h.moveTo(idChanges)
	h.keys("c")
	h.legendHas("View: branches(3) > commits(3)")
	if h.top().title() != "commits(3)" {
		t.Errorf("top view is %q, the commits of HEAD have no ref label", h.top().title())
	}
	h.command("tags")
	h.keys("c")
	h.legendHas("View: tags(1) > commits(2) v1")
	h.keys("<Esc>")
	if h.cursorID() != "refs/tags/v1" {
		t.Errorf("cursor is on %q", h.cursorID())
	}
}

func TestTagTable(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "light", "main~2")
	r.Git("tag", "-a", "annotated", "-m", "release notes\n\nbody of the tag", "main~1")
	h := newTableHarness(t, r, 120, 24)
	h.command("tags")
	ls := h.bodyLines()
	if got := squash(strings.SplitN(ls[0], "│", 2)[0]); got != "TAG HASH AGE SUBJECT" {
		t.Errorf("header is %q", got)
	}
	short := r.Git("rev-parse", "--short", "main~1")
	if got := squash(strings.SplitN(ls[1], "│", 2)[0]); got != "annotated "+short+" 1h release notes" {
		t.Errorf("first row is %q", got)
	}
	if got := squash(strings.SplitN(ls[2], "│", 2)[0]); !strings.HasPrefix(got, "light ") || !strings.HasSuffix(got, "first commit") {
		t.Errorf("second row is %q", got)
	}
	h.keys("s")
	h.legendHas("View: tags(2) > message")
	h.has("Tag: annotated", "release notes", "body of the tag")
	h.keys("<Esc>", "j", "s")
	if got := h.message(); got != "No tag message" {
		t.Errorf("message is %q", got)
	}
	if _, ok := h.top().(*tableScreen); !ok {
		t.Error("the warning pushed a view")
	}
	h.keys("<CR>")
	h.legendHas("Base: light", "Compare: working tree (main)")
}

func TestStashTable(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Write("untracked.txt", "only in the stash\n")
	r.Git("stash", "push", "-u", "-q")
	h := newTableHarness(t, r, 120, 24)
	h.command("stash")
	ls := h.bodyLines()
	if got := squash(strings.SplitN(ls[0], "│", 2)[0]); got != "STASH BRANCH AGE SUBJECT" {
		t.Errorf("header is %q", got)
	}
	if got := squash(strings.SplitN(ls[1], "│", 2)[0]); !strings.HasPrefix(got, "stash@{0} main ") || !strings.Contains(got, "WIP on main:") {
		t.Errorf("row is %q", got)
	}
	h.legendHas("View: stash(1)")
	h.has("untracked.txt ?", "a.txt M", "s.txt A")
	h.keys("<CR>")
	h.legendHas("View: stash(1) > diff(3)", "Compare: stash@{0}")
	if p := h.diffPaths(); !has(p, "untracked.txt") || !has(p, "a.txt") {
		t.Errorf("stash files %v", p)
	}
	h.keys("<Esc>", "<Esc>")
	h.legendHas("View: stash(1)")
}

func TestEmptyTables(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("stash")
	h.has("No stash entries")
	h.command("tags")
	h.has("No tags")
	h.command("branches")
	h.has("Changes", "Working tree against HEAD")
	h.hasNot("Unstaged changes", "Staged changes")
}

func TestUnbornRepository(t *testing.T) {
	t.Parallel()
	empty := newEmptyRepo(t)
	h := newTableHarness(t, empty, 120, 24)
	h.command("commits")
	h.has("No commits")
	h.command("branches")
	h.keys("<CR>")
	h.legendHas("Base: HEAD", "Compare: working tree (main)")
	h.has("staged.txt")
	if _, ok := h.top().(*diffScreen); !ok {
		t.Fatal("no diff view")
	}
}

func TestOpenFileOfPreview(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("G")
	h.settle()
	h.keys("<Tab>")
	h.legendHas("<CR> open")
	if strings.Contains(squash(h.legend()), "<s> show") {
		t.Errorf("the tree legend has the body keys: %s", h.legend())
	}
	h.keys("G", "<CR>")
	d := h.diff()
	if d.tr.Current() != "a.txt" {
		t.Errorf("shown file is %q, want a.txt", d.tr.Current())
	}
	h.legendHas("Base: root", "View: commits(3) > diff(2)")
	h.keys("<Esc>", "<Esc>")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Fatal("not back at the table")
	}
	h.keys("gg", "j", "<CR>")
	if got := h.diff().tr.Current(); got != "dir/b.txt" {
		t.Errorf("shown file is %q, want dir/b.txt", got)
	}
}

func TestOpenFileOfPreviewUsesSelection(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("G", "V", "k", "<Tab>", "G", "<CR>")
	h.legendHas("Base: root", "Compare: "+r.Git("rev-parse", "--short", "HEAD~1")+" second commit")
	h.keys("<Esc>")
	if !h.table().tb.HasSelection() {
		t.Fatal("the selection is gone after the diff view")
	}
	h.keys("<Esc>")
	if h.table().tb.HasSelection() {
		t.Error("the selection stays after <Esc>")
	}
}
