package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/review"
)

// runBounded runs the command and the commands that its messages return. It returns the number of messages and the commands left at the limit.
func (h *harness) runBounded(cmd tea.Cmd, limit int) (messages, left int) {
	h.t.Helper()
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 && messages < limit {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, m...)
		default:
			messages++
			_, next := h.a.Update(m)
			queue = append(queue, next)
		}
	}
	return messages, len(queue)
}

func TestDeletedRefDoesNotLoop(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	r.Git("branch", "feature")
	h := newHarness(t, r, 120, 36)
	h.command("diff feature")
	if h.diff().pair.Base.Ref != "feature" {
		t.Fatalf("pair %+v", h.diff().pair)
	}
	files := len(h.diff().files)
	r.Git("branch", "-D", "feature")
	before := h.loadCount(h.diff().keyPrefix())
	n, left := h.runBounded(h.a.refreshAll(refreshFull), 50)
	if left != 0 || n >= 50 {
		t.Fatalf("the refresh does not end: %d messages, %d commands left", n, left)
	}
	if got := h.loadCount(h.diff().keyPrefix()) - before; got != 1 {
		t.Errorf("the refresh started %d loads of the diff view, want 1", got)
	}
	if h.message() != "Not found: feature" {
		t.Errorf("message %q", h.message())
	}
	if len(h.diff().files) != files || h.diff().refreshing {
		t.Errorf("the screen lost its content: %d files, refreshing %v", len(h.diff().files), h.diff().refreshing)
	}
}

func TestFailedOpenOfARefLoadsTheTablesOnce(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	before := h.loadCount(h.table().key("rows"))
	h.command("diff nothere")
	if h.message() != "Not found: nothere" {
		t.Errorf("message %q", h.message())
	}
	if got := h.loadCount(h.table().key("rows")) - before; got != 1 {
		t.Errorf("the failed open loaded the rows %d times, want 1", got)
	}
}

func startComment(t *testing.T, h *harness, body string) {
	t.Helper()
	h.openFile("a.go")
	h.goLine(diff.Added, `"new", 1`)
	h.keys("c")
	h.typeText(body)
}

func TestFailedSaveKeepsTheText(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	startComment(t, h, "a long careful comment")
	bad := []byte(`{"version":2}`)
	if err := os.MkdirAll(filepath.Dir(draftPath(r)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(draftPath(r), bad, 0o644); err != nil {
		t.Fatal(err)
	}
	h.keys("<C-s>")
	tb, ok := h.a.input.(*textBoxState)
	if !ok || tb.saving {
		t.Fatalf("input %T after a failed save", h.a.input)
	}
	if tb.box.Value() != "a long careful comment" || !strings.Contains(h.screen(), "a long careful comment") {
		t.Errorf("text %q", tb.box.Value())
	}
	if !strings.Contains(h.message(), "unsupported version 2") {
		t.Errorf("message %q", h.message())
	}
	if data, _ := os.ReadFile(draftPath(r)); string(data) != string(bad) {
		t.Errorf("the draft file changed: %s", data)
	}
	if err := os.Remove(draftPath(r)); err != nil {
		t.Fatal(err)
	}
	h.keys("<C-s>")
	if h.a.input != nil {
		t.Fatalf("input %T after a good save", h.a.input)
	}
	if cs := draftOf(t, r).Comments; len(cs) != 1 || cs[0].Body != "a long careful comment" {
		t.Errorf("comments %+v", cs)
	}
}

func TestSavingStateIgnoresKeys(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	startComment(t, h, "text")
	_, cmd := h.a.Update(keyMsg("<C-s>"))
	tb, ok := h.a.input.(*textBoxState)
	if !ok || !tb.saving {
		t.Fatalf("input %T, want a saving text box", h.a.input)
	}
	if h.message() != "Saving..." {
		t.Errorf("message %q", h.message())
	}
	h.a.Update(keyMsg("x"))
	h.a.Update(keyMsg("<Esc>"))
	if tb.box.Value() != "text" || h.a.input != tb {
		t.Errorf("a key acted while the box was saving: %q", tb.box.Value())
	}
	h.run(cmd)
	if h.a.input != nil || h.message() == "Saving..." {
		t.Errorf("input %T, message %q after the save", h.a.input, h.message())
	}
}

func TestEditOfARemovedCommentKeepsTheText(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openFile("a.go")
	h.comment(diff.Added, `"new", 1`, "first")
	id := draftOf(t, r).Comments[0].ID
	h.keys("e")
	h.typeText(" and more")
	if _, err := h.a.rv.store.Update(func(rv *review.Review) error { return rv.Remove(id) }); err != nil {
		t.Fatal(err)
	}
	h.keys("<C-s>")
	tb, ok := h.a.input.(*textBoxState)
	if !ok || tb.saving || tb.box.Value() != "first and more" {
		t.Fatalf("input %T", h.a.input)
	}
	if h.message() != "The comment does not exist" {
		t.Errorf("message %q", h.message())
	}
}

type fakeNative struct{ err error }

func (f fakeNative) install(h *harness) {
	h.a.native = func(string) tea.Cmd {
		return func() tea.Msg { return nativeCopied{err: f.err} }
	}
}

func submitTwo(t *testing.T, h *harness) {
	t.Helper()
	h.openFile("b.go")
	h.comment(diff.Added, `"new", 0`, "This is wrong.")
	h.openFile("a.go")
	h.comment(diff.Added, `"new", 1`, "Return the error.")
	h.keys("<C-s>", "a")
}

func TestSubmitMarksNothingWhenTheNativeCopyFails(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	fakeNative{err: errors.New("xclip failed: no display\nsecond line")}.install(h)
	submitTwo(t, h)
	for _, c := range draftOf(t, r).Comments {
		if c.State != review.Draft {
			t.Errorf("comment %s is %s", c.Path, c.State)
		}
	}
	if !strings.Contains(h.message(), "Copy: xclip failed: no display") {
		t.Errorf("message %q", h.message())
	}
	if h.top().name() != "output" {
		t.Errorf("top view %s", h.top().name())
	}
}

func TestSubmitMarksSentAfterTheNativeCopy(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	fakeNative{}.install(h)
	submitTwo(t, h)
	for _, c := range draftOf(t, r).Comments {
		if c.State != review.Sent {
			t.Errorf("comment %s is %s", c.Path, c.State)
		}
	}
	if got := h.copied(); len(got) != 1 || got[0] != twoCommentPrompt {
		t.Errorf("copied %q", got)
	}
}

func TestSubmitMarksSentWithNoNativeTool(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	submitTwo(t, h)
	for _, c := range draftOf(t, r).Comments {
		if c.State != review.Sent {
			t.Errorf("comment %s is %s", c.Path, c.State)
		}
	}
}

func TestSubmitMarksOnlyTheCommentsOfThePrompt(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	fakeNative{}.install(h)
	h.openFile("a.go")
	h.comment(diff.Added, `"new", 1`, "first")
	h.keys("<C-s>", "a")
	if len(h.copied()) != 1 {
		t.Fatalf("copied %q", h.copied())
	}
	h.comment(diff.Added, `"new", 6`, "second")
	cs := draftOf(t, r).Comments
	if len(cs) != 2 {
		t.Fatalf("%d comments", len(cs))
	}
	var drafts, sent int
	for _, c := range cs {
		switch c.State {
		case review.Draft:
			drafts++
		case review.Sent:
			sent++
		}
	}
	if drafts != 1 || sent != 1 {
		t.Errorf("%d drafts, %d sent", drafts, sent)
	}
}

func TestSubmitPromptFlagsStaleDrafts(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 100, 30)
	h.openFile("a.go")
	h.comment(diff.Added, `"new", 1`, "first")
	orig, err := os.ReadFile(filepath.Join(r.Dir, "a.go"))
	if err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", strings.Replace(string(orig), `"new", 1`, `"agent", 1`, 1))
	h.keys("<C-s>", "a")
	got := h.copied()
	if len(got) != 1 || !strings.Contains(got[0], "the lines changed after this comment") {
		t.Errorf("copied %q", got)
	}
}

func TestFailedNativeCopyShowsAWarning(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 100, 30)
	fakeNative{err: errors.New("wl-copy failed: boom\nmore")}.install(h)
	h.keys("y", "f")
	if h.message() != "Copy failed: wl-copy failed: boom" {
		t.Errorf("message %q", h.message())
	}
	fakeNative{}.install(h)
	h.keys("y", "f")
	if !strings.HasPrefix(h.message(), "Copied") {
		t.Errorf("message %q", h.message())
	}
}
