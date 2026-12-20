package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
)

// tableRepo has three comments: a draft and a sent one in a.go, and a draft in b.go.
func tableHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	sent := wt("a.go", 30, "Second in a", "\treturn fmt.Sprint(\"new\", 6)")
	sent.State = review.Sent
	h.seed(
		wt("b.go", 6, "In b\nwith more", b0Text),
		sent,
		wt("a.go", 10, "First in a", a1Text),
	)
	return h
}

func (h *harness) rowTexts() []string {
	var out []string
	for _, l := range h.lines() {
		if i := strings.Index(l, "│"); i >= 0 {
			l = l[:i]
		}
		if strings.Contains(l, "a.go:") || strings.Contains(l, "b.go:") {
			out = append(out, squash(l))
		}
	}
	return out
}

func TestReviewTableRows(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	s := h.screen()
	if !strings.Contains(s, "review(3)") || !strings.Contains(s, "STATE") || !strings.Contains(s, "COMMENT") {
		t.Errorf("table:\n%s", s)
	}
	want := []string{"draft a.go:10 0s First in a", "sent a.go:30 0s Second in a", "draft b.go:6 0s In b"}
	got := h.rowTexts()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("rows %q, want %q", got, want)
	}
	var treeLines []string
	for _, l := range h.lines()[h.a.geo.bodyY:] {
		if _, rest, ok := strings.Cut(l, "│"); ok {
			treeLines = append(treeLines, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), "▎")))
		}
	}
	if !strings.Contains("\n"+strings.Join(treeLines, "\n"), "\na.go\nb.go\n") {
		t.Errorf("preview tree %q", treeLines)
	}
	if !strings.Contains(h.legend(), "2 draft, 1 sent") {
		t.Errorf("legend:\n%s", h.legend())
	}
}

func TestReviewTableEmpty(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 100, 30)
	h.command("review")
	if !strings.Contains(h.screen(), "No comments") || !strings.Contains(h.screen(), "review(0)") {
		t.Errorf("table:\n%s", h.screen())
	}
	h.keys("e", "r", "<C-x>", "<CR>")
	h.keys("<C-s>", "a")
	if h.message() != "No draft comment" {
		t.Errorf("message %q", h.message())
	}
}

func TestReviewOpenCard(t *testing.T) {
	slow(t)
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	h.keys("j", "j", "<CR>")
	d := h.diff()
	if d.path != "b.go" {
		t.Fatalf("path %s", d.path)
	}
	if id, ok := d.dv.CursorCard(); !ok {
		t.Errorf("the cursor is not on a card")
	} else if c, _ := h.a.rv.rev.Find(id); c.Body != "In b\nwith more" {
		t.Errorf("card %+v", c)
	}
	if len(h.a.stack) != 2 {
		t.Errorf("stack %d", len(h.a.stack))
	}
	h.keys("<Esc>", "<Esc>")
	if h.top().name() != "review" {
		t.Fatalf("top %s", h.top().name())
	}
	if id, _ := h.top().(*reviewScreen).cursorID(); id == "" {
		t.Fatal("no cursor row")
	} else if c, _ := h.a.rv.rev.Find(id); c.Path != "b.go" {
		t.Errorf("the cursor row is %+v", c)
	}
}

func TestReviewOpenInOtherPairs(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 30)
	hash := r.Git("rev-parse", "HEAD")
	c := review.Comment{Path: "c.txt", Source: review.Source{Kind: review.SourceCommit, Hash: hash}, StartLine: 1, EndLine: 1, LineText: []string{"unchanged"}, Body: "In a commit"}
	idx := review.Comment{Path: "a.go", Source: review.Source{Kind: review.SourceIndex}, StartLine: 1, EndLine: 1, LineText: []string{"package main"}, Body: "In the index"}
	h.seed(c, idx)
	h.command("review")
	h.keys("<CR>")
	if d := h.diff(); d.path != "a.go" || d.pair.Compare.Kind != git.SideIndex {
		t.Errorf("index comment: %s %+v", d.path, d.pair)
	}
	id, ok := h.diff().dv.CursorCard()
	if got, _ := h.a.rv.rev.Find(id); !ok || got.Body != "In the index" {
		t.Error("no card for the index comment")
	}
	h.keys("<Esc>", "<Esc>", "j", "<CR>")
	d := h.diff()
	if d.path != "c.txt" || d.pair.Kind != git.PairCommit {
		t.Errorf("commit comment: %s %+v", d.path, d.pair)
	}
	if _, ok := d.dv.CursorCard(); !ok {
		t.Errorf("no card for the commit comment:\n%s", h.screen())
	}
}

func TestReviewTableKeys(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	h.keys("e")
	if !strings.Contains(h.screen(), "Edit the comment on a.go:10") {
		t.Fatalf("edit box:\n%s", h.screen())
	}
	h.typeText(" edited")
	h.keys("<C-s>")
	if !strings.Contains(strings.Join(h.rowTexts(), "|"), "First in a edited") {
		t.Errorf("rows %q", h.rowTexts())
	}
	h.keys("r")
	if h.message() != "The comment is not sent" {
		t.Errorf("message %q", h.message())
	}
	h.keys("j", "r")
	if len(h.rowTexts()) != 2 {
		t.Errorf("rows after resolve %q", h.rowTexts())
	}
	h.keys("<C-x>")
	if !strings.Contains(h.screen(), "Delete the comment") || !strings.Contains(h.screen(), "b.go:6") {
		t.Errorf("confirmation:\n%s", h.screen())
	}
	h.wantButtons("Cancel", "Delete")
	h.keys("n")
	if len(h.rowTexts()) != 2 {
		t.Error("n deleted a row")
	}
	h.keys("<C-x>", "y")
	if got := h.rowTexts(); len(got) != 1 || !strings.Contains(got[0], "First in a edited") {
		t.Errorf("rows after delete %q", got)
	}
}

func TestReviewTableSelectionDelete(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	h.keys("V", "jj", "<C-x>")
	s := h.screen()
	if !strings.Contains(s, "Delete 3 comments") {
		t.Fatalf("confirmation:\n%s", s)
	}
	h.keys("y")
	if len(h.a.rv.rev.Comments) != 0 || !strings.Contains(h.screen(), "No comments") {
		t.Errorf("comments %d\n%s", len(h.a.rv.rev.Comments), h.screen())
	}
}

func TestReviewTableSelectionResolve(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	h.keys("V", "jj", "r")
	if len(h.a.rv.rev.Comments) != 2 || !strings.Contains(h.message(), "2 comments not sent") {
		t.Errorf("comments %d, message %q", len(h.a.rv.rev.Comments), h.message())
	}
}

func TestReviewTableFilter(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	h.keys("/")
	h.typeText("b.go")
	h.keys("<CR>")
	if got := h.rowTexts(); len(got) != 1 || !strings.Contains(got[0], "b.go:6") {
		t.Errorf("rows %q", got)
	}
	if !strings.Contains(h.lines()[5], "/b.go") {
		t.Errorf("no filter text:\n%s", h.screen())
	}
	h.keys("<Esc>")
	if len(h.rowTexts()) != 3 {
		t.Errorf("rows %q", h.rowTexts())
	}
	h.keys("<Esc>")
}

func TestReviewClear(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.command("review clear")
	if !strings.Contains(h.screen(), "Remove the sent comments") || !strings.Contains(h.screen(), "1 comment") {
		t.Fatalf("confirmation:\n%s", h.screen())
	}
	h.keys("n")
	if len(h.a.rv.rev.Comments) != 3 {
		t.Fatal("n removed comments")
	}
	h.command("review clear")
	h.keys("y")
	if len(h.a.rv.rev.Comments) != 2 {
		t.Errorf("comments %d", len(h.a.rv.rev.Comments))
	}
	h.command("review clear")
	if h.message() != "No sent comment" {
		t.Errorf("message %q", h.message())
	}
	h.command("review clear all")
	if !strings.Contains(h.screen(), "Remove all comments") || !strings.Contains(h.screen(), "2 comments") {
		t.Fatalf("confirmation:\n%s", h.screen())
	}
	h.wantButtons("Cancel", "Remove")
	h.keys("n")
	if len(h.a.rv.rev.Comments) != 2 {
		t.Fatal("n removed comments")
	}
	h.command("review clear all")
	h.keys("y")
	if len(h.a.rv.rev.Comments) != 0 {
		t.Errorf("comments %d", len(h.a.rv.rev.Comments))
	}
	h.command("review bad")
	if !strings.HasPrefix(h.message(), "Usage: :review") {
		t.Errorf("message %q", h.message())
	}
}

func TestTwoProcesses(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h1 := newHarness(t, r, 100, 30)
	h2 := newHarness(t, r, 100, 30)
	h2.comment(diff.Added, `"new", 1`, "From the second")
	h1.poll()
	if !strings.Contains(h1.legend(), "1 draft") || !strings.Contains(h1.screen(), "From the second") {
		t.Errorf("first process:\n%s", h1.screen())
	}
	h1.comment(diff.Added, `"new", 6`, "From the first")
	h2.openFile("b.go")
	h2.comment(diff.Added, `"new", 0`, "Again second")
	if n := len(draftOf(t, r).Comments); n != 3 {
		t.Fatalf("%d comments in the file", n)
	}
	h1.poll()
	h2.poll()
	for _, h := range []*harness{h1, h2} {
		if !strings.Contains(h.legend(), "3 draft") {
			t.Errorf("legend:\n%s", h.legend())
		}
	}
}

func TestBrokenDraftFile(t *testing.T) {
	slow(t)
	t.Parallel()
	for name, content := range map[string]string{
		"invalid JSON": "{not json",
		"new version":  `{"version": 9, "target": {"kind": "worktree"}, "comments": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			r := dirtyRepo(t)
			h := newHarness(t, r, 100, 30)
			if err := os.MkdirAll(filepath.Dir(draftPath(r)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(draftPath(r), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			h.poll()
			if !strings.HasPrefix(h.message(), "Review: ") {
				t.Errorf("message %q", h.message())
			}
			h.goLine(diff.Added, `"new", 1`)
			h.keys("c")
			if h.a.input != nil || !strings.HasPrefix(h.message(), "Review: ") {
				t.Errorf("c opened %T, message %q", h.a.input, h.message())
			}
			h.keys("<C-s>", "a")
			h.command("review clear all")
			h.command("review")
			if got, _ := os.ReadFile(draftPath(r)); string(got) != content {
				t.Errorf("the file changed: %q", got)
			}
		})
	}
}

func TestControlBytes(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	evil := "evil\x1b]52;c;QQ==\x07.txt"
	r.Write(evil, "line one\nline two\n")
	h := newHarness(t, r, 120, 30)
	body := "hello \x1b]52;c;QQ==\x07 world\nsecond \x1b[31mred"
	h.seed(wt(evil, 1, body, "line one"), wt("a.go", 10, body, a1Text))
	check := func(where string) {
		t.Helper()
		raw := h.raw()
		if strings.Contains(raw, "\x1b]52") || strings.Contains(raw, "\x07") || strings.Contains(raw, "\x1b[31mred") {
			t.Errorf("%s: a control sequence of the data reaches the view: %q", where, raw)
		}
	}
	check("diff")
	h.openFile(evil)
	check("evil file")
	h.command("review")
	check("table")
	h.keys("e")
	check("edit box")
	h.keys("<Esc>")
	h.keys("<C-x>")
	check("confirmation")
	h.keys("n", "<C-s>")
	check("menu")
	h.keys("a")
	if got := h.copied(); len(got) != 1 || !strings.Contains(got[0], body) || !strings.Contains(got[0], evil+":1") {
		t.Errorf("copied %q", got)
	}
	rev := draftOf(t, r)
	for _, c := range rev.Comments {
		if c.Body != body {
			t.Errorf("body %q", c.Body)
		}
	}
	check("after submit")
}

func TestReviewYank(t *testing.T) {
	slow(t)
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	s := h.top().(*reviewScreen)
	yank := func(key string) {
		menu, pick := s.yank(h.a)
		h.a.openMenu(menu, pick)
		h.keys(key)
	}
	yank("y")
	yank("r")
	yank("t")
	got := h.copied()
	if len(got) != 3 || got[0] != "First in a" || got[1] != "a.go:10" || !strings.HasPrefix(got[2], "Review of the working tree on branch `main`. 1 comment.\n") ||
		!strings.HasSuffix(got[2], "\na.go:10\nFirst in a\n") {
		t.Errorf("copied %q", got)
	}
	h.keys("V", "jj")
	yank("r")
	yank("y")
	got = h.copied()
	if got[3] != "a.go:10\na.go:30\nb.go:6" || got[4] != "First in a\n\nSecond in a\n\nIn b\nwith more" {
		t.Errorf("copied %q", got[3:])
	}
	yank("t")
	if p := h.copied()[5]; !strings.Contains(p, "3 comments.") || !strings.Contains(p, "\nb.go:6\nIn b\nwith more\n") {
		t.Errorf("prompt %q", p)
	}
	h.keys("<Esc>", "<Tab>")
	yank("f")
	if got := h.copied()[6]; got != "b.go" {
		t.Errorf("tree yank %q", got)
	}
}

func TestReviewWheelAndClick(t *testing.T) {
	slow(t)
	t.Parallel()
	h := tableHarness(t)
	h.command("review")
	s := h.top().(*reviewScreen)
	s.wheel(h.a, "body", 1)
	s.wheel(h.a, "tree", 1)
	h.send(nil)
	h.run(s.click(h.a, "body", 2, false))
	if id, _ := s.cursorID(); id == "" {
		t.Fatal("no cursor")
	} else if c, _ := h.a.rv.rev.Find(id); c.Path != "a.go" || c.StartLine != 30 {
		t.Errorf("click row 2: %+v", c)
	}
	h.run(s.click(h.a, "body", 3, true))
	if d := h.diff(); d.path != "b.go" {
		t.Errorf("double click opened %s", d.path)
	}
	h.keys("<Esc>", "<Esc>")
	h.run(h.top().(*reviewScreen).click(h.a, "tree", 2, true))
	if h.top().name() != "diff" {
		t.Errorf("double click in the tree: %s", h.top().name())
	}
}

func TestReviewGeometry(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {40, 10}, {80, 24}, {200, 50}} {
		t.Run(fmt.Sprint(sz), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, dirtyRepo(t), sz[0], sz[1])
			h.seed(wt("a.go", 10, "x", a1Text), wt("b.go", 6, "y", b0Text))
			h.command("review")
			h.screen()
			h.keys("V", "j", "<C-x>")
			h.screen()
			h.keys("n", "<Esc>", "e")
			h.screen()
			h.keys("<Esc>")
			h.keys("<Tab>", "j")
			h.screen()
			h.keys("<CR>")
			h.screen()
		})
	}
}

func TestReviewTimeIsStable(t *testing.T) {
	t.Parallel()
	h := tableHarness(t)
	h.a.now = func() time.Time { return fixedNow.Add(48 * time.Hour) }
	h.command("review")
	if !strings.Contains(strings.Join(h.rowTexts(), "|"), "2d") {
		t.Errorf("rows %q", h.rowTexts())
	}
}

func TestReviewTableLegendSides(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 30)
	hash := r.Git("rev-parse", "HEAD")
	c := review.Comment{Path: "c.txt", Source: review.Source{Kind: review.SourceCommit, Hash: hash}, StartLine: 1, EndLine: 1, LineText: []string{"unchanged"}, Body: "In a commit"}
	idx := review.Comment{Path: "a.go", Source: review.Source{Kind: review.SourceIndex}, StartLine: 1, EndLine: 1, LineText: []string{"package main"}, Body: "In the index"}
	h.seed(c, idx, wt("b.go", 6, "In b", b0Text))
	h.command("review")
	h.legendHas("Base: HEAD", "Compare: index (main)")
	h.keys("j")
	h.legendHas("Base: HEAD", "Compare: working tree (main)")
	h.keys("j")
	h.legendHas("Base: "+hash[:7]+"^", "Compare: "+hash[:7])
}
