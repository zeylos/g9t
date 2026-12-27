package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

func draftPath(r *testutil.Repo) string { return filepath.Join(r.Dir, ".git", "g9t", "review.json") }

func draftOf(t *testing.T, r *testutil.Repo) review.Review {
	t.Helper()
	rev, err := review.Open(draftPath(r)).Load()
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

// goLine moves the cursor of the diff body to the first line of this kind that has this text.
func (h *harness) goLine(kind diff.Kind, text string) {
	h.t.Helper()
	h.keys("gg")
	for i := 0; i < 400; i++ {
		d := h.diff()
		if idx, ok := d.dv.CursorLine(); ok {
			if l := d.dv.File().Lines[idx]; l.Kind == kind && strings.Contains(l.Text, text) {
				return
			}
		}
		h.keys("j")
	}
	h.t.Fatalf("no %v line with %q", kind, text)
}

func (h *harness) comment(kind diff.Kind, at, body string) {
	h.t.Helper()
	h.goLine(kind, at)
	h.keys("c")
	h.typeText(body)
	h.keys("<C-s>")
}

func (h *harness) openFile(path string) {
	h.t.Helper()
	h.run(h.diff().openPath(h.a, path, 0))
}

func (h *harness) seed(cs ...review.Comment) {
	h.t.Helper()
	_, err := h.a.rv.store.Update(func(r *review.Review) error {
		for _, c := range cs {
			if c.ID == "" {
				c.ID = review.NewID()
			}
			if c.State == "" {
				c.State = review.Draft
			}
			if c.CreatedAt.IsZero() {
				c.CreatedAt = h.a.now()
			}
			c.UpdatedAt = c.CreatedAt
			r.Comments = append(r.Comments, c)
		}
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
	h.poll()
}

func wt(path string, line int, body string, lineText ...string) review.Comment {
	return review.Comment{Path: path, Source: review.Source{Kind: review.SourceWorktree}, StartLine: line, EndLine: line, LineText: lineText, Body: body}
}

const (
	a1Text = "\treturn fmt.Sprint(\"new\", 1)"
	b0Text = "\treturn fmt.Sprint(\"new\", 0)"
)

func TestCommentOnLine(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "Return the error.")
	s := h.screen()
	if !strings.Contains(s, "draft · L10") || !strings.Contains(s, "Return the error.") {
		t.Errorf("no card on the screen:\n%s", s)
	}
	if countsOf(h) != "1 draft" {
		t.Errorf("counts %q", countsOf(h))
	}
	rev := draftOf(t, r)
	if len(rev.Comments) != 1 {
		t.Fatalf("%d comments", len(rev.Comments))
	}
	c := rev.Comments[0]
	if c.Path != "a.go" || c.Source != (review.Source{Kind: review.SourceWorktree}) || c.StartLine != 10 || c.EndLine != 10 ||
		len(c.LineText) != 1 || c.LineText[0] != a1Text || c.Body != "Return the error." || c.State != review.Draft {
		t.Errorf("comment %+v", c)
	}
	if id, ok := h.diff().dv.CursorCard(); !ok || id != c.ID {
		t.Errorf("cursor is not on the card: %q %v", id, ok)
	}
}

func TestCommentOnSelection(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.goLine(diff.Added, `"new", 1`)
	h.keys("V", "jj", "c")
	if !strings.Contains(h.screen(), "Comment on a.go:10-12") {
		t.Errorf("title:\n%s", h.screen())
	}
	h.typeText("Three lines.")
	h.keys("<C-s>")
	c := draftOf(t, r).Comments[0]
	if c.StartLine != 10 || c.EndLine != 12 || len(c.LineText) != 3 || c.LineText[1] != "}" || c.LineText[2] != "" {
		t.Errorf("comment %+v", c)
	}
	if h.diff().dv.HasSelection() {
		t.Error("the selection stays")
	}
	if !strings.Contains(h.screen(), "L10-12") {
		t.Errorf("no label:\n%s", h.screen())
	}
}

func TestCommentOnRemovedLine(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Removed, `"old", 1`, "Why remove it?")
	c := draftOf(t, r).Comments[0]
	if c.Source.Kind != review.SourceIndex || c.StartLine != 10 || c.LineText[0] != "\treturn fmt.Sprint(\"old\", 1)" {
		t.Errorf("comment %+v", c)
	}
	if !strings.Contains(h.screen(), "draft · L10") {
		t.Errorf("no card:\n%s", h.screen())
	}
}

func TestCommentOnMixedSelection(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.goLine(diff.Removed, `"old", 1`)
	h.keys("V", "j", "c")
	h.typeText("Both.")
	h.keys("<C-s>")
	c := draftOf(t, r).Comments[0]
	if c.Source.Kind != review.SourceWorktree || c.StartLine != 10 || c.EndLine != 10 || len(c.LineText) != 1 || c.LineText[0] != a1Text {
		t.Errorf("comment %+v", c)
	}
}

func TestCommentInCommitDiff(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	hash := r.Git("rev-parse", "HEAD")
	h := newHarness(t, r, 100, 30)
	h.run(h.a.showDiff(git.Pair{Kind: git.PairCommit, Compare: git.Ref(hash)}, "", "", modeReset))
	h.openFile("c.txt")
	h.comment(diff.Added, "unchanged", "Old file.")
	c := draftOf(t, r).Comments[0]
	if c.Path != "c.txt" || c.Source != (review.Source{Kind: review.SourceCommit, Hash: hash}) || c.StartLine != 1 {
		t.Errorf("comment %+v", c)
	}
	if !strings.Contains(h.screen(), "draft · L1") {
		t.Errorf("no card:\n%s", h.screen())
	}
}

func reviewBranchRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\ntwo\nthree\n")
	r.Commit("first")
	r.Git("checkout", "-b", "feature")
	r.Write("a.txt", "one\ntwo changed\nthree\n")
	r.Commit("change")
	r.Git("checkout", "main")
	return r
}

func TestCommentOnBranch(t *testing.T) {
	slow(t)
	t.Parallel()
	r := reviewBranchRepo(t)
	h := newHarness(t, r, 100, 30)
	h.command("diff main feature")
	h.comment(diff.Added, "two changed", "Branch comment.")
	hash := r.Git("rev-parse", "feature")
	c := draftOf(t, r).Comments[0]
	want := review.Source{Kind: review.SourceCommit, Hash: hash, Ref: "refs/heads/feature"}
	if c.Source != want || c.StartLine != 2 {
		t.Errorf("comment %+v, want source %+v", c, want)
	}
	r.Git("checkout", "feature")
	r.Write("a.txt", "zero\none\ntwo changed\nthree\n")
	r.Commit("move")
	r.Git("checkout", "main")
	h.poll()
	h.poll()
	if !h.a.rv.stale[c.ID] {
		t.Errorf("the comment follows the branch but is not stale: %v", h.a.rv.stale)
	}
	if d := h.diff(); len(h.a.cardsFor(d.rp, d.dv.File(), d.path)) != 1 {
		t.Error("the comment does not show after the branch moved")
	}
}

func TestTextBoxEscape(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.goLine(diff.Added, `"new", 1`)
	h.keys("c", "<Esc>")
	if h.a.input != nil {
		t.Fatal("the empty box stays open")
	}
	h.keys("c")
	h.typeText("text")
	h.keys("<Esc>")
	if !strings.Contains(h.screen(), "Close the text box?") {
		t.Fatalf("no confirmation:\n%s", h.screen())
	}
	h.wantButtons("Cancel", "Close")
	h.keys("n")
	if _, ok := h.a.input.(*textBoxState); !ok {
		t.Fatalf("n does not return to the box: %T", h.a.input)
	}
	h.keys("<Esc>", "y")
	if h.a.input != nil {
		t.Error("y does not cancel")
	}
	if _, err := os.Stat(draftPath(r)); err == nil {
		t.Error("a draft file exists")
	}
}

func TestEmptyCommentSave(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.goLine(diff.Added, `"new", 1`)
	h.keys("c", "<C-s>")
	if h.message() != "The comment has no text" {
		t.Errorf("message %q", h.message())
	}
	if _, ok := h.a.input.(*textBoxState); !ok {
		t.Error("the text box closed after a save with no text")
	}
	h.keys("<Esc>")
	h.keys("c")
	h.typeText("  ")
	h.keys("<C-s>")
	if h.message() != "The comment has no text" {
		t.Errorf("message %q", h.message())
	}
	if _, ok := h.a.input.(*textBoxState); !ok {
		t.Error("the text box closed after a save with spaces only")
	}
	if _, err := os.Stat(draftPath(r)); err == nil {
		t.Error("a draft file exists")
	}
}

func TestCommentWarnings(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	r.Write("bin.dat", "a\x00b\n")
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "x")
	h.keys("c")
	if h.message() != "The cursor is on a comment" {
		t.Errorf("message %q", h.message())
	}
	h.openFile("bin.dat")
	h.keys("c")
	if h.message() != "No line to comment on" {
		t.Errorf("message %q", h.message())
	}
}

func TestEditComment(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "First")
	h.keys("e")
	if !strings.Contains(h.screen(), "Edit the comment on a.go:10") {
		t.Fatalf("title:\n%s", h.screen())
	}
	h.typeText(" and more")
	h.keys("<C-s>")
	c := draftOf(t, r).Comments[0]
	if c.Body != "First and more" {
		t.Errorf("body %q", c.Body)
	}
	if id, ok := h.diff().dv.CursorCard(); !ok || id != c.ID {
		t.Error("the cursor left the card")
	}
	h.keys("<C-s>", "a")
	if draftOf(t, r).Comments[0].State != review.Sent {
		t.Fatal("not sent")
	}
	h.keys("e", "<C-s>")
	if draftOf(t, r).Comments[0].State != review.Sent {
		t.Error("an edit with the same text changed the state")
	}
	h.keys("e")
	h.typeText("!")
	h.keys("<C-s>")
	if c := draftOf(t, r).Comments[0]; c.State != review.Draft || c.Body != "First and more!" {
		t.Errorf("comment %+v", c)
	}
}

func TestDeleteAndResolveComment(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "Gone soon")
	h.keys("r")
	if h.message() != "The comment is not sent" {
		t.Errorf("message %q", h.message())
	}
	if len(draftOf(t, r).Comments) != 1 {
		t.Fatal("a draft comment was resolved")
	}
	h.keys("<C-x>")
	s := h.screen()
	if !strings.Contains(s, "Delete the comment") || !strings.Contains(s, "a.go:10") || !strings.Contains(s, "Gone soon") {
		t.Errorf("confirmation:\n%s", s)
	}
	h.keys("n")
	if len(draftOf(t, r).Comments) != 1 {
		t.Fatal("n deleted the comment")
	}
	h.keys("<C-x>", "y")
	if len(draftOf(t, r).Comments) != 0 || strings.Contains(h.screen(), "Gone soon") {
		t.Errorf("y did not delete:\n%s", h.screen())
	}
	h.comment(diff.Added, `"new", 1`, "Resolve me")
	h.keys("<C-s>", "a", "r")
	if len(draftOf(t, r).Comments) != 0 || strings.Contains(h.screen(), "Resolve me") {
		t.Errorf("r did not resolve:\n%s", h.screen())
	}
	if got := countsOf(h); got != "" {
		t.Errorf("counts %q", got)
	}
}

const twoCommentPrompt = "Review of the working tree on branch `main`. 2 comments.\n" +
	"Verify each comment against the current code before you change the code.\n" +
	"\n" +
	"a.go:10\n" +
	"Return the error.\n" +
	"\n" +
	"b.go:6\n" +
	"This is wrong.\n"

func TestSubmitCopiesPrompt(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.openFile("b.go")
	h.comment(diff.Added, `"new", 0`, "This is wrong.")
	h.openFile("a.go")
	h.comment(diff.Added, `"new", 1`, "Return the error.")
	h.keys("<C-s>")
	if !strings.Contains(h.legend(), "Copy the draft comments for an agent") {
		t.Errorf("menu legend:\n%s", h.legend())
	}
	h.keys("a")
	if got := h.copied(); len(got) != 1 || got[0] != twoCommentPrompt {
		t.Fatalf("copied %q", got)
	}
	for _, c := range draftOf(t, r).Comments {
		if c.State != review.Sent {
			t.Errorf("comment %s is %s", c.Path, c.State)
		}
	}
	if !strings.Contains(h.screen(), "sent · L10") || countsOf(h) != "2 sent" {
		t.Errorf("no sent card:\n%s", h.screen())
	}
	h.keys("<C-s>", "a")
	if h.message() != "No draft comment" || len(h.copied()) != 1 {
		t.Errorf("second submit: %q %q", h.message(), h.copied())
	}
	h.comment(diff.Added, `"new", 6`, "A new one.")
	h.keys("<C-s>", "a")
	want := "Review of the working tree on branch `main`. 1 comment.\n" +
		"Verify each comment against the current code before you change the code.\n\na.go:30\nA new one.\n"
	if got := h.copied(); len(got) != 2 || got[1] != want {
		t.Errorf("copied %q", got)
	}
}

func TestSubmitInTree(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "x")
	h.keys("<Tab>", "<C-s>", "a")
	if len(h.copied()) != 1 {
		t.Errorf("copied %q", h.copied())
	}
}

func TestSubmitDetachedHead(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	r.Git("checkout", "--detach")
	short := r.Git("rev-parse", "--short", "HEAD")
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "x")
	h.keys("<C-s>", "a")
	want := "Review of the working tree at `" + short + "`. 1 comment.\n"
	if got := h.copied(); len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Errorf("copied %q, want prefix %q", got, want)
	}
}

func TestSubmitUsesTemplates(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	cfg := testConfig()
	cfg.Copy.Line = "@{path}#L{line}"
	h := newHarnessConfig(t, r, 100, 30, cfg)
	h.comment(diff.Added, `"new", 1`, "x")
	h.keys("<C-s>", "a")
	if got := h.copied(); len(got) != 1 || !strings.Contains(got[0], "\n@a.go#L10\nx\n") {
		t.Errorf("copied %q", got)
	}
}

func TestStaleFlag(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 110, 30)
	h.comment(diff.Added, `"new", 1`, "Check this")
	orig, err := os.ReadFile(filepath.Join(r.Dir, "a.go"))
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(orig), `"new", 1`, `"agent", 1`, 1)
	r.Write("a.go", changed)
	h.poll()
	if !strings.Contains(h.screen(), "draft · L10 · 0s · stale") {
		t.Errorf("no stale flag:\n%s", h.screen())
	}
	if countsOf(h) != "1 draft, 1 stale" {
		t.Errorf("counts %q", countsOf(h))
	}
	h.command("review")
	if !strings.Contains(h.screen(), "draft stale") {
		t.Errorf("table:\n%s", h.screen())
	}
	h.keys("<Esc>")
	h.keys("<C-s>", "a")
	if got := h.copied(); len(got) != 1 || !strings.Contains(got[0], "a.go:10 (the lines changed after this comment)\nCheck this\n") {
		t.Errorf("copied %q", got)
	}
	r.Write("a.go", string(orig))
	h.poll()
	if strings.Contains(h.screen(), "stale") || len(h.a.rv.stale) != 0 {
		t.Errorf("the flag stays:\n%s", h.screen())
	}
}

func TestStaleOnMissingFile(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 140, 30)
	h.openFile("new.txt")
	h.comment(diff.Added, "brand new", "On new file")
	if h.a.rv.stale != nil && len(h.a.rv.stale) != 0 {
		t.Fatalf("stale %v", h.a.rv.stale)
	}
	r.Remove("new.txt")
	h.poll()
	if len(h.a.rv.stale) != 1 {
		t.Errorf("stale %v", h.a.rv.stale)
	}
}

func TestCommentFollowsWorkingTree(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "Everywhere")
	count := func() int {
		d := h.diff()
		return len(h.a.cardsFor(d.rp, d.dv.File(), d.path))
	}
	h.command("diff HEAD")
	if count() != 1 || !strings.Contains(h.screen(), "draft · L10") {
		t.Errorf("not in :diff HEAD (%d)\n%s", count(), h.screen())
	}
	h.command("diff main")
	if count() != 1 {
		t.Errorf("not in :diff main (%d)", count())
	}
	r.Git("add", "a.go")
	h.command("diff HEAD INDEX")
	if d := h.diff(); d.path != "a.go" || count() != 0 {
		t.Errorf("in :diff HEAD INDEX: path %s, %d cards", d.path, count())
	}
}

func TestAgentLoop(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.openFile("b.go")
	h.comment(diff.Added, `"new", 0`, "Fix b")
	h.openFile("a.go")
	h.comment(diff.Added, `"new", 1`, "Fix a")
	h.keys("<C-s>", "a")
	r.Git("add", "-A")
	r.Git("-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "agent")
	h.poll()
	s := h.screen()
	var treeLines []string
	for _, l := range strings.Split(s, "\n") {
		if _, rest, ok := strings.Cut(l, "│"); ok {
			treeLines = append(treeLines, strings.TrimRight(rest, " "))
		}
	}
	tr := strings.ReplaceAll(strings.Join(treeLines, "\n"), "▎", " ")
	if !strings.Contains(tr, "\n a.go\n") || !strings.Contains(tr, "\n b.go\n") || strings.Contains(tr, "a.go  ") {
		t.Errorf("tree has a status letter or lacks the files:\n%s", tr)
	}
	if !strings.Contains(s, "sent · L10") || !strings.Contains(s, "Fix a") {
		t.Errorf("no sent card:\n%s", s)
	}
	h.keys("z", "z")
	h.openFile("b.go")
	if s := h.screen(); !strings.Contains(s, "sent · L6") || !strings.Contains(s, "package main") {
		t.Errorf("b.go:\n%s", s)
	}
	if h.diff().title() != "changes(2)" {
		t.Errorf("title %s", h.diff().title())
	}
	// The agent changed a commented line: the sent card is stale.
	r.Write("b.go", strings.Replace(goSource(3, "x"), `"x", 0`, `"zz", 0`, 1))
	h.poll()
	if !strings.Contains(h.screen(), "stale") {
		t.Errorf("no stale flag:\n%s", h.screen())
	}
}

func TestCommentAge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		ago  time.Duration
		want string
	}{
		{-time.Minute, "0s"}, {5 * time.Second, "5s"}, {5 * time.Minute, "5m"}, {5 * time.Hour, "5h"},
		{5 * 24 * time.Hour, "5d"}, {13 * 24 * time.Hour, "13d"}, {14 * 24 * time.Hour, "2w"}, {100 * 24 * time.Hour, "14w"},
		{400 * 24 * time.Hour, "1y"}, {800 * 24 * time.Hour, "2y"},
	} {
		if got := age(now, now.Add(-c.ago)); got != c.want {
			t.Errorf("age %v: %q, want %q", c.ago, got, c.want)
		}
	}
}

func TestCardUsesClock(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	base := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	h.a.now = func() time.Time { return base.Add(5 * time.Minute) }
	c := wt("a.go", 10, "Aged", a1Text)
	c.CreatedAt = base
	h.seed(c)
	if !strings.Contains(h.screen(), "draft · L10 · 5m") {
		t.Errorf("age:\n%s", h.screen())
	}
}

func TestCommentPrompt(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.comment(diff.Added, `"new", 1`, "One only")
	id := draftOf(t, r).Comments[0].ID
	got, ok := h.a.commentPrompt(id)
	want := "Review of the working tree on branch `main`. 1 comment.\n" +
		"Verify each comment against the current code before you change the code.\n\na.go:10\nOne only\n"
	if !ok || got != want {
		t.Errorf("prompt %q %v", got, ok)
	}
	if draftOf(t, r).Comments[0].State != review.Draft {
		t.Error("the state changed")
	}
	if _, ok := h.a.commentPrompt("nothing"); ok {
		t.Error("a prompt for a missing comment")
	}
}

func TestCardGeometry(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {40, 10}, {80, 24}, {200, 50}} {
		t.Run(fmt.Sprint(sz), func(t *testing.T) {
			t.Parallel()
			r := dirtyRepo(t)
			h := newHarness(t, r, sz[0], sz[1])
			h.seed(wt("a.go", 30, "Near the bottom of the file, with a long text that wraps over several lines of the card.", "\treturn fmt.Sprint(\"new\", 6)"))
			h.keys("G", "c")
			h.typeText("hello")
			h.screen()
			h.keys("<C-s>")
			h.screen()
			h.keys("<C-x>")
			h.screen()
			h.keys("n", "e")
			h.screen()
			h.keys("<Esc>")
			h.screen()
			h.keys("<C-s>")
			h.screen()
			h.keys("<Esc>")
			h.command("review")
			h.screen()
			h.keys("<C-x>")
			h.screen()
			h.keys("n")
			h.command("review clear all")
			h.screen()
		})
	}
}

func TestCommentCrossesFiles(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.seed(
		wt("a.go", 3, "A first", "func f0() int {"),
		wt("a.go", 10, "A second", a1Text),
		wt("b.go", 3, "B first", `import "fmt"`),
		wt("new.txt", 1, "N first"),
	)
	cur := func() string { return h.diff().tr.Current() }
	cardBody := func() string {
		id, ok := h.diff().dv.CursorCard()
		if !ok {
			return ""
		}
		for _, c := range h.a.rv.rev.Comments {
			if c.ID == id {
				return c.Body
			}
		}
		return ""
	}
	expect := func(step, file, body string) {
		t.Helper()
		if cur() != file || cardBody() != body {
			t.Fatalf("%s: %q %q", step, cur(), cardBody())
		}
	}
	h.keys("<Tab>", "<Tab>", "gg", "]")
	expect("first ]", "a.go", "A first")
	h.keys("]")
	expect("second ]", "a.go", "A second")
	h.keys("]")
	expect("cross ] to a card above the hunk", "b.go", "B first")
	h.keys("]")
	expect("cross ] over a file", "new.txt", "N first")
	h.keys("]")
	if h.message() != "Last comment" {
		t.Errorf("end: %q", h.message())
	}
	expect("end", "new.txt", "N first")
	h.keys("[")
	expect("cross [", "b.go", "B first")
	h.keys("[")
	expect("cross [ to the last card", "a.go", "A second")
	h.keys("[")
	expect("in-file [", "a.go", "A first")
	h.keys("[")
	if h.message() != "First comment" {
		t.Errorf("start: %q", h.message())
	}
	expect("start", "a.go", "A first")
}

func countsOf(h *harness) string {
	draft, sent, stale := review.Counts(h.a.rv.rev.Comments, h.a.rv.stale)
	var parts []string
	for _, p := range []struct {
		n    int
		word string
	}{{draft, "draft"}, {sent, "sent"}, {stale, "stale"}} {
		if p.n > 0 {
			parts = append(parts, strconv.Itoa(p.n)+" "+p.word)
		}
	}
	return strings.Join(parts, ", ")
}
