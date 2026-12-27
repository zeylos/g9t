package app

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

var wantViewRows = []string{"diff", "branches", "tags", "commits", "changes", "stash", "pr", "mr", "review", "remotes", "keys"}

// notViews lists the commands of the command table that open no view.
var notViews = []string{"theme", "q", "views", "cd"}

func (h *harness) viewsTable() *viewsScreen {
	h.t.Helper()
	s, ok := h.a.top().(*viewsScreen)
	if !ok {
		h.t.Fatalf("top screen is %s", h.a.top().name())
	}
	return s
}

func (h *harness) viewsCursor() string {
	h.t.Helper()
	r, _ := h.viewsTable().tb.Cursor()
	return r.ID
}

func TestEachCommandIsAViewOrIsListedAsNotAView(t *testing.T) {
	t.Parallel()
	shown := map[string]bool{}
	for _, r := range viewRows(toolsOnPath("gh", "glab")) {
		shown[r.name] = true
	}
	for _, c := range commandTable() {
		if shown[c.name] == slices.Contains(notViews, c.name) {
			t.Errorf("command %q: in the views table %v, in the list of the commands that are not views %v", c.name, shown[c.name], slices.Contains(notViews, c.name))
		}
	}
	for _, n := range notViews {
		if !slices.ContainsFunc(commandTable(), func(c command) bool { return c.name == n }) {
			t.Errorf("%q is in the list of the commands that are not views, but not in the command table", n)
		}
	}
}

func TestViewsRowsFollowTheCommandTable(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	h.keys("<C-a>")
	var ids []string
	for _, r := range viewRows(toolsOnPath("gh", "glab")) {
		ids = append(ids, r.name)
	}
	if !slices.Equal(ids, wantViewRows) {
		t.Errorf("rows %v, want %v", ids, wantViewRows)
	}
	rows := h.viewsTable().tb.Total()
	if rows != len(wantViewRows) {
		t.Errorf("%d rows, want %d", rows, len(wantViewRows))
	}
	h.has("VIEW", "DESCRIPTION", ":branches", "The branches of the repository.", ":pr", ":mr")
	h.hasNot("ALIASES")
	h.hasNot(":theme", ":q ", ":views")
	if got := h.a.viewPath(); !strings.HasSuffix(got, "> views") {
		t.Errorf("path %q", got)
	}
}

func TestViewsKeyOpensTheTableFromEachView(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		open func(t *testing.T) *harness
		want string
	}{
		{"diff", func(t *testing.T) *harness {
			h := diffHarness(t, longRepo(t))
			h.command("diff HEAD INDEX")
			return h
		}, "diff"},
		{"changes", func(t *testing.T) *harness { return diffHarness(t, longRepo(t)) }, "changes"},
		{"table", func(t *testing.T) *harness {
			h := newTableHarness(t, branchRepo(t), 120, 30)
			h.command("tags")
			return h
		}, "tags"},
		{"review", func(t *testing.T) *harness {
			h := tableHarness(t)
			h.command("review")
			return h
		}, "review"},
		{"text", func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 120, 30)
			h.run(h.a.push(newTextScreen(h.a, "output", "output", "text\n")))
			return h
		}, "diff"},
		{"keys", func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 120, 30)
			h.keys("?")
			return h
		}, "keys"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.open(t)
			former, depth := h.top(), len(h.a.stack)
			h.keys("<C-a>")
			h.viewsTable()
			if len(h.a.stack) != depth+1 {
				t.Fatalf("stack %d, want %d", len(h.a.stack), depth+1)
			}
			if got := h.viewsCursor(); got != c.want {
				t.Errorf("cursor on %q, want %q", got, c.want)
			}
			h.keys("<Esc>")
			if h.top() != former || len(h.a.stack) != depth {
				t.Errorf("<Esc> gave %s with %d views, want the former view with %d", h.top().name(), len(h.a.stack), depth)
			}
		})
	}
}

func TestViewsCursorStartsOnTheRowOfAForgeView(t *testing.T) {
	t.Parallel()
	h, _ := legendPRHarness(t)
	h.command("pr")
	h.keys("<C-a>")
	if got := h.viewsCursor(); got != "pr" {
		t.Errorf("cursor on %q, want pr", got)
	}
}

func TestViewsEnterOpensTheViewOfTheTypedCommand(t *testing.T) {
	for _, name := range wantViewRows {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			open := func(t *testing.T) *harness {
				if name == "pr" {
					h, _ := legendPRHarness(t)
					return h
				}
				h := newTableHarness(t, branchRepo(t), 140, 36)
				h.command("tags")
				return h
			}
			outcome := func(h *harness, under int) string {
				h.settle()
				path := strings.Replace(h.a.viewPath(), "views > ", "", under)
				return h.top().name() + "|" + path + "|" + h.a.top().title() + "|" + strconv.Itoa(len(h.a.stack)-under)
			}
			typed := open(t)
			typed.command(name)
			want := outcome(typed, 0)

			h := open(t)
			h.keys("<C-a>")
			if !h.viewsTable().tb.SelectID(name) {
				t.Fatalf("no row %q", name)
			}
			h.keys("<CR>")
			under := 0
			if name == "keys" {
				under = 1
			}
			if got := outcome(h, under); got != want {
				t.Errorf("<CR> gave %q, the typed command gave %q", got, want)
			}
		})
	}
}

func TestViewsFilterAndEsc(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	former := h.top()
	h.keys("<C-a>")
	h.keys("/")
	h.typeText(":branch")
	h.keys("<CR>")
	if n := h.viewsTable().tb.Len(); n != 1 {
		t.Fatalf("%d rows match, want 1", n)
	}
	h.keys("<Esc>")
	if h.viewsTable().tb.Filter() != "" || h.viewsTable().tb.Len() != len(wantViewRows) {
		t.Errorf("the first <Esc> must clear the filter")
	}
	h.keys("<Esc>")
	if h.top() != former {
		t.Errorf("the second <Esc> gave %s", h.top().name())
	}
}

func TestViewsTableMoves(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	h.keys("<C-a>", "G")
	if got := h.viewsCursor(); got != "keys" {
		t.Errorf("G: cursor on %q", got)
	}
	h.keys("gg")
	if got := h.viewsCursor(); got != "diff" {
		t.Errorf("gg: cursor on %q", got)
	}
	h.keys("j")
	if got := h.viewsCursor(); got != "branches" {
		t.Errorf("gg j: cursor on %q", got)
	}
	h.keys("j")
	if got := h.viewsCursor(); got != "tags" {
		t.Errorf("gg j j: cursor on %q", got)
	}
	h.keys("k")
	if got := h.viewsCursor(); got != "branches" {
		t.Errorf("k: cursor on %q", got)
	}
}

func TestViewsKeyMovesPromptCursorToStartAndOpensNoTable(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	depth := len(h.a.stack)
	h.keys(":")
	h.typeText("abc")
	h.keys("<C-a>")
	h.typeText("X")
	p, ok := h.a.input.(*promptState)
	if !ok {
		t.Fatalf("input is %T", h.a.input)
	}
	if p.in.Value() != "Xabc" {
		t.Errorf("prompt text %q, want Xabc", p.in.Value())
	}
	if len(h.a.stack) != depth {
		t.Errorf("the stack changed")
	}
}

func TestViewsKeyKeepsTheFocusOfTheTree(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, longRepo(t))
	h.keys("<Tab>")
	if h.a.bodyFocus() {
		t.Fatal("<Tab> did not give the tree the focus")
	}
	h.keys("<C-a>", "<Esc>")
	if h.a.bodyFocus() {
		t.Error("the tree lost the focus after the views table")
	}
}

func TestToggleTreeNeedsATreeOnTheScreen(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, longRepo(t))
	h.keys("<C-a>", "?", "t", "<Esc>", "<Esc>", "<Esc>")
	if h.treeHiddenFlag() || !h.a.geo.hasTree {
		t.Errorf("t over the views table hid the tree of the diff view")
	}
	h.keys("t")
	if !h.treeHiddenFlag() || h.a.geo.hasTree {
		t.Errorf("t on the diff view did not hide the tree")
	}
	h.keys("<C-a>", "t", "<Esc>")
	if !h.treeHiddenFlag() {
		t.Errorf("t over the views table showed the tree again")
	}
	h.keys("t")
	if h.treeHiddenFlag() || !h.a.geo.hasTree {
		t.Errorf("t did not show the tree again")
	}
}

func (h *harness) treeHiddenFlag() bool { h.screen(); return h.a.treeHidden }

func TestViewsKeyDoesNothingInOtherInputs(t *testing.T) {
	t.Parallel()
	staged := func(t *testing.T) *testutil.Repo {
		r, _ := remoteRepo(t, true)
		stageFile(r)
		return r
	}
	cases := []struct {
		name string
		repo func(t *testing.T) *testutil.Repo
		open func(h *harness)
		keep bool
	}{
		{"search", stageRepo, func(h *harness) { h.keys("/") }, false},
		{"confirmation", stageRepo, func(h *harness) {
			h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard"))
		}, true},
		{"theme picker", stageRepo, func(h *harness) { h.command("theme") }, true},
		{"yank menu", stageRepo, func(h *harness) { h.keys("y") }, false},
		{"text box", staged, func(h *harness) { h.keys("C") }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, c.repo(t), 140, 36)
			c.open(h)
			input, depth := h.a.input, len(h.a.stack)
			if input == nil {
				t.Fatal("the input state did not open")
			}
			h.keys("<C-a>")
			if len(h.a.stack) != depth {
				t.Errorf("<C-a> pushed a view")
			}
			if _, ok := h.a.top().(*viewsScreen); ok {
				t.Errorf("<C-a> opened the views table")
			}
			if c.keep && h.a.input != input {
				t.Errorf("the input state changed")
			}
		})
	}
}

func TestViewsTableShowsNoTreeOfTheViewBelow(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, longRepo(t))
	h.screen()
	if !h.a.geo.hasTree || !strings.Contains(h.screen(), "b.go") {
		t.Fatalf("the diff view shows no tree:\n%s", h.screen())
	}
	treeW := h.a.geo.treeW
	treeX := h.a.rects.tree.X
	h.keys("<C-a>")
	screen := h.screen()
	if h.a.geo.hasTree || h.a.geo.bodyW != h.width || strings.Contains(screen, "b.go") {
		t.Errorf("the views table shows a tree (hasTree %v, body width %d):\n%s", h.a.geo.hasTree, h.a.geo.bodyW, screen)
	}
	if h.a.rects.tree.W != 0 {
		t.Errorf("the tree rectangle stays: %+v", h.a.rects.tree)
	}
	depth := len(h.a.stack)
	h.keys("gg")
	first := h.viewsCursor()
	h.keys("j")
	second := h.viewsCursor()
	h.keys("gg")
	click := tea.Mouse{X: treeX + 1, Y: h.a.geo.bodyY + 2, Button: tea.MouseLeft}
	h.send(tea.MouseClickMsg(click))
	h.send(tea.MouseReleaseMsg(click))
	if _, ok := h.top().(*viewsScreen); !ok || len(h.a.stack) != depth {
		t.Errorf("a click where the tree was changed the view: %s", h.top().name())
	}
	if got := h.viewsCursor(); got != second || got == first {
		t.Errorf("a click on the second row put the cursor on %q, want %q", got, second)
	}
	h.keys("t", "<Tab>")
	h.keys("<Esc>")
	if !h.a.geo.hasTree || h.a.geo.treeW != treeW || !strings.Contains(h.screen(), "b.go") {
		t.Errorf("the tree did not come back:\n%s", h.screen())
	}
}

func TestViewsKeyIsNeverReplayed(t *testing.T) {
	for _, why := range []typedWhy{typedSaving, typedReady} {
		t.Run(strconv.Itoa(int(why)), func(t *testing.T) {
			t.Parallel()
			h := newTableHarness(t, branchRepo(t), 120, 30)
			h.command("branches")
			former, depth := h.top(), len(h.a.stack)
			kept := typedKeys{why: why, view: h.a.top(), msgs: []tea.Msg{keyMsg("<C-a>"), keyMsg("<CR>")}}
			h.run(h.a.deliverTyped(kept))
			if h.top() != former || len(h.a.stack) != depth {
				t.Errorf("a replay changed the stack: top %s, %d views", h.top().name(), len(h.a.stack))
			}
			if got := h.message(); !strings.Contains(got, textTypedDropped) {
				t.Errorf("message %q, want the note %q", got, textTypedDropped)
			}
		})
	}
}

func TestViewsKeyTypedWhileABoxSavesIsDropped(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 30)
	h.keys("C")
	h.typeText("Subject")
	tb := h.a.textBox()
	if tb == nil {
		t.Fatal("no text box")
	}
	tb.saving = true
	h.keys("<C-a>")
	if _, ok := h.top().(*viewsScreen); ok {
		t.Error("<C-a> opened the table while the box saves")
	}
	if len(h.a.typed.msgs) != 1 {
		t.Fatalf("%d kept keys", len(h.a.typed.msgs))
	}
	h.a.closeInput()
	h.run(h.a.replayTyped())
	if _, ok := h.top().(*viewsScreen); ok {
		t.Error("the replay opened the table")
	}
	if got := h.message(); !strings.Contains(got, textTypedDropped) {
		t.Errorf("message %q", got)
	}
}

func TestViewsCursorStartsOnMROnGitLab(t *testing.T) {
	t.Parallel()
	e := newPREnv(t, "https://gitlab.com/acme/tools/g9t.git")
	list, err := os.ReadFile("../../forge/testdata/gitlab/list.json")
	if err != nil {
		t.Fatal(err)
	}
	e.fr.On(forgetest.Contains("glab", "merge_requests?state=opened"), forgetest.Out(string(list)))
	e.fr.On(forgetest.Contains("glab", "user"), forgetest.Out(`{"username":"me"}`))
	h := e.harness(140, 30)
	h.command("mr")
	if got := h.top().name(); got != "mr" {
		t.Fatalf("view name %q", got)
	}
	h.keys("<C-a>")
	if got := h.viewsCursor(); got != "mr" {
		t.Errorf("cursor on %q, want mr", got)
	}
}

func TestViewsTableHasNoAliasColumn(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 120, 30)
	h.run(h.a.push(newViewsScreen(h.a, []viewRow{{name: "tags", desc: "The tags."}, {name: "keys", desc: "The help."}})))
	h.has(":tags", "The tags.")
	h.hasNot("ALIASES")
	h.has("VIEW", "DESCRIPTION")
}

func TestViewsKeyOpensNoSecondTable(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	h.keys("<C-a>")
	depth := len(h.a.stack)
	h.keys("<C-a>")
	h.command("views")
	if len(h.a.stack) != depth {
		t.Errorf("stack %d, want %d", len(h.a.stack), depth)
	}
}

func TestViewsCommandOpensAndCompletes(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	if got := h.a.complete("vi"); got != "ews" {
		t.Errorf("completion of vi = %q", got)
	}
	h.command("views")
	h.viewsTable()
	h.keys("<Esc>")
	if _, ok := h.top().(*viewsScreen); ok {
		t.Error("<Esc> did not close the table")
	}
}

func TestViewsTableHasNoTreeKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	h.command("branches")
	h.keys("<C-a>")
	hidden, body := h.a.treeHidden, h.a.bodyFocus()
	h.keys("<Tab>", "t")
	if h.a.treeHidden != hidden || h.a.bodyFocus() != body {
		t.Error("<Tab> or t changed the tree state")
	}
	if got := h.legendKeys(); strings.Join(got, "|") != ": ! - ?|<CR>|/" {
		t.Errorf("legend %q", got)
	}
}

func TestViewsKeyHasNoLegendHint(t *testing.T) {
	for _, st := range legendStates() {
		t.Run(st.name, func(t *testing.T) {
			t.Parallel()
			if hint, ok := st.open(t).legendHint("<C-a>"); ok {
				t.Errorf("hint %+v", hint)
			}
		})
	}
}

func TestViewsTableFollowsTheTheme(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 100, 30)
	h.paint(true)
	h.keys("<C-a>")
	before := h.raw()
	h.run(h.a.applyTheme("opencode", "dark"))
	after := h.raw()
	if before == after {
		t.Error("the table did not change with the theme")
	}
	if !strings.Contains(strings.Join(themetest.Backgrounds(after), ","), "2;8;8;8") {
		t.Error("the table does not paint the opencode body")
	}
}

func TestKeysListTheViewsKeyAndCommand(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	text := keysText(h)
	if !strings.Contains(text, "<C-a>") || !strings.Contains(text, ":views") {
		t.Error("the keys view lacks <C-a> or :views")
	}
}

func TestViewsRowsFollowTheToolsOnPath(t *testing.T) {
	t.Parallel()
	base := []string{"diff", "branches", "tags", "commits", "changes", "stash"}
	tail := []string{"review", "remotes", "keys"}
	cases := []struct {
		name  string
		tools []string
		mid   []string
	}{
		{"both", []string{"gh", "glab"}, []string{"pr", "mr"}},
		{"gh only", []string{"gh"}, []string{"pr"}},
		{"glab only", []string{"glab"}, []string{"mr"}},
		{"none", nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, branchRepo(t), 140, 36)
			h.a.onPath = toolsOnPath(c.tools...)
			h.keys("<C-a>")
			var got []string
			for _, r := range viewRows(h.a.onPath) {
				got = append(got, r.name)
			}
			want := slices.Concat(base, c.mid, tail)
			if !slices.Equal(got, want) {
				t.Errorf("rows %v, want %v", got, want)
			}
			if n := h.viewsTable().tb.Total(); n != len(want) {
				t.Errorf("%d rows shown, want %d", n, len(want))
			}
			h.hasNot("ALIASES")
			if slices.Contains(c.tools, "gh") {
				h.has(":pr", "The open pull requests of the GitHub repository (gh).")
			} else {
				h.hasNot(":pr ", "pull requests")
			}
			if slices.Contains(c.tools, "glab") {
				h.has(":mr", "The open merge requests of the GitLab project (glab).")
			} else {
				h.hasNot(":mr ", "merge requests")
			}
		})
	}
}

func TestViewsTableChecksThePathEachTimeItOpens(t *testing.T) {
	t.Parallel()
	h := newHarness(t, branchRepo(t), 140, 36)
	h.a.onPath = toolsOnPath()
	h.keys("<C-a>")
	h.hasNot(":pr ")
	h.keys("<Esc>")
	h.a.onPath = toolsOnPath("gh")
	h.keys("<C-a>")
	h.has(":pr ")
	h.hasNot(":mr ")
}

func TestPRAndMRCommandsExistWithNoTool(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"pr", "mr"} {
		if !slices.ContainsFunc(commandTable(), func(c command) bool { return c.name == name }) {
			t.Errorf("no command %q", name)
		}
	}
	h := newHarness(t, branchRepo(t), 140, 36)
	h.a.onPath = toolsOnPath()
	if h.a.complete("p") != "r" || h.a.complete("m") != "r" || h.a.complete("pr") != "" || h.a.complete("mr") != "" {
		t.Errorf("completion with no tool: %q %q", h.a.complete("p"), h.a.complete("m"))
	}
}
