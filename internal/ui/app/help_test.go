package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func helpText(t *testing.T, h *harness) string {
	t.Helper()
	ts, ok := h.top().(*textScreen)
	if !ok || ts.name() != "help" {
		t.Fatalf("top screen is %s", h.top().name())
	}
	return ts.tv.Text()
}

func TestHelpFromDiffView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	if h.top().title() != "help" || h.a.viewPath() != "diff(4) > help" {
		t.Errorf("view path %q", h.a.viewPath())
	}
	body := helpText(t, h)
	if i, j := strings.Index(body, "(diff body)"), strings.Index(body, "(file tree)"); i < 0 || j < 0 || i > j {
		t.Errorf("body focus: diff-body at %d, tree at %d", i, j)
	}
	h.keys("<Esc>", "<Tab>", "?")
	body = helpText(t, h)
	if i, j := strings.Index(body, "(diff body)"), strings.Index(body, "(file tree)"); i < 0 || j < 0 || j > i {
		t.Errorf("tree focus: diff-body at %d, tree at %d", i, j)
	}
}

func TestHelpHasDiffBodyKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys(":")
	h.typeText("help")
	h.keys("<CR>")
	body := helpText(t, h)
	for _, c := range []keys.Context{keys.DiffBody, keys.Card, keys.Tree, keys.TreeDiff, keys.Motion, keys.Global} {
		for _, b := range h.a.matcher.Bindings(c) {
			for _, k := range b.Keys {
				if !strings.Contains(body, k) {
					t.Errorf("no key %q", k)
				}
			}
			if !strings.Contains(body, string(b.Action)) {
				t.Errorf("no action %q", b.Action)
			}
		}
	}
	for _, name := range []string{"next-hunk", "previous-hunk", "search", "next-match", "previous-match", "toggle-context", "toggle-wrap", "comment", "next-comment", "previous-comment", "submit", "edit-comment", "resolve-comment", "delete-comment", "stage", "unstage", "discard"} {
		if !strings.Contains(body, name) {
			t.Errorf("no action name %q", name)
		}
	}
}

func TestHelpSectionsInOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	body := helpText(t, h)
	last := -1
	for _, title := range []string{
		"Keys of the view diff (diff body)", "Yank menu of the view diff (diff body)", "Submit menu of the view diff", "Motion keys", "Global keys",
		"Prompt keys", "Filter input and search input keys", "Text box keys", "Confirmation keys", "Mouse", "TUI commands",
	} {
		i := strings.Index(body, title+"\n")
		if i < 0 || i < last {
			t.Errorf("section %q at %d after %d", title, i, last)
		}
		last = i
	}
	for _, want := range []string{"yy  yank  text", "yr  yank  reference", "yp  yank  patch", "yf  yank  file path", "Sa  submit  Copy the draft comments for an agent"} {
		if !strings.Contains(body, want) {
			t.Errorf("no yank entry %q", want)
		}
	}
	for _, c := range commandTable() {
		if !strings.Contains(body, "  :"+c.usage+"\n") {
			t.Errorf("no TUI command %q", c.usage)
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "  ") && strings.Contains(line, "  next-hunk") && !strings.HasPrefix(line, "  J  ") {
			t.Errorf("columns of next-hunk do not line up: %q", line)
		}
	}
}

func TestHelpYankSectionsListEveryFocus(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	for _, focus := range []string{"body", "tree"} {
		if focus == "tree" {
			h.keys("<Esc>", "<Tab>")
		}
		h.keys("?")
		body := helpText(t, h)
		for _, want := range []string{
			"Yank menu of the view diff (diff body)\n", "Yank menu of the view diff (comment card)\n", "Yank menu of the view diff (file tree)\n",
			"yy  yank  text", "yr  yank  reference", "yp  yank  patch", "yf  yank  file path",
			"yt  yank  comment as prompt", "yy  yank  path",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s focus: no %q:\n%s", focus, want, body)
			}
		}
	}
}

func TestHelpHasNoContextNames(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	body := helpText(t, h)
	for _, bad := range []string{"diff-body", "tree-diff", "(card)", "text-view", "(tree)", "table-"} {
		if strings.Contains(body, bad) {
			t.Errorf("help shows the internal name %q", bad)
		}
	}
	if !strings.Contains(body, "$VISUAL or $EDITOR") {
		t.Error("the help does not name $VISUAL")
	}
}

func TestHelpOfHelpView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	body := helpText(t, h)
	if !strings.Contains(body, "Keys of the help view (text view)") || !strings.Contains(body, "yy") {
		t.Error("the help has no text view keys")
	}
	h.keys("?")
	if len(h.a.stack) != 2 {
		t.Errorf("stack %d", len(h.a.stack))
	}
	h.run(h.a.push(newTextScreen(h.a, "message", "message", "x")))
	h.keys("?")
	body = helpText(t, h)
	if strings.Contains(body, "(diff body)") || strings.Count(body, "Keys of the view message (text view)") != 1 {
		t.Errorf("help of a text view:\n%s", body)
	}
}

func TestHelpSearchAndYank(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?", "/")
	h.typeText("mouse")
	h.keys("<CR>")
	if h.message() != "1 line matches" {
		t.Errorf("message %q", h.message())
	}
	h.keys("yy")
	body := helpText(t, h)
	if got := h.copied(); len(got) != 1 || got[0] != body {
		t.Errorf("copied %d bytes, want %d", len(got[0]), len(body))
	}
	if !strings.HasPrefix(h.message(), "Copied Keys of the view diff") || !strings.Contains(h.message(), "lines)") {
		t.Errorf("message %q", h.message())
	}
}

func TestOutputView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	raw := "fatal: broken \x1b[31mred\x1b]0;title\x07 end\nmore detail\n\tthird\x9b"
	err := &git.Error{Args: []string{"x"}, Stderr: raw, ExitCode: 128}
	h.run(h.a.fail("Open file", err))
	if h.top().name() != "output" {
		t.Fatalf("top screen %s", h.top().name())
	}
	if !strings.HasPrefix(h.message(), "Open file: fatal: broken") || strings.Contains(h.message(), "more detail") {
		t.Errorf("message %q", h.message())
	}
	s := h.screen()
	for _, want := range []string{"Open file", "more detail", "third"} {
		if !strings.Contains(s, want) {
			t.Errorf("output view has no %q", want)
		}
	}
	rawView := h.raw()
	for _, bad := range []string{"\x1b]", "\x07", "\x9b"} {
		if strings.Contains(rawView, bad) {
			t.Errorf("the screen has %q", bad)
		}
	}
	h.keys("yy")
	want := "Open file\n\n" + strings.TrimSpace(raw)
	if got := h.copied(); len(got) != 1 || got[0] != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	h.keys("<Esc>")
	if h.top().name() != "diff" || len(h.a.stack) != 1 {
		t.Errorf("top screen %s", h.top().name())
	}
}

func TestHelpAndMenuGeometry(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {40, 10}, {80, 24}, {200, 50}} {
		t.Run(fmt.Sprint(sz), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, dirtyRepo(t), sz[0], sz[1])
			h.keys("y")
			h.raw()
			h.keys("<Esc>", "<Tab>", "y")
			h.raw()
			h.keys("<Esc>", "?")
			h.raw()
			h.keys("y")
			h.raw()
			h.keys("<Esc>", "j", "G", "<C-d>", "?")
			h.raw()
			h.keys("<Esc>", "<Esc>")
			h.raw()
		})
	}
}

func TestHelpSubmitMenuOfReviewAndTables(t *testing.T) {
	t.Parallel()
	const entry = "Sa  submit  Copy the draft comments for an agent"
	h := newTableHarness(t, branchRepo(t), 120, 40)
	h.command("branches")
	h.keys("?")
	if body := helpText(t, h); strings.Contains(body, "Submit menu") {
		t.Errorf("the branches view has a submit menu:\n%s", body)
	}
	h.keys("<Esc>", "<Tab>", "?")
	if body := helpText(t, h); strings.Contains(body, "Submit menu") || strings.Contains(body, "next-file") {
		t.Errorf("the tree of a table lists keys that do nothing:\n%s", body)
	}
	h.keys("<Esc>", "<Tab>")
	h.command("review")
	h.keys("?")
	if body := helpText(t, h); !strings.Contains(body, "Submit menu of the view review\n") || !strings.Contains(body, entry) {
		t.Errorf("review help has no submit menu:\n%s", body)
	}
}
