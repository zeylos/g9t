package app

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

func TestStartScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	s := h.screen()
	leg := squash(h.legend())
	for _, want := range []string{"Base: HEAD", "Compare: working tree (main)", "View: changes(4)"} {
		if !strings.Contains(leg, want) {
			t.Errorf("legend has no %q: %s", want, leg)
		}
	}
	for _, want := range []string{"a.go M ○", "b.go M ○", "d.txt D ○", "new.txt ? ○"} {
		if !strings.Contains(squash(s), want) {
			t.Errorf("tree has no %q", want)
		}
	}
	for _, want := range []string{`- return fmt.Sprint("old", 1)`, `+ return fmt.Sprint("new", 1)`, "package main"} {
		if !strings.Contains(squash(s), want) {
			t.Errorf("body has no %q", want)
		}
	}
	if h.diff().tr.Current() != "a.go" {
		t.Errorf("current file is %q", h.diff().tr.Current())
	}
}

func TestFocusAndKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	body := squash(h.legend())
	if !strings.Contains(body, "next hunk") || strings.Contains(body, "next file") {
		t.Errorf("body hints: %s", body)
	}
	h.keys("<Tab>")
	if tree := squash(h.legend()); !strings.Contains(tree, "next file") || strings.Contains(tree, "next hunk") {
		t.Errorf("tree hints: %s", tree)
	}
	h.keys("<Tab>")
	if !h.a.bodyFocus() {
		t.Error("the body has no focus after the second <Tab>")
	}

	withTree := h.lines()[10]
	h.keys("t")
	if strings.Contains(h.screen(), "Unstaged") || h.a.geo.bodyW != 120 {
		t.Errorf("tree still shows after t (body width %d)", h.a.geo.bodyW)
	}
	h.keys("<Tab>")
	if !h.a.bodyFocus() {
		t.Error("<Tab> moved the focus with no tree")
	}
	h.keys("t")
	if h.lines()[10] != withTree {
		t.Error("the screen differs after t, t")
	}

	h.keys("J")
	if l := h.diff().dv.File().Lines[mustLine(t, h)]; !strings.Contains(l.Text, ", 6)") {
		t.Errorf("J did not go to the second hunk: %q", l.Text)
	}
	h.keys("J")
	if h.diff().tr.Current() != "b.go" {
		t.Errorf("J did not cross to b.go: %q", h.diff().tr.Current())
	}
	h.keys("K")
	if h.diff().tr.Current() != "a.go" {
		t.Errorf("K did not cross back to a.go: %q", h.diff().tr.Current())
	}
	if l := h.diff().dv.File().Lines[mustLine(t, h)]; !strings.Contains(l.Text, ", 6)") {
		t.Errorf("K did not land on the last hunk: %q", l.Text)
	}
	h.keys("J", "J", "J", "J")
	if h.diff().tr.Current() != "new.txt" {
		t.Errorf("current %q", h.diff().tr.Current())
	}
	h.keys("J")
	if h.message() != "Last file" {
		t.Errorf("message %q", h.message())
	}
	h.keys("K", "K", "K", "K", "K")
	if h.diff().tr.Current() != "a.go" {
		t.Errorf("current %q", h.diff().tr.Current())
	}
	h.keys("K", "K")
	if h.message() != "First file" {
		t.Errorf("message %q", h.message())
	}

	full := h.diff().dv.FullFile()
	h.keys("z")
	if h.diff().dv.FullFile() == full {
		t.Error("z did not toggle")
	}
	h.keys("z")

	h.keys("<Esc>")
	if !h.a.bodyFocus() {
		t.Error("<Esc> in the body moved the focus")
	}
	h.keys("<Esc>", "<Esc>")
	if len(h.a.stack) != 1 || h.top().name() != "changes" {
		t.Error("<Esc> on the last screen changed the stack")
	}
}

func mustLine(t *testing.T, h *harness) int {
	t.Helper()
	i, ok := h.diff().dv.CursorLine()
	if !ok {
		t.Fatal("no cursor line")
	}
	return i
}

func TestTreeKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("<Tab>", "J")
	if h.diff().tr.Current() != "b.go" || h.a.bodyFocus() {
		t.Errorf("J in the tree: current %q, body focus %v", h.diff().tr.Current(), h.a.bodyFocus())
	}
	h.keys("K")
	if h.diff().tr.Current() != "a.go" {
		t.Errorf("current %q", h.diff().tr.Current())
	}
	h.keys("j", "j", "<CR>")
	if h.diff().tr.Current() != "d.txt" || !h.a.bodyFocus() {
		t.Errorf("<CR> in the tree: current %q, body focus %v", h.diff().tr.Current(), h.a.bodyFocus())
	}
	if !strings.Contains(squash(h.screen()), "to delete") {
		t.Error("the body does not show the deleted file")
	}
}

func TestRefresh(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	h.keys("j", "j", "j")
	line := mustLine(t, h)
	r.Write("a.go", strings.Replace(goSource(8, "old"), `"old", 0`, `"CHANGED", 0`, 1))
	h.poll()
	if !strings.Contains(h.screen(), `"CHANGED"`) {
		t.Error("the body does not show the change")
	}
	if got := mustLine(t, h); got != line {
		t.Errorf("cursor line %d, want %d", got, line)
	}

	r.Write("zz.txt", "new\n")
	h.poll()
	if !strings.Contains(squash(h.screen()), "zz.txt ? ○") || !strings.Contains(squash(h.legend()), "changes(5)") {
		t.Error("the new file is not in the tree")
	}

	h.focus(false)
	r.Write("yy.txt", "x\n")
	h.poll()
	if strings.Contains(h.screen(), "yy.txt") {
		t.Error("the poll runs with no terminal focus")
	}
	h.focus(true)
	if !strings.Contains(h.screen(), "yy.txt") {
		t.Error("no full refresh on focus")
	}

	r.Write("xx.txt", "x\n")
	h.keys("<C-l>")
	if !strings.Contains(h.screen(), "xx.txt") {
		t.Error("no full refresh on <C-l>")
	}
}

func TestPollKeepsFileWhenGone(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	r.Git("checkout", "--", "a.go")
	h.poll()
	if h.diff().tr.Current() != "b.go" {
		t.Errorf("current file %q, want b.go", h.diff().tr.Current())
	}
}

func TestCleanAndUnusualRepositories(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 100, 30)
	if h.top().name() != kindCommits {
		t.Errorf("view %q, want the commits view", h.a.viewPath())
	}
	if h.message() != "Working tree is clean" {
		t.Errorf("message %q", h.message())
	}
	h.command("diff")
	if !strings.Contains(h.screen(), "No changes") {
		t.Error("no `No changes` in the body")
	}

	r := testutil.NewRepo(t)
	r.Write("x.txt", "hello\n")
	h = newHarness(t, r, 100, 30)
	if s := squash(h.screen()); !strings.Contains(s, "x.txt ?") || !strings.Contains(s, "hello") {
		t.Errorf("no commit: %s", s)
	}

	r = cleanRepo(t)
	r.Git("checkout", "-q", "--detach")
	short := r.Git("rev-parse", "--short", "HEAD")
	r.Write("a.txt", "two\n")
	h = newHarness(t, r, 140, 30)
	if !strings.Contains(squash(h.legend()), "Compare: working tree ("+short+")") {
		t.Errorf("detached legend: %s", h.legend())
	}
}

func TestDiffCommands(t *testing.T) {
	slow(t)
	t.Parallel()
	r := cleanRepo(t)
	r.Git("checkout", "-q", "-b", "feature")
	r.Write("f.txt", "feature\n")
	r.Commit("feature")
	r.Git("checkout", "-q", "main")
	r.Write("a.txt", "staged\n")
	r.Git("add", "a.txt")
	h := newHarness(t, r, 140, 30)

	run := func(line string) {
		h.keys(":")
		h.typeText(line)
		h.keys("<CR>")
	}
	run("diff main feature")
	leg := squash(h.legend())
	if !strings.Contains(leg, "Base: main") || !strings.Contains(leg, "Compare: feature") {
		t.Errorf("legend: %s", leg)
	}
	if !strings.Contains(squash(h.screen()), "f.txt A") {
		t.Errorf("tree: %s", h.screen())
	}

	run("diff nosuch")
	if h.message() != "Not found: nosuch" || !strings.Contains(squash(h.legend()), "Compare: feature") {
		t.Errorf("message %q", h.message())
	}
	run("diff INDEX INDEX")
	if h.message() != "Base and compare are the same side" {
		t.Errorf("message %q", h.message())
	}
	run("diff a b c")
	if h.message() != "Usage: :diff [<base> [<compare>]]" {
		t.Errorf("message %q", h.message())
	}
	run("diff HEAD INDEX")
	if s := squash(h.screen()); !strings.Contains(s, "Base HEAD") || !strings.Contains(s, "a.txt M") {
		t.Errorf("staged: %s", s)
	}
	if !strings.Contains(squash(h.legend()), "Base: HEAD") || !strings.Contains(squash(h.legend()), "Compare: index (main)") {
		t.Errorf("legend: %s", h.legend())
	}
	run("diff")
	if leg := squash(h.legend()); !strings.Contains(leg, "Base: HEAD") || !strings.Contains(leg, "Compare: working tree (main)") {
		t.Errorf("legend: %s", h.legend())
	}
	if len(h.a.stack) != 1 {
		t.Errorf("stack has %d screens", len(h.a.stack))
	}
}

func TestPrompt(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 100, 30)
	prompt := func() *promptState {
		p, ok := h.a.input.(*promptState)
		if !ok {
			t.Fatal("no prompt")
		}
		return p
	}
	h.keys(":")
	h.typeText("di")
	if g := h.a.complete(prompt().in.Value()); g != "ff" {
		t.Errorf("ghost %q", g)
	}
	h.keys("<Tab>")
	if prompt().in.Value() != "diff" {
		t.Errorf("value %q", prompt().in.Value())
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Error("<Esc> did not cancel")
	}
	h.keys(":")
	h.typeText("nope")
	h.keys("<CR>")
	if h.message() != "Unknown TUI command: nope" {
		t.Errorf("message %q", h.message())
	}
	h.keys(":", "<Up>")
	if prompt().in.Value() != "nope" {
		t.Errorf("history %q", prompt().in.Value())
	}
	h.keys("<Esc>")
	h.keys(":", "q", "<CR>")
	if !h.quitRequested() {
		t.Error("no quit after :q")
	}
	h = newHarness(t, dirtyRepo(t), 100, 30)
	h.keys("<C-c>")
	if !h.quitRequested() {
		t.Error("no quit after <C-c>")
	}
	h = newHarness(t, dirtyRepo(t), 100, 30)
	h.keys(":")
	h.typeText("branches")
	h.keys("<CR>")
	if _, ok := h.top().(*tableScreen); !ok {
		t.Errorf("top view is %s", h.top().name())
	}
	h.keys(":")
	h.typeText("diff ")
	if g := h.a.complete("diff "); g != "main" {
		t.Errorf("argument ghost %q", g)
	}
	if g := h.a.complete("diff WORK"); g != "TREE" {
		t.Errorf("argument ghost %q", g)
	}
	if g := h.a.complete("diff main main"); g != "" {
		t.Errorf("third argument ghost %q", g)
	}
}

func TestSearchAndFilter(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("/")
	h.typeText("new")
	h.keys("<CR>")
	if h.message() != "2 lines match" {
		t.Errorf("message %q", h.message())
	}
	first := mustLine(t, h)
	h.keys("n")
	second := mustLine(t, h)
	if second == first {
		t.Error("n did not move")
	}
	h.keys("N")
	if mustLine(t, h) != first {
		t.Error("N did not go back")
	}
	if !strings.Contains(h.lines()[5], "/new") {
		t.Errorf("bar row: %q", h.lines()[5])
	}
	h.keys("<Esc>")
	if h.diff().dv.Search() != "" || !h.a.bodyFocus() {
		t.Error("<Esc> did not clear the search")
	}

	h.keys("/")
	h.typeText("zzzz")
	h.keys("<CR>")
	if h.message() != "No match" {
		t.Errorf("message %q", h.message())
	}
	h.keys("<Esc>")

	h.keys("<Tab>", "/")
	h.typeText("b.")
	if got := h.diff().tr.Files(); len(got) != 1 || got[0] != "b.go" {
		t.Errorf("live filter shows %v", got)
	}
	h.keys("<CR>")
	if got := h.diff().tr.Files(); len(got) != 1 {
		t.Errorf("filter shows %v", got)
	}
	h.keys("<Esc>")
	if h.diff().tr.Filter() != "" || len(h.diff().tr.Files()) != 4 {
		t.Error("<Esc> did not clear the filter")
	}
	h.keys("/")
	h.typeText("b.")
	h.keys("<Esc>")
	if h.a.input != nil || h.diff().tr.Filter() != "" {
		t.Error("<Esc> in the filter input did not remove the filter")
	}
}

func TestKeysView(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.keys("j", "j")
	line := mustLine(t, h)
	d := h.diff()
	h.keys("?")
	if !strings.Contains(squash(h.legend()), "View: changes(4) > keys") {
		t.Errorf("legend: %s", h.legend())
	}
	if s := squash(h.screen()); !strings.Contains(s, "J next hunk :changes") || !strings.Contains(s, "KEY ACTION WHERE") {
		t.Errorf("the keys view shows:\n%s", h.screen())
	}
	if h.a.geo.hasTree {
		t.Error("the file tree shows under the keys view")
	}
	rows := allKeys(keysView(t, h))
	for _, want := range [][]string{{"J", "next hunk", ":changes"}, {"", "toggle tree", "global"}, {":diff [<base> [<compare>]]", "", "command"}, {":keys", "", "command"}} {
		if !hasRow(rows, want[0], want[1], want[2]) {
			t.Errorf("the keys view has no row %q", want)
		}
	}
	h.keys("?")
	if len(h.a.stack) != 2 {
		t.Error("a second ? pushed a screen")
	}
	h.keys("<Esc>", "<Esc>")
	if h.top() != screen(d) || mustLine(t, h) != line || d.tr.Current() != "a.go" {
		t.Error("the diff screen changed")
	}
	h.keys(":")
	h.typeText("keys")
	h.keys("<CR>")
	if h.top().name() != "keys" {
		t.Error(":keys did not push")
	}
	h.keys("/")
	h.typeText("toggle tree")
	h.keys("<CR>")
	if n := keysView(t, h).tb.Len(); n != 1 {
		t.Errorf("%d rows match toggle tree", n)
	}
	h.keys("<Esc>", "<Esc>")
	if h.top() != screen(d) {
		t.Error("<Esc> did not pop the keys view")
	}
}

var sgrFg = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

func TestSyntaxColours(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 36)
	colours := map[string]bool{}
	for _, l := range strings.Split(h.raw(), "\n")[5:20] {
		for _, m := range sgrFg.FindAllStringSubmatch(l, -1) {
			for _, p := range strings.Split(m[1], ";") {
				if len(p) == 2 && (p[0] == '3' || p[0] == '9') && p[1] != '9' {
					colours[p] = true
				}
			}
		}
	}
	if len(colours) < 2 {
		t.Errorf("foreground colours in the code: %v", colours)
	}
}

func TestLargeFile(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	r.Write("big.txt", strings.Repeat(strings.Repeat("x", 999)+"\n", 1200))
	h := newHarness(t, r, 120, 36)
	h.run(h.diff().openPath(h.a, "big.txt", 0))
	d := h.diff()
	if d.dv.File().Path != "big.txt" || !d.dv.File().Partial {
		t.Fatalf("big file not partial: %q %v", d.dv.File().Path, d.dv.File().Partial)
	}
	full := d.dv.FullFile()
	h.keys("z")
	if d.dv.FullFile() != full {
		t.Error("z changed the large file")
	}

	r.Write("long.txt", strings.Repeat("y\n", highlightLines()))
	h.keys("<C-l>")
	h.run(h.diff().openPath(h.a, "long.txt", 0))
	if !h.diff().dv.File().Partial {
		t.Error("a file of many lines is not partial")
	}
}

func highlightLines() int { return 20001 }

func TestStaleResult(t *testing.T) {
	t.Parallel()
	a := New(Options{}).(*Model)
	first := load(a, "k", func(context.Context) (int, error) { return 1, nil })
	second := load(a, "k", func(context.Context) (int, error) { return 2, nil })
	m2 := second().(loaded[int])
	m1 := first().(loaded[int])
	if !a.current(m2.key, m2.seq) || a.current(m1.key, m1.seq) {
		t.Error("current does not tell the newest result")
	}
	if a.current("other", 1) {
		t.Error("an unknown key is current")
	}

	h := newHarness(t, dirtyRepo(t), 100, 30)
	d := h.diff()
	stale := loaded[[]git.FileChange]{key: d.key("files"), seq: h.a.seqs[d.key("files")] - 1}
	h.send(stale)
	if len(d.files) != 4 || d.tr.Len() != 4 {
		t.Error("the screen applied a stale result")
	}
	fresh := loaded[[]git.FileChange]{key: d.key("files"), seq: h.a.seqs[d.key("files")], value: []git.FileChange{{Path: "only.txt", Status: 'M'}}}
	h.send(fresh)
	if len(d.files) != 1 {
		t.Error("the screen dropped a current result")
	}
}

func TestGeometry(t *testing.T) {
	t.Parallel()
	repo := dirtyRepo(t)
	sizes := [][2]int{{0, 0}, {1, 1}, {10, 3}, {40, 10}, {59, 20}, {60, 20}, {80, 24}, {200, 50}, {300, 80}}
	states := map[string]func(h *harness){
		"diff":   func(h *harness) {},
		"prompt": func(h *harness) { h.keys(":"); h.typeText("di") },
		"search": func(h *harness) { h.keys("/"); h.typeText("x") },
		"keys":   func(h *harness) { h.keys("?") },
		"hidden": func(h *harness) { h.keys("t") },
		"tree":   func(h *harness) { h.keys("<Tab>") },
		"menu": func(h *harness) {
			h.a.openMenu(overlayMenu(), func(string) tea.Cmd { return nil })
		},
		"confirm": func(h *harness) { h.a.askConfirm("Discard", []string{"file a.go", "3 lines"}, "Discard", nil) },
		"textbox": func(h *harness) { h.a.openTextBox("Comment", "text", nil) },
		"message": func(h *harness) { h.keys("J", "J", "J", "J", "J") },
	}
	for _, sz := range sizes {
		for name, setup := range states {
			for _, side := range []string{"right", "left"} {
				t.Run(fmt.Sprintf("%dx%d/%s/%s", sz[0], sz[1], name, side), func(t *testing.T) {
					t.Parallel()
					cfg := testConfig()
					cfg.Tree.Side = side
					h := newHarnessConfig(t, repo, sz[0], sz[1], cfg)
					setup(h)
					h.send(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
					h.screen()
					h.keys("<Esc>")
					h.screen()
				})
			}
		}
	}
}

func TestHostileText(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("e\x1bx.txt", "plain\n")
	r.Write("evil.txt", "a\x1b]52;c;QQ==\x07b\n")
	h := newHarness(t, r, 100, 30)
	check := func() {
		t.Helper()
		raw := sgrFg.ReplaceAllString(h.raw(), "")
		if strings.ContainsAny(raw, "\x1b\x07") {
			t.Errorf("control characters in the view: %q", raw)
		}
	}
	check()
	h.keys("<Tab>", "J")
	check()
	if h.diff().tr.Current() != "evil.txt" {
		t.Errorf("current %q", h.diff().tr.Current())
	}
	if !strings.Contains(h.screen(), "]52;c;QQ==") {
		t.Error("the content is not visible as text")
	}
	h.keys("<Tab>", "y")
	check()
}

func TestCommandCompletionOfCommitsAndChanges(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 24)
	for in, want := range map[string]string{"c": "ommits", "co": "mmits", "ch": "anges", "chan": "ges", "changes": ""} {
		if got := h.a.complete(in); got != want {
			t.Errorf("complete(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"c": "commits", "ch": "changes"} {
		h.keys(":")
		h.typeText(in)
		h.keys("<Tab>")
		if got := h.a.input.(*promptState).in.Value(); got != want {
			t.Errorf("prompt %q after <Tab> on %q", got, in)
		}
		h.keys("<Esc>")
	}
}

func TestCompleteReviewSubcommands(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 24)
	for line, want := range map[string]string{
		"review ":           "clear",
		"review cl":         "ear",
		"review clear ":     "all",
		"review clear a":    "ll",
		"review clear all ": "",
		"review other ":     "",
	} {
		if got := h.a.complete(line); got != want {
			t.Errorf("complete(%q) = %q, want %q", line, got, want)
		}
	}
	h.keys(":")
	h.typeText("review cl")
	h.keys("<Tab>")
	if got := h.a.input.(*promptState).in.Value(); got != "review clear" {
		t.Errorf("prompt %q after <Tab>", got)
	}
}
