package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

var (
	binOnce sync.Once
	binPath string
	binErr  error
)

// testBinary builds the real program once, in a directory whose name has a space and a quote.
func testBinary(t *testing.T) string {
	t.Helper()
	binOnce.Do(func() {
		dir, err := os.MkdirTemp("", "g9t bin's ")
		if err != nil {
			binErr = err
			return
		}
		binPath = filepath.Join(dir, "g9t")
		cmd := exec.Command("go", "build", "-o", binPath, "../../..")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			binErr = fmt.Errorf("go build: %v\n%s", err, out)
		}
	})
	if binErr != nil {
		t.Fatal(binErr)
	}
	return binPath
}

// historyRepo makes n commits by "Test User", then sets another identity in the repository config.
func historyRepo(t *testing.T, n int) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	for i := 0; i < n; i++ {
		r.Write(fmt.Sprintf("f%d.txt", i), fmt.Sprintf("content %d\n", i))
		r.Commit(fmt.Sprintf("commit %d\n\nbody %d", i, i))
	}
	r.Git("config", "user.name", "New Owner")
	r.Git("config", "user.email", "owner@example.invalid")
	r.Git("config", "commit.gpgsign", "false")
	return r
}

func historyHarness(t *testing.T, r *testutil.Repo) *harness {
	t.Helper()
	h := newTableHarness(t, r, 120, 36)
	h.a.executable = testBinary(t)
	h.command("commits")
	h.table()
	return h
}

// addRemote pushes main to a new bare repository and sets it as the upstream.
func addRemote(t *testing.T, r *testutil.Repo) {
	t.Helper()
	bare := t.TempDir()
	cmd := exec.Command("git", "init", "-q", "--bare", bare)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	r.Git("remote", "add", "origin", bare)
	r.Git("push", "-q", "-u", "origin", "main")
}

func logLines(r *testutil.Repo, format string) []string {
	return strings.Split(r.Git("log", "--format="+format), "\n")
}

func (h *harness) cursorIndex() int {
	h.t.Helper()
	s := h.table()
	id := h.cursorID()
	for i, r := range s.rows {
		if r.id == id {
			return i
		}
	}
	h.t.Fatal("cursor row is unknown")
	return -1
}

func TestResetAuthorsOnCursorCommit(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	before := logLines(r, "%H")
	h := historyHarness(t, r)
	h.keys("R")
	h.has("Reset authors?", "1 selected commit", "1 commit gets a new hash", "The author becomes New Owner <owner@example.invalid>")
	h.hasNot("upstream")
	h.keys("y")
	h.finishOps()
	if got := h.message(); got != "Reset the authors of 1 commit" {
		t.Errorf("message is %q", got)
	}
	if got := logLines(r, "%an"); got[0] != "New Owner" || got[1] != "Test User" || got[2] != "Test User" {
		t.Errorf("authors are %q", got)
	}
	after := logLines(r, "%H")
	if after[0] == before[0] || after[1] != before[1] {
		t.Errorf("hashes: before %q, after %q", before, after)
	}
}

func TestResetAuthorsOnSelectionInTheMiddle(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 6)
	before := map[string][]string{}
	for _, f := range []string{"%an", "%s", "%b", "%T", "%P"} {
		before[f] = logLines(r, f)
	}
	h := historyHarness(t, r)
	h.keys("j", "V", "j", "j")
	h.keys("R")
	h.has("3 selected commits", "4 commits get a new hash")
	h.keys("y")
	h.finishOps()
	if got := h.message(); got != "Reset the authors of 3 commits" {
		t.Errorf("message is %q", got)
	}
	want := []string{"Test User", "New Owner", "New Owner", "New Owner", "Test User", "Test User"}
	if got := logLines(r, "%an"); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("authors are %q, want %q", got, want)
	}
	for _, f := range []string{"%s", "%b", "%T"} {
		if got := logLines(r, f); strings.Join(got, "|") != strings.Join(before[f], "|") {
			t.Errorf("format %s changed: %q, was %q", f, got, before[f])
		}
	}
	if got := h.cursorIndex(); got != 3 {
		t.Errorf("cursor is on row %d, want 3", got)
	}
	if h.table().tb.HasSelection() {
		t.Error("the selection stays")
	}
	h.settle()
	h.has("New Owner")
}

func TestResetAuthorsOnRootCommit(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.keys("G")
	h.keys("R")
	h.has("1 selected commit", "3 commits get a new hash")
	h.keys("y")
	h.finishOps()
	want := "Test User,Test User,New Owner"
	if got := strings.Join(logLines(r, "%an"), ","); got != want {
		t.Errorf("authors are %q, want %q", got, want)
	}
	if got := h.cursorIndex(); got != 2 {
		t.Errorf("cursor is on row %d, want 2", got)
	}
}

func TestResetAuthorsCancel(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	before := r.Git("log", "--format=%H %an")
	h := historyHarness(t, r)
	h.keys("R", "n")
	h.finishOps()
	if len(h.ops) != 0 || h.a.input != nil || r.Git("log", "--format=%H %an") != before {
		t.Error("the cancel changed something")
	}
}

func TestResetAuthorsWarnsAboutUpstream(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Write("new.txt", "new\n")
	r.Commit("local only")
	h := historyHarness(t, r)
	h.keys("R")
	h.has("1 commit gets a new hash")
	h.hasNot("Some of these commits are on the upstream")
	h.keys("n")
	h.keys("jR")
	h.has("2 commits get a new hash", "Some of these commits are on the upstream. A normal push will fail.")
	h.keys("n")
}

func TestResetAuthorsWithoutAuthorLine(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	r.Git("config", "--unset", "user.name")
	r.Git("config", "--unset", "user.email")
	r.Git("config", "user.useConfigOnly", "true")
	h := historyHarness(t, r)
	h.keys("R")
	h.has("Reset authors?", "1 commit gets a new hash")
	h.hasNot("The author becomes")
	h.keys("n")
}

func TestRewordShowsFullMessage(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.keys("r")
	short := r.Git("rev-parse", "--short", "HEAD")
	h.has("Reword "+short, "commit 2", "body 2")
	if got := h.a.textBox().box.Value(); got != "commit 2\n\nbody 2" {
		t.Errorf("box text is %q", got)
	}
}

func TestRewordChangesOnlyThatMessage(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	beforeTrees := logLines(r, "%T")
	beforeHashes := logLines(r, "%H")
	beforeAuthors := logLines(r, "%an")
	h := historyHarness(t, r)
	h.keys("j")
	short := r.Git("rev-parse", "--short", "HEAD~1")
	h.keys("r")
	h.a.textBox().box.SetValue("commit 2 more\n\nbody 2")
	h.keys("<C-s>")
	h.has("Reword?", "2 commits get a new hash")
	h.wantButtons("Cancel", "Reword")
	h.keys("y")
	h.finishOps()
	if got := h.message(); got != "Reworded "+short {
		t.Errorf("message is %q", got)
	}
	got := logLines(r, "%s")
	if strings.Join(got, "|") != "commit 3|commit 2 more|commit 1|commit 0" {
		t.Errorf("subjects are %q", got)
	}
	if r.Git("log", "-1", "--format=%b", "HEAD~1") != "body 2" {
		t.Error("the body changed")
	}
	if strings.Join(logLines(r, "%T"), "|") != strings.Join(beforeTrees, "|") {
		t.Error("a tree changed")
	}
	if strings.Join(logLines(r, "%an"), "|") != strings.Join(beforeAuthors, "|") {
		t.Error("an author changed")
	}
	afterHashes := logLines(r, "%H")
	if afterHashes[0] == beforeHashes[0] || afterHashes[1] == beforeHashes[1] || afterHashes[2] != beforeHashes[2] {
		t.Errorf("hashes: before %q, after %q", beforeHashes, afterHashes)
	}
	if h.a.textBox() != nil || h.cursorIndex() != 1 {
		t.Errorf("box open %v, cursor on row %d", h.a.textBox() != nil, h.cursorIndex())
	}
}

func TestRewordUnchangedText(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	before := r.Git("rev-parse", "HEAD")
	h := historyHarness(t, r)
	h.keys("r", "<C-s>")
	if h.message() != "No change" || h.a.input != nil || len(h.ops) != 0 {
		t.Errorf("message %q, input %v, ops %d", h.message(), h.a.input, len(h.ops))
	}
	if r.Git("rev-parse", "HEAD") != before {
		t.Error("HEAD changed")
	}
}

func TestRewordEmptyText(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 2))
	h.keys("r")
	h.a.textBox().box.SetValue(" \n")
	h.keys("<C-s>")
	if h.message() != "The commit text is empty" || h.a.textBox() == nil {
		t.Errorf("message %q, box %v", h.message(), h.a.textBox() != nil)
	}
}

func TestRewordCancelKeepsText(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 2)
	h := historyHarness(t, r)
	h.keys("r")
	h.a.textBox().box.SetValue("another text")
	h.keys("<C-s>", "n")
	if tb := h.a.textBox(); tb == nil || tb.box.Value() != "another text" {
		t.Fatal("the box did not come back with its text")
	}
	if len(h.ops) != 0 {
		t.Error("an action started")
	}
}

func TestRewordTwoRows(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	h.keys("V", "j", "r")
	if h.message() != "Reword works on one commit" || h.a.input != nil {
		t.Errorf("message %q, input %v", h.message(), h.a.input)
	}
}

func TestRewordFailureKeepsText(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	hook := filepath.Join(r.Dir, ".git", "hooks", "commit-msg")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho refused by the hook >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := r.Git("log", "--format=%H %an %s")
	h := historyHarness(t, r)
	h.keys("j", "r")
	h.a.textBox().box.SetValue("a new text")
	h.keys("<C-s>", "y")
	h.finishOps()
	if got := r.Git("log", "--format=%H %an %s"); got != before {
		t.Errorf("the history changed:\n%s\nwas\n%s", got, before)
	}
	if r.Git("status", "--porcelain") != "" || r.Git("rev-parse", "--abbrev-ref", "HEAD") != "main" {
		t.Error("the repository is not as before")
	}
	if !strings.HasPrefix(h.message(), "Reword: ") {
		t.Errorf("message is %q", h.message())
	}
	for _, ok := h.top().(*tableScreen); !ok; _, ok = h.top().(*tableScreen) {
		h.keys("<Esc>")
	}
	h.keys("r")
	if tb := h.a.textBox(); tb == nil || tb.box.Value() != "a new text" {
		t.Fatalf("the box does not offer the failed text")
	}
	h.keys("<Esc>")
	h.keys("<Esc>")
	h.keys("r")
	if tb := h.a.textBox(); tb == nil || tb.box.Value() != "commit 1\n\nbody 1" {
		t.Errorf("the failed text came a second time")
	}
}

func TestHistoryRefusals(t *testing.T) {
	t.Parallel()
	t.Run("detached", func(t *testing.T) {
		r := historyRepo(t, 3)
		h := historyHarness(t, r)
		r.Git("checkout", "-q", "--detach")
		h.keys("R")
		if got := h.message(); got != "HEAD is detached" {
			t.Errorf("message is %q", got)
		}
		h.keys("r")
		if got := h.message(); got != "HEAD is detached" {
			t.Errorf("message is %q", got)
		}
	})
	t.Run("merge", func(t *testing.T) {
		r := historyRepo(t, 2)
		r.Git("checkout", "-q", "-b", "side")
		r.Write("side.txt", "side\n")
		r.Commit("side")
		r.Git("checkout", "-q", "main")
		r.Write("main.txt", "main\n")
		r.Commit("main")
		r.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
		h := historyHarness(t, r)
		h.keys("G")
		h.keys("R")
		if got := h.message(); got != "The range has a merge commit" {
			t.Errorf("message is %q", got)
		}
	})
	t.Run("operation", func(t *testing.T) {
		r := historyRepo(t, 2)
		h := historyHarness(t, r)
		if err := os.Mkdir(filepath.Join(r.Dir, ".git", "rebase-merge"), 0o755); err != nil {
			t.Fatal(err)
		}
		h.keys("R")
		if got := h.message(); got != "A rebase or a merge is in progress" {
			t.Errorf("message is %q", got)
		}
	})
	t.Run("other branch", func(t *testing.T) {
		h := newTableHarness(t, branchRepo(t), 120, 36)
		h.a.executable = testBinary(t)
		h.command("commits feature")
		h.keys("R")
		if got := h.message(); got != "Reset authors works in the commit table of the current branch (:commits)" {
			t.Errorf("message is %q", got)
		}
		h.keys("r")
		if got := h.message(); got != "Reword works in the commit table of the current branch (:commits)" {
			t.Errorf("message is %q", got)
		}
	})
	t.Run("history changed", func(t *testing.T) {
		if got := refusalText(git.ErrHistoryChanged); got != "The history changed. Try again." {
			t.Errorf("text is %q", got)
		}
	})
}

func TestHistoryWithoutExecutable(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 2))
	h.a.executable = ""
	for _, k := range []string{"R", "r"} {
		h.keys(k)
		if h.message() != "g9t cannot find its own program file" || h.a.input != nil {
			t.Errorf("key %s: message %q", k, h.message())
		}
	}
}

func TestEditorCommandQuotes(t *testing.T) {
	t.Parallel()
	got := sequenceEditor("/a b/it's/g9t")("/t m/p'q")
	want := `'/a b/it'\''s/g9t' sequence-editor '/t m/p'\''q'`
	if got != want {
		t.Errorf("command is %s, want %s", got, want)
	}
}

func TestShowsHeadOnlyForCurrentBranch(t *testing.T) {
	t.Parallel()
	head := git.Head{Branch: "main"}
	for ref, want := range map[string]bool{"": true, "HEAD": true, "main": true, "refs/heads/main": true, "feature": false, "refs/tags/v1": false} {
		if got := showsHead(ref, head); got != want {
			t.Errorf("showsHead(%q) is %v", ref, got)
		}
	}
	if showsHead("main", git.Head{Branch: "main", Detached: true}) {
		t.Error("a detached HEAD shows the history of HEAD for its old branch")
	}
}

func TestHistoryHintsAndHelp(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	addRemote(t, r)
	r.Write("n.txt", "n\n")
	r.Commit("new")
	h := historyHarness(t, r)
	h.legendHas("<R> reset authors", "<r> reword", "<?> help")
	help := h.a.helpText()
	for _, want := range []string{"reset-authors", "reset authors", "reword"} {
		if !strings.Contains(help, want) {
			t.Errorf("help has no %q", want)
		}
	}
}

func startHistoryScenario(t *testing.T, repo *testutil.Repo) *scenario {
	t.Helper()
	r, err := git.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Options{Dir: repo.Dir, Repo: r, Config: testConfig(), Getenv: func(string) string { return "" }, Executable: testBinary(t)}).(*Model)
	s := &scenario{t: t, repo: repo}
	m.requestBG = nil
	m.native = func(string) tea.Cmd { return nil }
	s.tm = teatest.NewTestModel(t, probe{m, s}, teatest.WithInitialTermSize(scenarioWidth, scenarioHeight))
	t.Cleanup(func() {
		s.tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		s.tm.WaitFinished(t, teatest.WithFinalTimeout(scenarioWait))
	})
	return s
}

func TestScenarioResetAuthors(t *testing.T) {
	slow(t)
	t.Parallel()
	r := historyRepo(t, 4)
	s := startHistoryScenario(t, r)
	s.command("commits")
	s.see("HASH", "commit 3", "Test User")
	s.keys("V", "j", "R")
	s.see("Reset authors?", "2 selected commits", "2 commits get a new hash", "The author becomes New Owner")
	s.keys("y")
	s.see("Reset the authors of 2 commits")
	if got := strings.Join(logLines(r, "%an"), ","); got != "New Owner,New Owner,Test User,Test User" {
		t.Errorf("authors are %q", got)
	}
	s.see("New Owner")
}
