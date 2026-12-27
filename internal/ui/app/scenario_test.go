package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/zeylos/g9t/internal/config"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

const (
	scenarioWidth  = 120
	scenarioHeight = 36
	scenarioWait   = 10 * time.Second
	frameMark      = 0
)

// scenario runs the real model in a real program and records each frame.
type scenario struct {
	t    *testing.T
	repo *testutil.Repo
	tm   *teatest.TestModel

	mu     sync.Mutex
	frames []string
	clips  []string
}

type probe struct {
	tea.Model
	s *scenario
}

func (p probe) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := p.Model.Update(msg)
	return p, cmd
}

func (p probe) View() tea.View {
	v := p.Model.View()
	p.s.record(ansi.Strip(v.Content))
	return v
}

func (s *scenario) record(frame string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.frames); n == 0 || s.frames[n-1] != frame {
		s.frames = append(s.frames, frame)
	}
}

func (s *scenario) screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.frames) == 0 {
		return ""
	}
	return s.frames[len(s.frames)-1]
}

func (s *scenario) copied() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.clips...)
}

// frameReader returns the frames that the program drew since its creation, each after a NUL byte. The first frame is the current one.
type frameReader struct {
	s       *scenario
	next    int
	pending bytes.Buffer
}

func (r *frameReader) Read(p []byte) (int, error) {
	r.s.mu.Lock()
	if r.next == 0 && len(r.s.frames) > 0 {
		r.next = len(r.s.frames) - 1
	}
	for ; r.next < len(r.s.frames); r.next++ {
		r.pending.WriteByte(frameMark)
		r.pending.WriteString(r.s.frames[r.next])
	}
	r.s.mu.Unlock()
	if r.pending.Len() == 0 {
		return 0, io.EOF
	}
	return r.pending.Read(p)
}

func startScenario(t *testing.T, repo *testutil.Repo) *scenario {
	t.Helper()
	cfg := testConfig()
	cfg.Refresh.StatusInterval = 100 * time.Millisecond
	cfg.Refresh.RefsInterval = 100 * time.Millisecond
	return startScenarioConfig(t, repo, cfg)
}

func startScenarioConfig(t *testing.T, repo *testutil.Repo, cfg config.Config) *scenario {
	t.Helper()
	r, err := git.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Options{Dir: repo.Dir, Repo: r, Config: cfg, Getenv: func(string) string { return "" }}).(*Model)
	s := &scenario{t: t, repo: repo}
	m.requestBG = nil
	m.native = func(string) tea.Cmd { return nil }
	m.clip = func(text string) tea.Cmd {
		s.mu.Lock()
		s.clips = append(s.clips, text)
		s.mu.Unlock()
		return nil
	}
	s.tm = teatest.NewTestModel(t, probe{m, s}, teatest.WithInitialTermSize(scenarioWidth, scenarioHeight))
	t.Cleanup(func() {
		s.tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		s.tm.WaitFinished(t, teatest.WithFinalTimeout(scenarioWait))
	})
	return s
}

// waitTB makes a failed wait show the last frame only.
type waitTB struct {
	testing.TB
	s    *scenario
	what string
}

func (w waitTB) Fatal(args ...any) {
	w.Helper()
	w.TB.Fatalf("waited for %s; the last frame is:\n%s\ncopied: %q", w.what, w.s.screen(), w.s.copied())
}

// waitFor waits for a frame that satisfies ok.
func (s *scenario) waitFor(what string, ok func(screen string) bool) {
	s.t.Helper()
	s.waitWithin(scenarioWait, what, ok)
}

// waitWithin waits like waitFor, with a budget of its own.
func (s *scenario) waitWithin(budget time.Duration, what string, ok func(screen string) bool) {
	s.t.Helper()
	teatest.WaitFor(waitTB{s.t, s, what}, &frameReader{s: s}, func(b []byte) bool {
		frame := b[bytes.LastIndexByte(b, frameMark)+1:]
		return ok(string(frame))
	}, teatest.WithDuration(budget), teatest.WithCheckInterval(10*time.Millisecond))
}

// see waits for a frame that has all the texts, with the spaces of each line reduced to one.
func (s *scenario) see(texts ...string) {
	s.t.Helper()
	s.waitFor("texts "+strings.Join(texts, " | "), func(screen string) bool {
		flat := squash(screen)
		for _, w := range texts {
			if !strings.Contains(flat, w) {
				return false
			}
		}
		return true
	})
}

// gone waits for a frame that has none of the texts.
func (s *scenario) gone(texts ...string) {
	s.t.Helper()
	s.waitFor("no texts "+strings.Join(texts, " | "), func(screen string) bool {
		flat := squash(screen)
		for _, w := range texts {
			if strings.Contains(flat, w) {
				return false
			}
		}
		return true
	})
}

func (s *scenario) keys(names ...string) {
	s.t.Helper()
	for _, n := range names {
		if strings.HasPrefix(n, "<") && len(n) > 1 {
			s.tm.Send(keyMsg(n))
			continue
		}
		for _, r := range n {
			s.tm.Send(keyMsg(string(r)))
		}
	}
}

func (s *scenario) typeText(text string) {
	for _, r := range text {
		s.tm.Send(tea.KeyPressMsg(tea.Key{Code: r, Text: string(r)}))
	}
}

func (s *scenario) command(line string) {
	s.keys(":")
	s.typeText(line)
	s.keys("<CR>")
}

func (s *scenario) draft() review.Review {
	s.t.Helper()
	rev, err := review.Open(draftPath(s.repo)).Load()
	if err != nil {
		s.t.Fatal(err)
	}
	return rev
}

func TestScenarioUnstagedChanges(t *testing.T) {
	t.Parallel()
	s := startScenario(t, dirtyRepo(t))
	s.see("package main", "Branch: main", "Base: HEAD", "Compare: working tree (main)", "View: changes(4)")
	screen := s.screen()
	for _, want := range []string{"Changes", "a.go M ○", "b.go M ○", "d.txt D ○", "new.txt ? ○"} {
		if !strings.Contains(squash(screen), want) {
			t.Errorf("no %q:\n%s", want, screen)
		}
	}
	var cursor []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), ">") {
			cursor = append(cursor, squash(l))
		}
	}
	if len(cursor) != 1 || !strings.HasPrefix(cursor[0], "> 10 ○ - return fmt.Sprint(\"old\", 1)") {
		t.Errorf("cursor is not on the first hunk: %q", cursor)
	}
	if !strings.Contains(squash(screen), "10 ○ + return fmt.Sprint(\"new\", 1)") {
		t.Errorf("no added line:\n%s", screen)
	}
}

func TestScenarioEditByAnotherProcess(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	s := startScenario(t, r)
	s.see(`"new", 1`)
	edit := func(tag string) string {
		return strings.Replace(strings.Replace(goSource(8, "old"), `"old", 1`, `"new", 1`, 1), `"old", 0`, `"`+tag+`", 0`, 1)
	}
	r.Write("a.go", edit("by-agent"))
	s.see(`"by-agent", 0`)
	r.Write("a.go", edit("by-agent-two"))
	s.see(`"by-agent-two", 0`)
	s.gone(`"by-agent", 0`)
}

func TestScenarioBranchesAndBack(t *testing.T) {
	slow(t)
	t.Parallel()
	s := startScenario(t, branchRepo(t))
	s.see("a.txt")
	s.command("branches")
	s.see("Changes", "feature")
	s.keys("jj")
	s.see("Base: main", "Compare: feature", "View: branches(3)")
	s.keys("<CR>")
	s.see("View: branches(3) > diff(1)", "Base: main", "Compare: feature", "+ feature file")
	s.keys("<Esc>", "<Esc>")
	s.see("Base: main", "Compare: feature", "View: branches(3)", "Changes")
	s.gone("> diff")
	s.keys("kk")
	s.see("Base: HEAD", "Compare: working tree (main)", "s.txt A")
}

func TestScenarioMarkTagThenBranch(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Git("tag", "v1", "main~2")
	s := startScenario(t, r)
	s.see("a.txt")
	s.command("tags")
	s.see("v1", "Base: v1")
	s.keys("b")
	s.see("Base: v1 (marked)")
	s.command("branches")
	s.see("Changes", "feature", "Compare: working tree (main)")
	s.keys("jj")
	s.see("Base: v1 (marked)", "Compare: feature")
	s.keys("<CR>")
	s.see("Base: v1", "Compare: feature", "View: branches(3) > diff(", "f.txt")
	s.gone("(marked)")
}

func TestScenarioCommitRange(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	s := startScenario(t, r)
	s.see("a.txt")
	s.command("branches")
	s.see("feature")
	s.keys("jj", "c")
	s.see("View: branches(3) > commits(3) feature", "feature commit", "second commit", "first commit")
	s.keys("s")
	s.see("feature commit", "Test User")
	s.gone("HASH")
	s.keys("<Esc>")
	s.see("HASH", "View: branches(3) > commits(3) feature")
	s.keys("V", "j")
	first := r.Git("rev-parse", "--short", "feature~2")
	newest := r.Git("rev-parse", "--short", "feature")
	s.see("Base: "+first, "Compare: "+newest+" feature commit")
	s.keys("<CR>")
	s.see("Base: "+first, "Compare: "+newest, "a.txt M", "c2.txt A", "f.txt A")
	s.gone("dir/b.txt")
}

func TestScenarioStash(t *testing.T) {
	slow(t)
	t.Parallel()
	r := branchRepo(t)
	r.Write("untracked.txt", "only in the stash\n")
	r.Git("stash", "push", "-u", "-q")
	s := startScenario(t, r)
	s.see("Working tree is clean")
	s.command("stash")
	s.see("stash@{0}", "WIP on main", "View: stash(1)")
	s.keys("<CR>")
	s.see("View: stash(1) > diff(3)", "Compare: stash@{0}", "untracked.txt", "a.txt", "s.txt")
	s.keys("<Esc>", "<Esc>")
	s.see("View: stash(1)", "STASH")
}

func TestScenarioYankInDiffBody(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	s := startScenario(t, r)
	removed, added := a1Removed, a1Added
	s.see(removed)
	selectBoth := func() {
		s.keys("V", "j")
		s.see(added)
	}
	selectBoth()
	s.keys("yr")
	s.see("Copied a.go:10")
	s.keys("k")
	s.see(removed)
	selectBoth()
	s.keys("yp")
	s.see("Copied --- a/a.go")
	s.keys("k")
	s.see(removed)
	selectBoth()
	s.keys("yy")
	s.see("Copied")
	wantPatch := "--- a/a.go\n+++ b/a.go\n@@ -7,7 +7,7 @@\n }\n \n func f1() string {\n" +
		"-\treturn fmt.Sprint(\"old\", 1)\n+\treturn fmt.Sprint(\"new\", 1)\n }\n \n func f2() string {\n"
	want := []string{"a.go:10", wantPatch, "\treturn fmt.Sprint(\"old\", 1)\n\treturn fmt.Sprint(\"new\", 1)"}
	got := s.copied()
	if len(got) != 3 {
		t.Fatalf("copied %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("copy %d is %q, want %q", i, got[i], want[i])
		}
	}
	check := exec.Command("git", "apply", "--check", "--cached")
	check.Dir, check.Env, check.Stdin = r.Dir, r.Env(), strings.NewReader(got[1])
	if out, err := check.CombinedOutput(); err != nil {
		t.Errorf("git apply --check: %v\n%s", err, out)
	}
}

const (
	a1Removed = `> 10 ○ - return fmt.Sprint("old", 1)`
	a1Added   = `> 10 ○ + return fmt.Sprint("new", 1)`
	b0Removed = `> 6 ○ - return fmt.Sprint("old", 0)`
	b0Added   = `> 6 ○ + return fmt.Sprint("new", 0)`
)

func TestScenarioCommentCard(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	s := startScenario(t, r)
	s.see(a1Removed)
	s.keys("j")
	s.see(a1Added)
	s.keys("c")
	s.see("Comment on a.go:10")
	s.typeText("Return the error.")
	s.keys("<C-s>")
	s.see("draft · L10", "Return the error.")
	rev := s.draft()
	if len(rev.Comments) != 1 {
		t.Fatalf("%d comments in the draft file", len(rev.Comments))
	}
	c := rev.Comments[0]
	if c.Path != "a.go" || c.StartLine != 10 || c.EndLine != 10 || c.Body != "Return the error." || c.State != review.Draft ||
		len(c.LineText) != 1 || c.LineText[0] != a1Text {
		t.Errorf("comment %+v", c)
	}
}

// commentTwoFiles writes a comment on a.go and one on b.go as a user does.
func (s *scenario) commentTwoFiles() {
	s.see(a1Removed)
	s.keys("j")
	s.see(a1Added)
	s.keys("c")
	s.see("Comment on a.go:10")
	s.typeText("Return the error.")
	s.keys("<C-s>")
	s.see("draft · L10")
	s.keys("<Tab>", "j", "<CR>")
	s.see(b0Removed)
	s.keys("j")
	s.see(b0Added)
	s.keys("c")
	s.see("Comment on b.go:6")
	s.typeText("This is wrong.")
	s.keys("<C-s>")
	s.see("draft · L6")
}

func TestScenarioSubmitToAgent(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	s := startScenario(t, r)
	s.commentTwoFiles()
	s.keys("<C-s>")
	s.see("Copy the draft comments for an agent")
	s.keys("a")
	s.see("sent · L6")
	if got := s.copied(); len(got) != 1 || got[0] != twoCommentPrompt {
		t.Errorf("copied %q", got)
	}
	rev := s.draft()
	if len(rev.Comments) != 2 {
		t.Fatalf("%d comments", len(rev.Comments))
	}
	for _, c := range rev.Comments {
		if c.State != review.Sent {
			t.Errorf("comment on %s is %s", c.Path, c.State)
		}
	}
}

func TestScenarioStaleAfterChange(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	s := startScenario(t, r)
	s.see(a1Removed)
	s.keys("j")
	s.see(a1Added)
	s.keys("c")
	s.see("Comment on a.go:10")
	s.typeText("Check this.")
	s.keys("<C-s>")
	s.see("draft · L10")
	s.gone("stale")
	orig, err := os.ReadFile(filepath.Join(r.Dir, "a.go"))
	if err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", strings.Replace(string(orig), `"new", 1`, `"agent", 1`, 1))
	s.see("stale")
	r.Write("a.go", string(orig))
	s.gone("stale")
}

func TestScenarioTwoPrograms(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	first := startScenario(t, r)
	second := startScenario(t, r)
	first.see(a1Removed)
	second.see(a1Removed)
	first.keys("j")
	first.see(a1Added)
	first.keys("c")
	first.see("Comment on a.go:10")
	first.typeText("From the first.")
	first.keys("<C-s>")
	first.see("draft · L10")
	second.see("draft · L10", "From the first.")
}

func TestScenarioFilterAndSearch(t *testing.T) {
	slow(t)
	t.Parallel()
	s := startScenario(t, branchRepo(t))
	s.see("a.txt")
	s.command("branches")
	s.see("Changes", "feature")
	s.keys("/")
	s.typeText("feat")
	s.see("/feat", "feature commit")
	s.gone("Changes", "third commit")
	s.keys("<CR>")
	s.see("Base: main", "Compare: feature")
	s.keys("<Esc>")
	s.see("Changes", "third commit")
}

func TestScenarioSearchInBody(t *testing.T) {
	t.Parallel()
	s := startScenario(t, dirtyRepo(t))
	s.see(a1Removed)
	s.keys("/")
	s.typeText("func f")
	s.see("/func f")
	s.keys("<CR>")
	s.see("8 lines match", "> 13 13 func f2() string {")
	s.keys("n")
	s.see("> 17 17 func f3() string {")
	s.keys("N")
	s.see("> 13 13 func f2() string {")
	s.keys("<Esc>")
	s.gone("/func f")
}

func TestScenarioAgentLoop(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	s := startScenario(t, r)
	s.commentTwoFiles()
	s.keys("<C-s>")
	s.see("Copy the draft comments for an agent")
	s.keys("a")
	s.see("sent ·")
	b, err := os.ReadFile(filepath.Join(r.Dir, "b.go"))
	if err != nil {
		t.Fatal(err)
	}
	r.Write("b.go", strings.Replace(string(b), `"new", 0`, `"fixed", 0`, 1))
	r.Git("add", "-A")
	r.Git("-c", "user.name=agent", "-c", "user.email=agent@example.invalid", "commit", "-q", "-m", "agent")
	s.waitFor("a default view with no status letters", func(screen string) bool {
		tree := treeOf(screen)
		return strings.Contains(squash(screen), "stale") && strings.Contains(tree, "a.go") && strings.Contains(tree, "b.go") &&
			!strings.ContainsAny(tree, "MD?")
	})
	s.command("review")
	s.see("sent a.go:10", "sent stale b.go:6", "View: review(2)")
	s.keys("<CR>")
	s.see("View: review(2) > changes(2)", "package main", "sent · L10", "Return the error.")
	s.keys("<Esc>", "<Esc>")
	s.see("STATE", "sent a.go:10")
	s.keys("j", "<CR>")
	s.see("View: review(2) > changes(2)", "package main", "sent · L6 · ", "stale", "This is wrong.")
	s.keys("<Esc>", "<Esc>")
	s.see("STATE", "sent a.go:10")
	s.keys("k", "r")
	s.see("View: review(1)")
	s.gone("a.go:10")
	if rev := s.draft(); len(rev.Comments) != 1 || rev.Comments[0].Path != "b.go" {
		t.Errorf("draft file after r: %+v", rev.Comments)
	}
	s.command("review clear")
	s.see("Remove the sent comments", "1 comment")
	s.keys("y")
	s.see("No comments")
	s.gone("b.go:6")
	if rev := s.draft(); len(rev.Comments) != 0 {
		t.Errorf("draft file after clear: %+v", rev.Comments)
	}
}

// treeOf returns the right pane of the screen.
func treeOf(screen string) string {
	var out []string
	for _, l := range strings.Split(screen, "\n") {
		if _, rest, ok := strings.Cut(l, "│"); ok {
			out = append(out, rest)
		}
	}
	return strings.Join(out, "\n")
}

func TestScenarioCleanRepository(t *testing.T) {
	t.Parallel()
	s := startScenario(t, cleanRepo(t))
	s.see("first", "Working tree is clean", "View: commits(1)")
	s.command("diff")
	s.see("No changes", "View: changes(0)")
}

func TestScenarioNoCommit(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("x.txt", "hello\n")
	s := startScenario(t, r)
	s.see("x.txt ? ○", "1 ○ + hello", "Compare: working tree (main)")
	s.command("commits")
	s.see("No commits")
	s.command("branches")
	s.see("Changes", "Working tree against HEAD")
	s.gone("Unstaged changes", "Staged changes")
}

func TestScenarioDetachedHead(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Git("checkout", "-q", "--detach")
	short := r.Git("rev-parse", "--short", "HEAD")
	r.Write("a.txt", "two\n")
	s := startScenario(t, r)
	s.see("Compare: working tree ("+short+")", "a.txt M", "+ two")
	s.command("branches")
	s.see("Changes", "Compare: working tree ("+short+")", "main")
}

// deleteConflictRepo has a merge conflict where one side changed a.txt and the other side deleted it.
func deleteConflictRepo(t *testing.T, oursDeleted bool) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "1\n2\n3\n")
	r.Commit("first")
	r.Git("checkout", "-q", "-b", "side")
	if oursDeleted {
		r.Write("a.txt", "1\nS\n3\n")
	} else {
		r.Remove("a.txt")
	}
	r.Commit("side")
	r.Git("checkout", "-q", "main")
	if oursDeleted {
		r.Remove("a.txt")
	} else {
		r.Write("a.txt", "1\nM\n3\n")
	}
	r.Commit("main")
	if _, err := r.GitErr("merge", "side"); err == nil {
		t.Fatal("the merge has no conflict")
	}
	return r
}

func TestScenarioConflictBothChanged(t *testing.T) {
	slow(t)
	t.Parallel()
	s := startScenario(t, conflictRepo(t))
	s.see("a.txt U", "+ <<<<<<< HEAD", "3 M", "+ =======", "+ S", "+ >>>>>>> side")
	s.command("diff HEAD INDEX")
	s.see("Unmerged file", "a.txt U")
}

func TestScenarioConflictDeletedByThem(t *testing.T) {
	t.Parallel()
	s := startScenario(t, deleteConflictRepo(t, false))
	s.see("a.txt U", "Unmerged file")
	s.gone("No changes")
	s.command("diff HEAD INDEX")
	s.see("Unmerged file", "a.txt U")
}

func TestScenarioConflictDeletedByUs(t *testing.T) {
	slow(t)
	t.Parallel()
	s := startScenario(t, deleteConflictRepo(t, true))
	s.see("a.txt U", "+ 1", "+ S", "+ 3")
	s.gone("No changes")
	s.command("diff HEAD INDEX")
	s.see("Unmerged file", "a.txt U")
}

func TestScenarioStageAndUnstageHunk(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	s := startScenario(t, r)
	s.see(a1Removed)
	s.keys("s")
	s.see("Staged hunk (2 lines)", "a.go M ◐", "b.go M ○", `> 30 ○ - return fmt.Sprint("old", 6)`)
	if got := r.Git("diff", "--cached", "--name-only"); got != "a.go" {
		t.Errorf("staged files %q", got)
	}
	s.command("diff HEAD INDEX")
	s.see("Base: HEAD", "Compare: index (main)", `- return fmt.Sprint("old", 1)`)
	s.command("diff")
	s.see("Base: HEAD", "Compare: working tree (main)", "View: changes(4)")
	s.see(`> 10 ● - return fmt.Sprint("old", 1)`, `10 ● + return fmt.Sprint("new", 1)`)
	s.keys("u")
	s.see("Unstaged hunk (2 lines)", a1Removed, "a.go M ○")
	if got := r.Git("diff", "--cached", "--name-only"); got != "" {
		t.Errorf("staged files %q", got)
	}
	if got := r.Git("diff", "--name-only"); got != "a.go\nb.go\nd.txt" {
		t.Errorf("unstaged files %q", got)
	}
}
