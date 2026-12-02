package app

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/overlay"
)

func TestFilterInEachTable(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~2")
	r.Git("tag", "v2", "main~1")
	r.Write("stashed.txt", "x\n")
	r.Git("stash", "push", "-u", "-q")
	h := newTableHarness(t, r, 120, 24)
	cases := []struct{ cmd, text, want, gone string }{
		{"branches", "feat", "feature", "main"},
		{"tags", "v2", "v2", "v1"},
		{"commits", "second", "second commit", "third commit"},
		{"stash", "WIP", "stash@{0}", "No matches"},
	}
	for _, c := range cases {
		h.command(c.cmd)
		h.keys("/")
		h.typeText(c.text)
		h.keys("<CR>")
		if got := h.lines()[5]; !strings.Contains(got, "/"+c.text) {
			t.Errorf("%s: bar row is %q", c.cmd, got)
		}
		h.has(c.want)
		if c.gone != "No matches" && strings.Contains(h.tableText(), c.gone) {
			t.Errorf("%s: the table still shows %q:\n%s", c.cmd, c.gone, h.tableText())
		}
		h.keys("<Esc>")
		if h.table().tb.Filter() != "" {
			t.Errorf("%s: <Esc> keeps the filter", c.cmd)
		}
		if strings.Contains(h.lines()[5], "/"+c.text) {
			t.Errorf("%s: the bar keeps the label", c.cmd)
		}
	}
}

func TestFilterWithNoMatch(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.keys("/")
	h.typeText("zzz")
	h.has("No matches")
	h.keys("<Esc>")
	h.has("feature")
}

func TestFilterIsLiveAndFollowsPreview(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	h.keys("/")
	h.typeText("Staged")
	h.settle()
	if h.cursorID() != idStaged {
		t.Errorf("cursor is on %q", h.cursorID())
	}
	h.has("s.txt A")
	h.hasNot("a.txt M")
}

func TestFilterOfPreviewTree(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("commits")
	h.keys("G")
	h.settle()
	h.keys("<Tab>", "/")
	h.typeText("b.txt")
	h.keys("<CR>")
	h.has("/b.txt", "b.txt A")
	h.hasNot("a.txt A")
	if h.table().tb.Filter() != "" {
		t.Error("the filter went to the table")
	}
	h.keys("<Esc>")
	if h.table().tr.Filter() != "" || h.table().bodyFocused {
		t.Error("the first <Esc> must remove the tree filter and keep the focus")
	}
	h.keys("<Esc>")
	if h.table().bodyFocused || len(h.a.stack) != 1 {
		t.Error("the second <Esc> must pop the view and keep the pane")
	}
	h.keys("<Esc>")
	if len(h.a.stack) != 1 {
		t.Error("<Esc> popped the last view")
	}
}

func TestTableEscapeOrder(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("b", "V", "j", "/")
	h.typeText("commit")
	h.keys("<CR>")
	h.keys("<Esc>")
	if h.table().tb.HasSelection() || h.table().tb.Filter() == "" || !h.a.tables.mark.set() {
		t.Error("first <Esc> must remove the selection only")
	}
	h.keys("<Esc>")
	if h.table().tb.Filter() != "" || !h.a.tables.mark.set() {
		t.Error("second <Esc> must remove the filter only")
	}
	h.keys("<Esc>")
	if h.a.tables.mark.set() {
		t.Error("third <Esc> must remove the mark")
	}
	h.keys("<Tab>")
	h.keys("<Esc>")
	if len(h.a.stack) != 1 || h.table().bodyFocused {
		t.Error("fourth <Esc> must pop the view and keep the pane")
	}
}

func TestRefreshKeepsCursorAndShowsNewRows(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("j")
	id := h.cursorID()
	r.Write("n.txt", "new\n")
	r.Commit("brand new commit")
	h.poll()
	h.has("brand new commit")
	if h.cursorID() != id {
		t.Errorf("cursor moved from %q to %q", id, h.cursorID())
	}
	h.legendHas("commits(4)")

	h.command("branches")
	h.moveTo("refs/heads/feature")
	r.Git("branch", "late", "main")
	h.poll()
	h.has("late")
	if h.cursorID() != "refs/heads/feature" {
		t.Errorf("cursor is on %q", h.cursorID())
	}
}

func TestRefreshReloadsPreview(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.has("a.txt M")
	r.Write("extra.txt", "x\n")
	h.keys("<C-l>")
	h.has("extra.txt ?")
}

func TestBranchDisappears(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	r.Git("branch", "-D", "-q", "feature")
	h.keys("<CR>")
	if got := h.message(); got != "Not found: feature" {
		t.Errorf("message is %q", got)
	}
	if _, ok := h.top().(*tableScreen); !ok || len(h.a.stack) != 1 {
		t.Fatal("the table is not the only view")
	}
	h.hasNot("feature commit")
}

func TestNoCommonAncestor(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("checkout", "-q", "--orphan", "other")
	r.Git("rm", "-rf", "-q", ".")
	r.Write("o.txt", "orphan\n")
	r.Commit("orphan commit")
	r.Git("checkout", "-q", "main")
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/other")
	h.keys("<CR>")
	if got := h.message(); got != "No common ancestor" {
		t.Errorf("message is %q", got)
	}
	if _, ok := h.top().(*tableScreen); !ok {
		t.Error("the table is not the top view")
	}
}

func TestControlBytesInData(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	evil := "\x1b]52;c;QQ==\x07evil"
	r.Write("e.txt", "e\n")
	r.Commit("subject " + evil)
	r.Git("tag", "-a", "tagged", "-m", "tag "+evil)
	r.Write("p\x1b]0;x\x07.txt", "x\n")
	h := newTableHarness(t, r, 120, 24)
	check := func(what string) {
		t.Helper()
		raw := h.raw()
		for _, bad := range []string{"\x1b]", "\x07", "\x9b"} {
			if strings.Contains(raw, bad) {
				t.Errorf("%s: view has the sequence %q", what, bad)
			}
		}
	}
	h.command("commits")
	check("commits")
	h.has("subject ?]52;c;QQ==?evil")
	h.keys("s")
	check("message")
	h.keys("<Esc>")
	h.command("tags")
	check("tags")
	h.keys("s")
	check("tag message")
	h.keys("<Esc>")
	h.command("branches")
	check("branches")
}

func TestTableGeometry(t *testing.T) {
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~1")
	r.Write("stashed.txt", "x\n")
	r.Git("stash", "push", "-u", "-q")
	sizes := [][2]int{{0, 0}, {1, 1}, {40, 10}, {80, 24}, {200, 50}}
	for _, sz := range sizes {
		t.Run(fmt.Sprint(sz), func(t *testing.T) {
			t.Parallel()
			h := newTableHarness(t, r, sz[0], sz[1])
			for _, cmd := range []string{"branches", "tags", "commits", "stash"} {
				h.command(cmd)
				h.raw()
				h.keys("j", "<Tab>", "j", "<Tab>", "V", "/")
				h.typeText("a")
				h.raw()
				h.keys("<Esc>", "<Esc>", "<Esc>")
				h.keys("s", "<Esc>", "<CR>")
				h.raw()
				h.keys("<Esc>", "<Esc>")
				h.raw()
			}
		})
	}
}

func TestWheelAndClick(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	many(t, r, 30)
	h := newTableHarness(t, r, 120, 14)
	h.command("commits")
	s := h.table()
	first := h.cursorID()
	s.wheel(h.a, "body", 3)
	h.send(nil)
	h.settle()
	if h.cursorID() == first {
		t.Error("the wheel did not move the cursor")
	}
	if s.pvKey == "" {
		t.Error("no preview key")
	}
	want := s.pvKey
	if cur, _ := s.previewTarget(); pairKey(cur.pair) != want {
		t.Error("the preview does not follow the wheel")
	}
	cmd := s.click(h.a, "body", 2, false)
	h.run(cmd)
	rows := s.tb.Selected()
	if len(rows) != 1 {
		t.Fatal("no cursor row")
	}
	if rows[0].ID == first {
		t.Error("the click did not move the cursor")
	}
	h.run(s.click(h.a, "body", 0, true))
	if _, ok := h.top().(*tableScreen); !ok {
		t.Error("a click on the header opened a view")
	}
	h.run(s.click(h.a, "body", 3, true))
	if _, ok := h.top().(*diffScreen); !ok {
		t.Fatal("a double click did not open the diff view")
	}
	h.keys("<Esc>", "<Esc>")
	s = h.table()
	h.run(s.click(h.a, "tree", 1, false))
	if h.a.bodyFocus() {
		t.Error("a click in the tree kept the focus in the body")
	}
	s.wheel(h.a, "tree", 1)
	h.run(s.click(h.a, "tree", 1, true))
	if _, ok := h.top().(*diffScreen); !ok {
		t.Fatal("a double click on a file did not open the diff view")
	}
}

type yankMenu interface {
	yank(a *Model) (overlay.Menu, func(id string) tea.Cmd)
}

func (h *harness) openYank() {
	h.t.Helper()
	y, ok := h.a.top().(yankMenu)
	if !ok {
		h.t.Fatal("the top view has no yank method")
	}
	menu, pick := y.yank(h.a)
	h.a.openMenu(menu, pick)
	h.send(nil)
}

func (h *harness) yankKey(key string) string {
	h.t.Helper()
	before := len(h.copied())
	h.openYank()
	h.keys(key)
	if len(h.copied()) != before+1 {
		h.t.Fatalf("yank %s copied %d texts", key, len(h.copied())-before)
	}
	return h.copied()[before]
}

func TestYankMenuChoices(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1")
	r.Write("st.txt", "x\n")
	r.Git("stash", "push", "-u", "-q")
	h := newTableHarness(t, r, 120, 24)
	cases := []struct {
		cmd  string
		want []string
	}{
		{"branches", []string{"branch name", "full hash"}},
		{"tags", []string{"tag name", "full hash"}},
		{"commits", []string{"short hash", "full hash", "subject", "message", "patch"}},
		{"stash", []string{"stash name"}},
	}
	for _, c := range cases {
		h.command(c.cmd)
		h.openYank()
		h.legendHas(c.want...)
		h.keys("<Esc>")
		if h.a.input != nil {
			t.Errorf("%s: the menu stays open", c.cmd)
		}
	}
}

func TestYankBranchesTagsStash(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~1")
	r.Write("st.txt", "x\n")
	r.Git("stash", "push", "-u", "-q")
	h := newTableHarness(t, r, 120, 24)
	h.command("branches")
	h.moveTo("refs/heads/feature")
	if got := h.yankKey("y"); got != "feature" {
		t.Errorf("branch name %q", got)
	}
	if got, want := h.yankKey("h"), r.Git("rev-parse", "feature"); got != want {
		t.Errorf("branch hash %q, want %q", got, want)
	}
	h.keys("gg", "V", "G")
	if got := h.yankKey("y"); got != "main\nfeature" {
		t.Errorf("selection of rows without a ref: %q", got)
	}
	h.keys("<Esc>", "gg")
	h.openYank()
	h.keys("y")
	if got := h.message(); got != "No ref on this row" {
		t.Errorf("message is %q", got)
	}

	h.command("tags")
	if got := h.yankKey("y"); got != "v1" {
		t.Errorf("tag name %q", got)
	}
	if got, want := h.yankKey("h"), r.Git("rev-parse", "main~1"); got != want {
		t.Errorf("tag hash %q, want %q", got, want)
	}
	h.command("stash")
	if got := h.yankKey("y"); got != "stash@{0}" {
		t.Errorf("stash name %q", got)
	}
}

func TestYankCommits(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Write("body.txt", "x\n")
	r.Commit("with a body\n\nfirst body line\nsecond body line")
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	head := r.Git("rev-parse", "HEAD")
	if got := h.yankKey("y"); got != head[:len(got)] || len(got) < 7 {
		t.Errorf("short hash %q", got)
	}
	if got := h.yankKey("h"); got != head {
		t.Errorf("hash %q", got)
	}
	if got := h.yankKey("s"); got != "with a body" {
		t.Errorf("subject %q", got)
	}
	if got := h.yankKey("m"); got != "with a body\n\nfirst body line\nsecond body line" {
		t.Errorf("message %q", got)
	}
	patch := h.yankKey("p")
	if !strings.Contains(patch, "+x") || !strings.Contains(patch, "body.txt") {
		t.Errorf("patch %q", patch)
	}
	applyCheck(t, r, "HEAD~1", patch)

	h.keys("V", "j", "j")
	if got := h.yankKey("s"); strings.Count(got, "\n") != 2 || !strings.HasPrefix(got, "with a body\nthird commit\nsecond commit") {
		t.Errorf("subjects of a selection %q", got)
	}
	if got := h.yankKey("h"); len(strings.Split(got, "\n")) != 3 {
		t.Errorf("hashes of a selection %q", got)
	}
	msgs := h.yankKey("m")
	if !strings.Contains(msgs, "second body line\n\nthird commit\n\nsecond commit") {
		t.Errorf("messages of a selection %q", msgs)
	}
	rangePatch := h.yankKey("p")
	if !strings.Contains(rangePatch, "c2.txt") || !strings.Contains(rangePatch, "body.txt") {
		t.Errorf("range patch %q", rangePatch)
	}
	applyCheck(t, r, "HEAD~3", rangePatch)
}

func TestYankRootCommitPatch(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("G")
	patch := h.yankKey("p")
	if !strings.Contains(patch, "new file mode") {
		t.Errorf("patch of the root commit %q", patch)
	}
	applyCheck(t, testutil.NewRepo(t), "", patch)
}

// applyCheck runs git apply --check in a checkout of rev, or in r when rev is empty.
func applyCheck(t *testing.T, r *testutil.Repo, rev, patch string) {
	t.Helper()
	dir := r.Dir
	if rev != "" {
		dir = t.TempDir()
		r.Git("worktree", "add", "--detach", "-q", dir, rev)
	}
	cmd := exec.Command("git", "apply", "--check", "-")
	cmd.Dir = dir
	cmd.Env = r.Env()
	cmd.Stdin = strings.NewReader(patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("git apply --check at %q: %v\n%s", rev, err, out)
	}
}

func TestYankTreePath(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	h := newTableHarness(t, r, 120, 24)
	h.command("commits")
	h.keys("G")
	h.settle()
	h.keys("<Tab>", "gg")
	if got := h.yankKey("y"); got != "dir" {
		t.Errorf("directory path %q", got)
	}
	h.keys("j")
	if got := h.yankKey("f"); got != "dir/b.txt" {
		t.Errorf("file path %q", got)
	}
	h.keys("gg", "V", "G")
	if got := h.yankKey("y"); got != "dir/b.txt\na.txt" {
		t.Errorf("selection of files %q", got)
	}
}

func TestStalePreviewResultIsDropped(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 24)
	h.command("branches")
	s := h.table()
	h.keys("j")
	h.settle()
	key := s.key("preview")
	stale := loaded[previewResult]{
		key: key, seq: h.a.seqs[key] - 1,
		value: previewResult{key: s.pvKey, files: nil},
	}
	h.send(stale)
	h.has("s.txt A")
	fresh := loaded[previewResult]{key: key, seq: h.a.seqs[key] + 5, value: previewResult{key: "other"}}
	h.send(fresh)
	h.has("s.txt A")
}

func TestHelpListsTableKeys(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newTableHarness(t, branchRepo(t), 120, 40)
	h.command("tags")
	h.keys("?")
	h.has("Keys of the view tags (table)", "mark-base", "show-message", "(file tree)")
}
