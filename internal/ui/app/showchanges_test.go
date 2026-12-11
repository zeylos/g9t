package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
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

func (h *harness) wantView(staged bool) {
	h.t.Helper()
	d := h.diff()
	if d.inStagedView() != staged || d.inUnstagedView() == staged {
		h.t.Fatalf("the view is staged=%v, want %v", d.inStagedView(), staged)
	}
	if got, want := h.activeTab(), map[bool]int{false: 0, true: 1}[staged]; got != want {
		h.t.Errorf("active tab %d, want %d: %q", got, want, h.treeTitle())
	}
}

// treeTitle returns the title row of the file tree, with no escape code.
func (h *harness) treeTitle() string {
	h.t.Helper()
	g := h.a.geo
	rows := strings.Split(h.raw(), "\n")
	return ansi.Strip(ansi.Cut(rows[g.bodyY], g.treeX, g.treeX+g.treeW))
}

func styleBefore(raw, word string) string {
	i := strings.Index(raw, word)
	if i < 0 {
		return ""
	}
	return raw[strings.LastIndex(raw[:i], "\x1b["):i]
}

// activeTab returns the tab that has the bold style of the title (painted) or the brackets (unpainted). It is -1 when no tab is active.
func (h *harness) activeTab() int {
	h.t.Helper()
	title := h.treeTitle()
	if !h.a.th.Painted() {
		switch {
		case strings.Contains(title, "[Unstaged - 1]"):
			return 0
		case strings.Contains(title, "[Staged - 2]"):
			return 1
		}
		return -1
	}
	g := h.a.geo
	raw := ansi.Cut(strings.Split(h.raw(), "\n")[g.bodyY], g.treeX, g.treeX+g.treeW)
	bold := func(sgr string) bool { return strings.HasPrefix(sgr, "\x1b[1;") || sgr == "\x1b[1m" }
	one, two := styleBefore(raw, "Unstaged - 1"), styleBefore(raw, "Staged - 2")
	switch {
	case bold(one) && !bold(two):
		return 0
	case bold(two) && !bold(one):
		return 1
	}
	return -1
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

func TestSwitchShowsTheOtherListAndKeepsTheFile(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.wantView(false)
	h.openBody("f.txt")
	h.legendHas("Base: index", "Compare: working tree (main)")
	h.has("W25")
	h.hasNot("S3")
	d := h.diff()
	h.keys("2")
	h.wantNoWarning()
	h.wantView(true)
	if h.diff() == d || len(h.a.stack) != 1 {
		t.Errorf("the screen is the old one or the stack has %d views", len(h.a.stack))
	}
	h.legendHas("Base: main", "Compare: index (main)")
	if got := sorted(h.diffPaths()); got != "f.txt s.txt" {
		t.Errorf("staged files %q", got)
	}
	if d := h.diff(); d.path != "f.txt" || !d.bodyFocused {
		t.Errorf("file %q, body %v", d.path, d.bodyFocused)
	}
	h.has("S3")
	h.hasNot("W25")
	d = h.diff()
	if idx, ok := d.dv.CursorLine(); !ok || d.dv.File().Lines[idx].Kind == diff.Context {
		t.Errorf("the cursor is not on a change: %d %v", idx, ok)
	}
	h.keys("1")
	h.wantNoWarning()
	h.wantView(false)
	if got := sorted(h.diffPaths()); got != "f.txt w.txt" {
		t.Errorf("unstaged files %q", got)
	}
	if h.diff().path != "f.txt" {
		t.Errorf("file %q", h.diff().path)
	}
	h.has("W25")
	h.hasNot("S3")
	if got := h.gitIndex(r); got != "f.txt\ns.txt" {
		t.Errorf("the index changed: %q", got)
	}
}

func TestSwitchKeyOfTheShownViewDoesNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("f.txt")
	d, loads := h.diff(), h.loadTotal()
	h.keys("1")
	h.wantNoWarning()
	if h.diff() != d || h.loadTotal() != loads || h.a.opening != nil {
		t.Errorf("1 in the unstaged view changed the view or started a load")
	}
	h.keys("2")
	d, loads = h.diff(), h.loadTotal()
	h.keys("2")
	h.wantNoWarning()
	if h.diff() != d || h.loadTotal() != loads || h.a.opening != nil {
		t.Errorf("2 in the staged view changed the view or started a load")
	}
	h.wantView(true)
}

func TestSwitchOpensTheFirstFileWhenTheFileIsInOnlyOneList(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("w.txt")
	h.keys("2")
	if h.diff().path != "f.txt" {
		t.Errorf("staged view opens %q, want f.txt", h.diff().path)
	}
	h.keys("<Tab>")
	h.treeAt("s.txt")
	h.keys("<CR>")
	h.keys("1")
	if h.diff().path != "f.txt" {
		t.Errorf("unstaged view opens %q, want f.txt", h.diff().path)
	}
}

func TestSwitchToAListWithNoFile(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Write("a.txt", "one\ntwo\n")
	h := newHarness(t, r, 140, 36)
	h.has("a.txt")
	h.keys("2")
	h.wantView(true)
	h.has("No changes")
	if len(h.diffPaths()) != 0 || h.diff().hasFile {
		t.Errorf("staged files %v", h.diffPaths())
	}
	h.keys("C")
	h.wantExactMessage("Nothing staged")
	h.keys("1")
	h.wantView(false)
	h.has("a.txt")
	r.Git("add", "a.txt")
	h.keys("<C-l>")
	h.has("No changes")
	h.keys("2")
	h.has("a.txt")
	h.keys("1")
	h.wantView(false)
	h.has("No changes")
	h.wantExactMessage("Working tree is clean")
}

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
	t.Run("row Staged changes", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.command("branches")
		h.moveTo(idStaged)
		h.keys("<CR>")
		h.wantView(true)
		h.legendHas("Base: main")
		if len(h.a.stack) != 2 {
			t.Fatalf("stack %d", len(h.a.stack))
		}
		h.keys("1")
		h.wantView(false)
		if len(h.a.stack) != 2 {
			t.Errorf("stack %d", len(h.a.stack))
		}
		h.keys("<Esc>")
		if _, ok := h.top().(*tableScreen); !ok || h.cursorID() != idStaged {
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
		h.wantView(false)
		h.keys("2")
		h.wantView(true)
		h.legendHas("Base: main", "Compare: index (main)")
		if len(h.a.stack) != 1 {
			t.Errorf("stack %d", len(h.a.stack))
		}
	})
}

func TestSwitchKeepsTheTreeFocus(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.treeAt("f.txt")
	h.keys("2")
	h.wantView(true)
	if h.diff().bodyFocused || h.a.bodyFocus() {
		t.Fatal("the tree lost the focus")
	}
	h.treeAt("s.txt")
	h.keys("u")
	h.finishAllOps()
	if got := h.gitIndex(r); got != "f.txt" {
		t.Errorf("the index lists %q, want only f.txt", got)
	}
}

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
	h.keys("2")
	h.wantView(true)
	h.has("X10")
	h.keys("u")
	h.finishAllOps()
	if got := cachedText(r); got != "" {
		t.Errorf("the index is not empty:\n%s", got)
	}
	h.keys("1")
	h.wantView(false)
	h.has("X10")
	h.keys("s")
	h.finishAllOps()
	h.keys("2")
	h.has("X10")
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
			h.moveTo(idUnstaged)
			h.keys("<CR>")
			return h
		}},
		{"mark and the index", func(t *testing.T) *harness {
			h := baseHarness(t, baseRepo(t))
			h.markRow("refs/heads/feature")
			h.moveTo(idStaged)
			h.keys("<CR>")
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
		{"help", func(t *testing.T) *harness {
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
			top, depth := h.top(), len(h.a.stack)
			for _, k := range []string{"1", "2"} {
				h.keys(k)
				if got := h.message(); got != showChangesText {
					t.Errorf("key %s: message %q", k, got)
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
		top, depth := h.top(), len(h.a.stack)
		h.keys("1")
		h.wantExactMessage(showChangesText)
		h.keys("2")
		h.wantExactMessage(showChangesText)
		if h.top() != top || len(h.a.stack) != depth {
			t.Error("the keys changed the view")
		}
		if title := h.treeTitle(); strings.Contains(title, "Unstaged") || strings.Contains(title, "Staged") {
			t.Errorf("title %q", title)
		}
	})
}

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
	h.keys("2")
	h.wantExactMessage(opBusyText)
	if h.diff() != d || h.a.opening != nil {
		t.Error("the view changed")
	}
	h.finishAllOps()
	if got := cachedText(r); !strings.Contains(got, "+X10") || strings.Contains(got, "X25") {
		t.Errorf("the index:\n%s", got)
	}
	h.wantView(false)
	h.has("X25")
}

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
	h.keys("2")
	if len(h.a.kq) != 0 || h.a.kqFull {
		t.Errorf("the queue holds %d keys", len(h.a.kq))
	}
	if m := h.message(); !strings.Contains(m, keysDroppedText) {
		t.Errorf("message %q", m)
	}
	if h.diff() != d || h.a.opening != nil {
		t.Error("the view changed")
	}
	h.finishAllOps()
	got := cachedText(r)
	if !strings.Contains(got, "+X10") || strings.Contains(got, "X25") {
		t.Errorf("the index:\n%s", got)
	}
	if staged := r.Git("diff", "--cached", "--name-only"); staged != "f.txt" {
		t.Errorf("staged files %q", staged)
	}
	if h.diff().inStagedView() {
		t.Error("the view is the staged view")
	}
}

func TestSwitchRefusedWhileTheViewLoadsTheFirstTime(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.keys(":")
	h.typeText("diff")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("2")
	h.wantExactMessage(viewLoadingText)
	h.keys("1")
	h.wantExactMessage(viewLoadingText)
	h.run(cmd)
	h.wantView(false)
	if h.a.opening != nil {
		t.Error("an open is pending")
	}
}

func TestSwitchHoldsTheKeysUntilTheNewViewShows(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.openBody("f.txt")
	old := h.diff()
	before := r.Git("status", "--porcelain")
	cmd := h.hold(keyMsg("2"))
	if h.diff() != old || !h.diff().inUnstagedView() {
		t.Fatal("the old view must stay until the new view is ready")
	}
	for _, k := range []string{"s", "u", "1", "2", "<C-x>"} {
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
	if title := h.treeTitle(); !strings.HasSuffix(strings.TrimSpace(title), "(loading)") || !strings.Contains(title, "Unstaged - 1   Staged - 2") {
		t.Errorf("title %q", title)
	}
	for _, k := range []string{"u", "s", "1", "2"} {
		h.keys(k)
		h.wantExactMessage(viewLoadingText)
	}
	if len(h.ops) != 0 || h.opBusy() {
		t.Error("a key started an action")
	}
	h.run(cmd)
	h.wantView(true)
	h.keys("s")
	if m := h.message(); m != stageWarning(doStage) {
		t.Errorf("message %q", m)
	}
	if got := r.Git("status", "--porcelain"); got != before {
		t.Errorf("the repository changed:\n%s\nbefore:\n%s", got, before)
	}
}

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

func TestSwitchClosesTheSearchTheMenuAndTheSelection(t *testing.T) {
	t.Parallel()
	t.Run("open search", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, changesRepo(t), 140, 36)
		h.openBody("f.txt")
		cmd := h.hold(keyMsg("2"))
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
		cmd := h.hold(keyMsg("2"))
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
		h.keys("2")
		d = h.diff()
		if d.dv.Search() != "" || d.dv.HasSelection() {
			t.Errorf("search %q, selection %v", d.dv.Search(), d.dv.HasSelection())
		}
	})
}

func TestSwitchIgnoresTheLateResultsOfTheOldView(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.treeAt("f.txt")
	h.keys("j")
	file := h.hold(keyMsg("<CR>"))
	refresh := h.hold(statusTick{gen: h.a.pollGen})
	h.keys("2")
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

func TestSwitchShowsTheRefreshAndTheStageOfAnotherProcess(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 36)
	h.keys("2")
	r.Git("add", "w.txt")
	h.poll()
	if got := sorted(h.diffPaths()); got != "f.txt s.txt w.txt" {
		t.Errorf("staged files %q", got)
	}
	r.Git("reset", "-q", "s.txt")
	h.poll()
	if got := sorted(h.diffPaths()); got != "f.txt w.txt" {
		t.Errorf("staged files %q", got)
	}
	h.keys("1")
	if got := sorted(h.diffPaths()); got != "f.txt s.txt" {
		t.Errorf("unstaged files %q", got)
	}
}

func TestSwitchWorksWithAnUnbornHead(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Git("add", "a.txt")
	r.Write("b.txt", "two\n")
	h := newHarness(t, r, 140, 36)
	h.wantView(false)
	if got := sorted(h.diffPaths()); got != "b.txt" {
		t.Errorf("unstaged files %q", got)
	}
	h.keys("2")
	h.wantView(true)
	if got := sorted(h.diffPaths()); got != "a.txt" {
		t.Errorf("staged files %q", got)
	}
	h.has("one")
	h.keys("1")
	h.wantView(false)
	h.has("two")
}

func TestSwitchShowsTheDetachedHeadAsBase(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	r.Git("stash", "-q")
	r.Git("checkout", "-q", "--detach")
	r.Git("stash", "pop", "-q")
	h := newHarness(t, r, 140, 36)
	h.keys("2")
	h.wantView(true)
	short := h.diff().head.Short
	if short == "" || !strings.HasPrefix(rev(r, "HEAD"), short) {
		t.Fatalf("short hash %q", short)
	}
	h.legendHas("Base: " + short)
}

func TestSwitchShowsTheCommentsOfEachSide(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.openBody("f.txt")
	h.comment(diff.Added, "W25", "work comment")
	h.has("work comment")
	h.keys("2")
	h.hasNot("work comment")
	h.comment(diff.Added, "S3", "index comment")
	h.has("index comment")
	h.keys("1")
	h.has("work comment")
	h.hasNot("index comment")
	h.keys("2")
	h.has("index comment")
	h.hasNot("work comment")
}

func TestTabsInTheTitleOfTheTree(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	if title := h.treeTitle(); !strings.HasPrefix(title, " Unstaged - 1   Staged - 2 ─") {
		t.Errorf("unstaged title %q", title)
	}
	h.wantView(false)
	h.keys("2")
	if title := h.treeTitle(); !strings.HasPrefix(title, " Unstaged - 1   Staged - 2 ─") {
		t.Errorf("staged title %q", title)
	}
	h.wantView(true)
}

func TestTabsHaveBracketsWithoutPaintedColours(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if h.a.th.Painted() {
		t.Fatal("the theme is painted")
	}
	if title := h.treeTitle(); !strings.HasPrefix(title, "[Unstaged - 1]  Staged - 2 ─") {
		t.Errorf("unstaged title %q", title)
	}
	h.keys("2")
	if title := h.treeTitle(); !strings.HasPrefix(title, " Unstaged - 1  [Staged - 2] ─") {
		t.Errorf("staged title %q", title)
	}
	h.wantView(true)
}

func TestTabsAreCutInANarrowTree(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.Tree.Width = 20
	h := newHarnessConfig(t, changesRepo(t), 140, 36, cfg)
	if h.a.geo.treeW != 20 {
		t.Fatalf("tree width %d", h.a.geo.treeW)
	}
	if title := h.treeTitle(); !strings.HasPrefix(title, " Unstaged - 1   Sta") || !strings.HasSuffix(title, "…") {
		t.Errorf("title %q", title)
	}
	h.keys("2")
	h.raw()
	if !h.diff().inStagedView() {
		t.Error("the view is not the staged view")
	}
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
		t.Fatalf("no commit box in the unstaged view:\n%s", h.screen())
	}
	h.keys("<Esc>")
	h.a.commitDraft = ""
	if h.a.input != nil {
		h.keys("n")
	}
	h.keys("2", "C")
	if h.boxOpen() == nil {
		t.Fatalf("no commit box in the staged view:\n%s", h.screen())
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		h.keys("n")
	}
	r.Git("reset", "-q")
	h.keys("<C-l>")
	h.keys("C")
	h.wantExactMessage("Nothing staged")
	h.keys("1", "C")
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
		{"help", func(t *testing.T) *harness {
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
			h.moveTo(idStaged)
			h.keys("<CR>")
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
	if got := last(); got != "C commit, P push, 2 staged, s stage" {
		t.Errorf("unstaged view: %q", got)
	}
	h.keys("2")
	if got := last(); got != "C commit, P push, 1 unstaged, u unstage" {
		t.Errorf("staged view: %q", got)
	}
	h.keys("<Tab>")
	if got := last(); got != "C commit, P push, 1 unstaged, u unstage" {
		t.Errorf("staged view, tree: %q", got)
	}
	h.keys("<Tab>", "1")
	h.comment(diff.Added, "W25", "work comment")
	h.keys("]")
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on the card")
	}
	if got := last(); got != "C commit, P push, 2 staged" {
		t.Errorf("card: %q", got)
	}
}

func TestHelpListsTheSwitchKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, changesRepo(t), 140, 36)
	help := squash(h.a.helpText())
	for _, want := range []string{"1 show-unstaged show the unstaged changes", "2 show-staged show the staged changes"} {
		if !strings.Contains(help, want) {
			t.Errorf("the help lacks %q:\n%s", want, h.a.helpText())
		}
	}
}
