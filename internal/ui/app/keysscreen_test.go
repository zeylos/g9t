package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/keys"
)

func keysView(t *testing.T, h *harness) *keysScreen {
	t.Helper()
	s, ok := h.top().(*keysScreen)
	if !ok {
		t.Fatalf("top screen is %s", h.top().name())
	}
	return s
}

// visibleKeys returns the cells of the rows that the filter shows. It leaves the cursor on the first row.
func visibleKeys(s *keysScreen) [][]string {
	var out [][]string
	s.tb.Handle(keys.Top)
	for range s.tb.Len() {
		r, _ := s.tb.Cursor()
		out = append(out, r.Cells)
		s.tb.Handle(keys.Down)
	}
	s.tb.Handle(keys.Top)
	return out
}

// allKeys returns the cells of all rows, with no filter. It sets the filter back.
func allKeys(s *keysScreen) [][]string {
	f := s.tb.Filter()
	s.tb.SetFilter("")
	out := visibleKeys(s)
	s.tb.SetFilter(f)
	return out
}

func hasRow(rows [][]string, key, action, where string) bool {
	return countRows(rows, key, action, where) > 0
}

func countRows(rows [][]string, key, action, where string) int {
	n := 0
	for _, r := range rows {
		if (key == "" || r[0] == key) && (action == "" || strings.Contains(r[1], action)) && (where == "" || r[2] == where) {
			n++
		}
	}
	return n
}

func linesOf(rows [][]string) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.Join(r, " | ") + "\n")
	}
	return b.String()
}

func TestKeysFromDiffView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	if h.top().title() != "keys" || h.a.viewPath() != "changes(4) > keys" {
		t.Errorf("view path %q", h.a.viewPath())
	}
	s := keysView(t, h)
	if s.tb.Filter() != ":changes" || h.a.top().(*keysScreen).searchLabel() != ":changes" {
		t.Errorf("filter %q", s.tb.Filter())
	}
	rows := visibleKeys(s)
	if len(rows) == 0 || len(rows) == s.tb.Total() {
		t.Fatalf("%d rows of %d show", len(rows), s.tb.Total())
	}
	for _, r := range rows {
		if !strings.Contains(strings.Join(r, " "), ":changes") {
			t.Errorf("row %q has no :changes", r)
		}
	}
	if first, _ := s.tb.Cursor(); first.Cells[2] != ":changes" {
		t.Errorf("the cursor is on %q", first.Cells)
	}
	if !strings.Contains(h.screen(), "KEY") || !strings.Contains(h.screen(), "WHERE") {
		t.Errorf("no header:\n%s", h.screen())
	}
	if !hasRow(rows, "Marks", "● staged  ○ unstaged  ◐ staged, then changed", ":changes") {
		t.Errorf("no row of the marks:\n%s", linesOf(rows))
	}
	h.keys("<Esc>", "<Esc>", "<Tab>", "?")
	if keysView(t, h).tb.Filter() != ":changes" {
		t.Error("the filter differs with the focus on the tree")
	}
}

func TestKeysEscapeClearsTheFilterThenCloses(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	s := keysView(t, h)
	h.keys("<Esc>")
	if h.top() != screen(s) || s.tb.Filter() != "" || s.tb.Len() != s.tb.Total() {
		t.Fatalf("after the first <Esc>: filter %q, %d of %d rows", s.tb.Filter(), s.tb.Len(), s.tb.Total())
	}
	h.keys("<Esc>")
	if h.top().name() != "changes" || len(h.a.stack) != 1 {
		t.Errorf("top screen %s", h.top().name())
	}
}

func TestKeysCommandHasNoFilter(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	s := keysView(t, h)
	if s.tb.Filter() != "" || s.tb.Len() != s.tb.Total() || h.a.viewPath() != "changes(4) > keys" {
		t.Errorf("filter %q, %d of %d rows, path %q", s.tb.Filter(), s.tb.Len(), s.tb.Total(), h.a.viewPath())
	}
	if r, _ := s.tb.Cursor(); r.ID != "0" {
		t.Errorf("the cursor is on row %s", r.ID)
	}
}

func TestHelpCommandIsUnknown(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("help")
	if len(h.a.stack) != 1 || h.message() != "Unknown TUI command: help" {
		t.Errorf("stack %d, message %q", len(h.a.stack), h.message())
	}
}

func TestKeysSlashEditsThePresentFilter(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?", "/")
	st, ok := h.a.input.(*searchState)
	if !ok || st.in.Value() != ":changes" {
		t.Fatalf("input %#v", h.a.input)
	}
	h.typeText(" yank")
	h.keys("<CR>")
	s := keysView(t, h)
	if s.tb.Filter() != ":changes yank" {
		t.Fatalf("filter %q", s.tb.Filter())
	}
	rows := visibleKeys(s)
	for _, want := range [][2]string{{"y", "yank"}, {"yy", "yank menu: text"}, {"yr", "yank menu: reference"}, {"yp", "yank menu: patch"}, {"yf", "yank menu: file path"}, {"yt", "yank menu: comment as prompt (comment card)"}, {"yy", "yank menu: path (file tree)"}} {
		if !hasRow(rows, want[0], want[1], ":changes") {
			t.Errorf("no row %v:\n%s", want, linesOf(rows))
		}
	}
	for _, r := range rows {
		if r[2] != ":changes" || !strings.Contains(r[1], "yank") {
			t.Errorf("row %q does not match :diff yank", r)
		}
	}
	h.keys("/", "<Esc>")
	if keysView(t, h).tb.Filter() != "" {
		t.Error("<Esc> in the input keeps the filter")
	}
}

func TestKeysHasARowForEachBinding(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	rows := allKeys(keysView(t, h))
	for _, c := range []keys.Context{
		keys.Global, keys.Motion, keys.PushKeys, keys.Table, keys.TableBranches, keys.TableTags, keys.TableCommits, keys.TableStash, keys.TableReview,
		keys.TablePR, keys.TableRemotes, keys.Tree, keys.TreeDiff, keys.DiffBody, keys.Card, keys.TextView,
	} {
		for _, b := range h.a.matcher.Bindings(c) {
			if !hasRow(rows, strings.Join(b.Keys, ", "), b.Hint, "") {
				t.Errorf("context %s: no row for %v %q", c, b.Keys, b.Hint)
			}
		}
	}
	for _, c := range commandTable() {
		if !hasRow(rows, ":"+c.usage, "", whereCommand) {
			t.Errorf("no TUI command %q", c.usage)
		}
	}
}

func TestKeysViewsOwnTheirContexts(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	rows := allKeys(keysView(t, h))
	for _, want := range []struct{ key, action, where string }{
		{"J", "next hunk", ":changes"}, {"J", "next file", ":changes"}, {"/", "search in the diff", ":changes"}, {"/", "filter the file tree", ":changes"},
		{"J", "next hunk", ":diff"}, {"/", "search in the diff", ":diff"},
		{"/", "filter", ":branches"}, {"p", "pull", ":branches"}, {"s", "switch", ":branches"}, {"s", "message", ":tags"}, {"R", "reset authors", ":commits"},
		{"<C-x>", "drop", ":stash"}, {"c", "commits", ":pr"}, {"c", "commits", ":mr"}, {"<C-s>", "submit", ":review"}, {"f", "fetch", ":remotes"},
		{"<C-a>", "views", "global"}, {"?", "keys", "global"}, {"j, <Down>", "down", "motion"}, {"/", "filter", ":views"}, {"/", "filter", ":keys"},
		{"n", "next match", "text-view"}, {"w", "wrap or cut long lines", ":changes"}, {"s", "stage", ":changes"}, {"u", "unstage", ":changes"}, {"Marks", "● staged  ○ unstaged  ◐ staged, then changed", ":changes"},
	} {
		if !hasRow(rows, want.key, want.action, want.where) {
			t.Errorf("no row %v", want)
		}
	}
	if hasRow(rows, "<CR>, l", "open", ":keys") {
		t.Error("the keys view lists <CR>")
	}
	if countRows(rows, "s", "stage", ":changes") != 1 {
		t.Errorf("rows of s, stage, :changes: %d", countRows(rows, "s", "stage", ":changes"))
	}
	for _, key := range []string{"s", "u", "S", "U", "<C-x>"} {
		if hasRow(rows, key, "stage", ":diff") || hasRow(rows, key, "discard", ":diff") {
			t.Errorf("the :diff section has the key %s of the changes view", key)
		}
	}
	if hasRow(rows, "Marks", "", ":diff") {
		t.Error("the :diff section has the row of the marks")
	}
	seen := map[string]bool{}
	for _, r := range rows {
		k := strings.Join(r, "\x00")
		if seen[k] {
			t.Errorf("row %q two times", r)
		}
		seen[k] = true
	}
}

func TestKeysRowsFollowTheOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	rows := allKeys(keysView(t, h))
	wheres := []string{"global", "motion"}
	for _, r := range viewRows(toolsOnPath("gh", "glab")) {
		if r.name != "keys" {
			wheres = append(wheres, ":"+r.name)
		}
	}
	wheres = append(wheres, ":views", ":keys", "text-view", "prompt", "filter input", "text box", "confirmation", "theme picker", "directory picker", "git output", "mouse", "command", "git prompt")
	last := -1
	for _, w := range wheres {
		i := slices.IndexFunc(rows, func(r []string) bool { return r[2] == w })
		if i < 0 || i < last {
			t.Errorf("rows of %q start at %d after %d", w, i, last)
		}
		last = i
	}
}

func TestKeysHasNoContextNames(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	body := linesOf(allKeys(keysView(t, h)))
	for _, bad := range []string{"diff-body", "tree-diff", "(card)", "(tree)", "table-", "next-hunk", "previous-hunk", "toggle-context", "edit-comment", "switch-pane", "scroll-left"} {
		if strings.Contains(body, bad) {
			t.Errorf("the keys view shows the internal name %q", bad)
		}
	}
	if !strings.Contains(body, "$VISUAL or $EDITOR") {
		t.Error("the keys view does not name $VISUAL")
	}
	for _, gone := range []string{"Colours of the commit table", "green hash", "While a write action runs"} {
		if strings.Contains(body, gone) {
			t.Errorf("the keys view has the removed text %q", gone)
		}
	}
}

func TestKeysYankAndSubmitRowsOfEachView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	rows := allKeys(keysView(t, h))
	for _, want := range []struct{ key, action, where string }{
		{"y", "yank", ":diff"}, {"yy", "yank menu: text", ":diff"}, {"yr", "yank menu: reference", ":diff"}, {"yp", "yank menu: patch", ":diff"},
		{"yf", "yank menu: file path", ":diff"}, {"yt", "yank menu: comment as prompt (comment card)", ":diff"}, {"yt", "yank menu: thread as text (thread card)", ":diff"},
		{"yy", "yank menu: path (file tree)", ":diff"}, {"yy", "yank menu: branch name", ":branches"}, {"yy", "yank menu: tag name", ":tags"},
		{"ys", "yank menu: subject", ":commits"}, {"yy", "yank menu: stash name", ":stash"}, {"yu", "yank menu: URL", ":pr"}, {"yb", "yank menu: head branch", ":mr"},
		{"yt", "yank menu: agent prompt", ":review"}, {"yu", "yank menu: URL", ":remotes"}, {"yy", "yank menu: all text", "text-view"},
		{"<C-s>a", "submit menu: Copy the draft comments for an agent", ":diff"}, {"<C-s>a", "submit menu: Copy the draft comments for an agent", ":review"},
		{"<C-s>p", "submit menu: Send the draft comments to the forge and approve", ":diff"}, {"<C-s>x", "submit menu", ":review"}, {"<C-s>c", "submit menu", ":review"},
	} {
		if !hasRow(rows, want.key, want.action, want.where) {
			t.Errorf("no row %v", want)
		}
	}
	for _, w := range []string{":branches", ":tags", ":commits", ":stash", ":pr", ":remotes", ":views", ":keys", "text-view"} {
		if hasRow(rows, "", "submit menu", w) {
			t.Errorf("%s has a submit menu", w)
		}
	}
	for _, w := range []string{":views", ":keys"} {
		if hasRow(rows, "", "yank", w) {
			t.Errorf("%s has a yank row", w)
		}
	}
}

func TestKeysRowsDoNotDependOnTheFocus(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.command("keys")
	body := allKeys(keysView(t, h))
	h.keys("<Esc>", "<Esc>", "<Tab>", "?")
	tree := allKeys(keysView(t, h))
	if len(body) != len(tree) {
		t.Fatalf("%d rows with the body focus, %d with the tree focus", len(body), len(tree))
	}
	for i := range body {
		if body[i][2] != whereGit && !slices.Equal(body[i], tree[i]) {
			t.Errorf("row %q differs from %q", body[i], tree[i])
		}
	}
	if !hasRow(tree, "$FILE", "", whereGit) {
		t.Error("no variable rows")
	}
}

func TestKeysTwiceKeepsTheStack(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?", "?")
	if len(h.a.stack) != 2 {
		t.Errorf("stack %d", len(h.a.stack))
	}
	h.command("keys")
	if len(h.a.stack) != 2 {
		t.Errorf("stack %d after :keys", len(h.a.stack))
	}
	if keysView(t, h).tb.Filter() != ":changes" {
		t.Error("the second ? changed the filter")
	}
}

func TestKeysOfATextView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.run(h.a.push(newTextScreen(h.a, "message", "message", "x")))
	h.keys("?")
	s := keysView(t, h)
	if s.tb.Filter() != "text-view" {
		t.Fatalf("filter %q", s.tb.Filter())
	}
	rows := visibleKeys(s)
	if !hasRow(rows, "n", "next match", "text-view") || !hasRow(rows, "yy", "yank menu: all text", "text-view") || hasRow(rows, "J", "", ":diff") {
		t.Errorf("rows:\n%s", linesOf(rows))
	}
}

func TestKeysFilterOfEachView(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 40)
	for _, c := range []string{"branches", "tags", "commits", "stash", "remotes", "review", "views"} {
		h.command(c)
		h.keys("?")
		if got := keysView(t, h).tb.Filter(); got != ":"+c {
			t.Errorf("from :%s the filter is %q", c, got)
		}
		h.keys("<Esc>", "<Esc>")
	}
}

func TestKeysViewDoesNothingOnOpenAndYank(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	h.keys("?")
	h.keys("<CR>", "l")
	if h.top().name() != "keys" || len(h.a.stack) != 2 || h.message() != "" {
		t.Errorf("open: top %s, stack %d, message %q", h.top().name(), len(h.a.stack), h.message())
	}
	h.keys("y")
	if h.message() != "Nothing to yank here" {
		t.Errorf("y: message %q", h.message())
	}
	h.keys("y")
	if h.a.input != nil || len(h.copied()) != 0 || h.top().name() != "keys" {
		t.Errorf("yank: input %#v, copied %d", h.a.input, len(h.copied()))
	}
	if strings.Contains(squash(h.legend()), "yank") {
		t.Errorf("the legend shows yank:\n%s", h.legend())
	}
}

func TestKeysLegendHint(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 40)
	if !strings.Contains(squash(h.legend()), "<?> keys") || strings.Contains(squash(h.legend()), "<?> help") {
		t.Errorf("legend:\n%s", h.legend())
	}
	h.keys("?")
	if !strings.Contains(squash(h.legend()), "<?> keys") || !strings.Contains(squash(h.legend()), "</> filter") {
		t.Errorf("legend of the keys view:\n%s", h.legend())
	}
}

func TestKeysVariablesShowTheValuesOfTheViewBelow(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 40)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	want := h.a.rawVars()["REF"]
	if want == "" {
		t.Fatal("the branch row has no REF")
	}
	h.keys("?")
	rows := allKeys(keysView(t, h))
	if !hasRow(rows, "$REF", want, "git prompt") || !hasRow(rows, "$HASH", "", "git prompt") || !hasRow(rows, "$BRANCH", h.a.upstream.head.Branch, "git prompt") {
		t.Errorf("variables:\n%s", linesOf(rows))
	}
	if !hasRow(rows, "$FILES", "(no value)", "git prompt") {
		t.Error("a variable with no value shows no (no value)")
	}
	h.keys("!")
	if _, ok := h.a.input.(*promptState); !ok {
		t.Errorf("! opens %#v", h.a.input)
	}
}

func TestKeysSubmitMenuRowsOfReviewAndTables(t *testing.T) {
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 40)
	h.command("branches")
	h.keys("?")
	for _, r := range visibleKeys(keysView(t, h)) {
		if strings.Contains(r[1], "submit menu") {
			t.Errorf("the branches view has a submit menu: %q", r)
		}
	}
	h.keys("<Esc>", "<Esc>")
	h.command("review")
	h.keys("?")
	if rows := visibleKeys(keysView(t, h)); !hasRow(rows, "<C-s>a", "submit menu: Copy the draft comments for an agent", ":review") {
		t.Errorf("no submit menu row:\n%s", linesOf(rows))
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
	if h.top().name() != "changes" || len(h.a.stack) != 1 {
		t.Errorf("top screen %s", h.top().name())
	}
}

func TestKeysViewAndMenuGeometry(t *testing.T) {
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

// keysText returns all rows of the keys view, one line for each row, with two spaces between the cells.
func keysText(h *harness) string {
	var b strings.Builder
	for _, r := range h.a.keyRows() {
		b.WriteString(r.key + "  " + r.action + "  " + r.where + "\n")
	}
	return b.String()
}

func TestKeysViewsOwnTheirRunTimeContexts(t *testing.T) {
	t.Parallel()
	// The table previews use TreeDiff on purpose, and the keys table leaves it out.
	exception := func(s screen, c keys.Context) bool {
		_, isTable := s.(*tableScreen)
		return isTable && c == keys.TreeDiff
	}
	h := newTableHarness(t, branchRepo(t), 120, 40)
	check := func(name string) {
		t.Helper()
		s := h.top()
		var want []keys.Context
		for _, v := range viewKeysTable {
			if v.where == whereOf(s) {
				want = v.ctxs
			}
		}
		if want == nil {
			t.Fatalf("%s: no entry for %q in the keys table", name, whereOf(s))
		}
		for _, c := range s.contexts(h.a) {
			if !slices.Contains(want, c) && !exception(s, c) {
				t.Errorf("%s: the context %q is not in the keys table entry %q", name, c, whereOf(s))
			}
		}
	}
	check("diff body")
	h.keys("<Tab>")
	check("diff tree")
	h.keys("<Tab>")
	for _, c := range []string{"branches", "tags", "commits", "stash", "remotes", "review", "views", "keys"} {
		h.command(c)
		check(c)
		if c != "views" && c != "keys" {
			h.keys("<Tab>")
			check(c + " tree")
		}
		h.keys("<Esc>")
	}
	h.run(h.a.push(newTextScreen(h.a, "message", "message", "x")))
	check("text view")
}

func TestKeysWidthsAt80Columns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 80, 60)
	h.keys("?")
	screen := h.screen()
	if !strings.Contains(screen, "WHERE") {
		t.Errorf("no WHERE column:\n%s", screen)
	}
	n := 0
	for _, r := range visibleKeys(keysView(t, h)) {
		if strings.HasPrefix(r[1], "yank menu") || strings.HasPrefix(r[1], "submit menu") || strings.HasPrefix(r[1], "On a thread") || r[2] != ":changes" {
			continue
		}
		n++
		if !strings.Contains(squash(screen), squash(r[1])+" :changes") {
			t.Errorf("the action %q is cut:\n%s", r[1], screen)
		}
	}
	if n < 20 {
		t.Errorf("%d binding rows", n)
	}
}

func TestKeysWidthsAt40Columns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 40, 60)
	h.keys("?")
	sc := squash(h.screen())
	for _, want := range []string{"KEY ACTION", "J next hunk", "w wrap or cut long"} {
		if !strings.Contains(sc, want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
	if strings.Contains(sc, "WHERE") {
		t.Errorf("WHERE shows at 40 columns:\n%s", h.screen())
	}
}
