package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func TestBranchesTableHasOneChangesRow(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	rows := h.table().rows
	if len(rows) == 0 || rows[0].kind != rowChanges || rows[0].id != idChanges || rows[0].name != "Changes" {
		t.Fatalf("first row %+v", rows)
	}
	for _, r := range rows[1:] {
		if r.kind == rowChanges {
			t.Errorf("a second Changes row: %+v", r)
		}
	}
	h.has("Changes", "Working tree against HEAD")
	h.hasNot("Unstaged changes", "Staged changes")
	h.legendHas("View: branches(", "Base: HEAD", "Compare: working tree (main)")
	if id := h.cursorID(); id != idChanges {
		t.Errorf("cursor is on %q", id)
	}
}

func TestChangesRowPreviewListsTheFilesOfTheChangesScreen(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Write("new.txt", "untracked\n")
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.settle()
	h.has("a.txt M", "s.txt A", "new.txt ?")
	key := pairKey(changesPair())
	if _, ok := h.table().pvCache[key]; !ok {
		t.Errorf("no cached preview for %q: %v", key, h.table().pvCache)
	}
	if key == pairKey(sidesPair(git.Ref("HEAD"), git.Worktree())) {
		t.Error("the cache key of the Changes row is the key of HEAD against the working tree")
	}
}

func TestChangesRowOpensTheChangesScreen(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo(idChanges)
	h.keys("<CR>")
	h.wantChangesScreen()
	h.legendHas("Base: HEAD", "Compare: working tree (main)", "View: branches(")
	if p := h.diffPaths(); !slices.Contains(p, "a.txt") || !slices.Contains(p, "s.txt") {
		t.Errorf("files %v", p)
	}
	h.keys("<Esc>")
	h.legendHas("View: branches(")
}

func TestChangesRowOpensTheFileOfThePreview(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo(idChanges)
	h.settle()
	h.keys("<Tab>", "j", "<CR>")
	h.wantChangesScreen()
	if d := h.diff(); d.path != "s.txt" {
		t.Errorf("path %q, want s.txt", d.path)
	}
}

func TestChangesRowWithAMarkOpensAnOrdinaryDiffOfTheMark(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.markRow("refs/heads/feature")
	h.moveTo(idChanges)
	h.legendHas("Base: feature", "Compare: working tree (main)")
	h.keys("<CR>")
	d := h.wantOrdinaryPair(git.Ref("refs/heads/feature"), git.Worktree())
	h.legendHas("Base: feature", "Compare: working tree (main)")
	if h.a.tables.mark.set() {
		t.Error("the mark stays after <CR> on Changes")
	}
	if p := h.diffPaths(); !slices.Contains(p, "a.txt") || slices.Contains(p, "f.txt") {
		t.Errorf("files %v (%s)", p, d.name())
	}
}

func TestChangesRowShowsCommitsAndRefusesDelete(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo(idChanges)
	h.keys("<C-x>")
	h.wantExactMessage("Changes is not a branch. g9t does not delete it.")
	h.keys("b")
	if h.a.tables.mark.set() {
		t.Error("the Changes row got the mark")
	}
	h.keys("c")
	h.legendHas("View: branches(", "> commits(")
}

func TestChangesRowPreviewDropsWithTheStatus(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.settle()
	h.hasNot("late.txt")
	r.Write("late.txt", "late\n")
	h.keys("<C-l>")
	h.settle()
	h.has("late.txt ?")
}

func TestViewsTableHasAChangesRow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.keys("<C-a>")
	if got := h.viewsCursor(); got != changesName {
		t.Errorf("the cursor is on %q, want %q over the changes screen", got, changesName)
	}
	h.has(":changes", "The staged and the unstaged changes of the working tree.")
	h.keys("<Esc>")
	h.command("diff HEAD INDEX")
	h.keys("<C-a>")
	if got := h.viewsCursor(); got != "diff" {
		t.Errorf("the cursor is on %q, want diff over an ordinary pair", got)
	}
}

func TestViewsTableOpensTheChangesRow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("tags")
	h.keys("<C-a>", "gg")
	for n := 0; h.viewsCursor() != changesName; n++ {
		if n > 20 {
			t.Fatal("no changes row")
		}
		h.keys("j")
	}
	h.keys("<CR>")
	h.wantChangesScreen()
}

func TestKeysViewHasAChangesSectionWithTheMarks(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.keys("?")
	s := keysView(t, h)
	if got := s.tb.Filter(); got != ":changes" {
		t.Errorf("filter %q, want :changes", got)
	}
	rows := allKeys(s)
	if !hasRow(rows, "Marks", "● staged  ○ unstaged  ◐ staged, then changed", ":changes") {
		t.Errorf("no marks row:\n%s", linesOf(rows))
	}
	for _, key := range []string{"s", "u", "S", "U", "<C-x>"} {
		if !hasRow(rows, key, "", ":changes") {
			t.Errorf("no row for %s in :changes", key)
		}
	}
	if countRows(rows, "", "", ":changes") <= countRows(rows, "", "", ":diff") {
		t.Error("the :changes section is not larger than the :diff section")
	}
}

func TestKeysViewDiffSectionHasNoStageKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.command("diff HEAD INDEX")
	h.keys("?")
	s := keysView(t, h)
	if got := s.tb.Filter(); got != ":diff" {
		t.Errorf("filter %q, want :diff", got)
	}
	rows := allKeys(s)
	for _, key := range []string{"s", "u", "S", "U", "<C-x>"} {
		if hasRow(rows, key, "", ":diff") && key != "<C-x>" {
			t.Errorf("a stage key %s in :diff", key)
		}
	}
	if hasRow(rows, "Marks", "", ":diff") {
		t.Error("the marks row is in :diff")
	}
	for _, r := range rows {
		if r[2] == ":diff" && (r[1] == "stage" || r[1] == "unstage" || r[1] == "discard") {
			t.Errorf("row %v in :diff", r)
		}
	}
}

func TestKeysViewHasNoKeysOneAndTwo(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.keys("?")
	for _, r := range allKeys(keysView(t, h)) {
		if r[0] == "1" || r[0] == "2" || strings.Contains(r[1], "staged changes, in place") {
			t.Errorf("row %v", r)
		}
	}
	for _, c := range []keys.Context{keys.Global, keys.DiffBody, keys.Tree, keys.TreeDiff} {
		for _, bd := range h.a.matcher.Bindings(c) {
			if slices.Contains(bd.Keys, "1") || slices.Contains(bd.Keys, "2") {
				t.Errorf("binding %v in %s", bd, c)
			}
		}
	}
}

func TestWhereOfTheChangesScreenIsItsName(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	if got := whereOf(h.top()); got != ":changes" {
		t.Errorf("where %q", got)
	}
	h.command("diff HEAD")
	if got := whereOf(h.top()); got != ":diff" {
		t.Errorf("where %q", got)
	}
}
