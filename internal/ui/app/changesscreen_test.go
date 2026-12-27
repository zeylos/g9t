package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

// changesView opens the changes screen on a repository. It replaces the start view.
func changesView(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	h := newHarness(t, r, 140, 40)
	h.openChanges()
	return h
}

func (h *harness) openChanges() {
	h.t.Helper()
	h.command("diff")
	if d, ok := h.a.top().(*diffScreen); !ok || !d.inChanges() {
		h.t.Fatalf("the top screen is not the changes screen: %s", h.a.top().name())
	}
}

// changeBody returns the rows of the body with no colour, the cursor mark and the trailing spaces.
func (h *harness) changeBody() []string {
	h.t.Helper()
	g := h.a.geo
	lines := h.lines()
	var out []string
	for _, l := range lines[g.bodyY : len(lines)-g.msgRows] {
		row := strings.TrimRight(ansi.Cut(l, 0, g.treeX-1), " ")
		if strings.HasPrefix(row, ">") {
			row = " " + row[1:]
		}
		out = append(out, row)
	}
	return out
}

// changeTree returns the rows of the file tree under the title: the name, the letter and the mark of each file.
func (h *harness) changeTree() []string {
	h.t.Helper()
	g := h.a.geo
	lines := h.lines()
	var out []string
	for _, l := range lines[g.bodyY : len(lines)-g.msgRows] {
		cell := strings.Join(strings.Fields(strings.TrimPrefix(ansi.Cut(l, g.treeX, g.treeX+g.treeW), "│")), " ")
		if cell != "" && !strings.HasPrefix(cell, "Changes") {
			out = append(out, strings.TrimPrefix(cell, "▎"))
		}
	}
	return out
}

func wantRows(t *testing.T, got, want []string) {
	t.Helper()
	n := min(len(want), len(got))
	for i := 0; i < n; i++ {
		if got[i] != want[i] {
			t.Errorf("row %d:\n got  %q\n want %q", i, got[i], want[i])
		}
	}
	if len(got) < len(want) {
		t.Errorf("%d rows, want at least %d", len(got), len(want))
	}
}

func chmodFile(t *testing.T, r *testutil.Repo, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(filepath.Join(r.Dir, path), mode); err != nil {
		t.Fatal(err)
	}
}

func symlinkFile(t *testing.T, r *testutil.Repo, path string) {
	t.Helper()
	if err := os.Symlink("target", filepath.Join(r.Dir, path)); err != nil {
		t.Fatal(err)
	}
}

const rnBody = "line one of the file\nline two of the file\nline three of the file\nline four of the file\nline five of the file\n"

// stateRepo has one file for each state of the table of the design.
func stateRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	for _, p := range []string{"a_m_staged", "b_m_unstaged", "c_mm", "g_d_staged", "h_d_unstaged", "i_md", "m_dq"} {
		r.Write(p+".txt", "1\n2\n3\n")
	}
	r.Write("old_k.txt", rnBody)
	r.Write("old_l.txt", rnBody+"x\n")
	r.Commit("base")
	edit := func(p string) { r.Write(p+".txt", "1\nx\n3\n") }
	edit("a_m_staged")
	r.Git("add", "a_m_staged.txt")
	edit("b_m_unstaged")
	edit("c_mm")
	r.Git("add", "c_mm.txt")
	r.Write("c_mm.txt", "1\nx\ny\n")
	r.Write("d_a_staged.txt", "n\n")
	r.Git("add", "d_a_staged.txt")
	r.Write("e_am.txt", "n\n")
	r.Git("add", "e_am.txt")
	r.Write("e_am.txt", "n\nm\n")
	r.Write("f_untracked.txt", "u\n")
	r.Git("rm", "-q", "g_d_staged.txt")
	r.Remove("h_d_unstaged.txt")
	edit("i_md")
	r.Git("add", "i_md.txt")
	r.Remove("i_md.txt")
	r.Write("j_ad.txt", "n\n")
	r.Git("add", "j_ad.txt")
	r.Remove("j_ad.txt")
	r.Git("mv", "old_k.txt", "k_rn.txt")
	r.Git("mv", "old_l.txt", "l_rm.txt")
	r.Write("l_rm.txt", rnBody+"x\ny\n")
	r.Git("rm", "-q", "m_dq.txt")
	r.Write("m_dq.txt", "new\n")
	return r
}

func TestChangesTreeRowsHaveTheLetterAndTheMark(t *testing.T) {
	t.Parallel()
	h := changesView(t, stateRepo(t))
	want := []string{
		"a_m_staged.txt M ●", "b_m_unstaged.txt M ○", "c_mm.txt M ◐", "d_a_staged.txt A ●", "e_am.txt A ◐",
		"f_untracked.txt ? ○", "g_d_staged.txt D ●", "h_d_unstaged.txt D ○", "i_md.txt D ◐", "j_ad.txt D ◐",
		"k_rn.txt R ●", "l_rm.txt R ◐", "m_dq.txt M ◐",
	}
	got := h.changeTree()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("tree rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, e := range h.diff().chg.Entries {
		if e.Status == 0 {
			t.Errorf("entry %s has no letter", e.Path)
		}
	}
}

func sixKindsRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("k.txt", "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n")
	r.Commit("first")
	r.Write("k.txt", "a\nc\nX\nd\ne\nY\nf\ng\nh\ni\nj\n")
	r.Git("add", "k.txt")
	r.Write("k.txt", "a\nc\nX\nd\nY2\nf\ng\nh\ni\nj\nZ\n")
	return r
}

func TestChangesBodyShowsTheSixKindsOfRows(t *testing.T) {
	t.Parallel()
	h := changesView(t, sixKindsRepo(t))
	d := h.diff()
	if d.path != "k.txt" || d.merged == nil || !d.dv.File().Merged {
		t.Fatalf("path %q, merged %v", d.path, d.merged != nil)
	}
	wantRows(t, h.changeBody(), []string{
		"   1   1     a",
		"   2     ● - b",
		"   3   2     c",
		"       3 ● + X",
		"   4   4     d",
		"   5     ○ - e",
		"         ◐ - Y",
		"       5 ○ + Y2",
		"   6   6     f",
		"   7   7     g",
		"   8   8     h",
		"   9   9     i",
		"  10  10     j",
		"      11 ○ + Z",
	})
	if got := h.changeTree(); len(got) != 1 || got[0] != "k.txt M ◐" {
		t.Errorf("tree %q", got)
	}
}

func TestChangesBodyShowsTheExamplesOfTheDesign(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("f.go", "one\nold line\nx := 1\ntail\n")
	r.Commit("first")
	r.Write("f.go", "one\nnew line\nx := 1\ny := 2\ntail\n")
	r.Git("add", "f.go")
	r.Write("f.go", "one\nnew line\nx := 1\ny := 2\ny2 := 3\ntail\n")
	h := changesView(t, r)
	wantRows(t, h.changeBody(), []string{
		"   1   1     one",
		"   2     ● - old line",
		"       2 ● + new line",
		"   3   3     x := 1",
		"       4 ● + y := 2",
		"       5 ○ + y2 := 3",
		"   4   6     tail",
	})
}

func TestChangesUntrackedFileShowsUnstagedRows(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Write("n.txt", "one\ntwo\n")
	h := changesView(t, r)
	wantRows(t, h.changeBody(), []string{"       1 ○ + one", "       2 ○ + two"})
	if got := h.changeTree(); len(got) != 1 || got[0] != "n.txt ? ○" {
		t.Errorf("tree %q", got)
	}
}

func TestChangesBinaryFileInThreeStates(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	for _, p := range []string{"b1.dat", "b2.dat", "b3.dat"} {
		r.Write(p, "a\x00b\n")
	}
	r.Commit("base")
	r.Write("b1.dat", "a\x00c\n")
	r.Git("add", "b1.dat")
	r.Write("b2.dat", "a\x00c\n")
	r.Write("b3.dat", "a\x00c\n")
	r.Git("add", "b3.dat")
	r.Write("b3.dat", "a\x00d\n")
	h := changesView(t, r)
	for path, want := range map[string]string{"b1.dat": "Binary file (staged)", "b2.dat": "Binary file (unstaged)", "b3.dat": "Binary file (partly staged)"} {
		h.openBody(path)
		if !strings.Contains(h.screen(), want) || h.diff().dv.File().Merged && len(h.diff().dv.File().Lines) > 0 {
			t.Errorf("%s: want %q:\n%s", path, want, h.screen())
		}
	}
}

func TestChangesModeChangeAndRename(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("m1.txt", "1\n")
	r.Write("m2.txt", "1\n")
	r.Write("old.txt", rnBody)
	r.Commit("base")
	chmodFile(t, r, "m1.txt", 0o755)
	chmodFile(t, r, "m2.txt", 0o755)
	r.Git("add", "m2.txt")
	r.Git("mv", "old.txt", "new.txt")
	h := changesView(t, r)
	for path, want := range map[string]string{
		"m1.txt":  "Mode change: 100644 to 100755 (unstaged)",
		"m2.txt":  "Mode change: 100644 to 100755 (staged)",
		"new.txt": "Renamed from old.txt (staged)",
	} {
		h.openBody(path)
		if !strings.Contains(h.screen(), want) {
			t.Errorf("%s: want %q:\n%s", path, want, h.screen())
		}
	}
}

func TestChangesStagedRenameThenEdit(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("old.txt", rnBody)
	r.Commit("base")
	r.Git("mv", "old.txt", "new.txt")
	r.Write("new.txt", rnBody+"six\n")
	h := changesView(t, r)
	if got := h.changeTree(); len(got) != 1 || got[0] != "new.txt R ◐" {
		t.Errorf("tree %q", got)
	}
	d := h.diff()
	if d.merged == nil || d.dv.File().OldPath != "old.txt" || d.dv.File().Path != "new.txt" {
		t.Fatalf("merged %v file %+v", d.merged != nil, d.dv.File())
	}
	if rows := h.changeBody(); !strings.Contains(strings.Join(rows, "\n"), "○ + six") {
		t.Errorf("rows %q", rows)
	}
}

func TestChangesTypeChange(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "1\n")
	r.Write("b.txt", "1\n")
	r.Write("c.txt", "1\n")
	r.Commit("base")
	for _, p := range []string{"a.txt", "b.txt", "c.txt"} {
		r.Remove(p)
		symlinkFile(t, r, p)
	}
	r.Git("add", "b.txt", "c.txt")
	r.Remove("c.txt")
	r.Write("c.txt", "again\n")
	h := changesView(t, r)
	for path, want := range map[string]string{"a.txt": "Type change (unstaged)", "b.txt": "Type change (staged)", "c.txt": "Type change (partly staged)"} {
		h.openBody(path)
		if !strings.Contains(h.screen(), want) || h.diff().merged != nil {
			t.Errorf("%s: want %q:\n%s", path, want, h.screen())
		}
	}
}

func TestChangesConflictShowsWhatTheUnstagedViewShows(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("c.txt", "1\n2\n3\n")
	r.Commit("base")
	r.Git("checkout", "-q", "-b", "side")
	r.Write("c.txt", "1\nside\n3\n")
	r.Commit("side")
	r.Git("checkout", "-q", "main")
	r.Write("c.txt", "1\nmain\n3\n")
	r.Commit("main")
	if _, err := r.GitErr("merge", "side"); err == nil {
		t.Fatal("the merge did not conflict")
	}
	want := func() []string {
		h := newHarness(t, r, 140, 40)
		h.openBody("c.txt")
		return h.changeBody()
	}()
	h := changesView(t, r)
	if got := h.changeTree(); len(got) != 1 || got[0] != "c.txt U ○" {
		t.Errorf("tree %q", got)
	}
	d := h.diff()
	if d.merged != nil || d.dv.File().Merged {
		t.Error("a conflict is merged")
	}
	wantRows(t, h.changeBody(), want)
	if strings.ContainsAny(strings.Join(h.changeBody(), ""), "●○◐") {
		t.Errorf("marks in the body:\n%s", strings.Join(h.changeBody(), "\n"))
	}
}

func TestChangesLargeFileUsesTheLargestSide(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("big.txt", strings.Repeat("0123456789\n", 30))
	r.Commit("base")
	r.Write("big.txt", "small\n")
	h, start := newHarnessLazy(t, r, 140, 40, testConfig())
	h.a.maxFileBytes = 100
	h.run(start)
	h.openChanges()
	if !strings.Contains(h.screen(), "Large file (330 B)") {
		t.Fatalf("screen:\n%s", h.screen())
	}
	if d := h.diff(); d.merged != nil || len(d.dv.File().Lines) != 0 {
		t.Error("a large file has lines")
	}
	if got := h.changeTree(); len(got) != 1 || got[0] != "big.txt M ○" {
		t.Errorf("tree %q", got)
	}
}

func TestChangesPartialFileKeepsTheJoinExact(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("long.txt", stageLines(20100, nil))
	r.Commit("base")
	r.Write("long.txt", stageLines(20100, map[int]string{3: ""}))
	r.Git("add", "long.txt")
	r.Write("long.txt", stageLines(20100, map[int]string{3: "", 20050: "W"}))
	h := changesView(t, r)
	f := h.diff().dv.File()
	if !f.Partial || !f.Merged {
		t.Fatalf("partial %v merged %v", f.Partial, f.Merged)
	}
	var removed, added bool
	for _, l := range f.Lines {
		switch {
		case l.Text == "l20050" && l.Old == 20050 && l.New == 0:
			removed = true
		case l.Text == "W" && l.New == 20049 && l.Old == 0:
			added = true
		}
	}
	if !removed || !added {
		t.Errorf("removed row %v, added row %v", removed, added)
	}
}

func TestChangesPartialRuleUsesTheLargestSide(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("w.txt", strings.Repeat(strings.Repeat("x", 999)+"\n", 1200))
	r.Commit("base")
	r.Write("w.txt", "small\n")
	h := changesView(t, r)
	if f := h.diff().dv.File(); !f.Partial {
		t.Error("the file is not partial although HEAD has more than one megabyte")
	}
}

func TestChangesCleanRepository(t *testing.T) {
	t.Parallel()
	h := newHarness(t, cleanRepo(t), 140, 40)
	h.openChanges()
	h.has("No changes")
	if got := h.message(); got != "Working tree is clean" {
		t.Errorf("message %q", got)
	}
	if got := h.changeTree(); h.diff().hasFile || len(got) != 1 || got[0] != "No changes" {
		t.Error("the screen shows a file")
	}
}

func TestChangesTopBoxTitleLegendAndName(t *testing.T) {
	t.Parallel()
	r := sixKindsRepo(t)
	r.Git("checkout", "-q", "-b", "feature")
	h := changesView(t, r)
	h.legendHas("Base: HEAD", "Compare: working tree (feature)", "<C> commit", "<P> push", "<s> stage", "<u> unstage")
	if title := h.treeTitle(); !strings.HasPrefix(strings.TrimSpace(title), "Changes") || strings.Contains(title, "Unstaged") || strings.Contains(title, "Staged") {
		t.Errorf("tree title %q", title)
	}
	if h.diff().name() != "changes" || whereOf(h.diff()) != ":changes" {
		t.Errorf("name %q, where %q", h.diff().name(), whereOf(h.diff()))
	}
	if got := newViewsScreen(h.a, viewRows(h.a.onPath)); func() string { r, _ := got.tb.Cursor(); return r.ID }() != "changes" {
		t.Error("the views table does not select the changes row")
	}
	h.keys("<Tab>")
	h.legendHas("<C> commit", "<P> push", "<s> stage", "<u> unstage")
}

func TestChangesLegendHidesStageKeysOnACard(t *testing.T) {
	t.Parallel()
	h := changesView(t, sixKindsRepo(t))
	h.seed(wt("k.txt", 5, "note", "Y2"))
	h.keys("]")
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on a card")
	}
	h.legendHas("<C> commit", "<P> push")
	if l := squash(h.legend()); strings.Contains(l, "<s> stage") || strings.Contains(l, "<u> unstage") {
		t.Errorf("legend on a card: %s", l)
	}
}

func TestChangesKeepsTheCursorAndTheFileOnRefresh(t *testing.T) {
	t.Parallel()
	r := sixKindsRepo(t)
	h := changesView(t, r)
	h.goLine(diff.Context, "g")
	before := h.diff()
	r.Git("add", "k.txt")
	h.poll()
	d := h.diff()
	if d != before || d.path != "k.txt" {
		t.Fatalf("screen changed or file %q", d.path)
	}
	idx, ok := d.dv.CursorLine()
	if !ok || d.dv.File().Lines[idx].Text != "g" {
		t.Errorf("the cursor is not on the line g: %d %v", idx, ok)
	}
	body := strings.Join(h.changeBody(), "\n")
	if strings.Contains(body, "◐") || strings.Contains(body, "○") || !strings.Contains(body, "● + Y2") {
		t.Errorf("rows after the reload:\n%s", body)
	}
	if got := h.changeTree(); len(got) != 1 || got[0] != "k.txt M ●" {
		t.Errorf("tree %q", got)
	}
}

func TestChangesReloadsWhenHeadMoves(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := changesView(t, r)
	r.Git("commit", "-q", "-m", "staged part")
	h.send(refsTick{gen: h.a.pollGen})
	h.poll()
	if got := h.changeTree(); strings.Join(got, "|") != "f.txt M ○|w.txt M ○" {
		t.Errorf("tree %q", got)
	}
}

func TestChangesCommitWorks(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	configRepo(t, r)
	h := changesView(t, r)
	h.keys("C")
	if h.boxOpen() == nil || !strings.Contains(h.screen(), "Commit on main") {
		t.Fatalf("no commit box:\n%s", h.screen())
	}
	h.typeText("Commit from the changes view")
	h.keys("<C-s>")
	h.finishOps()
	if got := strings.TrimSpace(r.Git("log", "-1", "--format=%s")); got != "Commit from the changes view" {
		t.Errorf("subject %q, message %q", got, h.message())
	}
}

func TestPlainDiffHeadIsNotAChangesScreen(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := newHarness(t, r, 140, 40)
	h.command("diff HEAD")
	d := h.diff()
	if d.inChanges() || d.name() != "diff" || d.pair.Kind != git.PairSides {
		t.Fatalf("kind %v name %q", d.pair.Kind, d.name())
	}
	h.openBody("f.txt")
	if d.merged != nil || d.dv.File().Merged {
		t.Error("the plain diff is merged")
	}
	if s := h.screen(); strings.ContainsAny(s, "●○◐") {
		t.Errorf("marks on the screen:\n%s", s)
	}
	h.keys("s")
	if !strings.Contains(h.message(), "Stage works in the changes view (:diff)") {
		t.Errorf("message %q", h.message())
	}
}

func TestChangesResolveAcceptsTheKindAndAnUnbornHead(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	r.Git("add", "a.txt")
	h := newHarness(t, r, 140, 40)
	h.openChanges()
	d := h.diff()
	empty, err := h.a.repo.EmptyTree(context.Background())
	if err != nil || d.rp.BaseRev != empty || d.rp.Pair.Kind != git.PairChanges {
		t.Errorf("BaseRev %q (empty tree %q), kind %v, %v", d.rp.BaseRev, empty, d.rp.Pair.Kind, err)
	}
	if got := h.changeTree(); len(got) != 1 || got[0] != "a.txt A ●" {
		t.Errorf("tree %q", got)
	}
}

func TestChangeSumKeepsTheTwoDiffsApart(t *testing.T) {
	t.Parallel()
	a := changeSum(git.ChangeDiff{Unstaged: "X"})
	b := changeSum(git.ChangeDiff{Staged: "X"})
	if a == b || a != changeSum(git.ChangeDiff{Unstaged: "X"}) {
		t.Error("the sum does not tell the two diffs apart")
	}
	if changeSum(git.ChangeDiff{Staged: "ab", Unstaged: "c"}) == changeSum(git.ChangeDiff{Staged: "a", Unstaged: "bc"}) {
		t.Error("the sum does not keep the border of the two diffs")
	}
}

// splitReader gives a staged diff of one index state and an unstaged diff of another.
func splitReader(t *testing.T, r *testutil.Repo, repo *git.Repo, calls *int, bad int) changeReader {
	t.Helper()
	ctx := context.Background()
	r.Write("s.txt", "1\n2\n3\n")
	r.Git("add", "s.txt")
	c1, err := repo.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d1, err := repo.ChangeDiff(ctx, c1, c1.Entries[0], -1)
	if err != nil {
		t.Fatal(err)
	}
	r.Write("s.txt", "1\nz\n3\n")
	r.Git("add", "s.txt")
	r.Write("s.txt", "1\nz\n3\nw\n")
	return func(ctx context.Context, c git.Changes, e git.ChangeEntry, n int) (git.ChangeDiff, error) {
		*calls++
		d, err := repo.ChangeDiff(ctx, c, e, n)
		if *calls <= bad {
			d.Staged = d1.Staged
		}
		return d, err
	}
}

func TestChangesReadsAgainWhenTheIndexChangedBetweenTheReads(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	h := newHarness(t, r, 140, 40)
	calls := 0
	read := splitReader(t, r, h.a.repo, &calls, 1)
	h.openChanges()
	d := h.diff()
	calls = 0
	e, ok := changeEntry(d.chg, "s.txt")
	if !ok {
		t.Fatalf("no entry: %v", d.chg.Entries)
	}
	res := h.a.readChangeWith(context.Background(), d.rp, d.chg, e, 3, read)
	if calls != 2 || res.merged == nil || res.msg != "" || res.err != nil {
		t.Errorf("calls %d, merged %v, msg %q, err %v", calls, res.merged != nil, res.msg, res.err)
	}
}

func TestChangesGivesUpAfterThreeMismatches(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	h := newHarness(t, r, 140, 40)
	calls := 0
	read := splitReader(t, r, h.a.repo, &calls, 100)
	h.openChanges()
	d := h.diff()
	calls = 0
	e, _ := changeEntry(d.chg, "s.txt")
	res := h.a.readChangeWith(context.Background(), d.rp, d.chg, e, 3, read)
	if calls != 3 || res.merged != nil || res.msg != fileChangedText || res.err != nil || len(res.file.Lines) != 0 {
		t.Errorf("calls %d, merged %v, msg %q, err %v", calls, res.merged != nil, res.msg, res.err)
	}
}

// applyOnFiles reports whether git apply --check accepts the patch on a directory that holds the files.
func applyOnFiles(t *testing.T, files map[string]string, patch string) error {
	t.Helper()
	dir := t.TempDir()
	for p, c := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "apply", "--check", "-")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

func spanText(spans []highlight.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func TestChangesHighlightKeepsTheHeadLinesInPlace(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("k.go", "package k\n\nvar one = 1\nvar two = 2\nvar three = 3\n")
	r.Commit("base")
	r.Write("k.go", "package k\n\nvar idx = 0\nvar one = 1\nvar two = 2\nvar three = 3\n")
	r.Git("add", "k.go")
	r.Write("k.go", "package k\n\nvar one = 1\nvar three = 3\n")
	h := changesView(t, r)
	f := h.diff().dv.File()
	var sawIndexOnly, sawRemoved bool
	for _, l := range f.Lines {
		sawIndexOnly = sawIndexOnly || l.Stage == diff.IndexOnly
		sawRemoved = sawRemoved || l.Text == "var two = 2" && l.Stage == diff.Unstaged
	}
	if !sawIndexOnly || !sawRemoved {
		t.Fatalf("the file has no row of kind 6 or no removed row: %+v", f.Lines)
	}
	ctx := context.Background()
	old, err := h.a.colour(ctx, "k.go", diff.OldText(f))
	if err != nil {
		t.Fatal(err)
	}
	cur, err := h.a.colour(ctx, "k.go", diff.NewText(f))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range f.Lines {
		if l.Kind == diff.Gap {
			continue
		}
		if l.Old > 0 && (l.Old > len(old) || spanText(old[l.Old-1]) != l.Text) {
			t.Errorf("HEAD line %d %q has the spans of another line", l.Old, l.Text)
		}
		if l.New > 0 && (l.New > len(cur) || spanText(cur[l.New-1]) != l.Text) {
			t.Errorf("working tree line %d %q has the spans of another line", l.New, l.Text)
		}
	}
}

func yankedPatchRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("f.txt", stageLines(10, nil))
	r.Commit("base")
	r.Write("f.txt", stageLines(10, map[int]string{4: ""}))
	r.Git("add", "f.txt")
	r.Write("f.txt", stageLines(10, map[int]string{4: "", 5: "W5"}))
	return r
}

func TestChangesYankPatchOfAHunkAppliesToHead(t *testing.T) {
	t.Parallel()
	r := yankedPatchRepo(t)
	h := changesView(t, r)
	h.goLine(diff.Removed, "l04")
	h.keys("yp")
	got := h.copied()
	if len(got) != 1 {
		t.Fatalf("copies %q, message %q", got, h.message())
	}
	for _, want := range []string{"-l04\n", "-l05\n", "+W5\n"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("patch has no %q:\n%s", want, got[0])
		}
	}
	if err := applyOnFiles(t, map[string]string{"f.txt": stageLines(10, nil)}, got[0]); err != nil {
		t.Errorf("the patch does not apply to HEAD: %v\n%s", err, got[0])
	}
}

func TestChangesYankPatchLeavesOutTheRowOfTheIndex(t *testing.T) {
	t.Parallel()
	h := changesView(t, sixKindsRepo(t))
	h.goLine(diff.Removed, "e")
	h.keys("V", "j", "j", "yp")
	got := h.copied()
	if len(got) != 1 {
		t.Fatalf("copies %q, message %q", got, h.message())
	}
	if strings.Contains(got[0], "Y\n") {
		t.Errorf("the patch has the row of the index:\n%s", got[0])
	}
	if err := applyOnFiles(t, map[string]string{"k.txt": "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n"}, got[0]); err != nil {
		t.Errorf("the patch does not apply to HEAD: %v\n%s", err, got[0])
	}
}

func TestChangesYankPatchOfOnlyTheRowOfTheIndexGivesNothing(t *testing.T) {
	t.Parallel()
	h := changesView(t, sixKindsRepo(t))
	h.goLine(diff.Removed, "Y")
	h.keys("V", "yp")
	if len(h.copied()) != 0 || h.message() != "No changed line to put in the patch" {
		t.Errorf("copies %q, message %q", h.copied(), h.message())
	}
}

func TestChangesYankTextAndReferenceKeepTheirRules(t *testing.T) {
	t.Parallel()
	h := changesView(t, sixKindsRepo(t))
	h.goLine(diff.Removed, "Y")
	h.keys("yy")
	h.keys("yr")
	if got := h.copied(); len(got) != 2 || got[0] != "Y" || got[1] != "k.txt:5" {
		t.Errorf("copies %q", got)
	}
}

func TestChangesYankPatchOfAFileThatIsNotOpen(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := changesView(t, r)
	h.openBody("w.txt")
	h.treeAt("f.txt")
	h.keys("yp")
	got := h.copied()
	if len(got) != 1 {
		t.Fatalf("copies %q, message %q", got, h.message())
	}
	if !strings.Contains(got[0], "+S3\n") || !strings.Contains(got[0], "+W25\n") {
		t.Errorf("patch:\n%s", got[0])
	}
	if err := applyOnFiles(t, map[string]string{"f.txt": stageLines(30, nil)}, got[0]); err != nil {
		t.Errorf("the patch does not apply to HEAD: %v\n%s", err, got[0])
	}
}

func TestChangesRawVariables(t *testing.T) {
	t.Parallel()
	h := changesView(t, sixKindsRepo(t))
	h.goLine(diff.Added, "Y2")
	vars := map[string]string{}
	h.diff().rawVars(true, func(k, v string) { vars[k] = v })
	if vars["BASE"] != "HEAD" || vars["FILE"] != "k.txt" || vars["RANGE"] != "5" {
		t.Errorf("variables %v", vars)
	}
	if _, ok := vars["COMPARE"]; ok {
		t.Errorf("COMPARE is set: %v", vars)
	}
}

// cardRows lists the cards of the open file: the label, then the text of the first and of the last row.
func (h *harness) cardRows() []string {
	h.t.Helper()
	d := h.diff()
	f := d.dv.File()
	var out []string
	for _, c := range h.a.cardsWith(d.rp, f, d.origins(), d.path) {
		out = append(out, c.Label+" "+f.Lines[c.Start].Text+".."+f.Lines[c.End].Text)
	}
	return out
}

func srcComment(src review.Source, start, end int, body string) review.Comment {
	return review.Comment{Path: "k.txt", Source: src, StartLine: start, EndLine: end, Body: body}
}

func TestChangesCardsSitOnTheRowsOfTheirSource(t *testing.T) {
	t.Parallel()
	r := sixKindsRepo(t)
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	h := changesView(t, r)
	h.seed(
		srcComment(review.Source{Kind: review.SourceWorktree}, 5, 5, "work"),
		srcComment(review.Source{Kind: review.SourceIndex}, 5, 6, "index"),
		srcComment(review.Source{Kind: review.SourceCommit, Hash: head}, 2, 3, "head"),
		srcComment(review.Source{Kind: review.SourceCommit, Hash: strings.Repeat("a", 40)}, 2, 3, "other commit"),
	)
	got := strings.Join(h.cardRows(), "|")
	if want := "L2-3 b..c|L5 Y2..Y2|L5-6 e..Y"; got != want {
		t.Errorf("cards %q, want %q", got, want)
	}
	h.has("work", "index", "head")
	h.hasNot("other commit")
}

func TestChangesNewCommentTakesTheSourceOfTheRows(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		kind       diff.Kind
		at         string
		down       int
		wantSource review.SourceKind
		start, end int
	}{
		{"unstaged add", diff.Added, "Y2", 0, review.SourceWorktree, 5, 5},
		{"staged add", diff.Added, "X", 0, review.SourceWorktree, 3, 3},
		{"unstaged removal", diff.Removed, "e", 0, review.SourceIndex, 5, 5},
		{"staged removal", diff.Removed, "b", 0, review.SourceCommit, 2, 2},
		{"index only", diff.Removed, "Y", 0, review.SourceIndex, 6, 6},
		{"kind 5, kind 6 and kind 4", diff.Removed, "e", 2, review.SourceWorktree, 5, 5},
		{"kind 5 and kind 6", diff.Removed, "e", 1, review.SourceIndex, 5, 6},
		{"staged removal to unstaged removal", diff.Removed, "b", 4, review.SourceWorktree, 2, 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := sixKindsRepo(t)
			h := changesView(t, r)
			h.goLine(c.kind, c.at)
			if c.down > 0 {
				h.keys("V")
				for range c.down {
					h.keys("j")
				}
			}
			h.keys("c")
			h.typeText("note")
			h.keys("<C-s>")
			cs := draftOf(t, r).Comments
			if len(cs) != 1 {
				t.Fatalf("%d comments, message %q", len(cs), h.message())
			}
			got := cs[0]
			want := review.Source{Kind: c.wantSource}
			if c.wantSource == review.SourceCommit {
				want.Hash = strings.TrimSpace(r.Git("rev-parse", "HEAD"))
			}
			if got.Source != want || got.StartLine != c.start || got.EndLine != c.end {
				t.Errorf("source %+v lines %d-%d, want %+v lines %d-%d", got.Source, got.StartLine, got.EndLine, want, c.start, c.end)
			}
			if len(h.cardRows()) != 1 {
				t.Errorf("the new comment has no card: %q", h.cardRows())
			}
		})
	}
}

func TestChangesCommentOfTheChangesScreenShowsInThePlainViews(t *testing.T) {
	t.Parallel()
	r := sixKindsRepo(t)
	h := changesView(t, r)
	write := func(kind diff.Kind, at string) {
		h.goLine(kind, at)
		h.keys("c")
		h.typeText("note")
		h.keys("<C-s>")
	}
	write(diff.Added, "Y2")
	write(diff.Removed, "e")
	write(diff.Removed, "b")
	h.command("diff INDEX WORKTREE")
	if got := strings.Join(h.cardRows(), "|"); got != "L5 Y2..Y2|L5 e..e" {
		t.Errorf("unstaged view: %q", got)
	}
	h.command("diff HEAD INDEX")
	if got := strings.Join(h.cardRows(), "|"); got != "L2 b..b|L5 e..e" {
		t.Errorf("staged view: %q", got)
	}
}

func TestChangesShowsTheCommentsOfThePlainViews(t *testing.T) {
	t.Parallel()
	r := sixKindsRepo(t)
	h := newHarness(t, r, 140, 40)
	write := func(kind diff.Kind, at string) {
		h.goLine(kind, at)
		h.keys("c")
		h.typeText("note")
		h.keys("<C-s>")
	}
	write(diff.Added, "Y2")
	h.command("diff HEAD INDEX")
	write(diff.Added, "X")
	write(diff.Removed, "b")
	h.openChanges()
	if got := strings.Join(h.cardRows(), "|"); got != "L2 b..b|L3 X..X|L5 Y2..Y2" {
		t.Errorf("changes screen: %q", got)
	}
}

func TestChangesFilesWithACommentAndNoChange(t *testing.T) {
	t.Parallel()
	r := sixKindsRepo(t)
	r.Write("n.txt", "n1\nn2\nn3\n")
	r.Git("add", "n.txt")
	r.Git("commit", "-q", "-m", "n", "--", "n.txt")
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	h := changesView(t, r)
	d := h.diff()
	for _, c := range []struct {
		name string
		src  review.Source
		want bool
	}{
		{"working tree", review.Source{Kind: review.SourceWorktree}, true},
		{"index", review.Source{Kind: review.SourceIndex}, true},
		{"HEAD", review.Source{Kind: review.SourceCommit, Hash: head}, true},
		{"other commit", review.Source{Kind: review.SourceCommit, Hash: strings.Repeat("b", 40)}, false},
	} {
		com := review.Comment{Path: "n.txt", Source: c.src, StartLine: 2, EndLine: 2}
		if got := h.a.commentShown(d.rp, com); got != c.want {
			t.Errorf("%s: shown %v, want %v", c.name, got, c.want)
		}
	}
	h.seed(
		review.Comment{Path: "n.txt", Source: review.Source{Kind: review.SourceIndex}, StartLine: 2, EndLine: 2, Body: "index"},
		review.Comment{Path: "gone.txt", Source: review.Source{Kind: review.SourceCommit, Hash: strings.Repeat("b", 40)}, StartLine: 1, EndLine: 1, Body: "other"},
	)
	d = h.diff()
	if got := strings.Join(d.extra, " "); got != "n.txt" {
		t.Errorf("extra files %q", got)
	}
	if !h.a.pathHasComment(d.rp, "n.txt") || h.a.pathHasComment(d.rp, "gone.txt") {
		t.Error("pathHasComment does not follow the rule of the three sources")
	}
	h.openBody("n.txt")
	if got := strings.Join(h.cardRows(), "|"); got != "L2 n2..n2" {
		t.Errorf("cards of the extra file %q", got)
	}
	if got := h.changeTree(); strings.Join(got, "|") != "k.txt M ◐|n.txt" {
		t.Errorf("tree %q", got)
	}
}

func TestChangesReadUnchangedReadsTheWorkingTreeThenTheIndexThenHead(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("u.txt", "h1\nh2\n")
	r.Commit("base")
	r.Write("u.txt", "i1\ni2\ni3\n")
	r.Git("add", "u.txt")
	r.Write("u.txt", "w1\n")
	h := changesView(t, r)
	d := h.diff()
	text := func() string {
		res := h.a.readUnchanged(context.Background(), d.rp, git.FileChange{Path: "u.txt"})
		return diff.NewText(res.file)
	}
	if got := text(); got != "w1" {
		t.Errorf("working tree: %q", got)
	}
	r.Remove("u.txt")
	if got := text(); got != "i1\ni2\ni3" {
		t.Errorf("index: %q", got)
	}
	r.Git("reset", "-q", "--", "u.txt")
	if got := text(); got != "h1\nh2" {
		t.Errorf("HEAD: %q", got)
	}
}
