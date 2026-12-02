package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// twoRemotes has origin (main, topic) and up (main) as bare repositories, and the local branches main and topic.
func twoRemotes(t *testing.T) (r *testutil.Repo, origin, up string) {
	t.Helper()
	r, origin = remoteBranchRepo(t)
	up = addBareRemote(t, r, "up")
	return r, origin, up
}

func (h *harness) tableRowIDs() string {
	h.t.Helper()
	var ids []string
	for _, row := range h.table().rows {
		ids = append(ids, row.id)
	}
	return strings.Join(ids, " ")
}

func TestRemoteBranchesOfOneRemote(t *testing.T) {
	t.Parallel()
	r, _, _ := twoRemotes(t)
	r.Write("dirty.txt", "x\n")
	h := remotesAt(t, r, 120)
	if h.remoteCursor() != "origin" {
		t.Fatalf("cursor on %q", h.remoteCursor())
	}
	h.keys("<CR>")
	s := h.table()
	if s.kind != kindBranches || s.remote != "origin" {
		t.Fatalf("the view is %s of %q", s.kind, s.remote)
	}
	if got := h.tableRowIDs(); got != "refs/remotes/origin/topic refs/remotes/origin/main" && got != "refs/remotes/origin/main refs/remotes/origin/topic" {
		t.Errorf("rows: %s", got)
	}
	h.hasNot("Unstaged changes", "Staged changes", "up/main", "refs/heads")
	for _, row := range s.rows {
		if row.kind != rowBranch || row.current {
			t.Errorf("row %s has the kind %d, current %v", row.id, row.kind, row.current)
		}
	}
	if got := h.a.viewPath(); got != "remotes(2) > branches(2) origin" {
		t.Errorf("view path %q", got)
	}
	for _, row := range s.rows {
		if !strings.HasPrefix(row.cells[1], "origin/") {
			t.Errorf("row %v is not a branch of origin", row.cells)
		}
	}
	if s.tb.Total() != 2 {
		t.Errorf("%d rows", s.tb.Total())
	}
}

func TestRemoteBranchesCountAgreesWithTheColumn(t *testing.T) {
	t.Parallel()
	r, _, _ := twoRemotes(t)
	h := remotesAt(t, r, 120)
	counts := map[string]int{}
	for _, rm := range h.remotes().remotes {
		counts[rm.Name] = rm.Branches
	}
	for name, n := range counts {
		h.keys("gg")
		if name == "up" {
			h.keys("j")
		}
		h.keys("<CR>")
		if got := h.table().tb.Total(); got != n {
			t.Errorf("remote %s: %d rows, the column says %d", name, got, n)
		}
		h.keys("<Esc>")
	}
}

func TestRemoteBranchesOfTheLinkedRemoteHasNoHeadRow(t *testing.T) {
	t.Parallel()
	r, _, _ := twoRemotes(t)
	r.Git("remote", "set-head", "origin", "main")
	h := remotesAt(t, r, 120)
	if h.remotes().remotes[0].Branches != 2 {
		t.Fatalf("branches %d", h.remotes().remotes[0].Branches)
	}
	h.keys("<CR>")
	h.hasNot("origin/HEAD")
	if got := h.table().tb.Total(); got != 2 {
		t.Errorf("%d rows", got)
	}
}

func TestRemoteBranchesRefreshKeepsTheScope(t *testing.T) {
	t.Parallel()
	r, origin, _ := twoRemotes(t)
	h := remotesAt(t, r, 120)
	h.keys("<CR>")
	otherCommit(t, r, origin, "news")
	r.Git("push", "-q", "origin", "main:newbranch")
	r.Git("fetch", "-q", "origin")
	r.Git("branch", "local-new")
	for _, why := range []refreshReason{refreshRefs, refreshFull, refreshManual} {
		h.run(h.a.refreshAll(why))
		h.settle()
		got := h.tableRowIDs()
		if !strings.Contains(got, "refs/remotes/origin/newbranch") {
			t.Fatalf("refresh %d: the new branch is missing: %s", why, got)
		}
		if strings.Contains(got, "refs/heads") || strings.Contains(got, "up/") || strings.Contains(got, "pseudo") {
			t.Errorf("refresh %d lost the scope: %s", why, got)
		}
		if h.table().remote != "origin" {
			t.Errorf("the scope is %q", h.table().remote)
		}
	}
	if got := h.a.viewPath(); got != "remotes(2) > branches(3) origin" {
		t.Errorf("view path %q", got)
	}
}

func TestRemoteBranchesNoBranchesAndGoneRemote(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "empty", "https://example.invalid/e.git")
	fakeRemote(r, "full", "https://example.invalid/f.git", "main")
	h := remotesAt(t, r, 120)
	h.keys("<CR>")
	h.has("No branches")
	if got := h.a.viewPath(); got != "remotes(2) > branches(0) empty" {
		t.Errorf("view path %q", got)
	}
	h.keys("<Esc>", "j", "<CR>")
	h.hasNot("No branches")
	r.Git("remote", "remove", "full")
	h.keys("<C-l>")
	h.settle()
	h.has("No branches")
	if got := h.a.viewPath(); got != "remotes(1) > branches(0) full" {
		t.Errorf("view path %q", got)
	}
}

func TestRemoteBranchesEscGoesBack(t *testing.T) {
	t.Parallel()
	r, _, _ := twoRemotes(t)
	h := remotesAt(t, r, 120)
	h.keys("j", "<CR>")
	if h.table().remote != "up" {
		t.Fatalf("scope %q", h.table().remote)
	}
	h.keys("<Esc>")
	if h.remoteCursor() != "up" || len(h.a.stack) != 1 {
		t.Errorf("<Esc> gave %s with %d views", h.top().name(), len(h.a.stack))
	}
	if got := h.a.viewPath(); got != "remotes(2)" {
		t.Errorf("view path %q", got)
	}
}

func TestRemoteBranchesKeysOfTheBranchTable(t *testing.T) {
	t.Parallel()
	r, _, _ := twoRemotes(t)
	h := remotesAt(t, r, 140)
	h.keys("<CR>")
	h.moveTo("refs/remotes/origin/topic")
	h.keys("<CR>")
	d := h.diff()
	if d.pair.Base.Ref != "HEAD" || d.pair.Compare.Ref != "refs/remotes/origin/topic" {
		t.Errorf("<CR> compares %+v with %+v, want HEAD with the remote branch", d.pair.Base, d.pair.Compare)
	}
	h.keys("<Esc>")
	h.moveTo("refs/remotes/origin/main")
	h.keys("b")
	if h.a.tables.mark.ref != "refs/remotes/origin/main" {
		t.Fatalf("mark %+v", h.a.tables.mark)
	}
	h.moveTo("refs/remotes/origin/topic")
	h.keys("<CR>")
	d = h.diff()
	if d.pair.Base.Ref != "refs/remotes/origin/main" || d.pair.Compare.Ref != "refs/remotes/origin/topic" {
		t.Errorf("with a mark <CR> compares %+v with %+v", d.pair.Base, d.pair.Compare)
	}
	h.keys("<Esc>")
	h.keys("c")
	if s, ok := h.top().(*tableScreen); !ok || s.kind != kindCommits || s.ref != "refs/remotes/origin/topic" {
		t.Errorf("c gave %s", h.top().name())
	}
	h.keys("<Esc>")
	h.keys("yy")
	if got := h.copied(); len(got) != 1 || got[0] != "origin/topic" {
		t.Errorf("yy copied %q", got)
	}
	h.keys("V", "j")
	if got := len(h.table().selectedInfos()); got != 2 {
		t.Errorf("V selected %d rows", got)
	}
	h.keys("<Esc>")
	h.keys("/")
	h.typeText("main")
	h.keys("<CR>")
	if h.table().tb.Len() != 1 {
		t.Errorf("the filter left %d rows", h.table().tb.Len())
	}
	h.keys("<Esc>", "<Tab>")
	if h.a.bodyFocus() {
		t.Error("<Tab> did not move the focus to the preview")
	}
}

func TestRemoteBranchesDeleteOnTheRemote(t *testing.T) {
	t.Parallel()
	r, bare, _ := twoRemotes(t)
	short := shortOf(r, "origin/topic")
	h := remotesAt(t, r, 120)
	h.keys("<CR>")
	h.moveTo("refs/remotes/origin/topic")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the branch on the remote?", []string{
		"This deletes origin/topic on the remote origin.",
		"origin/topic " + short,
	}, "Cancel", "Delete")
	h.keys("y")
	h.finishAllOps()
	h.wantExactMessage("Deleted the branch origin/topic on the remote (was " + short + ")")
	if got := bareBranches(r, bare); got != "main" {
		t.Errorf("the remote has: %s", got)
	}
	if h.table().remote != "origin" || strings.Contains(h.tableRowIDs(), "topic") {
		t.Errorf("rows after the delete: %s, scope %q", h.tableRowIDs(), h.table().remote)
	}
}

func TestRemoteBranchesBaseIsTheCurrentBranchOrTheMark(t *testing.T) {
	t.Parallel()
	r, _, _ := twoRemotes(t)
	h := remotesAt(t, r, 140)
	h.keys("<CR>")
	h.moveTo("refs/remotes/origin/topic")
	if base, compare, marked := h.top().sides(); base != "main" || compare != "origin/topic" || marked {
		t.Errorf("no mark: base %q, compare %q, marked %v", base, compare, marked)
	}
	h.moveTo("refs/remotes/origin/main")
	h.keys("b")
	h.moveTo("refs/remotes/origin/topic")
	if base, compare, marked := h.top().sides(); base != "origin/main" || compare != "origin/topic" || !marked {
		t.Errorf("mark: base %q, compare %q, marked %v", base, compare, marked)
	}
	h.has("origin/main (marked)")
	h.keys("<Esc>")
	if h.a.tables.mark.set() {
		t.Error("<Esc> kept the mark")
	}
	if base, _, marked := h.top().sides(); base != "main" || marked {
		t.Errorf("after <Esc>: base %q, marked %v", base, marked)
	}
}

func moveRemoteCommits(t *testing.T, r *testutil.Repo, bare string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		otherCommit(t, r, bare, "news")
	}
}

func TestFetchInTheRemotesTableFetchesTheRemoteOfTheRow(t *testing.T) {
	t.Parallel()
	r, origin, up := twoRemotes(t)
	moveRemoteCommits(t, r, origin, 1)
	moveRemoteCommits(t, r, up, 1)
	originBefore, upBefore := rev(r, "refs/remotes/origin/main"), rev(r, "refs/remotes/up/main")
	h := remotesAt(t, r, 120)
	h.keys("j")
	h.keys("f")
	if got := h.a.opProgress(); got != "Fetch..." {
		t.Errorf("progress %q", got)
	}
	h.finishAllOps()
	if got := rev(r, "refs/remotes/up/main"); got == upBefore {
		t.Error("the remote of the row was not fetched")
	}
	if got := rev(r, "refs/remotes/origin/main"); got != originBefore {
		t.Error("another remote was fetched")
	}
	if got := h.message(); !strings.HasPrefix(got, "Fetched: ") {
		t.Errorf("message %q", got)
	}
	if h.top().name() != "remotes" {
		t.Errorf("top view %s", h.top().name())
	}
}

func TestFetchInTheRemotesTableFetchesTheSelection(t *testing.T) {
	t.Parallel()
	r, origin, up := twoRemotes(t)
	third := addBareRemote(t, r, "zz")
	for _, bare := range []string{origin, up, third} {
		moveRemoteCommits(t, r, bare, 1)
	}
	before := map[string]string{}
	for _, n := range []string{"origin", "up", "zz"} {
		before[n] = rev(r, "refs/remotes/"+n+"/main")
	}
	h := remotesAt(t, r, 120)
	h.keys("V", "j")
	h.keys("f")
	h.finishAllOps()
	for n, want := range map[string]bool{"origin": true, "up": true, "zz": false} {
		if changed := rev(r, "refs/remotes/"+n+"/main") != before[n]; changed != want {
			t.Errorf("remote %s: fetched %v, want %v", n, changed, want)
		}
	}
	if h.remotes().tb.HasSelection() {
		t.Error("the selection stays after the fetch")
	}
	if got := h.message(); !strings.HasPrefix(got, "Fetched: ") {
		t.Errorf("message %q", got)
	}
}

func TestFetchInTheRemotesTableWithAFilterFetchesTheVisibleRow(t *testing.T) {
	t.Parallel()
	r, origin, up := twoRemotes(t)
	moveRemoteCommits(t, r, origin, 1)
	moveRemoteCommits(t, r, up, 1)
	originBefore := rev(r, "refs/remotes/origin/main")
	h := remotesAt(t, r, 120)
	h.keys("/")
	h.typeText("up")
	h.keys("<CR>")
	h.keys("f")
	h.finishAllOps()
	if rev(r, "refs/remotes/origin/main") != originBefore {
		t.Error("the hidden remote was fetched")
	}
}

func TestFetchInTheRemotesTableStopsAndFails(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "gone", "/nonexistent/remote/path.git")
	fakeRemote(r, "other", "/nonexistent/other.git")
	h := remotesAt(t, r, 120)
	h.keys("V", "j", "f")
	h.keys("<C-c>")
	h.wantDialog("Stop Fetch?")
	h.keys("n")
	h.finishAllOps()
	if got := h.message(); !strings.HasPrefix(got, "Fetch: ") {
		t.Errorf("message %q", got)
	}
	if h.top().name() != "output" {
		t.Errorf("a failed fetch of two remotes gave the view %s, want the output view", h.top().name())
	}
	if h.a.stack[0].scr.(*remotesScreen).tb.HasSelection() {
		t.Error("the selection stays after a failed fetch")
	}
}

func TestFetchStopInTheRemotesTable(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "one", "/nonexistent/one.git")
	h := remotesAt(t, r, 120)
	h.keys("f")
	h.a.op.stopping = true
	h.a.op.cancel()
	h.finishAllOps()
	h.wantExactMessage("Fetch: stopped")
	if h.remotes().tb.HasSelection() {
		t.Error("selection")
	}
}

func TestFetchWhileAGitCommandRunsInTheRemotesTable(t *testing.T) {
	t.Parallel()
	r := plainRepo(t)
	fakeRemote(r, "one", "/nonexistent/one.git")
	h := remotesAt(t, r, 120)
	h.startOp(okOp("Push"))
	h.keys("f")
	h.wantExactMessage("A git command runs")
	h.finishAllOps()
}

func TestFetchIsThePlainFetchInEachOtherView(t *testing.T) {
	views := []struct {
		name string
		open func(h *harness)
	}{
		{"branches", func(h *harness) { h.command("branches") }},
		{"tags", func(h *harness) { h.command("tags") }},
		{"commits", func(h *harness) { h.command("commits") }},
		{"stash", func(h *harness) { h.command("stash") }},
		{"diff", func(h *harness) { h.command("diff HEAD") }},
		{"views", func(h *harness) { h.keys("<C-a>") }},
		{"help", func(h *harness) { h.keys("?") }},
		{"scoped branches of the other remote", func(h *harness) {
			h.command("remotes")
			h.keys("j", "<CR>")
		}},
		{"scoped branches of the same remote", func(h *harness) {
			h.command("remotes")
			h.keys("<CR>")
		}},
		{"output view over the remotes table", func(h *harness) {
			h.command("remotes")
			h.keys("j")
			h.run(h.a.push(newTextScreen(h.a, "output", "output", "text\n")))
		}},
	}
	for _, v := range views {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			r, origin, up := twoRemotes(t)
			moveRemoteCommits(t, r, origin, 1)
			moveRemoteCommits(t, r, up, 1)
			originBefore, upBefore := rev(r, "refs/remotes/origin/main"), rev(r, "refs/remotes/up/main")
			h := newTableHarness(t, r, 120, 40)
			v.open(h)
			h.keys("f")
			if got := h.a.opProgress(); got != "Fetch..." {
				t.Fatalf("progress %q", got)
			}
			h.finishAllOps()
			if rev(r, "refs/remotes/origin/main") == originBefore {
				t.Error("the plain fetch did not fetch the remote of the branch")
			}
			if rev(r, "refs/remotes/up/main") != upBefore {
				t.Error("f fetched the remote of the row, not the plain fetch")
			}
		})
	}
}
