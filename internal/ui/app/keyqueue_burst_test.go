package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
)

// sixHunks has f.txt with the lines 1 to 100 and six far hunks: lines 10, 25, 40 (with one added line), 55, 70 (deleted) and 85.
func sixHunks(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var b, c strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "%d\n", i)
		switch i {
		case 10, 25, 55, 85:
			fmt.Fprintf(&c, "X%d\n", i)
		case 40:
			c.WriteString("X40\nadd40\n")
		case 70:
		default:
			fmt.Fprintf(&c, "%d\n", i)
		}
	}
	r.Write("f.txt", b.String())
	r.Commit("init")
	r.Write("f.txt", c.String())
	return r
}

// deletedBlock has f.txt with the lines 1 to 80, the lines 5 to 19 deleted, and the lines 30 and 45 changed.
func deletedBlock(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	var b, c strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&b, "%d\n", i)
		switch {
		case i >= 5 && i <= 19:
		case i == 30:
			c.WriteString("B30\n")
		case i == 45:
			c.WriteString("C45\n")
		default:
			fmt.Fprintf(&c, "%d\n", i)
		}
	}
	r.Write("f.txt", b.String())
	r.Commit("init")
	r.Write("f.txt", c.String())
	return r
}

func (h *harness) finishAllOps() {
	h.t.Helper()
	for i := 0; len(h.ops) > 0; i++ {
		if i > 20 {
			h.t.Fatal("the actions do not end")
		}
		h.finishOps()
	}
}

func (h *harness) resize(w, ht int) {
	h.t.Helper()
	h.width, h.height = w, ht
	h.send(tea.WindowSizeMsg{Width: w, Height: ht})
}

func cachedText(r *testutil.Repo) string { return r.Git("diff", "--cached", "-U0") }

func TestKeyQueueBurstStagesInOrder(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "s", "s")
	if len(h.a.kq) != 2 {
		t.Fatalf("%d keys wait, want 2", len(h.a.kq))
	}
	h.finishAllOps()
	got := cachedText(r)
	for _, want := range []string{"+X10", "+X25", "+X40", "+add40"} {
		if !strings.Contains(got, want) {
			t.Errorf("the index lacks %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{"X55", "-70", "X85"} {
		if strings.Contains(got, bad) {
			t.Errorf("the index has %q:\n%s", bad, got)
		}
	}
	if len(h.a.kq) != 0 || h.opBusy() {
		t.Errorf("%d keys wait, busy %v", len(h.a.kq), h.opBusy())
	}
}

func TestKeyQueueKeysBeforeRefreshLands(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s")
	pending := h.ops
	h.ops = nil
	cmd := h.hold(pending[0]())
	if h.opBusy() {
		t.Fatal("the action still runs")
	}
	h.keys("s")
	if len(h.ops) != 0 || len(h.a.kq) != 1 {
		t.Fatalf("%d actions, %d keys wait", len(h.ops), len(h.a.kq))
	}
	h.run(cmd)
	h.finishAllOps()
	got := cachedText(r)
	if !strings.Contains(got, "+X10") || !strings.Contains(got, "+X25") || strings.Contains(got, "X40") {
		t.Errorf("wrong hunks in the index:\n%s", got)
	}
}

func TestKeyQueueFailureDropsKeys(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "J", "s")
	r.Write("f.txt", "changed\n")
	h.finishOps()
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait", len(h.a.kq))
	}
	if m := h.message(); m != "The file changed. Try again. The next keys were dropped." {
		t.Errorf("message %q", m)
	}
	h.finishAllOps()
	if got := cachedText(r); got != "" {
		t.Errorf("the index has changes:\n%s", got)
	}
}

func TestKeyQueueEscClears(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "J", "s", "<Esc>")
	if len(h.a.kq) != 0 {
		t.Fatalf("%d keys wait", len(h.a.kq))
	}
	h.finishAllOps()
	if got := cachedText(r); strings.Contains(got, "X25") {
		t.Errorf("the second hunk is staged:\n%s", got)
	}
}

func TestKeyQueueGivesWarningToDiscard(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "J", "<C-x>")
	h.wantExactMessage("A git command runs. The next keys were dropped.")
	if len(h.a.kq) != 0 || h.a.input != nil {
		t.Errorf("%d keys wait, input %T", len(h.a.kq), h.a.input)
	}
}

func TestKeyQueueLimit(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s")
	for i := 0; i < keyQueueLimit; i++ {
		h.keys("j")
	}
	if len(h.a.kq) != keyQueueLimit {
		t.Fatalf("%d keys wait, want %d", len(h.a.kq), keyQueueLimit)
	}
	h.keys("j")
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait after the extra key", len(h.a.kq))
	}
	h.wantExactMessage(keysDroppedText)
	h.keys("j", "j")
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait after the dropped queue", len(h.a.kq))
	}
	h.finishAllOps()
}

func TestStageMovesToNextHunkAfterDeletedBlock(t *testing.T) {
	t.Parallel()
	r := deletedBlock(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	for i := 0; i < 14; i++ {
		h.keys("j")
	}
	h.doOp("s")
	h.doOp("s")
	got := cachedText(r)
	if !strings.Contains(got, "-5") || !strings.Contains(got, "+B30") || strings.Contains(got, "C45") {
		t.Errorf("wrong hunks in the index:\n%s", got)
	}
}

func TestCursorGoesToNextHunkAfterUnstage(t *testing.T) {
	t.Parallel()
	r := deletedBlock(t)
	r.Git("add", "f.txt")
	h := changesView(t, r)
	h.openBody("f.txt")
	h.doOp("u")
	h.wantExactMessage("Unstaged hunk (15 lines)")
	h.wantCursor("f.txt -S30")
	h.doOp("u")
	got := r.Git("diff", "-U0")
	if !strings.Contains(got, "-5") || !strings.Contains(got, "+B30") || strings.Contains(got, "C45") {
		t.Errorf("wrong hunks in the worktree diff:\n%s", got)
	}
	if got := cachedText(r); !strings.Contains(got, "+C45") || strings.Contains(got, "B30") || strings.Contains(got, "-5") {
		t.Errorf("wrong hunks in the index:\n%s", got)
	}
}

func TestStageRefusesWhenFileChangedBeforeApply(t *testing.T) {
	t.Parallel()
	block := "p1\np2\np3\np4\np5\np6\n"
	r := testutil.NewRepo(t)
	r.Write("f.txt", block+block)
	r.Commit("f")
	r.Write("f.txt", block+"p1\np2\np3\nX\np4\np5\np6\n")
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s")
	r.Write("f.txt", "h1\nh2\nh3\n"+block+"p1\np2\np3\nX\np4\np5\np6\n"+"p1\np2\np3\nX\np4\np5\np6\n")
	h.finishOps()
	h.wantExactMessage("The file changed. Try again.")
	if got := cachedText(r); got != "" {
		t.Errorf("the index changed:\n%s", got)
	}
	if h.a.top().name() != "changes" {
		t.Errorf("top view %s", h.a.top().name())
	}
}

func TestDiscardRefusesWhenFileChangedAfterDialog(t *testing.T) {
	t.Parallel()
	block := "p1\np2\np3\np4\np5\np6\n"
	r := testutil.NewRepo(t)
	r.Write("f.txt", block+block)
	r.Commit("f")
	r.Write("f.txt", block+"p1\np2\np3\nX\np4\np5\np6\n")
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	changed := "h1\nh2\nh3\nh4\nh5\nh6\n" + "p1\np2\np3\nX\np4\np5\np6\n" + "p1\np2\np3\nX\np4\np5\np6\n"
	r.Write("f.txt", changed)
	h.poll()
	h.focus(true)
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("The file changed. Try again.")
	if got := repoFile(t, r, "f.txt"); got != changed {
		t.Errorf("the file changed:\n%s", got)
	}
}

func TestDiscardFilesUsesTheListOfTheDialog(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	r.Commit("first")
	r.Write("d/n0.txt", "x\n")
	h := newHarness(t, r, 120, 36)
	h.treeAt("d")
	h.keys("<C-x>")
	h.wantDialog("1 untracked file")
	r.Write("d/late.txt", "late\n")
	h.keys("y")
	h.finishOps()
	if _, err := os.Stat(filepath.Join(r.Dir, "d", "late.txt")); err != nil {
		t.Errorf("the discard removed a file that the dialog did not name: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "d", "n0.txt")); err == nil {
		t.Error("the discard kept the listed file")
	}
}

func TestWriteKeysWaitWhileFirstLoad(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h, start := newHarnessLazy(t, r, 120, 36, testConfig())
	h.keys("j", "s")
	h.wantExactMessage("The view is loading.")
	h.noOp()
	h.run(start)
	h.finishAllOps()
	if got := cachedText(r); got != "" {
		t.Errorf("a key acted before the load:\n%s", got)
	}
}

func TestRewriteKeysWaitWhileTableOpens(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	h := historyHarness(t, r)
	h.keys(":")
	h.typeText("commits")
	cmd := h.hold(keyMsg("<CR>"))
	h.keys("R")
	h.wantExactMessage("The view is loading.")
	h.keys("r")
	h.wantExactMessage("The view is loading.")
	h.keys("<C-r>")
	h.wantExactMessage("The view is loading.")
	if len(h.execs) != 0 {
		t.Errorf("got %d execs", len(h.execs))
	}
	h.run(cmd)
	h.noOp()
	if h.a.input != nil {
		t.Errorf("input %T", h.a.input)
	}
}

func TestStageLinesOfPartialNewFileGiveError(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	r.Commit("first")
	var b strings.Builder
	for i := 0; i < 25000; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	r.Write("big.txt", b.String())
	h := newHarness(t, r, 120, 36)
	h.openBody("big.txt")
	h.keys("V", "j", "s")
	h.noOp()
	if m := h.message(); !strings.HasPrefix(m, "No patch for these lines: ") {
		t.Errorf("message %q", m)
	}
	if got := r.Git("diff", "--cached", "--name-only"); got != "" {
		t.Errorf("the whole file is staged: %q", got)
	}
}

func TestStageBodyOnConflictedFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("z.txt", "base\n")
	r.Commit("base")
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
	h.openBody("z.txt")
	h.doOp("s")
	h.wantExactMessage("Staged z.txt")
}

func TestStageFoldedContextLine(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("g.txt")
	h.keys("z", "k")
	h.doOp("s")
	h.wantExactMessage("Staged hunk (2 lines)")
	wantGit(t, r, "g.txt", "diff", "--cached", "--name-only")
}

func TestPushBusyFirst(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, false)
	h := newHarness(t, r, 120, 36)
	h.command("diff")
	h.startOp(okOp("Commit"))
	h.keys("P")
	h.wantExactMessage("A git command runs")
	h.keys("C")
	h.wantExactMessage("A git command runs")
}

func TestPushTargetChangedIsWarning(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	r.Write("b.txt", "two\n")
	r.Commit("second")
	h := newHarness(t, r, 120, 36)
	h.command("diff")
	h.keys("P")
	if len(h.ops) != 1 {
		t.Fatalf("%d actions", len(h.ops))
	}
	r.Git("checkout", "-q", "-b", "other")
	h.finishOps()
	h.wantExactMessage("The branch or its push destination changed. Try again.")
	if h.a.top().name() != "changes" {
		t.Errorf("top view %s", h.a.top().name())
	}
}

func TestRewriteInOtherRefTableRefused(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	r.Commit("c0")
	r.Write("b.txt", "b\n")
	r.Commit("c1 shared")
	r.Git("branch", "feature")
	r.Write("c.txt", "c\n")
	r.Commit("c2 on main")
	r.Git("checkout", "-q", "feature")
	r.Write("d.txt", "d\n")
	r.Commit("d1 on feature")
	r.Git("config", "user.name", "New Owner")
	r.Git("config", "user.email", "owner@example.invalid")
	r.Git("config", "commit.gpgsign", "false")
	before := r.Git("rev-parse", "feature")
	h := newTableHarness(t, r, 120, 36)
	h.a.executable = testBinary(t)
	h.command("commits main")
	h.keys("j", "R")
	h.wantExactMessage("Reset authors works in the commit table of the current branch (:commits)")
	h.keys("r")
	h.wantExactMessage("Reword works in the commit table of the current branch (:commits)")
	if h.a.input != nil || r.Git("rev-parse", "feature") != before {
		t.Errorf("input %T", h.a.input)
	}
}

func TestResetAuthorsConfirmNamesBranchAndCommits(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 8)
	h := historyHarness(t, r)
	h.keys("V", "j", "j", "j", "j", "j", "j")
	h.keys("R")
	h.wantDialog("Branch: main", "commit 7", "commit 6", "commit 5", "commit 4", "commit 3", "and 2 more", "7 selected commits")
	scr := h.screen()
	if strings.Index(scr, "Branch: main") > strings.Index(scr, "7 selected commits") {
		t.Errorf("the branch comes after the counts:\n%s", scr)
	}
	if strings.Contains(scr, "commit 2") {
		t.Errorf("the dialog lists more than five commits:\n%s", scr)
	}
}

func TestResetAuthorsRefusesWhenHistoryMovesAfterKey(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.keys("R")
	h.wantDialog("Branch: main")
	r.Write("late.txt", "late\n")
	r.Commit("late")
	before := rev(r, "HEAD")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("The history changed. Try again.")
	if rev(r, "HEAD") != before {
		t.Error("HEAD moved")
	}
}

func TestResetAuthorsWithStagedChanges(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.keys("R")
	h.wantDialog("Branch: main")
	r.Write("late.txt", "late\n")
	r.Git("add", "late.txt")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Staged changes exist. Commit or unstage them first.")
	if h.a.top().name() != "commits" {
		t.Errorf("top view %s", h.a.top().name())
	}
}

func TestRewordFailureShowsCauseAndKeepsDraft(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	r.Write("f0.txt", "dirty\n")
	hook := filepath.Join(r.Dir, ".git", "hooks", "commit-msg")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'hook says no' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := historyHarness(t, r)
	h.keys("r")
	h.typeText(" more")
	h.keys("<C-s>")
	h.wantDialog("Reword?")
	h.keys("y")
	if len(h.a.rewrites.drafts) == 0 {
		t.Error("the draft is not saved before the action")
	}
	h.finishOps()
	m := h.message()
	if !strings.HasPrefix(m, "Reword: ") || strings.Contains(m, "autostash") {
		t.Errorf("message %q", m)
	}
	if h.a.top().name() != "output" || !strings.Contains(h.screen(), "g9t aborted the rebase. The repository is as before.") {
		t.Errorf("no note in the output view:\n%s", h.screen())
	}
	if len(h.a.rewrites.drafts) == 0 {
		t.Error("the draft is lost after the failure")
	}
}

func TestRewordDraftSurvivesStop(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	h := historyHarness(t, r)
	h.keys("r")
	h.typeText(" kept")
	h.keys("<C-s>", "y")
	if d := h.a.rewrites.drafts; len(d) != 1 || !strings.Contains(fmt.Sprint(d), "kept") {
		t.Fatalf("drafts %v", d)
	}
	h.finishOps()
	if len(h.a.rewrites.drafts) != 0 {
		t.Errorf("the draft stays after success: %v", h.a.rewrites.drafts)
	}
}

func TestDialogsRefuseOnSmallTerminal(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 40, 10)
	h.keys("C")
	if !strings.HasPrefix(h.message(), "The terminal is too small") {
		t.Errorf("message %q", h.message())
	}
	if h.boxOpen() != nil {
		t.Error("the box is open")
	}

	r2 := stageRepo(t)
	h2 := newHarness(t, r2, 60, 12)
	h2.treeAt("sub")
	h2.keys("<C-x>")
	h2.wantExactMessage("The terminal is too small for this dialog.")
	if h2.a.input != nil {
		t.Errorf("input %T", h2.a.input)
	}
}

func TestDialogKeysRefusedAfterShrink(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.treeAt("sub")
	h.keys("<C-x>")
	h.wantDialog("Discard?")
	h.resize(60, 12)
	h.keys("y")
	h.wantExactMessage("The terminal is too small for this dialog.")
	h.noOp()
	h.keys("<Tab>")
	h.wantExactMessage("The terminal is too small for this dialog.")
	h.noOp()
	h.resize(120, 36)
	h.keys("<CR>")
	if h.a.input != nil || len(h.ops) != 0 {
		t.Errorf("the focus moved while the dialog did not fit: input %T, %d actions", h.a.input, len(h.ops))
	}

	h.keys("<C-x>", "<Tab>")
	h.resize(60, 12)
	h.keys("<CR>")
	h.wantExactMessage("The terminal is too small for this dialog.")
	h.noOp()
	h.resize(120, 36)
	h.keys("<CR>")
	if len(h.ops) != 1 {
		t.Errorf("%d actions", len(h.ops))
	}
}

func TestCommitBoxRefusesCtrlSAfterShrink(t *testing.T) {
	t.Parallel()
	r, _ := remoteRepo(t, true)
	stageFile(r)
	h := newHarness(t, r, 120, 36)
	h.keys("C")
	h.typeText("text")
	h.resize(40, 10)
	h.keys("<C-s>")
	if !strings.HasPrefix(h.message(), "The terminal is too small") {
		t.Errorf("message %q", h.message())
	}
	h.noOp()
	if h.boxOpen() == nil {
		t.Error("the box closed")
	}
}

func TestGitPromptSubmitRefusedWhileOpRuns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 36)
	h.startOp(okOp("Fetch"))
	h.keys("!")
	h.typeText("status")
	h.keys("<CR>")
	p, ok := h.a.input.(*promptState)
	if !ok || p.in.Value() != "status" || h.message() != "A git command runs" {
		t.Fatalf("input %T, message %q", h.a.input, h.message())
	}
}

func TestMoreKeysAreNotLostToTheViewAfterBang(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "!")
	h.typeText("st")
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait", len(h.a.kq))
	}
	if _, ok := h.a.input.(*promptState); !ok {
		t.Errorf("input %T", h.a.input)
	}
}

func TestScenarioBurstStagesThreeHunks(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	s := startScenario(t, r)
	s.see("X10")
	s.keys("s", "s", "s")
	// Each stage shows the same message, so the wait ends when the third hunk is in the index. Three stages take long under a heavy load.
	s.waitWithin(3*scenarioWait, "the third staged hunk", func(screen string) bool {
		return strings.Contains(squash(screen), "Staged hunk (3 lines)") && strings.Contains(cachedText(r), "+X40")
	})
	got := cachedText(r)
	for _, want := range []string{"+X10", "+X25", "+X40"} {
		if !strings.Contains(got, want) {
			t.Errorf("the index lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "X55") || strings.Contains(got, "X85") {
		t.Errorf("the index has a later hunk:\n%s", got)
	}
}
