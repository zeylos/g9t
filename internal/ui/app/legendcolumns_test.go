package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/forge/forgetest"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/text"
)

// legendKeys formats the keys of each legend column. An empty row shows as "-".
func (h *harness) legendKeys() []string {
	h.t.Helper()
	var out []string
	for _, col := range h.a.legendColumns() {
		keys := make([]string, len(col))
		for i, hint := range col {
			keys[i] = hint.Key
			if hint.Key == "" {
				keys[i] = "-"
			}
		}
		out = append(out, strings.Join(keys, " "))
	}
	return out
}

func (h *harness) legendHint(key string) (chrome.Hint, bool) {
	for _, col := range h.a.legendColumns() {
		for _, hint := range col {
			if hint.Key == key {
				return hint, true
			}
		}
	}
	return chrome.Hint{}, false
}

// legendFiveColumnsWidth is the least width at which the changes view with body focus shows its git column.
const legendFiveColumnsWidth = 102

// legendStagedFiveColumnsWidth is the same for :diff HEAD INDEX.
const legendStagedFiveColumnsWidth = 101

type legendState struct {
	name string
	open func(t *testing.T) *harness
	want string
}

func legendTagRepo(t *testing.T) *testutil.Repo {
	r := branchRepo(t)
	r.Git("tag", "v1")
	return r
}

func legendPRHarness(t *testing.T) (*harness, *prEnv) {
	e := newPREnv(t, prRemoteURL)
	list, err := os.ReadFile("../../forge/testdata/github/list.json")
	if err != nil {
		t.Fatal(err)
	}
	e.answerGitHub(e.head)
	e.fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(string(list)))
	return e.harness(140, 36), e
}

func legendStates() []legendState {
	table := func(cmd string, tab bool) func(t *testing.T) *harness {
		return func(t *testing.T) *harness {
			h := newTableHarness(t, legendTagRepo(t), 140, 36)
			h.command(cmd)
			h.settle()
			if tab {
				h.keys("<Tab>")
			}
			return h
		}
	}
	body := func(cmd, path string) func(t *testing.T) *harness {
		return func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			h.command(cmd)
			h.openBody(path)
			return h
		}
	}
	tree := func(cmd, path string) func(t *testing.T) *harness {
		return func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			h.command(cmd)
			h.treeAt(path)
			return h
		}
	}
	text := func(open func(h *harness)) func(t *testing.T) *harness {
		return func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			open(h)
			return h
		}
	}
	return []legendState{
		{"diff body", body("diff main feature", "f.txt"), ": ! <Tab> ?|J K z y|/ n N t|c ] [ <C-s>|- P f"},
		{"diff tree", tree("diff main feature", "f.txt"), ": ! <Tab> ?|<CR> J K y|/ - - t|- - - <C-s>|- P f"},
		{"changes body", func(t *testing.T) *harness {
			h := newHarness(t, stageRepo(t), 140, 36)
			h.openBody("g.txt")
			return h
		}, ": ! <Tab> ?|J K z y|/ n N t|c ] [ <C-s>|C P s u"},
		{"changes tree", func(t *testing.T) *harness {
			h := newHarness(t, stageRepo(t), 140, 36)
			h.treeAt("g.txt")
			return h
		}, ": ! <Tab> ?|<CR> J K y|/ - - t|- - - <C-s>|C P s u"},
		{"staged body", body("diff HEAD INDEX", "s.txt"), ": ! <Tab> ?|J K z y|/ n N t|c ] [ <C-s>|C P f"},
		{"staged tree", tree("diff HEAD INDEX", "s.txt"), ": ! <Tab> ?|<CR> J K y|/ - - t|- - - <C-s>|C P f"},
		{"comment card", func(t *testing.T) *harness {
			h := newHarness(t, stageRepo(t), 140, 36)
			h.openBody("g.txt")
			h.comment(diff.Added, "G3", "check")
			h.keys("]")
			if !h.diff().onCard() {
				t.Fatal("the cursor is not on the card")
			}
			return h
		}, ": ! <Tab> ?|J K z y|/ n N t|e r <C-x> <C-s>|C P"},
		{"branches body", table("branches", false), ": ! <Tab> ?|<CR> c b y|/ t|p s <C-r> <C-x>"},
		{"branches tree", table("branches", true), ": ! <Tab> ?|<CR> - - y|/ t"},
		{"commits body", table("commits", false), ": ! <Tab> ?|<CR> s b y|/ t|r R <C-r> <C-x>"},
		{"commits tree", table("commits", true), ": ! <Tab> ?|<CR> - - y|/ t"},
		{"tags body", table("tags", false), ": ! <Tab> ?|<CR> s b y|/ t|a P - <C-x>"},
		{"tags tree", table("tags", true), ": ! <Tab> ?|<CR> - - y|/ t"},
		{"stash body", table("stash", false), ": ! <Tab> ?|<CR> - b y|/ t|- - - <C-x>"},
		{"stash tree", table("stash", true), ": ! <Tab> ?|<CR> - - y|/ t"},
		{"remotes table", func(t *testing.T) *harness {
			h := newTableHarness(t, removeRepo(t), 140, 36)
			h.command("remotes")
			return h
		}, ": ! - ?|<CR> - - y|/|f a - <C-x>"},
		{"review body", func(t *testing.T) *harness {
			h := tableHarness(t)
			h.command("review")
			return h
		}, ": ! <Tab> ?|<CR> s y t|/|e r <C-s> <C-x>"},
		{"review tree", func(t *testing.T) *harness {
			h := tableHarness(t)
			h.command("review")
			h.keys("<Tab>")
			return h
		}, ": ! <Tab> ?|<CR> - y t|/"},
		{"pull request table", func(t *testing.T) *harness {
			h, _ := legendPRHarness(t)
			h.command("pr")
			return h
		}, ": ! - ?|<CR> c s y|/"},
		{"pull request diff", func(t *testing.T) *harness {
			h, e := legendPRHarness(t)
			openedPR(t, e, h)
			return h
		}, ": ! <Tab> ?|J K z y|/ n N t|c ] [ <C-s>|- - f"},
		{"keys", text(func(h *harness) { h.keys("?") }), ": ! - ?|/"},
		{"views", text(func(h *harness) { h.keys("<C-a>") }), ": ! - ?|<CR>|/"},
		{"output", text(func(h *harness) {
			h.run(h.a.push(newTextScreen(h.a, "output", "output", "text\n")))
		}), ": ! - ?|- - - y|/ n N"},
	}
}

func TestLegendColumnsOfEachState(t *testing.T) {
	for _, st := range legendStates() {
		t.Run(st.name, func(t *testing.T) {
			t.Parallel()
			h := st.open(t)
			got := h.legendKeys()
			if len(got) > chrome.LegendColumns {
				t.Fatalf("%d columns: %q", len(got), got)
			}
			if strings.Join(got, "|") != st.want {
				t.Errorf("columns %q, want %q", strings.Join(got, "|"), st.want)
			}
			cols := h.a.legendColumns()
			for i, col := range cols {
				if len(col) > chrome.LegendRows {
					t.Errorf("column %d has %d rows", i+1, len(col))
				}
				if i > 0 && i < len(cols)-1 && len(col) == 0 {
					t.Errorf("column %d is empty in the middle", i+1)
				}
			}
			nav := cols[0]
			if len(nav) != 4 || nav[0].Key != ":" || nav[1].Key != "!" || nav[3].Key != "?" {
				t.Fatalf("column 1 = %v", nav)
			}
			if hasTab := h.a.treeFocusable(); hasTab != (nav[2].Key == "<Tab>") || (!hasTab && nav[2].Key != "") {
				t.Errorf("pane row = %q with treeFocusable %v", nav[2].Key, h.a.treeFocusable())
			}
			h.checkHintsFollowSpecs(t)
		})
	}
}

// checkHintsFollowSpecs checks that each hint is the binding of the action that its spec names: the key, and the text.
func (h *harness) checkHintsFollowSpecs(t *testing.T) {
	t.Helper()
	ctxs := h.top().contexts(h.a)
	specs := h.top().legendSpecs(h.a)
	cols := h.a.legendColumns()[1:]
	if len(cols) > len(specs) {
		t.Fatalf("%d columns for %d specs", len(cols), len(specs))
	}
	for i, col := range specs {
		var got []chrome.Hint
		if i < len(cols) {
			got = cols[i]
		}
		for j, sp := range col {
			var hint chrome.Hint
			if j < len(got) {
				hint = got[j]
			}
			bd, ok := h.binding(ctxs, sp.act)
			switch {
			case sp.act == "" || !ok:
				if hint.Key != "" {
					t.Errorf("column %d row %d: hint %+v with no binding of %q", i+2, j+1, hint, sp.act)
				}
			case hint.Key != bd.Keys[0]:
				t.Errorf("column %d row %d: key %q, binding of %q has %q", i+2, j+1, hint.Key, sp.act, bd.Keys[0])
			default:
				want := sp.desc
				if want == "" {
					want = legendShort[sp.act]
				}
				if want == "" {
					want = bd.Hint
				}
				if hint.Desc != want {
					t.Errorf("column %d row %d: text %q, want %q", i+2, j+1, hint.Desc, want)
				}
			}
		}
	}
}

func (h *harness) binding(ctxs []keys.Context, act keys.Action) (keys.Binding, bool) {
	for _, c := range append(slices.Clone(ctxs), keys.Global) {
		for _, b := range h.a.matcher.Bindings(c) {
			if b.Action == act && len(b.Keys) > 0 {
				return b, true
			}
		}
	}
	return keys.Binding{}, false
}

func TestLegendRowsKeepTheirPlaceInTheTreeFocus(t *testing.T) {
	t.Parallel()
	rowOf := func(h *harness, key string) int {
		for _, col := range h.a.legendColumns() {
			for i, hint := range col {
				if hint.Key == key {
					return i
				}
			}
		}
		return -1
	}
	byName := map[string]legendState{}
	for _, st := range legendStates() {
		byName[st.name] = st
	}
	for _, name := range []string{"branches", "commits", "tags", "stash", "review", "diff"} {
		bodyName, treeName := name+" body", name+" tree"
		if name == "diff" {
			bodyName, treeName = "diff body", "diff tree"
		}
		body, tree := byName[bodyName].open(t), byName[treeName].open(t)
		for _, key := range []string{"y", "t", "/", "<C-s>", "C", "P", "f", "<CR>"} {
			bodyRow, treeRow := rowOf(body, key), rowOf(tree, key)
			if bodyRow >= 0 && treeRow >= 0 && bodyRow != treeRow {
				t.Errorf("%s: %s is on row %d with the tree focus and row %d with the body focus", name, key, treeRow+1, bodyRow+1)
			}
		}
	}
}

func TestLegendPaneHintFollowsTheTree(t *testing.T) {
	t.Parallel()
	h := newHarness(t, stageRepo(t), 140, 36)
	pane := func() string { return h.a.legendColumns()[0][2].Key }
	if pane() != "<Tab>" {
		t.Fatalf("pane row = %q", pane())
	}
	h.keys("t")
	if pane() != "" || h.a.legendColumns()[0][3].Key != "?" {
		t.Errorf("hidden tree: column 1 = %v", h.a.legendColumns()[0])
	}
	h.keys("t")
	h.resize(59, 36)
	if pane() != "" || h.a.legendColumns()[0][3].Key != "?" {
		t.Errorf("under 60 columns: column 1 = %v", h.a.legendColumns()[0])
	}
}

func TestLegendShowsFiveColumnsAt102Cells(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Git("checkout", "-q", "-b", "feature/a-very-long-branch-name-for-the-legend-check")
	h := newHarness(t, r, 102, 36)
	h.openBody("g.txt")
	has := func() bool { return strings.Contains(squash(h.legend()), "<s> stage") }
	if !has() {
		t.Fatalf("no git column at 102 cells:\n%s", h.legend())
	}
	if !strings.Contains(squash(h.legend()), "<C> commit") || !strings.Contains(h.legend(), "…") {
		t.Errorf("the context value must be cut and the git column must show:\n%s", h.legend())
	}
	least := 0
	for w := 102; w >= 60; w-- {
		h.resize(w, 36)
		if !has() {
			break
		}
		least = w
	}
	if least != legendFiveColumnsWidth {
		t.Errorf("the diff view shows 5 columns down to %d cells, want %d", least, legendFiveColumnsWidth)
	}
}

func TestLegendCutsTheContextOfTheStagedDiffAt103Cells(t *testing.T) {
	t.Parallel()
	// The legend of :diff HEAD INDEX has no <s> and <u>: it keeps five columns down to 101 cells, not 103.
	h := newHarness(t, stageRepo(t), 103, 36)
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	h.keys("<CR>")
	if n := len(h.a.legendColumns()); n != 5 {
		t.Errorf("legend columns at 103 cells = %d, want 5", n)
	}
	if leg := squash(h.legend()); !strings.Contains(leg, "Compare: index (main)") || !strings.Contains(leg, "<C> commit") {
		t.Errorf("the context value must show at 103 cells with the git column:\n%s", h.legend())
	}
	h.resize(legendStagedFiveColumnsWidth, 36)
	if leg := squash(h.legend()); !strings.Contains(leg, "Compare: index") || strings.Contains(leg, "(main)") || !strings.Contains(leg, "<C> commit") {
		t.Errorf("the context value must be cut at %d cells and the git column must show:\n%s", legendStagedFiveColumnsWidth, h.legend())
	}
	least := 0
	for w := 103; w >= 60; w-- {
		h.resize(w, 36)
		if !strings.Contains(squash(h.legend()), "<C> commit") {
			break
		}
		least = w
	}
	if least != legendStagedFiveColumnsWidth {
		t.Errorf("the staged view shows 5 columns down to %d cells, want %d", least, legendStagedFiveColumnsWidth)
	}
	h.resize(106, 36)
	if !strings.Contains(squash(h.legend()), "index (main)") {
		t.Errorf("the context value must show at 106 cells:\n%s", h.legend())
	}
}

func TestMenusFitTheLegend(t *testing.T) {
	t.Parallel()
	max := chrome.LegendRows * chrome.LegendColumns
	h := newHarness(t, branchRepo(t), 140, 36)
	lists := map[string][]overlay.MenuItem{
		"card": cardYankItems(), "line": lineYankItems(), "thread": threadYankItems(),
		"tree": treeYankItems(true), "tree without patch": treeYankItems(false), "text": textYankItems(),
		"pull request": prYankItems(), "remotes": remotesYankItems(), "review": reviewYankItems(), "submit": h.a.submitMenuItems(),
		"pull request submit": append(append([]overlay.MenuItem(nil), submitItems...), submitForgeItems...),
		"review url":          append(reviewYankItems(), overlay.MenuItem{Key: "u", Desc: "URL of the last sent review", ID: "review-url"}),
	}
	for _, kind := range []string{"branches", "tags", "commits", "stash"} {
		h.command(kind)
		lists[kind] = h.table().yankItems()
	}
	for name, items := range lists {
		if len(items) > max {
			t.Errorf("menu %s has %d items, the legend draws %d", name, len(items), max)
		}
	}
}

func TestLegendShowDescription(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"commits body", "tags body", "review body"} {
		for _, st := range legendStates() {
			if st.name != name {
				continue
			}
			hint, ok := st.open(t).legendHint("s")
			if !ok || hint.Desc != "show" {
				t.Errorf("%s: hint of s = %+v", name, hint)
			}
		}
	}
}

// cellOf returns the cell where want starts in the row, or -1.
func cellOf(row, want string) int {
	row = ansi.Strip(row)
	i := strings.Index(row, want)
	if i < 0 {
		return -1
	}
	return text.Width(row[:i])
}

// cellsFrom returns the text of the row from the cell x on, with no escape code.
func cellsFrom(row string, x int) string {
	return ansi.Cut(ansi.Strip(row), x, text.Width(ansi.Strip(row)))
}

func (h *harness) legendTexts() string {
	var cols []string
	for _, col := range h.a.legendColumns() {
		var hs []string
		for _, hint := range col {
			if hint.Key == "" {
				hs = append(hs, "-")
				continue
			}
			hs = append(hs, hint.Key+" "+hint.Desc)
		}
		cols = append(cols, strings.Join(hs, ", "))
	}
	return strings.Join(cols, " | ")
}

func TestLegendTextsOfTheListedViews(t *testing.T) {
	want := map[string]string{
		"diff body":     ": prompt, ! git, <Tab> pane, ? keys | J next hunk, K prev hunk, z context, y yank | / search, n next match, N prev match, t tree | c comment, ] next comment, [ prev comment, <C-s> submit | -, P push, f fetch",
		"branches body": ": prompt, ! git, <Tab> pane, ? keys | <CR> open, c commits, b mark base, y yank | / filter, t tree | p pull, s switch, <C-r> rebase, <C-x> delete",
		"stash body":    ": prompt, ! git, <Tab> pane, ? keys | <CR> open, -, b mark base, y yank | / filter, t tree | -, -, -, <C-x> drop",
		"commits body":  ": prompt, ! git, <Tab> pane, ? keys | <CR> open, s show, b mark base, y yank | / filter, t tree | r reword, R reset authors, <C-r> rebase -i, <C-x> reset --mixed",
		"tags body":     ": prompt, ! git, <Tab> pane, ? keys | <CR> open, s show, b mark base, y yank | / filter, t tree | a add, P push, -, <C-x> delete",
		"remotes table": ": prompt, ! git, -, ? keys | <CR> branches, -, -, y yank | / filter | f fetch, a add, -, <C-x> remove",
		"review body":   ": prompt, ! git, <Tab> pane, ? keys | <CR> open, s show, y yank, t tree | / filter | e edit, r resolve, <C-s> submit, <C-x> delete",
	}
	for _, st := range legendStates() {
		w, ok := want[st.name]
		if !ok {
			continue
		}
		t.Run(st.name, func(t *testing.T) {
			t.Parallel()
			if got := st.open(t).legendTexts(); got != w {
				t.Errorf("legend texts:\n%s\nwant:\n%s", got, w)
			}
		})
	}
}
