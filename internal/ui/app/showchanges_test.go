package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

// changesRepo has f.txt with a staged hunk (line 3) and an unstaged hunk (line 25), w.txt with an unstaged change only, and s.txt as a new staged file.
func changesRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("f.txt", stageLines(30, nil))
	r.Write("w.txt", "w one\n")
	r.Commit("first")
	r.Write("f.txt", stageLines(30, map[int]string{3: "S3"}))
	r.Write("s.txt", "staged new\n")
	r.Git("add", "f.txt", "s.txt")
	r.Write("f.txt", stageLines(30, map[int]string{3: "S3", 25: "W25"}))
	r.Write("w.txt", "w one\nw two\n")
	return r
}

func sorted(list []string) string {
	out := append([]string(nil), list...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return strings.Join(out, " ")
}

// wantView checks the open view: the changes screen, or the pair of HEAD against the index when staged is set.
func (h *harness) wantView(staged bool) {
	h.t.Helper()
	d := h.diff()
	if staged && !d.inStagedView() || !staged && !d.inChanges() {
		h.t.Fatalf("the view is %s, want staged=%v", d.name(), staged)
	}
}

// treeTitle returns the title row of the file tree, with no escape code.
func (h *harness) treeTitle() string {
	h.t.Helper()
	g := h.a.geo
	rows := strings.Split(h.raw(), "\n")
	return ansi.Strip(ansi.Cut(rows[g.bodyY], g.treeX, g.treeX+g.treeW))
}

func (h *harness) loadTotal() int {
	n := 0
	for _, v := range h.loads {
		n += v
	}
	return n
}

func (h *harness) wantNoWarning() {
	h.t.Helper()
	if m := h.message(); m != "" {
		h.t.Errorf("message %q, want none", m)
	}
}

func (h *harness) gitIndex(r *testutil.Repo) string { return r.Git("diff", "--cached", "--name-only") }

// The commands open the staged pair and the unstaged pair as read only views. The keys 1 and 2 do nothing.
func TestSwitchShowsTheOtherListAndKeepsTheFile(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.wantView(false)
	h.openBody("f.txt")
	h.legendHas("Base: HEAD", "Compare: working tree (main)")
	h.has("W25", "S3")
	if got := sorted(h.diffPaths()); got != "f.txt s.txt w.txt" {
		t.Errorf("changed files %q", got)
	}
	d := h.diff()
	h.wantKeyDoesNothing("1")
	h.wantKeyDoesNothing("2")
	if h.diff() != d || !d.bodyFocused || d.path != "f.txt" {
		t.Errorf("file %q, body %v", d.path, d.bodyFocused)
	}
	// The staged content shows read-only in the pair of HEAD against the index.
	h.command("diff HEAD INDEX")
	h.wantNoWarning()
	h.wantView(true)
	h.legendHas("Base: HEAD", "Compare: index (main)")
	if got := sorted(h.diffPaths()); got != "f.txt s.txt" {
		t.Errorf("staged files %q", got)
	}
	h.has("S3")
	h.hasNot("W25")
	// The unstaged content shows read-only in the pair of the index against the working tree.
	h.command("diff INDEX WORKTREE")
	h.wantNoWarning()
	if d := h.diff(); d.inChanges() || d.inStagedView() {
		t.Errorf("the view %s is not an ordinary pair", d.name())
	}
	h.legendHas("Base: index", "Compare: working tree (main)")
	if got := sorted(h.diffPaths()); got != "f.txt w.txt" {
		t.Errorf("unstaged files %q", got)
	}
	h.has("W25")
	h.hasNot("S3")
	if got := h.gitIndex(r); got != "f.txt\ns.txt" {
		t.Errorf("the index changed: %q", got)
	}
}

// The unbound keys 1 and 2 do nothing in the changes view and in the staged pair.
func TestSwitchKeyOfTheShownViewDoesNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("f.txt")
	h.wantKeyDoesNothing("1")
	h.wantKeyDoesNothing("2")
	h.wantView(false)
	h.command("diff HEAD INDEX")
	h.wantKeyDoesNothing("2")
	h.wantKeyDoesNothing("1")
	h.wantView(true)
}

// A command that opens a pair shows the first file when the open file is not in that pair.
func TestSwitchOpensTheFirstFileWhenTheFileIsInOnlyOneList(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("w.txt")
	h.command("diff HEAD INDEX")
	if h.diff().path != "f.txt" {
		t.Errorf("staged pair opens %q, want f.txt", h.diff().path)
	}
	h.keys("<Tab>")
	h.treeAt("s.txt")
	h.keys("<CR>")
	h.command("diff INDEX WORKTREE")
	if h.diff().path != "f.txt" {
		t.Errorf("unstaged pair opens %q, want f.txt", h.diff().path)
	}
}

// The commands open the staged pair and the unstaged pair, also when the pair has no file.
func TestSwitchToAListWithNoFile(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Write("a.txt", "one\ntwo\n")
	h := newHarness(t, r, 140, 36)
	h.has("a.txt")
	h.command("diff HEAD INDEX")
	h.wantView(true)
	h.has("No changes")
	if len(h.diffPaths()) != 0 || h.diff().hasFile {
		t.Errorf("staged files %v", h.diffPaths())
	}
	h.keys("C")
	h.wantExactMessage("Nothing staged")
	h.command("diff")
	h.wantView(false)
	h.has("a.txt")
	r.Git("add", "a.txt")
	h.keys("<C-l>")
	h.has("a.txt")
	h.hasNot("No changes")
	if got := h.changeTree(); len(got) != 1 || got[0] != "a.txt M ●" {
		t.Errorf("tree %q", got)
	}
	h.command("diff HEAD INDEX")
	h.has("a.txt")
	h.command("diff INDEX WORKTREE")
	h.has("No changes")
	if len(h.diffPaths()) != 0 {
		t.Errorf("unstaged files %v", h.diffPaths())
	}
}

// The commands and the unbound keys 1 and 2 keep one view on the stack.
func TestSwitchKeepsTheStack(t *testing.T) {
	t.Parallel()
	t.Run("start view", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.keys("2")
		if len(h.a.stack) != 1 {
			t.Errorf("stack %d", len(h.a.stack))
		}
		h.keys("1", "2", "1")
		if len(h.a.stack) != 1 {
			t.Errorf("stack %d", len(h.a.stack))
		}
	})
	t.Run("row Changes", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.command("branches")
		h.moveTo(idChanges)
		h.keys("<CR>")
		h.wantView(false)
		h.legendHas("Base: HEAD")
		if len(h.a.stack) != 2 {
			t.Fatalf("stack %d", len(h.a.stack))
		}
		h.keys("1")
		h.wantView(false)
		if len(h.a.stack) != 2 {
			t.Errorf("stack %d", len(h.a.stack))
		}
		h.keys("<Esc>")
		if _, ok := h.top().(*tableScreen); !ok || h.cursorID() != idChanges {
			t.Errorf("top %s, cursor %q", h.top().name(), h.cursorID())
		}
	})
	t.Run("command diff HEAD INDEX", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.command("diff HEAD INDEX")
		h.wantView(true)
		h.keys("2")
		h.wantNoWarning()
		h.keys("1")
		h.wantView(true)
		h.keys("2")
		h.wantView(true)
		h.legendHas("Base: HEAD", "Compare: index (main)")
		if len(h.a.stack) != 1 {
			t.Errorf("stack %d", len(h.a.stack))
		}
	})
}

// The unbound key 2 leaves the focus on the tree. Then u unstages the file of the tree.
func TestSwitchKeepsTheTreeFocus(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.treeAt("f.txt")
	h.keys("2")
	h.wantView(false)
	if h.diff().bodyFocused || h.a.bodyFocus() {
		t.Fatal("the tree lost the focus")
	}
	h.treeAt("s.txt")
	h.keys("u")
	h.finishAllOps()
	if got := h.gitIndex(r); got != "f.txt" {
		t.Errorf("the index lists %q, want only f.txt", got)
	}
	if h.diff().bodyFocused {
		t.Error("the tree lost the focus after u")
	}
}

// The changes view stages, unstages, stages again and commits in the same view.
func TestSwitchLoopStagesUnstagesAndCommits(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	configRepo(t, r)
	h := newHarness(t, r, 140, 36)
	h.openBody("f.txt")
	h.keys("s")
	h.finishAllOps()
	if got := cachedText(r); !strings.Contains(got, "+X10") {
		t.Fatalf("the hunk is not staged:\n%s", got)
	}
	h.wantRow("+SX10")
	h.goTo("+SX10")
	h.keys("u")
	h.finishAllOps()
	if got := cachedText(r); got != "" {
		t.Errorf("the index is not empty:\n%s", got)
	}
	h.wantRow("+UX10")
	h.goTo("+UX10")
	h.keys("s")
	h.finishAllOps()
	h.wantRow("+SX10")
	h.keys("C")
	if h.boxOpen() == nil {
		t.Fatalf("no commit box:\n%s", h.screen())
	}
	h.typeText("Change the first line")
	h.keys("<C-s>")
	h.finishAllOps()
	if got := r.Git("show", "--stat", "--format=%s", "HEAD"); !strings.Contains(got, "Change the first line") || !strings.Contains(got, "f.txt | 2 +-") {
		t.Errorf("commit:\n%s", got)
	}
	if got := r.Git("diff", "--name-only"); got != "f.txt" {
		t.Errorf("the other hunks left the working tree: %q", got)
	}
}

// The unbound keys 1 and 2 do nothing in each other view: no message and no view change.
func TestSwitchKeysInOtherViewsGiveTheWarning(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		open func(t *testing.T) *harness
	}{
		{"diff of two refs", func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			h.command("diff main feature")
			return h
		}},
		{"mark and the working tree", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.markRow("refs/heads/feature")
			h.moveTo(idChanges)
			h.keys("<CR>")
			return h
		}},
		{"mark and the index", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.markRow("refs/heads/feature")
			h.command("diff feature INDEX")
			return h
		}},
		{"branch row", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.moveTo("refs/heads/feature")
			h.keys("<CR>")
			return h
		}},
		{"table", func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			h.command("branches")
			return h
		}},
		{"commits table", func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			h.command("commits")
			return h
		}},
		{"keys", func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			h.keys("?")
			return h
		}},
		{"text view", func(t *testing.T) *harness {
			h := newHarness(t, branchRepo(t), 140, 36)
			h.run(h.a.push(newTextScreen(h.a, "output", "output", "text\n")))
			return h
		}},
		{"review table", func(t *testing.T) *harness {
			h := tableHarness(t)
			h.command("review")
			return h
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.open(t)
			top, depth, msg := h.top(), len(h.a.stack), h.message()
			for _, k := range []string{"1", "2"} {
				h.keys(k)
				if got := h.message(); got != msg {
					t.Errorf("key %s: message %q, want %q", k, got, msg)
				}
				if h.top() != top || len(h.a.stack) != depth || h.a.opening != nil {
					t.Errorf("key %s changed the view", k)
				}
			}
		})
	}
	t.Run("pull request", func(t *testing.T) {
		t.Parallel()
		h, e := legendPRHarness(t)
		openedPR(t, e, h)
		top, depth, msg := h.top(), len(h.a.stack), h.message()
		h.keys("1")
		h.wantExactMessage(msg)
		h.keys("2")
		h.wantExactMessage(msg)
		if h.top() != top || len(h.a.stack) != depth {
			t.Error("the keys changed the view")
		}
		if title := h.treeTitle(); strings.Contains(title, "Unstaged") || strings.Contains(title, "Staged") {
			t.Errorf("title %q", title)
		}
	})
}

// The product does not refuse the command while a stage runs. The new view opens at once and the stage ends in the index.
func TestSwitchRefusedWhileTheStageRuns(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 140, 36)
	h.openBody("f.txt")
	d := h.diff()
	h.keys("s")
	if !h.opBusy() {
		t.Fatal("the stage action does not run")
	}
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	h.keys("<CR>")
	if h.diff() == d || !h.diff().inStagedView() {
		t.Errorf("the view is %s, want the new staged pair", h.diff().name())
	}
	h.finishAllOps()
	h.wantExactMessage("Staged hunk (2 lines)")
	if got := cachedText(r); !strings.Contains(got, "+X10") || strings.Contains(got, "X25") {
		t.Errorf("the index:\n%s", got)
	}
	h.wantView(true)
	h.has("X10")
	h.hasNot("X25")
}

// A command typed while keys wait drops the keys, and only the first stage runs.
func TestSwitchDropsTheKeptKeysAndStagesNothingElse(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 140, 36)
	h.openBody("f.txt")
	d := h.diff()
	h.keys("s", "J", "s")
	if len(h.a.kq) != 2 {
		t.Fatalf("%d keys wait, want 2", len(h.a.kq))
	}
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	h.keys("<CR>")
	if len(h.a.kq) != 0 || h.a.kqFull {
		t.Errorf("the queue holds %d keys", len(h.a.kq))
	}
	if h.diff() == d || !h.diff().inStagedView() {
		t.Errorf("the view is %s, want the new staged pair", h.diff().name())
	}
	h.finishAllOps()
	if m := h.message(); !strings.Contains(m, keysDroppedText) {
		t.Errorf("message %q", m)
	}
	got := cachedText(r)
	if !strings.Contains(got, "+X10") || strings.Contains(got, "X25") || strings.Contains(got, "X40") {
		t.Errorf("the index:\n%s", got)
	}
	if staged := r.Git("diff", "--cached", "--name-only"); staged != "f.txt" {
		t.Errorf("staged files %q", staged)
	}
}

// While the first load runs, the unbound keys 1 and 2 do nothing and s gives `The view is loading.`
func TestSwitchRefusedWhileTheViewLoadsTheFirstTime(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.keys(":")
	h.typeText("diff")
	cmd := h.hold(keyMsg("<CR>"))
	msg := h.message()
	for _, k := range []string{"2", "1"} {
		h.keys(k)
		if len(h.ops) != 0 || h.opBusy() {
			t.Errorf("the key %s started an action", k)
		}
		h.wantExactMessage(msg)
	}
	h.keys("s")
	h.wantExactMessage(viewLoadingText)
	if len(h.ops) != 0 || h.opBusy() {
		t.Error("the stage key started an action")
	}
	h.run(cmd)
	h.wantView(false)
	if h.a.opening != nil {
		t.Error("an open is pending")
	}
}

// While a command opens a pair, the stage keys give `The view is loading.` and start no action.
func TestSwitchHoldsTheKeysUntilTheNewViewShows(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.openBody("f.txt")
	old := h.diff()
	before := r.Git("status", "--porcelain")
	h.keys(":")
	h.typeText("diff HEAD INDEX")
	cmd := h.hold(keyMsg("<CR>"))
	if h.diff() != old || !h.diff().inChanges() {
		t.Fatal("the old view must stay until the new view is ready")
	}
	for _, k := range []string{"s", "u", "<C-x>"} {
		h.keys(k)
		h.wantExactMessage(viewLoadingText)
	}
	if _, confirm := h.a.input.(*confirmState); len(h.ops) != 0 || h.opBusy() || confirm {
		t.Error("a key started an action")
	}
	msg := cmd()
	cmd = h.hold(msg)
	if h.diff() == old || !h.diff().inStagedView() || !h.diff().firstLoading {
		t.Fatal("the new view must be on the screen and load")
	}
	if title := h.treeTitle(); !strings.HasSuffix(strings.TrimSpace(title), "(loading)") {
		t.Errorf("title %q", title)
	}
	for _, k := range []string{"u", "s"} {
		h.keys(k)
		h.wantExactMessage(viewLoadingText)
	}
	if len(h.ops) != 0 || h.opBusy() {
		t.Error("a key started an action")
	}
	h.run(cmd)
	h.wantView(true)
	h.keys("s")
	if m := h.message(); m != stageRefusal(doStage) {
		t.Errorf("message %q", m)
	}
	if got := r.Git("status", "--porcelain"); got != before {
		t.Errorf("the repository changed:\n%s\nbefore:\n%s", got, before)
	}
}

// The unbound keys 1 and 2 pressed during a commit save are dropped or do nothing, and no key waits.
func TestSwitchKeyIsNeverKeptOrReplayed(t *testing.T) {
	t.Parallel()
	for _, act := range []string{"1", "2"} {
		r := amendRepo(t)
		h := newHarness(t, r, 120, 36)
		h.command("diff")
		h.keys("C")
		h.typeText("text")
		_, save := h.a.Update(keyMsg("<C-s>"))
		h.send(keyMsg(act))
		h.run(save)
		if !strings.Contains(h.a.msg.text, textTypedDropped) && h.message() == "" {
			t.Errorf("key %s: message %q", act, h.a.msg.text)
		}
		h.finishAllOps()
		h.wantView(false)
		if h.a.opening != nil || len(h.a.kq) != 0 {
			t.Errorf("key %s: an open is pending or keys wait", act)
		}
	}
}

// A command that opens a pair closes the search, the menu and the selection.
func TestSwitchClosesTheSearchTheMenuAndTheSelection(t *testing.T) {
	t.Parallel()
	t.Run("open search", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		h.keys(":")
		h.typeText("diff HEAD INDEX")
		cmd := h.hold(keyMsg("<CR>"))
		h.keys("/")
		if _, ok := h.a.input.(*searchState); !ok {
			t.Fatalf("no search: %T", h.a.input)
		}
		h.run(cmd)
		if h.a.input != nil {
			t.Errorf("the search stays open: %T", h.a.input)
		}
		h.wantView(true)
	})
	t.Run("open menu", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		h.keys(":")
		h.typeText("diff HEAD INDEX")
		cmd := h.hold(keyMsg("<CR>"))
		h.keys("y")
		if _, ok := h.a.input.(*menuState); !ok {
			t.Fatalf("no menu: %T", h.a.input)
		}
		h.run(cmd)
		if h.a.input != nil {
			t.Errorf("the menu stays open: %T", h.a.input)
		}
		h.wantView(true)
	})
	t.Run("search result and selection", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		h.keys("/")
		h.typeText("l04")
		h.keys("<CR>")
		h.keys("V", "j")
		d := h.diff()
		if d.dv.Search() == "" || !d.dv.HasSelection() {
			t.Fatalf("search %q, selection %v", d.dv.Search(), d.dv.HasSelection())
		}
		h.command("diff HEAD INDEX")
		d = h.diff()
		if d.dv.Search() != "" || d.dv.HasSelection() {
			t.Errorf("search %q, selection %v", d.dv.Search(), d.dv.HasSelection())
		}
	})
}

// After a command opens the staged pair, the late results of the old view do not change the new view.
func TestSwitchIgnoresTheLateResultsOfTheOldView(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.treeAt("f.txt")
	h.keys("j")
	file := h.hold(keyMsg("<CR>"))
	refresh := h.hold(statusTick{gen: h.a.pollGen})
	h.command("diff HEAD INDEX")
	h.wantView(true)
	want := h.diff().path
	h.run(file)
	h.run(refresh)
	h.wantView(true)
	if h.diff().path != want || len(h.a.stack) != 1 {
		t.Errorf("file %q, want %q", h.diff().path, want)
	}
	if got := sorted(h.diffPaths()); got != "f.txt s.txt" {
		t.Errorf("staged files %q", got)
	}
	h.hasNot("w.txt")
}

// The changes view and the pairs show the changes that another process makes.
func TestSwitchShowsTheRefreshAndTheStageOfAnotherProcess(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.keys("2")
	want := func(rows ...string) {
		t.Helper()
		if got := h.changeTree(); strings.Join(got, "|") != strings.Join(rows, "|") {
			t.Errorf("tree rows %q, want %q", got, rows)
		}
	}
	want("f.txt M ◐", "s.txt A ●", "w.txt M ○")
	r.Git("add", "w.txt")
	h.poll()
	want("f.txt M ◐", "s.txt A ●", "w.txt M ●")
	r.Git("reset", "-q", "s.txt")
	h.poll()
	want("f.txt M ◐", "s.txt ? ○", "w.txt M ●")
	h.command("diff HEAD INDEX")
	if got := sorted(h.diffPaths()); got != "f.txt w.txt" {
		t.Errorf("staged files %q", got)
	}
	h.command("diff INDEX WORKTREE")
	if got := sorted(h.diffPaths()); got != "f.txt s.txt" {
		t.Errorf("unstaged files %q", got)
	}
}

// The commands that open the pairs work when HEAD has no commit.
func TestSwitchWorksWithAnUnbornHead(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Git("add", "a.txt")
	r.Write("b.txt", "two\n")
	h := newHarness(t, r, 140, 36)
	h.wantView(false)
	if got := h.changeTree(); strings.Join(got, "|") != "a.txt A ●|b.txt ? ○" {
		t.Errorf("tree rows %q", got)
	}
	h.command("diff HEAD INDEX")
	h.wantView(true)
	if got := sorted(h.diffPaths()); got != "a.txt" {
		t.Errorf("staged files %q", got)
	}
	h.has("one")
	h.command("diff INDEX WORKTREE")
	if got := sorted(h.diffPaths()); got != "b.txt" {
		t.Errorf("unstaged files %q", got)
	}
	h.has("two")
}

// The commands that open the pairs show a detached HEAD as the base.
func TestSwitchShowsTheDetachedHeadAsBase(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	r.Git("stash", "-q")
	r.Git("checkout", "-q", "--detach")
	r.Git("stash", "pop", "-q")
	h := newHarness(t, r, 140, 36)
	h.legendHas("Base: HEAD")
	h.command("diff HEAD INDEX")
	h.wantView(true)
	short := h.diff().head.Short
	if short == "" || !strings.HasPrefix(rev(r, "HEAD"), short) {
		t.Fatalf("short hash %q", short)
	}
	h.legendHas("Base: HEAD")
}

// Each pair shows the comments of its own sides.
func TestSwitchShowsTheCommentsOfEachSide(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("f.txt")
	h.comment(diff.Added, "W25", "work comment")
	h.seed(review.Comment{Path: "f.txt", Source: review.Source{Kind: review.SourceIndex}, StartLine: 3, EndLine: 3, LineText: []string{"S3"}, Body: "index comment"})
	h.goTo("+UW25")
	h.keys("j", "j", "j")
	h.has("work comment")
	h.goTo("+SS3")
	h.has("index comment")
	h.command("diff HEAD INDEX")
	h.hasNot("work comment")
	h.has("index comment")
	h.command("diff INDEX WORKTREE")
	h.goTo("+W25")
	h.keys("j", "j", "j")
	h.has("work comment")
	h.hasNot("index comment")
}

// The title of the tree is `Changes`, with no tabs. The key 2 does not change it.
func TestTabsInTheTitleOfTheTree(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	if title := h.treeTitle(); !strings.HasPrefix(title, " Changes ─") || strings.Contains(title, "Staged") {
		t.Errorf("title %q", title)
	}
	h.wantView(false)
	h.keys("2")
	if title := h.treeTitle(); !strings.HasPrefix(title, " Changes ─") || strings.Contains(title, "Staged") {
		t.Errorf("title after 2 %q", title)
	}
	h.wantView(false)
}

// With no painted colours the title has no brackets. The key 2 does not change it.
func TestTabsHaveBracketsWithoutPaintedColours(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if h.a.th.Painted() {
		t.Fatal("the theme is painted")
	}
	if title := h.treeTitle(); !strings.HasPrefix(title, " Changes ─") || strings.ContainsAny(title, "[]") {
		t.Errorf("title %q", title)
	}
	h.keys("2")
	if title := h.treeTitle(); !strings.HasPrefix(title, " Changes ─") || strings.ContainsAny(title, "[]") {
		t.Errorf("title after 2 %q", title)
	}
	h.wantView(false)
}

// A narrow tree shows the title `Changes` with no cut. The key 2 does nothing.
func TestTabsAreCutInANarrowTree(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.Tree.Width = 20
	h := newHarnessConfig(t, changesRepo(t), 140, 36, cfg)
	if h.a.geo.treeW != 20 {
		t.Fatalf("tree width %d", h.a.geo.treeW)
	}
	if title := h.treeTitle(); !strings.HasPrefix(title, " Changes ─") || strings.Contains(title, "…") || ansi.StringWidth(title) != 20 {
		t.Errorf("title %q", title)
	}
	h.keys("2")
	h.raw()
	h.wantView(false)
}

func TestOtherDiffViewsKeepTheirTreeTitle(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	h := newHarness(t, r, 140, 36)
	h.command("diff main feature")
	if title := h.treeTitle(); !strings.HasPrefix(title, " Base main ─") {
		t.Errorf("title %q", title)
	}
	h.command("commits")
	h.keys("<CR>")
	short := strings.TrimSpace(r.Git("rev-parse", "--short", "HEAD"))
	if title := h.treeTitle(); !strings.HasPrefix(title, " Commit "+short[:7]) {
		t.Errorf("title %q, want the commit %s", title, short)
	}
}

func TestCommitKeyInTheTwoChangeViews(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.keys("C")
	if h.boxOpen() == nil {
		t.Fatalf("no commit box in the changes view:\n%s", h.screen())
	}
	h.keys("<Esc>")
	h.a.commitDraft = ""
	if h.a.input != nil {
		h.keys("n")
	}
	h.command("diff HEAD INDEX")
	h.keys("C")
	if h.boxOpen() == nil {
		t.Fatalf("no commit box in the pair of HEAD and the index:\n%s", h.screen())
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		h.keys("n")
	}
	r.Git("reset", "-q")
	h.keys("<C-l>")
	h.keys("C")
	h.wantExactMessage("Nothing staged")
	h.command("diff")
	h.keys("C")
	h.wantExactMessage("Nothing staged")
}

func TestCommitKeyGivesTheWarningOutsideTheTwoChangeViews(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		open func(t *testing.T) *harness
	}{
		{"branches", func(t *testing.T) *harness { return baseHarness(t, baseRepo(t)) }},
		{"commits", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.command("commits")
			return h
		}},
		{"tags", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.command("tags")
			return h
		}},
		{"stash", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.command("stash")
			return h
		}},
		{"keys", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.keys("?")
			return h
		}},
		{"output", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.run(h.a.push(newTextScreen(h.a, "output", "output", "text\n")))
			return h
		}},
		{"review", func(t *testing.T) *harness {
			h := tableHarness(t)
			h.command("review")
			return h
		}},
		{"diff of two refs", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.command("diff main feature")
			return h
		}},
		{"branch row", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.moveTo("refs/heads/feature")
			h.keys("<CR>")
			return h
		}},
		{"mark and the index", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.markRow("refs/heads/feature")
			h.command("diff feature INDEX")
			return h
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.open(t)
			top := h.top()
			h.keys("C")
			if got := h.message(); got != commitViewText {
				t.Errorf("message %q", got)
			}
			if h.boxOpen() != nil || h.top() != top || len(h.ops) != 0 || h.opBusy() {
				t.Errorf("the key changed the state: input %T", h.a.input)
			}
		})
	}
	t.Run("pull request", func(t *testing.T) {
		t.Parallel()
		h, e := legendPRHarness(t)
		openedPR(t, e, h)
		h.keys("C")
		h.wantExactMessage(commitViewText)
		if h.boxOpen() != nil {
			t.Error("a box is open")
		}
	})
}

func TestCommitKeyWarnsAboutTheViewBeforeTheRunningCommand(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 140, 36)
	h.command("branches")
	h.keys("f")
	if !h.opBusy() {
		t.Fatal("the fetch does not run")
	}
	h.keys("C")
	h.wantExactMessage(commitViewText)
	h.finishAllOps()
	h.command("diff")
	h.keys("f")
	h.keys("C")
	h.wantExactMessage(opBusyText)
	h.finishAllOps()
}

func TestPushAndFetchWorkFromATable(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	h := newHarness(t, r, 140, 36)
	h.command("branches")
	h.keys("f")
	if !h.opBusy() {
		t.Error("the fetch does not run in a table")
	}
	h.finishAllOps()
	h.keys("P")
	if !h.opBusy() {
		t.Error("the push does not run in a table")
	}
	h.finishAllOps()
}

func TestLegendHintsOfTheTwoChangeViews(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("f.txt")
	last := func() string { cols := strings.Split(h.legendTexts(), " | "); return cols[len(cols)-1] }
	if got := last(); got != "C commit, P push, s stage, u unstage" {
		t.Errorf("changes view: %q", got)
	}
	h.keys("<Tab>")
	if got := last(); got != "C commit, P push, s stage, u unstage" {
		t.Errorf("changes view, tree: %q", got)
	}
	h.keys("<Tab>")
	h.comment(diff.Added, "W25", "work comment")
	h.keys("]")
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on the card")
	}
	if got := last(); got != "C commit, P push" {
		t.Errorf("card: %q", got)
	}
	h.command("diff HEAD INDEX")
	if got := last(); !strings.HasPrefix(got, "C commit, P push") || strings.Contains(got, "stage") {
		t.Errorf("pair of HEAD and the index: %q", got)
	}
}

// The keys view lists no key 1 or 2, and it lists the marks.
func TestKeysListTheSwitchKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	help := squash(keysText(h))
	for _, bad := range []string{"1 show the unstaged changes", "2 show the staged changes"} {
		if strings.Contains(help, bad) {
			t.Errorf("the keys view lists %q:\n%s", bad, keysText(h))
		}
	}
	if want := squash("● staged  ○ unstaged  ◐ staged, then changed"); !strings.Contains(help, want) {
		t.Errorf("the keys view lacks the marks %q:\n%s", want, keysText(h))
	}
}

func (h *harness) wantRow(row string) {
	h.t.Helper()
	if !slices.Contains(h.rows(), row) {
		h.t.Errorf("no row %q in %q", row, h.rows())
	}
}

// wantKeyDoesNothing presses the key and checks that the view, the stack, the loads and the message do not change.
func (h *harness) wantKeyDoesNothing(key string) {
	h.t.Helper()
	d, depth, loads, msg := h.diff(), len(h.a.stack), h.loadTotal(), h.message()
	h.keys(key)
	if h.diff() != d || len(h.a.stack) != depth || h.loadTotal() != loads || h.a.opening != nil || len(h.ops) != 0 || h.opBusy() {
		h.t.Errorf("the key %s changed the view or started a load or an action", key)
	}
	if got := h.message(); got != msg {
		h.t.Errorf("the key %s changed the message %q to %q", key, msg, got)
	}
}
