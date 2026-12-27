package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func stageLines(n int, edit map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if s, ok := edit[i]; ok {
			if s != "" {
				b.WriteString(s + "\n")
			}
			continue
		}
		fmt.Fprintf(&b, "l%02d\n", i)
	}
	return b.String()
}

// stageRepo has f.txt with two hunks (the first one removes three lines and adds three), g.txt with one hunk, and the directory sub with changes, untracked files and a nested directory.
func stageRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("f.txt", stageLines(20, nil))
	r.Write("g.txt", stageLines(6, nil))
	r.Write("sub/x.txt", stageLines(6, nil))
	r.Write("sub/deep/y.txt", stageLines(6, nil))
	r.Write("keep.txt", "keep\n")
	r.Commit("first")
	r.Write("f.txt", stageLines(20, map[int]string{2: "A2\nA3\nA3b", 3: "", 4: "", 15: "B15"}))
	r.Write("g.txt", stageLines(6, map[int]string{3: "G3"}))
	r.Write("sub/x.txt", stageLines(6, map[int]string{2: "X2"}))
	r.Write("sub/deep/y.txt", stageLines(6, map[int]string{5: "Y5"}))
	r.Write("sub/new.txt", "one\ntwo\n")
	r.Write("sub/deep/n.txt", "n\n")
	return r
}

func (h *harness) treeAt(path string) {
	h.t.Helper()
	if h.diff().bodyFocused {
		h.keys("<Tab>")
	}
	h.keys("gg")
	tr := h.diff().tr
	for i := 0; i < 40; i++ {
		if p, _, ok := tr.CursorPath(); ok && p == path {
			return
		}
		h.keys("j")
	}
	h.t.Fatalf("the tree cursor does not reach %q:\n%s", path, h.screen())
}

func (h *harness) cursorPath() string {
	h.t.Helper()
	p, _, _ := h.diff().tr.CursorPath()
	return p
}

func (h *harness) doOp(keys ...string) {
	h.t.Helper()
	h.keys(keys...)
	h.finishOps()
}

// openTree shows the file in the body and returns the focus to the tree.
func (h *harness) openTree(path string) {
	h.t.Helper()
	h.treeAt(path)
	h.keys("<CR>", "<Tab>")
}

// openBody shows the file in the body and keeps the focus there.
func (h *harness) openBody(path string) {
	h.t.Helper()
	h.treeAt(path)
	h.keys("<CR>")
	if h.diff().path != path || !h.diff().bodyFocused {
		h.t.Fatalf("the body shows %q", h.diff().path)
	}
}

func (h *harness) wantExactMessage(want string) {
	h.t.Helper()
	if got := h.message(); got != want {
		h.t.Errorf("message %q, want %q\n%s", got, want, h.screen())
	}
}

func (h *harness) noOp() {
	h.t.Helper()
	if len(h.ops) != 0 || h.opBusy() {
		h.t.Errorf("an action started: %d pending", len(h.ops))
	}
}

func wantGit(t *testing.T, r *testutil.Repo, want string, args ...string) {
	t.Helper()
	if got := r.Git(args...); got != strings.TrimSpace(want) {
		t.Errorf("git %s:\n%s\nwant:\n%s", strings.Join(args, " "), got, strings.TrimSpace(want))
	}
}

func repoFile(t *testing.T, r *testutil.Repo, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Dir, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(r *testutil.Repo, path string) bool {
	_, err := os.Stat(filepath.Join(r.Dir, path))
	return err == nil
}

func TestStageFileInTree(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openTree("g.txt")
	h.doOp("s")
	wantGit(t, r, "g.txt", "diff", "--cached", "--name-only")
	h.wantExactMessage("Staged g.txt")
	if !slices.Contains(h.changeTree(), "g.txt M ●") {
		t.Errorf("tree %q", h.changeTree())
	}
	h.wantCursor("tree g.txt")
}

// The staged file stays in the tree and the cursor stays on it.
func TestStageFileLeavesToNextFile(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openTree("f.txt")
	h.doOp("s")
	h.wantExactMessage("Staged f.txt")
	h.wantCursor("tree f.txt")
	h.keys("j")
	h.doOp("s")
	h.wantExactMessage("Staged g.txt")
	wantGit(t, r, "f.txt\ng.txt", "diff", "--cached", "--name-only")
}

func TestStageEverythingShowsNoChanges(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.keys("<Tab>", "gg", "V", "G")
	h.doOp("s")
	h.wantExactMessage("Staged 6 files")
	for _, row := range h.changeTree() {
		if strings.Contains(row, ".txt") && !strings.HasSuffix(row, " ●") {
			t.Errorf("tree row %q is not staged", row)
		}
	}
	if h.diff().tr.HasSelection() {
		t.Error("the selection stays")
	}
	wantGit(t, r, "", "diff", "--name-only")
	h.keys("s")
	h.wantExactMessage("Nothing to stage in this file")
	h.keys("<C-x>", "j", "k")
	h.noOp()
}

func TestStageDirectory(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.treeAt("sub")
	h.doOp("s")
	h.wantExactMessage("Staged sub/")
	wantGit(t, r, "sub/deep/n.txt\nsub/deep/y.txt\nsub/new.txt\nsub/x.txt", "diff", "--cached", "--name-only")
	wantGit(t, r, "f.txt\ng.txt", "diff", "--name-only")
}

func TestStageSelectionOfTreeRows(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.treeAt("f.txt")
	h.keys("V", "j")
	h.doOp("s")
	h.wantExactMessage("Staged 2 files")
	wantGit(t, r, "f.txt\ng.txt", "diff", "--cached", "--name-only")
	if h.diff().tr.HasSelection() {
		t.Error("the selection stays")
	}
}

func TestStageHunk(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.doOp("s")
	h.wantExactMessage("Staged hunk (6 lines)")
	wantGit(t, r, stageLines(20, map[int]string{2: "A2\nA3\nA3b", 3: "", 4: ""}), "show", ":f.txt")
	rest := r.Git("diff", "--", "f.txt")
	if !strings.Contains(rest, "-l15\n+B15") || strings.Contains(rest, "A2") {
		t.Errorf("unstaged:\n%s", rest)
	}
}

func TestStageThreeSelectedLines(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.selectRows("-Ul04", "+UA3")
	h.doOp("s")
	h.wantExactMessage("Staged 3 lines")
	wantGit(t, r, stageLines(20, map[int]string{2: "l02\nl03\nA2\nA3", 3: "", 4: ""}), "show", ":f.txt")
	if got := h.rows(); !slices.Contains(got, "-Sl04") || !slices.Contains(got, "+SA3") || !slices.Contains(got, "+UA3b") || !slices.Contains(got, "-Ul02") {
		t.Errorf("rows %q", got)
	}
	rest := r.Git("diff", "--", "f.txt")
	for _, want := range []string{"-l02", "-l03", "+A3b", "-l15", "+B15"} {
		if !strings.Contains(rest, want) {
			t.Errorf("unstaged lacks %q:\n%s", want, rest)
		}
	}
	if strings.Contains(rest, "+A2") || h.diff().dv.HasSelection() {
		t.Errorf("unstaged has A2, or the selection stays:\n%s", rest)
	}
}

func TestStageLinesOfUntrackedFile(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("sub/new.txt")
	h.keys("V")
	h.doOp("s")
	wantGit(t, r, "one", "show", ":sub/new.txt")
	rest := r.Git("diff", "--", "sub/new.txt")
	if !strings.Contains(rest, "+two") || strings.Contains(rest, "+one") {
		t.Errorf("unstaged:\n%s", rest)
	}
	if got := r.Git("status", "--porcelain", "--", "sub/new.txt"); got != "AM sub/new.txt" {
		t.Errorf("status %q", got)
	}
}

func TestStageHunkOfUntrackedFileStagesWholeFile(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("sub/new.txt")
	h.doOp("s")
	wantGit(t, r, "one\ntwo", "show", ":sub/new.txt")
	if got := r.Git("status", "--porcelain", "--", "sub/new.txt"); got != "A  sub/new.txt" {
		t.Errorf("status %q", got)
	}
}

func TestStageAndUnstageDeletedFile(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Remove("g.txt")
	h := newHarness(t, r, 120, 36)
	h.openBody("g.txt")
	h.doOp("s")
	wantGit(t, r, "D\tg.txt", "diff", "--cached", "--name-status")
	h.doOp("u")
	wantGit(t, r, "", "diff", "--cached", "--name-only", "--", "g.txt")
	if exists(r, "g.txt") {
		t.Error("the file exists")
	}
}

func TestUnstageEach(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Git("add", "f.txt", "g.txt", "sub")
	h := newHarness(t, r, 120, 36)
	h.openBody("g.txt")
	h.doOp("u")
	h.wantExactMessage("Unstaged hunk (2 lines)")
	wantGit(t, r, "", "diff", "--cached", "--name-only", "--", "g.txt")
	h.openBody("f.txt")
	h.selectRows("-Sl04", "+SA3")
	h.doOp("u")
	h.wantExactMessage("Unstaged 3 lines")
	wantGit(t, r, stageLines(20, map[int]string{2: "", 3: "", 4: "l04\nA3b", 15: "B15"}), "show", ":f.txt")
	got := r.Git("diff", "--cached", "--", "f.txt")
	for _, want := range []string{"-l02", "-l03", "+A3b", "-l15", "+B15"} {
		if !strings.Contains(got, want) {
			t.Errorf("staged lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "+A2") || strings.Contains(got, "-l04") {
		t.Errorf("staged has too much:\n%s", got)
	}
}

func TestUnstageFilesAndDirectory(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Git("add", "-A")
	h := newHarness(t, r, 120, 36)
	h.treeAt("sub")
	h.doOp("u")
	h.wantExactMessage("Unstaged sub/")
	wantGit(t, r, "f.txt\ng.txt", "diff", "--cached", "--name-only")
	h.treeAt("f.txt")
	h.keys("V", "j")
	h.doOp("u")
	h.wantExactMessage("Unstaged 2 files")
	wantGit(t, r, "", "diff", "--cached", "--name-only")
	for _, row := range h.changeTree() {
		if strings.Contains(row, ".txt") && !strings.HasSuffix(row, " ○") {
			t.Errorf("tree row %q is not unstaged", row)
		}
	}
}

func TestStageAndUnstageWithoutCommit(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\ntwo\n")
	r.Write("b.txt", "b\n")
	h := newHarness(t, r, 120, 36)
	h.openTree("a.txt")
	h.doOp("s")
	wantGit(t, r, "a.txt", "diff", "--cached", "--name-only")
	h.treeAt("a.txt")
	h.doOp("u")
	wantGit(t, r, "", "diff", "--cached", "--name-only")
	if got := r.Git("status", "--porcelain"); got != "?? a.txt\n?? b.txt" {
		t.Errorf("status %q", got)
	}
}

func TestStageRename(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("old.txt", "one\ntwo\nthree\n")
	r.Commit("first")
	r.Git("mv", "old.txt", "new.txt")
	h := newHarness(t, r, 120, 36)
	h.openBody("new.txt")
	h.doOp("u")
	if got := r.Git("status", "--porcelain"); got != "D old.txt\n?? new.txt" {
		t.Errorf("status %q", got)
	}
	wantGit(t, r, "", "diff", "--cached", "--name-only")
}

func TestStageBinaryAndModeChange(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("bin.dat", "a\x00b\x00")
	r.Write("run.sh", "echo\n")
	r.Commit("first")
	r.Write("bin.dat", "a\x00c\x00")
	if err := os.Chmod(filepath.Join(r.Dir, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, r, 120, 36)
	h.openBody("bin.dat")
	h.doOp("s")
	h.wantExactMessage("Staged bin.dat")
	wantGit(t, r, "bin.dat", "diff", "--cached", "--name-only")
	h.openBody("run.sh")
	h.doOp("s")
	wantGit(t, r, "bin.dat\nrun.sh", "diff", "--cached", "--name-only")
}

func TestStageNoHunkUnderCursor(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("G")
	h.keys("s")
	h.wantExactMessage("No hunk under the cursor")
	h.keys("<C-x>")
	h.wantExactMessage("No hunk under the cursor")
	h.noOp()
	h.keys("V", "s")
	h.wantExactMessage("Nothing to stage in the selection")
	h.noOp()
}

func TestStageNonASCIIAndSpaces(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	name := "dir é/my file ü.txt"
	r.Write(name, stageLines(8, nil))
	r.Commit("first")
	r.Write(name, stageLines(8, map[int]string{2: "X2", 7: "X7"}))
	r.Write("dir é/new ü.txt", "n\n")
	h := newHarness(t, r, 120, 36)
	h.openBody(name)
	h.doOp("s")
	wantGit(t, r, stageLines(8, map[int]string{2: "X2"}), "show", ":"+name)
	h.keys("<Tab>")
	h.openTree("dir é/new ü.txt")
	h.doOp("s")
	h.wantExactMessage("Staged dir é/new ü.txt")
	wantGit(t, r, "dir é/my file ü.txt\ndir é/new ü.txt", "-c", "core.quotePath=false", "diff", "--cached", "--name-only")
}

func (h *harness) wantDialog(texts ...string) {
	h.t.Helper()
	if _, ok := h.a.input.(*confirmState); !ok {
		h.t.Fatalf("no confirmation:\n%s", h.screen())
	}
	flat := squash(h.screen())
	for _, w := range texts {
		if !strings.Contains(flat, w) {
			h.t.Errorf("the dialog lacks %q:\n%s", w, h.screen())
		}
	}
}

func TestDiscardHunk(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("<C-x>")
	h.wantDialog("Discard?", "f.txt", "the hunk at line 2", "3 added lines, 3 removed lines")
	h.wantButtons("Cancel", "Discard")
	h.noOp()
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Discarded hunk (6 lines)")
	wantGit(t, r, "", "diff", "--cached", "--name-only")
	if got := repoFile(t, r, "f.txt"); got != stageLines(20, map[int]string{15: "B15"}) {
		t.Errorf("file:\n%s", got)
	}
}

func TestDiscardSelectedLines(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.selectRows("-Ul04", "+UA3")
	h.keys("<C-x>")
	h.wantDialog("Discard?", "f.txt", "lines 2-3", "2 added lines, 1 removed line")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Discarded 3 lines")
	want := stageLines(20, map[int]string{2: "l04\nA3b", 3: "", 4: "", 15: "B15"})
	if got := repoFile(t, r, "f.txt"); got != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	wantGit(t, r, "", "diff", "--cached", "--name-only")
}

func TestDiscardFile(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openTree("g.txt")
	h.keys("<C-x>")
	h.wantDialog("Discard?", "g.txt", "2 changed lines")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Discarded g.txt")
	if got := repoFile(t, r, "g.txt"); got != stageLines(6, nil) {
		t.Errorf("file:\n%s", got)
	}
}

func TestDiscardDirectory(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.treeAt("sub")
	h.keys("<C-x>")
	h.wantDialog("Discard?", "sub/", "4 changed lines in 2 files", "2 untracked files will be deleted", "sub/deep/n.txt", "sub/new.txt")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Discarded sub/")
	if exists(r, "sub/new.txt") || exists(r, "sub/deep/n.txt") {
		t.Error("an untracked file stays")
	}
	if got := repoFile(t, r, "sub/deep/y.txt"); got != stageLines(6, nil) {
		t.Errorf("y.txt:\n%s", got)
	}
	wantGit(t, r, "f.txt\ng.txt", "diff", "--name-only")
	if got := r.Git("status", "--porcelain"); got != "M f.txt\n M g.txt" {
		t.Errorf("status %q", got)
	}
}

func TestDiscardDialogListsFiveFiles(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	r.Commit("first")
	for i := 0; i < 8; i++ {
		r.Write(fmt.Sprintf("d/n%d.txt", i), "x\n")
	}
	h := newHarness(t, r, 120, 36)
	h.treeAt("d")
	h.keys("<C-x>")
	h.wantDialog("8 untracked files will be deleted", "d/n0.txt", "d/n4.txt", "and 3 more")
	if strings.Contains(h.screen(), "d/n5.txt") || strings.Contains(h.screen(), "changed line") {
		t.Error("the dialog lists more than five files or a changed line count")
	}
}

func TestDiscardCancels(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	before := r.Git("status", "--porcelain")
	h.openBody("f.txt")
	for _, cancel := range [][]string{{"n"}, {"<Esc>"}, {"<CR>"}, {"<Right>", "<Left>", "<CR>"}, {"<Tab>", "<S-Tab>", "<CR>"}} {
		h.keys("<C-x>")
		h.wantDialog("Discard?")
		h.keys("x", "j", "<Space>")
		h.wantDialog("Discard?")
		h.keys(cancel...)
		if h.a.input != nil {
			t.Fatalf("the dialog stays after %v", cancel)
		}
		h.noOp()
	}
	h.openTree("sub")
	h.keys("<C-x>", "n")
	h.noOp()
	if got := r.Git("status", "--porcelain"); got != before {
		t.Errorf("status changed:\n%s\nwas:\n%s", got, before)
	}
	if got := repoFile(t, r, "f.txt"); got == stageLines(20, nil) {
		t.Error("f.txt changed")
	}
}

func TestDiscardEnterOnTheActionButtonDiscards(t *testing.T) {
	for _, focus := range []string{"<Tab>", "<S-Tab>", "<Left>", "<Right>", "h", "l"} {
		t.Run(focus, func(t *testing.T) {
			t.Parallel()
			r := stageRepo(t)
			h := newHarness(t, r, 120, 36)
			before := repoFile(t, r, "f.txt")
			h.openBody("f.txt")
			h.keys("<C-x>")
			h.wantDialog("Discard?")
			h.keys(focus)
			h.wantDialog("Discard?")
			h.noOp()
			h.keys("<CR>")
			if h.a.input != nil {
				t.Fatalf("the dialog stays after %s <CR>", focus)
			}
			h.finishOps()
			if got := repoFile(t, r, "f.txt"); got == before {
				t.Error("the hunk is not discarded")
			}
		})
	}
}

func TestDiscardTooSmallRefusesEnterOnTheActionButton(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.treeAt("sub")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.keys("<Tab>")
	h.resize(60, 12)
	h.keys("<CR>")
	h.wantExactMessage(tooSmallDialog)
	h.noOp()
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input = %T, want the dialog to stay", h.a.input)
	}
	h.resize(120, 36)
	h.keys("<CR>")
	if len(h.ops) != 1 {
		t.Errorf("%d actions after <CR> on the action button, want 1", len(h.ops))
	}
}

func TestDiscardDeletedAndUntrackedFiles(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Remove("g.txt")
	h := newHarness(t, r, 120, 36)
	h.openBody("g.txt")
	h.doOp("<C-x>", "y")
	if got := repoFile(t, r, "g.txt"); got != stageLines(6, nil) {
		t.Errorf("g.txt:\n%s", got)
	}
	h.openBody("sub/new.txt")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.keys("y")
	h.finishOps()
	if exists(r, "sub/new.txt") {
		t.Error("the untracked file stays")
	}
}

func TestDiscardNotInStagedView(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Git("add", "-A")
	h := newHarness(t, r, 120, 36)
	h.command("diff HEAD INDEX")
	h.keys("<C-x>")
	h.wantExactMessage("Discard works in the changes view (:diff)")
	h.keys("s")
	h.wantExactMessage("Stage works in the changes view (:diff)")
	h.keys("<Tab>", "<C-x>")
	h.wantExactMessage("Discard works in the changes view (:diff)")
	h.noOp()
}

func TestStageKeysInOtherPairs(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.command("diff INDEX WORKTREE")
	h.keys("u")
	h.wantExactMessage("Unstage works in the changes view (:diff)")
	h.command("diff HEAD")
	for _, k := range []string{"s", "<C-x>"} {
		h.keys(k)
		if !strings.Contains(h.message(), "works in the changes view (:diff)") {
			t.Errorf("%s: message %q", k, h.message())
		}
	}
	h.keys("u")
	if !strings.Contains(h.message(), "Unstage works in the changes view (:diff)") {
		t.Errorf("message %q", h.message())
	}
	h.command("diff HEAD WORKTREE")
	h.keys("<Tab>", "s")
	if !strings.Contains(h.message(), "Stage works in the changes view (:diff)") {
		t.Errorf("message %q", h.message())
	}
	h.noOp()
	wantGit(t, r, "", "diff", "--cached", "--name-only")
}

func TestStageKeysInTablePreview(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Commit("second")
	h := newHarness(t, r, 120, 36)
	h.command("commits")
	h.settle()
	h.keys("<Tab>")
	if h.table().bodyFocused {
		t.Fatal("the preview tree has no focus")
	}
	for _, k := range []string{"s", "u", "<C-x>"} {
		h.keys(k)
		h.wantExactMessage("Not available in the preview")
	}
	h.noOp()
}

func TestStageKeysOnCommentCard(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("g.txt")
	h.comment(diff.Added, "G3", "check")
	h.keys("]")
	if !h.diff().onCard() {
		t.Fatal("the cursor is not on the card")
	}
	h.keys("s")
	h.wantExactMessage("Not available on a comment card")
	h.keys("u")
	h.wantExactMessage("Not available on a comment card")
	h.noOp()
	if _, ok := h.a.input.(*confirmState); ok {
		t.Error("a confirmation is open")
	}
	h.keys("<C-x>")
	h.wantDialog("Delete")
}

func TestStageFileWithOnlyComments(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.seed(wt("keep.txt", 1, "note", "keep"))
	h.treeAt("keep.txt")
	for k, msg := range map[string]string{"s": "Nothing to stage in this file", "<C-x>": "Nothing to discard in this file"} {
		h.keys(k)
		h.wantExactMessage(msg)
	}
	h.noOp()
	h.keys("V", "k", "s")
	h.doOp()
	h.wantExactMessage("Staged g.txt")
}

func TestStageConflictFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("z.txt", "base\n")
	r.Commit("first")
	r.Git("checkout", "-q", "-b", "other")
	r.Write("z.txt", "other\n")
	r.Commit("other")
	r.Git("checkout", "-q", "main")
	r.Write("z.txt", "main\n")
	r.Commit("main")
	if _, err := r.GitErr("merge", "other"); err == nil {
		t.Fatal("no conflict")
	}
	h := newHarness(t, r, 120, 36)
	h.treeAt("z.txt")
	h.keys("<C-x>")
	h.wantExactMessage("No discard of a file with a merge conflict")
	h.noOp()
	h.doOp("s")
	h.wantExactMessage("Staged z.txt")
	if got := r.Git("status", "--porcelain"); !strings.HasPrefix(got, "M  z.txt") {
		t.Errorf("status %q", got)
	}
}

func TestStageRefusesSecondAction(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openTree("g.txt")
	h.keys("s")
	if !h.opBusy() {
		t.Fatal("no action runs")
	}
	h.keys("<C-x>")
	h.wantExactMessage("A git command runs")
	h.keys("P")
	h.wantExactMessage("A git command runs")
	h.keys("j", "k")
	if len(h.ops) != 1 {
		t.Errorf("%d pending actions", len(h.ops))
	}
	h.finishOps()
	wantGit(t, r, "g.txt", "diff", "--cached", "--name-only")
}

func legendLine(h *harness, text string) (row, col int) {
	for i, l := range h.lines()[:4] {
		if c := cellOf(l, text); c >= 0 {
			return i, c
		}
	}
	return -1, -1
}

func TestStageHints(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	r.Git("add", "g.txt")
	h := newHarness(t, r, 120, 36)
	for _, focus := range []string{"body", "tree"} {
		if focus == "tree" {
			h.keys("<Tab>")
		}
		leg := h.legend()
		if !strings.Contains(leg, "<s> stage") || !strings.Contains(leg, "<u> unstage") || strings.Contains(leg, "<C-x>") || strings.Contains(leg, "discard") {
			t.Errorf("%s, changes view:\n%s", focus, leg)
		}
		hr, hc := legendLine(h, "<?>")
		if hr != 3 || hc != cellOf(h.lines()[0], "<:>") {
			t.Errorf("%s: the help hint is not in the first column (%d, %d):\n%s", focus, hr, hc, leg)
		}
	}
	h.command("diff HEAD INDEX")
	leg := h.legend()
	if !strings.Contains(leg, "<C> commit") || strings.Contains(leg, "stage") || strings.Contains(leg, "<C-x>") {
		t.Errorf("staged pair:\n%s", leg)
	}
	h.command("diff HEAD")
	if leg := h.legend(); strings.Contains(leg, "stage") || strings.Contains(leg, "<C-x>") {
		t.Errorf("view of another pair:\n%s", leg)
	}
}

func TestStageKeysRows(t *testing.T) {
	t.Parallel()
	h := newHarness(t, stageRepo(t), 140, 60)
	h.keys("?")
	rows := visibleKeys(keysView(t, h))
	for _, want := range [][2]string{{"<C-x>", "discard"}, {"s", "stage"}, {"u", "unstage"}} {
		if n := countRows(rows, want[0], want[1], ":changes"); n != 1 {
			t.Errorf("%d rows of %v, want one row that merges the file tree and the diff body:\n%s", n, want, linesOf(rows))
		}
	}
}

func TestStageKeepsCardAndSearchAfterReload(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.comment(diff.Added, "B15", "look")
	h.keys("/", "l1")
	h.keys("<CR>")
	h.goLine(diff.Removed, "l02")
	h.keys("V", "j")
	h.doOp("s")
	h.wantExactMessage("Staged 2 lines")
	if h.diff().path != "f.txt" || h.diff().dv.HasSelection() || !strings.Contains(h.screen(), "look") {
		t.Errorf("path %q, selection %v:\n%s", h.diff().path, h.diff().dv.HasSelection(), h.screen())
	}
	h.keys("n", "N", "]", "[", "j", "k")
}
