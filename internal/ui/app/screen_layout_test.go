package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

// rowOf returns the first screen row that has the text, or -1.
func rowOf(lines []string, text string) int {
	for i, l := range lines {
		if strings.Contains(l, text) {
			return i
		}
	}
	return -1
}

// bodyCursorRow returns the screen row of the cursor line of the diff body.
func bodyCursorRow(t *testing.T, h *harness) int {
	t.Helper()
	ls := h.lines()
	for i := 5; i < len(ls)-1; i++ {
		if strings.HasPrefix(ls[i], ">") {
			return i
		}
	}
	t.Fatalf("no cursor row:\n%s", h.screen())
	return -1
}

func boxRows(h *harness) (first, last int) {
	first, last = -1, -1
	for i, l := range h.lines() {
		if strings.Contains(l, "╭") && strings.Contains(l, "omment on") {
			first = i
		}
		if strings.Contains(l, "╰") && strings.Contains(l, "<C-s> save") {
			last = i
		}
	}
	return first, last
}

func TestTextBoxBelowTheLine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("gg", "j", "j")
	cur := bodyCursorRow(t, h)
	h.keys("c")
	first, last := boxRows(h)
	if first != cur+1 || last-first+1 < 7 {
		t.Errorf("box rows %d-%d, cursor row %d:\n%s", first, last, cur, h.screen())
	}
	if !strings.Contains(h.lines()[cur], "return") && !strings.Contains(h.lines()[cur], "import") && !strings.Contains(h.lines()[cur], "package") {
		t.Errorf("the box hides the line:\n%s", h.screen())
	}
}

func TestTextBoxAboveTheLine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("G")
	cur := bodyCursorRow(t, h)
	h.keys("c")
	first, last := boxRows(h)
	if last != cur-1 || last-first+1 < 7 {
		t.Errorf("box rows %d-%d, cursor row %d:\n%s", first, last, cur, h.screen())
	}
}

func TestTextBoxInTheCentreOfATinyBody(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 14)
	h.keys("gg", "j", "j", "j")
	h.keys("c")
	first, last := boxRows(h)
	bodyTop, bodyH := 5, 14-6
	if first != bodyTop || last != bodyTop+bodyH-1 {
		t.Errorf("box rows %d-%d, want %d-%d:\n%s", first, last, bodyTop, bodyTop+bodyH-1, h.screen())
	}
}

func TestTextBoxGeometryAtAllSizes(t *testing.T) {
	slow(t)
	t.Parallel()
	for _, size := range [][2]int{{120, 8}, {120, 12}, {120, 20}, {60, 16}, {30, 24}, {20, 10}, {5, 5}} {
		for _, steps := range []int{0, 3, 20} {
			h := newHarness(t, dirtyRepo(t), size[0], size[1])
			h.keys("gg")
			for range steps {
				h.keys("j")
			}
			h.keys("c")
			h.typeText("x")
			h.screen()
			h.keys("<Esc>", "<Esc>")
		}
	}
}

func TestTextBoxOfEditIsBelowTheCard(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("gg", "j")
	h.keys("c")
	h.typeText("first note")
	h.keys("<C-s>")
	ls := h.lines()
	card := rowOf(ls, "first note")
	if card < 0 {
		t.Fatalf("no card:\n%s", h.screen())
	}
	h.keys("e")
	first, _ := boxRows(h)
	if first <= card {
		t.Errorf("box starts at row %d, the card text is at row %d:\n%s", first, card, h.screen())
	}
}

func TestKeysKeyShowsAtEachWidth(t *testing.T) {
	t.Parallel()
	steps := map[string]func(h *harness){
		"diff body": func(h *harness) {},
		"diff tree": func(h *harness) { h.keys("<Tab>") },
		"card": func(h *harness) {
			h.comment(diff.Added, `"new", 1`, "note")
		},
		"branches":      func(h *harness) { h.command("branches") },
		"branches tree": func(h *harness) { h.command("branches"); h.settle(); h.keys("<Tab>") },
		"tags":          func(h *harness) { h.command("tags") },
		"commits":       func(h *harness) { h.command("commits") },
		"stash":         func(h *harness) { h.command("stash") },
		"review":        func(h *harness) { h.command("review") },
		"keys":          func(h *harness) { h.keys("?") },
	}
	for name, step := range steps {
		for _, w := range []int{60, 80, 140} {
			t.Run(fmt.Sprintf("%s/%d", name, w), func(t *testing.T) {
				t.Parallel()
				r := branchRepo(t)
				r.Git("tag", "v1")
				r.Write("s.txt", "staged two\n")
				r.Git("stash", "-u")
				r.Write("a.go", goSource(8, "old"))
				h := newTableHarness(t, r, w, 24)
				if name == "diff body" || name == "diff tree" || name == "card" {
					h = newHarness(t, dirtyRepo(t), w, 24)
				}
				if name == "review" {
					h = newHarness(t, dirtyRepo(t), w, 24)
					h.comment(diff.Added, `"new", 1`, "note")
				}
				step(h)
				if !strings.Contains(squash(h.legend()), "<?> keys") {
					t.Errorf("no keys key in the legend:\n%s", h.legend())
				}
			})
		}
	}
}

func TestLegendFirstColumn(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 140, 24)
	firstColumn := func(want ...string) {
		t.Helper()
		col := h.a.legendColumns()[0]
		var got []string
		for _, hint := range col {
			got = append(got, strings.TrimSpace(hint.Key+" "+hint.Desc))
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("first column %q, want %q", got, want)
		}
		rows := strings.Split(h.legend(), "\n")
		start := cellOf(rows[0], "<:>")
		if start < 0 {
			t.Fatalf("no prompt hint on row 1:\n%s", h.legend())
		}
		for i, w := range want {
			tail := cellsFrom(rows[i], start)
			if w == "" {
				if strings.TrimSpace(tail[:min(len(tail), len("<Tab>"))]) != "" {
					t.Errorf("row %d must be blank at cell %d:\n%s", i+1, start, h.legend())
				}
				continue
			}
			key, desc, _ := strings.Cut(w, " ")
			if !strings.HasPrefix(key, "<") {
				key = "<" + key + ">"
			}
			if !strings.HasPrefix(squash(tail), key+" "+desc) || !strings.HasPrefix(tail, key) {
				t.Errorf("row %d does not start with %q at cell %d:\n%s", i+1, key+" "+desc, start, h.legend())
			}
		}
	}
	firstColumn(": prompt", "! git", "<Tab> pane", "? keys")
	h.keys("<Tab>")
	firstColumn(": prompt", "! git", "<Tab> pane", "? keys")
	h.command("branches")
	firstColumn(": prompt", "! git", "<Tab> pane", "? keys")
	h.command("review")
	firstColumn(": prompt", "! git", "<Tab> pane", "? keys")
	h.keys("?")
	firstColumn(": prompt", "! git", "", "? keys")
}

func TestMarkIsRemovedInADiffView(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b")
	h.command("diff")
	if !h.a.bodyFocus() {
		t.Fatal("the body has no focus")
	}
	h.keys("<Esc>")
	if got := h.message(); got != "The mark is removed" {
		t.Errorf("message %q", got)
	}
	if !h.a.bodyFocus() || h.a.tables.mark.set() {
		t.Errorf("focus on the body %v, mark %v", h.a.bodyFocus(), h.a.tables.mark)
	}
	h.command("branches")
	h.hasNot("(marked)")
}

func TestMarkIsRemovedInTheKeysView(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b", "?")
	h.keys("<Esc>", "<Esc>")
	if got := h.message(); got != "The mark is removed" {
		t.Errorf("message %q", got)
	}
	if h.a.top().name() != "keys" {
		t.Errorf("top view is %s", h.a.top().name())
	}
	h.keys("<Esc>")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Errorf("top view is %s", h.a.top().name())
	}
}

func TestMarkIsRemovedInATableWithNoMessage(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b", "<Esc>")
	if h.message() != "" || h.a.tables.mark.set() {
		t.Errorf("message %q, mark %v", h.message(), h.a.tables.mark)
	}
}

func TestPreviewTreeGivesAWarningForSubmit(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.settle()
	h.keys("<Tab>", "J", "K")
	if h.message() != "" {
		t.Errorf("J or K gave the message %q", h.message())
	}
	h.keys("<C-s>")
	if got := h.message(); got != "Not available in the preview" {
		t.Errorf("message %q", got)
	}
	if h.a.input != nil {
		t.Error("<C-s> opened a menu")
	}
}

func TestStartWarningExpires(t *testing.T) {
	t.Parallel()
	h, start := newHarnessWarnings(t, dirtyRepo(t), 120, 24, testConfig(), []string{"bad value"})
	h.run(start)
	if got := h.message(); got != "bad value" {
		t.Fatalf("message %q", got)
	}
	var expired bool
	for _, m := range h.timers {
		if e, ok := m.(messageExpired); ok {
			expired = true
			h.send(e)
		}
	}
	if !expired {
		t.Fatal("no timer for the start message")
	}
	if got := h.message(); got == "bad value" {
		t.Errorf("message %q stays", got)
	}
}

func TestManyStartWarningsPushATextView(t *testing.T) {
	t.Parallel()
	h, start := newHarnessWarnings(t, dirtyRepo(t), 120, 24, testConfig(), []string{"first bad", "second bad", "third bad"})
	h.run(start)
	if got := h.message(); got != "first bad (and 2 more)" {
		t.Errorf("message %q", got)
	}
	if h.a.top().name() != "configuration" || len(h.a.stack) != 2 {
		t.Fatalf("top view %s, %d views", h.a.top().name(), len(h.a.stack))
	}
	h.has("first bad", "second bad", "third bad", "View: diff(4) > configuration")
	h.keys("<Esc>")
	if h.a.top().name() != "diff" {
		t.Errorf("top view %s", h.a.top().name())
	}
}

func TestConfigErrorOpensDetailView(t *testing.T) {
	t.Parallel()
	detail := "Configuration error\n\nFile:   /x/config.toml\nLine:   3, column 9\nCause:  expected value\n"
	h, start := newHarnessDetail(t, dirtyRepo(t), 120, 24, testConfig(), []string{"Config error: line 3: expected value"}, detail)
	h.run(start)
	if got := h.message(); got != "Config error: line 3: expected value" {
		t.Errorf("message %q", got)
	}
	if h.a.top().name() != "configuration" || len(h.a.stack) != 2 {
		t.Fatalf("top view %s, %d views", h.a.top().name(), len(h.a.stack))
	}
	h.has("/x/config.toml", "Line: 3, column 9", "Cause: expected value")
	h.keys("<Esc>")
	if h.a.top().name() != "diff" {
		t.Errorf("top view %s", h.a.top().name())
	}
}

func TestConflictStatusInEachPair(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		command string
		body    string
	}{
		{"diff", "<<<<<<<"},
		{"diff HEAD", "Unmerged file"},
		{"diff HEAD INDEX", "Unmerged file"},
		{"diff side", "Unmerged file"},
		{"diff INDEX side", "Unmerged file"},
	} {
		t.Run(c.command, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, conflictRepo(t), 120, 24)
			h.command(c.command)
			var got byte
			for _, f := range h.diff().files {
				if f.Path == "a.txt" {
					got = f.Status
				}
			}
			if got != 'U' {
				t.Fatalf("status of a.txt is %q:\n%s", got, h.screen())
			}
			h.has(c.body)
			if !regexp.MustCompile(`a\.txt\s+U`).MatchString(h.screen()) {
				t.Errorf("the tree has no U:\n%s", h.screen())
			}
		})
	}
}

func TestConflictStatusInThePreview(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, conflictRepo(t), 120, 24)
	h.command("branches")
	h.settle()
	if !regexp.MustCompile(`a\.txt\s+U`).MatchString(h.screen()) {
		t.Errorf("the preview has no U:\n%s", h.screen())
	}
}

func TestRenameWithNoChange(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("old.txt", "same content\nsecond line\n")
	r.Commit("first")
	r.Git("mv", "old.txt", "new.txt")
	h := newHarness(t, r, 120, 24)
	h.command("diff HEAD INDEX")
	h.has("Renamed from old.txt")
	h.hasNot("No changes")
}

func binaryRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("b.bin", "\x00\x01\x02")
	r.Commit("first")
	r.Write("b.bin", "\x00\x01\x03")
	return r
}

func TestYankMenuOfABodyWithNoLines(t *testing.T) {
	slow(t)
	t.Parallel()
	cfg := testConfig()
	cfg.Copy.File = "@{path}"
	for name, h := range map[string]*harness{
		"binary":   newHarnessConfig(t, binaryRepo(t), 120, 24, cfg),
		"unmerged": nil,
	} {
		if h == nil {
			h = newHarnessConfig(t, conflictRepo(t), 120, 24, cfg)
			h.command("diff HEAD")
		}
		h.keys("y")
		legend := squash(h.legend())
		for _, want := range []string{"<y> text", "<r> reference", "<f> file path", "<p> patch"} {
			if !strings.Contains(legend, want) {
				t.Errorf("%s: no %q in the legend: %s", name, want, legend)
			}
		}
		h.keys("y")
		if got := h.message(); got != nothingToCopy || len(h.copied()) != 0 {
			t.Errorf("%s: yy message %q, copies %q", name, got, h.copied())
		}
		h.keys("yp")
		if got := h.message(); got != "No patch for this file" {
			t.Errorf("%s: message %q", name, got)
		}
		path := h.diff().path
		h.keys("yr")
		h.keys("yf")
		if got := h.copied(); len(got) != 2 || got[0] != "@"+path || got[1] != "@"+path {
			t.Errorf("%s: copies %q", name, got)
		}
		if strings.Contains(h.message(), "diff:") {
			t.Errorf("%s: message %q", name, h.message())
		}
	}
}

func TestYankFileUsesTheTemplate(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.Copy.File = "@{path}"
	h := newHarnessConfig(t, dirtyRepo(t), 120, 30, cfg)
	h.keys("yf")
	if got := h.copied(); len(got) != 1 || got[0] != "@a.go" {
		t.Errorf("body yf copies %q", got)
	}
	h.keys("<Tab>", "yy")
	h.keys("yf")
	if got := h.copied(); len(got) != 3 || got[1] != "@a.go" || got[2] != "@a.go" {
		t.Errorf("tree copies %q", got)
	}
	h.keys("V", "j", "yy")
	if got := h.copied(); got[len(got)-1] != "@a.go\n@b.go" {
		t.Errorf("tree selection copies %q", got)
	}
	h.keys("yf")
	if got := h.copied(); got[len(got)-1] != "@a.go\n@b.go" {
		t.Errorf("tree selection yf copies %q", got)
	}
}

func TestYankFileInTheTreeOfATable(t *testing.T) {
	slow(t)
	t.Parallel()
	cfg := testConfig()
	cfg.Copy.File = "@{path}"
	h := newHarnessConfig(t, branchRepo(t), 120, 24, cfg)
	h.command("branches")
	h.moveTo(idUnstaged)
	h.keys("<Tab>", "yy")
	if got := h.copied(); len(got) != 1 || got[0] != "@a.txt" {
		t.Errorf("copies %q", got)
	}
}

func TestYankPatchOfSelectedFiles(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	h.keys("<Tab>", "V", "j", "yp")
	got := h.copied()
	if len(got) != 1 {
		t.Fatalf("copies %q, message %q", got, h.message())
	}
	ia, ib := strings.Index(got[0], "a/a.go"), strings.Index(got[0], "a/b.go")
	if ia < 0 || ib < ia || strings.Count(got[0], "\n--- ") != 1 || !strings.HasPrefix(got[0], "--- a/a.go") {
		t.Errorf("patch is %q", got[0])
	}
	h.keys("<Esc>", "gg", "yp")
	if got := h.copied(); len(got) != 2 || strings.Contains(got[1], "b.go") || !strings.Contains(got[1], "a/a.go") {
		t.Errorf("one file: %q", got)
	}
	h.keys("<Esc>", "G", "V", "k", "yp")
	if got := h.copied(); len(got) != 3 || !strings.Contains(got[2], "d.txt") || !strings.Contains(got[2], "new.txt") {
		t.Errorf("selection that reaches the end: %q", got)
	}
}

func TestMarkAndSelectionInTheCommitTable(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 140, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b")
	h.command("commits")
	h.settle()
	h.keys("V", "j")
	h.settle()
	oldest := r.Git("rev-parse", "--short", "HEAD~1")
	newest := r.Git("rev-parse", "--short", "HEAD")
	h.legendHas("Base: "+r.Git("rev-parse", "--short", "HEAD~2"), "Compare: "+newest+" third commit")
	h.hasNot("(marked)")
	_ = oldest
	s := h.table()
	rows := s.selectedInfos()
	if len(rows) != 2 || s.pvKey != pairKey(rangeTarget(rows).pair) {
		t.Errorf("preview key %q for %d rows", s.pvKey, len(rows))
	}
	h.keys("<Esc>")
	h.settle()
	h.legendHas("Base: feature (marked)")
	if h.table().tb.HasSelection() || h.table().pvKey != pairKey(rowTarget(h.table().rowOf(h.cursorID()), h.a.tables.mark).pair) {
		t.Errorf("the preview does not follow the end of the selection: key %q", h.table().pvKey)
	}
}

func TestMarkStaysWhenASelectionOpensTheDiff(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 140, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b")
	h.command("commits")
	h.keys("V", "j", "<CR>")
	h.legendHas("Compare: "+r.Git("rev-parse", "--short", "HEAD")+" third commit", "diff(")
	if !h.a.tables.mark.set() {
		t.Error("the selection removed the mark")
	}
}

func TestLegendOfPseudoRowWithTheMark(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 140, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	h.keys("b")
	h.moveTo(idStaged)
	h.legendHas("Base: feature (marked)", "Compare: index (main)")
	h.moveTo(idUnstaged)
	h.legendHas("Base: feature (marked)", "Compare: working tree (main)")
}

func TestLegendOfOpenedComment(t *testing.T) {
	slow(t)
	t.Parallel()
	for name, src := range map[string]review.Source{
		"hash": {Kind: review.SourceCommit},
		"ref":  {Kind: review.SourceCommit, Ref: "refs/heads/feature"},
	} {
		r := branchRepo(t)
		hash := r.Git("rev-parse", "feature")
		want := r.Git("log", "-1", "--format=%h %s", "feature")
		src.Hash = hash
		h := newHarness(t, r, 140, 24)
		h.seed(review.Comment{Path: "f.txt", Source: src, StartLine: 1, EndLine: 1, LineText: []string{"feature file"}, Body: "note"})
		h.command("review")
		h.keys("<CR>")
		compare := want
		if name == "ref" {
			compare = "feature"
		}
		h.legendHas("Compare: " + compare)
		if h.a.top().name() != "diff" {
			t.Fatalf("%s: top view %s", name, h.a.top().name())
		}
		if strings.Contains(h.legend(), "refs/heads") || strings.Contains(h.legend(), hash) {
			t.Errorf("%s: long name in the legend:\n%s", name, h.legend())
		}
	}
}

func TestCommentOnASelectionThatEndsOnACard(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 40)
	h.comment(diff.Added, `"new", 1`, "first note")
	h.keys("k", "k", "V", "j", "j")
	if _, ok := h.diff().dv.CursorCard(); !ok {
		t.Fatalf("the cursor is not on the card:\n%s", h.screen())
	}
	h.keys("c")
	if _, ok := h.a.input.(*textBoxState); !ok {
		t.Fatalf("no text box, message %q", h.message())
	}
	h.typeText("second note")
	h.keys("<C-s>")
	if n := len(draftOf(t, r).Comments); n != 2 {
		t.Errorf("%d comments", n)
	}
}

func TestCommentOnACardWithNoSelectionWarns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.comment(diff.Added, `"new", 1`, "first note")
	h.keys("c")
	if got := h.message(); got != "The cursor is on a comment" || h.a.input != nil {
		t.Errorf("message %q", got)
	}
}

func TestFirstLoadShowsLoading(t *testing.T) {
	slow(t)
	t.Parallel()
	for name, mk := range map[string]func(h *harness) screen{
		"diff": func(h *harness) screen {
			return newDiffScreen(h.a, git.Pair{Kind: git.PairSides, Base: git.Index(), Compare: git.Worktree()}, "", "")
		},
		"branches": func(h *harness) screen { return newTableScreen(h.a, kindBranches, "", "") },
	} {
		h, _ := newHarnessLazy(t, dirtyRepo(t), 120, 24, testConfig())
		cmd := h.a.reset(mk(h))
		if strings.Count(strings.Join(h.lines()[5:10], "\n"), "Loading...") != 2 {
			t.Errorf("%s: no loading text in the body and in the tree:\n%s", name, h.screen())
		}
		legend := squash(h.legend())
		if !strings.Contains(legend, "View: "+name+" ") || strings.Contains(legend, "(0)") {
			t.Errorf("%s: legend %q", name, legend)
		}
		h.hasNot("No changes", "No files", "No branches")
		h.run(cmd)
		h.settle()
		h.hasNot("Loading...")
		if !strings.Contains(squash(h.legend()), "View: "+name+"(") {
			t.Errorf("%s: no count after the load: %s", name, h.legend())
		}
	}
}

func TestTreeWidthOnANarrowTerminal(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 80, 24)
	h.command("branches")
	if w := h.a.geo.treeW; w > 28 || w < 20 {
		t.Errorf("tree width %d at 80 columns", w)
	}
	h.has("SUBJECT", "third commit")
	h = newTableHarness(t, branchRepo(t), 59, 24)
	h.command("branches")
	if h.a.geo.hasTree {
		t.Error("the tree shows at 59 columns")
	}
	h = newTableHarness(t, branchRepo(t), 200, 24)
	if h.a.geo.treeW != 40 {
		t.Errorf("tree width %d at 200 columns", h.a.geo.treeW)
	}
}

func TestBoxRect(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		w, h         int
		span         *rowSpan
		y, boxHeight int
	}{
		{"below", 100, 30, &rowSpan{2, 4}, 5, 10},
		{"below with less room", 100, 14, &rowSpan{2, 5}, 6, 8},
		{"above", 100, 30, &rowSpan{25, 26}, 15, 10},
		{"centre when both are small", 100, 10, &rowSpan{4, 5}, 0, 10},
		{"centre with no anchor", 100, 30, nil, 8, 14},
		{"tiny body", 100, 4, &rowSpan{1, 1}, 0, 4},
	} {
		x, y, w, h := boxRect(c.w, c.h, c.span)
		if y != c.y || h != c.boxHeight || x < 0 || x+w > c.w || y < 0 || y+h > c.h {
			t.Errorf("%s: box %d,%d %dx%d in %dx%d", c.name, x, y, w, h, c.w, c.h)
		}
	}
}
