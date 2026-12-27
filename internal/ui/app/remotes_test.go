package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/text"
)

// fakeRemote adds a remote with a URL that no test uses, and one remote branch for each name.
func fakeRemote(r *testutil.Repo, name, url string, branches ...string) {
	r.Git("remote", "add", name, url)
	head := rev(r, "HEAD")
	for _, b := range branches {
		r.Git("update-ref", "refs/remotes/"+name+"/"+b, head)
	}
}

// addBareRemote adds a remote with a local bare repository that has main, and fetches it.
func addBareRemote(t *testing.T, r *testutil.Repo, name string) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), name+".git")
	r.Git("init", "-q", "--bare", "-b", "main", bare)
	r.Git("remote", "add", name, bare)
	r.Git("push", "-q", name, "main")
	return bare
}

func plainRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	configRepo(t, r)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	return r
}

func remotesAt(t *testing.T, r *testutil.Repo, width int) *harness {
	t.Helper()
	h := newTableHarness(t, r, width, 40)
	h.command("remotes")
	return h
}

func (h *harness) remotes() *remotesScreen {
	h.t.Helper()
	s, ok := h.a.top().(*remotesScreen)
	if !ok {
		h.t.Fatalf("top screen is %s", h.a.top().name())
	}
	return s
}

func (h *harness) remoteCursor() string {
	h.t.Helper()
	r, _ := h.remotes().tb.Cursor()
	return r.ID
}

func (h *harness) remoteRowIDs() []string {
	h.t.Helper()
	var ids []string
	for _, l := range h.bodyLines()[1:] {
		if f := strings.Fields(l); len(f) > 0 {
			ids = append(ids, f[0])
		}
	}
	return ids
}

func remoteNames(r *testutil.Repo) string {
	return strings.ReplaceAll(r.Git("remote"), "\n", " ")
}

func refsOf(r *testutil.Repo, prefix string) string {
	return strings.ReplaceAll(r.Git("for-each-ref", "--format=%(refname)", prefix), "\n", " ")
}

func TestRemotesWithNoRemote(t *testing.T) {
	t.Parallel()
	h := remotesAt(t, plainRepo(t), 120)
	h.has("No remotes")
	if got := h.a.viewPath(); got != "remotes(0)" {
		t.Errorf("view path %q", got)
	}
	depth := len(h.a.stack)
	h.keys("<CR>")
	if len(h.a.stack) != depth {
		t.Errorf("<CR> with no row pushed a view")
	}
	h.keys("f")
	h.wantExactMessage("No remote under the cursor")
	h.keys("<C-x>")
	h.wantExactMessage("No remote under the cursor")
	h.wantIdle()
}

func TestRemotesTableWithOneRemote(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/a.git", "main", "topic")
	h := remotesAt(t, r, 120)
	h.has("REMOTE", "URL", "BRANCHES", "origin", "https://example.invalid/a.git")
	h.hasNot("PUSH URL", "No remotes", "Working tree against HEAD")
	rows := h.bodyLines()
	if got := squash(rows[1]); got != "origin https://example.invalid/a.git 2" {
		t.Errorf("row %q", got)
	}
	if got := h.a.viewPath(); got != "remotes(1)" {
		t.Errorf("view path %q", got)
	}
	if h.a.geo.hasTree || h.a.rects.tree.W != 0 {
		t.Errorf("the remotes table has a tree")
	}
	if h.remotes().tree() != nil {
		t.Error("the remotes table owns a tree")
	}
}

func TestRemotesTableWithSeveralRemotes(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "zed", "https://example.invalid/z.git")
	fakeRemote(r, "origin", "https://example.invalid/o.git", "main")
	fakeRemote(r, "mid", "https://example.invalid/m.git", "a", "b", "c")
	r.Git("config", "--add", "remote.mid.url", "https://example.invalid/m2.git")
	r.Git("config", "--add", "remote.mid.url", "https://example.invalid/m3.git")
	h := remotesAt(t, r, 120)
	want := strings.Fields(r.Git("remote"))
	if got := h.remoteRowIDs(); strings.Join(got, " ") != strings.Join(want, " ") || len(want) != 3 {
		t.Errorf("rows %v, want the order of git remote %v", got, want)
	}
	flat := map[string]string{}
	for _, l := range h.bodyLines()[1:] {
		if f := strings.Fields(l); len(f) > 0 {
			flat[f[0]] = squash(l)
		}
	}
	for name, row := range map[string]string{
		"mid":    "mid https://example.invalid/m.git (+2) 3",
		"origin": "origin https://example.invalid/o.git 1",
		"zed":    "zed https://example.invalid/z.git 0",
	} {
		if flat[name] != row {
			t.Errorf("row of %s is %q, want %q", name, flat[name], row)
		}
	}
	if got := h.a.viewPath(); got != "remotes(3)" {
		t.Errorf("view path %q", got)
	}
}

func TestRemotesPushURLColumnShowsOnlyWithAValue(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "one", "https://example.invalid/one.git")
	fakeRemote(r, "two", "https://example.invalid/two.git")
	h := remotesAt(t, r, 140)
	h.hasNot("PUSH URL")
	r.Git("remote", "set-url", "--push", "two", "ssh://git@example.invalid/two-push.git")
	h.keys("<C-l>")
	h.has("PUSH URL", "ssh://git@example.invalid/two-push.git")
	var one, two string
	for _, l := range h.bodyLines()[1:] {
		switch f := strings.Fields(l); {
		case len(f) > 0 && f[0] == "one":
			one = squash(l)
		case len(f) > 0 && f[0] == "two":
			two = squash(l)
		}
	}
	if one != "one https://example.invalid/one.git 0" {
		t.Errorf("the row with no push URL: %q", one)
	}
	if two != "two https://example.invalid/two.git ssh://git@example.invalid/two-push.git 0" {
		t.Errorf("the row with a push URL: %q", two)
	}
	r.Git("config", "--unset", "remote.two.pushurl")
	h.keys("<C-l>")
	h.hasNot("PUSH URL")
}

func TestRemotesShowNoSecretInTheCellTheFilterOrTheYank(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "a", "https://tok:SECRETPW@example.invalid/a.git?private_token=SECRETQ")
	r.Git("remote", "set-url", "--push", "a", "https://example.invalid/p.git#SECRETF")
	fakeRemote(r, "b", "https://SECRETUSER@example.invalid/b.git")
	fakeRemote(r, "c", "ssh://short/c.git")
	r.Git("config", "url.https://ins:SECRETINS@example.invalid/.insteadOf", "ssh://short/")
	h := remotesAt(t, r, 160)
	h.has("PUSH URL", "https://example.invalid/a.git", "https://example.invalid/p.git", "https://example.invalid/b.git", "https://example.invalid/c.git")
	h.hasNot("SECRET", "private_token")
	for _, q := range []string{"SECRET", "private_token", "tok:", "ins:"} {
		h.keys("/")
		h.typeText(q)
		h.keys("<CR>")
		if n := h.remotes().tb.Len(); n != 0 {
			t.Errorf("the filter %q matches %d rows", q, n)
		}
		h.keys("<Esc>")
	}
	h.keys("gg", "V", "G", "yu")
	got := h.copied()
	if len(got) != 1 || got[0] != "https://example.invalid/a.git\nhttps://example.invalid/b.git\nhttps://example.invalid/c.git" {
		t.Errorf("yu copied %q", got)
	}
}

func TestRemotesPushURLCellIsEmptyWhenOnlyTheCredentialDiffers(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "a", "https://user:one@example.invalid/a.git")
	r.Git("remote", "set-url", "--push", "a", "https://user:two@example.invalid/a.git")
	h := remotesAt(t, r, 160)
	h.hasNot("PUSH URL")
}

// remotesPushWidth is the least width at which PUSH URL shows when the URL is 56 cells wide: the URL column keeps 20 cells at least.
const remotesPushWidth = 82

func TestRemotesColumnsFollowTheWidth(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/some/long/path/to/the/repository.git", "main")
	r.Git("remote", "set-url", "--push", "origin", "ssh://git@example.invalid/some/long/path/to/the/repository.git")
	h := remotesAt(t, r, 140)
	shows := func(col string) bool { return strings.Contains(h.bodyLines()[0], col) }
	var least = map[string]int{}
	for w := 140; w >= 20; w-- {
		h.resize(w, 40)
		for _, col := range []string{"REMOTE", "URL", "PUSH URL", "BRANCHES"} {
			if shows(col) {
				least[col] = w
			}
		}
	}
	if least["PUSH URL"] != remotesPushWidth || least["URL"] == 0 || least["BRANCHES"] == 0 || least["REMOTE"] == 0 {
		t.Errorf("columns show down to %v cells, want PUSH URL down to %d and the other columns down to the least width", least, remotesPushWidth)
	}
}

func TestRemotesFilter(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git")
	fakeRemote(r, "upstream", "https://example.invalid/u.git")
	fakeRemote(r, "fork", "https://example.invalid/f.git")
	h := remotesAt(t, r, 120)
	h.keys("/")
	h.typeText("up")
	h.keys("<CR>")
	if got := h.remoteRowIDs(); strings.Join(got, " ") != "upstream" {
		t.Fatalf("rows %v", got)
	}
	h.has("/up")
	h.keys("<Esc>")
	if got := h.remoteRowIDs(); len(got) != 3 || h.remotes().tb.Filter() != "" {
		t.Errorf("the first <Esc> must clear the filter: rows %v", got)
	}
}

func TestRemotesSelectionAndEsc(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "a", "https://example.invalid/a.git")
	fakeRemote(r, "b", "https://example.invalid/b.git")
	h := remotesAt(t, r, 120)
	h.keys("V", "j")
	if got := len(h.remotes().selectedRemotes()); got != 2 {
		t.Fatalf("%d selected", got)
	}
	h.keys("<Esc>")
	if h.remotes().tb.HasSelection() || h.top().name() != "remotes" {
		t.Error("<Esc> must only clear the selection")
	}
	h.keys("G")
	if h.remoteCursor() != "b" {
		t.Errorf("cursor on %q", h.remoteCursor())
	}
	h.keys("gg")
	if h.remoteCursor() != "a" {
		t.Errorf("cursor on %q", h.remoteCursor())
	}
}

func TestRemotesRefreshKeepsTheCursorRow(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "b", "https://example.invalid/b.git")
	fakeRemote(r, "c", "https://example.invalid/c.git")
	h := remotesAt(t, r, 120)
	h.keys("j")
	if h.remoteCursor() != "c" {
		t.Fatalf("cursor on %q", h.remoteCursor())
	}
	r.Git("remote", "add", "a", "https://example.invalid/a.git")
	h.keys("<C-l>")
	if got := h.remoteRowIDs(); strings.Join(got, " ") != "a b c" {
		t.Errorf("rows %v", got)
	}
	if h.remoteCursor() != "c" {
		t.Errorf("the cursor moved to %q", h.remoteCursor())
	}
	r.Git("remote", "set-url", "c", "https://example.invalid/new.git")
	before := h.loadCount("remotes.")
	h.send(statusPolled{gen: h.a.pollGen, sig: "x"})
	h.run(h.a.refreshAll(refreshStatus))
	if h.loadCount("remotes.") != before {
		t.Error("a status refresh reloaded the remotes")
	}
	h.has("https://example.invalid/c.git")
	h.run(h.a.refreshAll(refreshRefs))
	h.has("https://example.invalid/new.git")
	h.run(h.a.refreshAll(refreshFull))
	if h.loadCount("remotes.") != before+2 {
		t.Errorf("loads %d, want %d", h.loadCount("remotes."), before+2)
	}
}

func TestRemotesRefreshAfterAGitCommand(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "a", "https://example.invalid/a.git")
	h := remotesAt(t, r, 120)
	h.rawGitTerm("remote add zz https://example.invalid/zz.git")
	r.Git("remote", "add", "zz", "https://example.invalid/zz.git")
	h.send(h.editorDoneFor(0, nil))
	if got := h.remoteRowIDs(); strings.Join(got, " ") != "a zz" {
		t.Errorf("rows %v", got)
	}
}

func TestRemotesCommandAndViewsRow(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git")
	h := newTableHarness(t, r, 140, 40)
	if got := h.a.complete("rem"); got != "otes" {
		t.Errorf("completion of rem = %q", got)
	}
	h.command("tags")
	h.command("remotes")
	if len(h.a.stack) != 1 || h.top().name() != "remotes" {
		t.Errorf("the command left %d views, top %s", len(h.a.stack), h.top().name())
	}
	h.keys("<C-a>")
	h.has(":remotes", "The remotes of the repository.")
	h.viewsTable().tb.SelectID("remotes")
	h.keys("<CR>")
	if h.top().name() != "remotes" {
		t.Errorf("the views table opened %s", h.top().name())
	}
	h.keys("<C-a>")
	if got := h.viewsCursor(); got != "remotes" {
		t.Errorf("the views table starts on %q, want remotes", got)
	}
	h.command("remotes extra")
	h.wantExactMessage("Usage: :remotes")
}

func TestRemotesViewsRowOrder(t *testing.T) {
	t.Parallel()
	var names []string
	for _, v := range viewRows(toolsOnPath("gh", "glab")) {
		names = append(names, v.name)
	}
	want := "diff branches tags commits changes stash pr mr review remotes keys"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("views %q, want %q", got, want)
	}
}

func TestRemotesKeysView(t *testing.T) {
	t.Parallel()
	h := remotesAt(t, plainRepo(t), 140)
	text := keysText(h)
	for _, want := range []string{":remotes", "remove"} {
		if !strings.Contains(text, want) {
			t.Errorf("the keys view lacks %q", want)
		}
	}
	h.keys("?")
	if keysView(t, h).tb.Filter() != ":remotes" {
		t.Errorf("filter %q", keysView(t, h).tb.Filter())
	}
	h.has("remove")
}

func TestRemotesRawVarsHaveNoRefAndNoHash(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	h := remotesAt(t, r, 120)
	vars := h.a.rawVars()
	for _, name := range []string{"REF", "HASH", "HASHES", "FIRST", "LAST"} {
		if v, ok := vars[name]; ok {
			t.Errorf("%s = %q in the remotes table", name, v)
		}
	}
	if vars["REMOTE"] != "origin" || vars["BRANCH"] != "main" {
		t.Errorf("REMOTE and BRANCH must keep their sense: %v", vars)
	}
}

func TestRemotesYankMenu(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "one", "https://example.invalid/one.git")
	fakeRemote(r, "two", "https://example.invalid/two.git")
	r.Git("config", "--add", "remote.two.url", "https://example.invalid/two-b.git")
	fakeRemote(r, "zero", "")
	h := remotesAt(t, r, 120)
	h.keys("y")
	h.has("remote name", "URL")
	h.keys("<Esc>")
	h.keys("yy")
	if got := h.copied(); len(got) != 1 || got[0] != "one" {
		t.Errorf("yy copied %q", got)
	}
	h.keys("yu")
	if got := h.copied(); got[len(got)-1] != "https://example.invalid/one.git" {
		t.Errorf("yu copied %q", got)
	}
	h.keys("j", "yu")
	if got := h.copied(); got[len(got)-1] != "https://example.invalid/two.git" {
		t.Errorf("yu on a remote with two URLs copied %q, want the first URL with no (+n)", got[len(got)-1])
	}
	h.keys("gg", "V", "j", "j", "yy")
	if got := h.copied(); got[len(got)-1] != "one\ntwo\nzero" {
		t.Errorf("yy with a selection copied %q", got[len(got)-1])
	}
	h.keys("yu")
	if got := h.copied(); got[len(got)-1] != "https://example.invalid/one.git\nhttps://example.invalid/two.git" {
		t.Errorf("yu with a selection copied %q", got[len(got)-1])
	}
	h.keys("<Esc>", "G", "yu")
	h.wantExactMessage("Nothing to copy")
}

func TestRemotesYankKeysRows(t *testing.T) {
	t.Parallel()
	h := remotesAt(t, plainRepo(t), 140)
	text := keysText(h)
	for _, want := range []string{"yy  yank menu: remote name  :remotes", "yu  yank menu: URL  :remotes"} {
		if !strings.Contains(text, want) {
			t.Errorf("the keys view lacks %q", want)
		}
	}
}

func TestRemotesMouse(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "a", "https://example.invalid/a.git", "main")
	fakeRemote(r, "b", "https://example.invalid/b.git")
	fakeRemote(r, "c", "https://example.invalid/c.git")
	m := newMouseHarness(t, r, 100, 30)
	m.command("remotes")
	m.screen()
	y := m.a.geo.bodyY + 1
	m.click(5, y+1)
	if m.remoteCursor() != "b" {
		t.Fatalf("a click put the cursor on %q", m.remoteCursor())
	}
	if m.top().name() != "remotes" {
		t.Fatal("the click changed the view")
	}
	m.doubleClick(5, y)
	s, ok := m.top().(*tableScreen)
	if !ok || s.remote != "a" {
		t.Fatalf("a double click gave %s, want the branches of a", m.top().name())
	}
	if got := m.a.viewPath(); got != "remotes(3) > branches(1) a" {
		t.Errorf("view path %q", got)
	}
}

func TestRemotesHorizontalKeysMoveTheBody(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/"+strings.Repeat("long/", 30)+"r.git")
	h := newHarness(t, r, 40, 20)
	h.command("remotes")
	h.keys("L")
	if h.x() == 0 {
		t.Error("L did not move the body")
	}
	h.keys("0")
	if h.x() != 0 {
		t.Error("0 did not move the body to the start")
	}
}

func TestRemotesLoadFailureAndFirstLoad(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git")
	h := newTableHarness(t, r, 120, 40)
	h.keys(":")
	h.typeText("remotes")
	cmd := h.hold(keyMsg("<CR>"))
	if !h.remotes().firstPending() {
		t.Fatal("the table is not loading")
	}
	h.keys("f")
	h.wantExactMessage("The view is loading.")
	h.keys("<C-x>")
	h.wantExactMessage("The view is loading.")
	h.wantIdle()
	h.run(cmd)
	if h.remotes().firstPending() {
		t.Error("the table is still loading")
	}
}

func TestRemotesMotionKeysTypedBeforeTheLoadAreKept(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "a", "https://example.invalid/a.git")
	fakeRemote(r, "b", "https://example.invalid/b.git")
	fakeRemote(r, "c", "https://example.invalid/c.git")
	h := newTableHarness(t, r, 120, 40)
	h.keys(":")
	h.typeText("remotes")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("G")
	h.run(cmd)
	if h.remoteCursor() != "c" {
		t.Errorf("cursor on %q, want c", h.remoteCursor())
	}
}

// The legend of the remotes table shows its columns down to these widths with the view path remotes(1): the write column, the search column, the read column.
const (
	remotesLegendWriteWidth  = 76
	remotesLegendSearchWidth = 61
	remotesLegendReadWidth   = 48
)

func TestRemotesLegendColumnsFollowTheWidth(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "origin", "https://example.invalid/o.git")
	h := remotesAt(t, r, 140)
	least := map[string]int{}
	for w := 140; w >= 30; w-- {
		h.resize(w, 40)
		for key, name := range map[string]string{"<CR>": "read", "</>": "search", "<C-x>": "write"} {
			if strings.Contains(h.legend(), key) {
				least[name] = w
			}
		}
	}
	got := [3]int{least["write"], least["search"], least["read"]}
	want := [3]int{remotesLegendWriteWidth, remotesLegendSearchWidth, remotesLegendReadWidth}
	if got != want {
		t.Errorf("the legend shows the write, search and read columns down to %v cells, want %v", got, want)
	}
}

func TestRemotesMouseWheelMovesTheRows(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	for i := 1; i <= 40; i++ {
		fakeRemote(r, fmt.Sprintf("r%02d", i), fmt.Sprintf("https://example.invalid/r%02d.git", i))
	}
	m := newMouseHarness(t, r, 100, 20)
	m.command("remotes")
	m.has("r01 ")
	y := m.a.geo.bodyY + 3
	for i := 0; i < 6; i++ {
		m.wheel(5, y, true)
	}
	m.hasNot("r01 ")
	m.has("r19 ")
	for i := 0; i < 20; i++ {
		m.wheel(5, y, false)
	}
	m.has("r01 ")
}

func TestRemotesNameWithControlAndWideCharacters(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	path := filepath.Join(r.Dir, ".git", "config")
	cfg, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	extra := "[remote \"a\x1b[31mred\x07\"]\n\turl = https://example.invalid/\x1b]0;title\x07x.git\n" +
		"[remote \"\u65e5\u672c\u8a9e\"]\n\turl = https://example.invalid/wide.git\n"
	if err := os.WriteFile(path, append(cfg, extra...), 0o644); err != nil {
		t.Fatal(err)
	}
	h := remotesAt(t, r, 80)
	if n := h.remotes().tb.Total(); n != 2 {
		t.Fatalf("%d rows", n)
	}
	raw := h.raw()
	for _, bad := range []string{"\x1b[31m", "\x1b]0;", "\x07"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the screen has the control sequence %q", bad)
		}
	}
	h.has("https://example.invalid/wide.git")
	for i, l := range h.lines() {
		if w := text.Width(l); w != 80 {
			t.Errorf("line %d is %d cells wide", i, w)
		}
	}
	h.keys("gg", "yy")
	if got := h.copied(); len(got) != 1 || strings.ContainsAny(got[0], "\x1b\x07") {
		t.Errorf("yy copied %q", got)
	}
	h.keys("<C-x>")
	if got := h.message(); strings.ContainsAny(got, "\x1b\x07") || !strings.Contains(got, "is not valid") {
		t.Errorf("message %q", got)
	}
	h.keys("j", "<C-x>")
	if got := h.dialogTexts(); !strings.Contains(strings.Join(got, " "), "\u65e5\u672c\u8a9e") {
		t.Errorf("dialog %q", got)
	}
	h.paint(true)
	h.resizeTo(screenSize{20, 3})
	if _, faults := h.frame(); len(faults) > 0 {
		t.Errorf("faults at 20x3: %v", faults)
	}
}
