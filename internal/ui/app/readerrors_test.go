package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func runCmd(h *harness, line string) {
	h.t.Helper()
	h.keys(":")
	h.typeText(line)
	h.keys("<CR>")
}

func wantWarning(t *testing.T, h *harness, line, msg string) {
	t.Helper()
	before := h.a.top()
	n := len(h.a.stack)
	runCmd(h, line)
	if h.message() != msg {
		t.Errorf(":%s: message %q, want %q", line, h.message(), msg)
	}
	if h.a.top() != before || len(h.a.stack) != n {
		t.Errorf(":%s changed the view stack", line)
	}
}

func TestReadErrorMissingRef(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	wantWarning(t, h, "diff nosuch", "Not found: nosuch")
	wantWarning(t, h, "diff HEAD nosuch", "Not found: nosuch")
	wantWarning(t, h, "diff nosuch WORKTREE", "Not found: nosuch")
}

func TestReadErrorNoMergeBase(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Git("checkout", "--orphan", "other")
	r.Git("rm", "-rf", ".")
	r.Write("o.txt", "o\n")
	r.Commit("other")
	r.Git("checkout", "main")
	h := newHarness(t, r, 120, 30)
	wantWarning(t, h, "diff main other", "No common ancestor")
	wantWarning(t, h, "diff other main", "No common ancestor")
}

func TestReadErrorSameSide(t *testing.T) {
	t.Parallel()
	h := newHarness(t, dirtyRepo(t), 120, 30)
	for _, line := range []string{"diff main main", "diff HEAD HEAD", "diff INDEX INDEX", "diff WORKTREE WORKTREE"} {
		wantWarning(t, h, line, "Base and compare are the same side")
	}
	wantWarning(t, h, "diff main HEAD", "HEAD and main are at the same commit")
}

func TestReadErrorRepositoryWithNoCommit(t *testing.T) {
	slow(t)
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("n.txt", "hello\n")
	h := newHarness(t, r, 120, 30)
	if !strings.Contains(h.screen(), "+ hello") || h.diff().tr.Current() != "n.txt" {
		t.Errorf("default diff:\n%s", h.screen())
	}
	runCmd(h, "diff HEAD INDEX")
	if h.top().name() != "diff" || len(h.a.top().(*diffScreen).files) != 0 || !strings.Contains(h.screen(), "No changes") {
		t.Errorf("empty staged diff:\n%s", h.screen())
	}
	r.Git("add", "n.txt")
	h.poll()
	if !strings.Contains(h.screen(), "+ hello") || h.message() != "" {
		t.Errorf("staged diff:\n%s", h.screen())
	}
	runCmd(h, "diff")
	runCmd(h, "diff HEAD")
	if !strings.Contains(h.screen(), "+ hello") || h.diff().tr.Current() != "n.txt" {
		t.Errorf("diff HEAD:\n%s", h.screen())
	}
	if strings.Contains(h.message(), "fatal") {
		t.Errorf("message %q", h.message())
	}
}

func conflictRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "1\n2\n3\n")
	r.Commit("first")
	r.Git("checkout", "-b", "side")
	r.Write("a.txt", "1\nS\n3\n")
	r.Commit("side")
	r.Git("checkout", "main")
	r.Write("a.txt", "1\nM\n3\n")
	r.Commit("main")
	if _, err := r.GitErr("merge", "side"); err == nil {
		t.Fatal("the merge has no conflict")
	}
	return r
}

func TestReadErrorMergeConflict(t *testing.T) {
	slow(t)
	t.Parallel()
	h := newHarness(t, conflictRepo(t), 120, 30)
	s := h.screen()
	if !strings.Contains(s, "a.txt") || !strings.Contains(s, "U") || strings.Contains(s, "Unmerged file") {
		t.Errorf("default pair:\n%s", s)
	}
	for _, want := range []string{"+ <<<<<<< HEAD", "M", "+ =======", "+ S", "+ >>>>>>> side"} {
		if !strings.Contains(s, want) {
			t.Errorf("default pair has no %q", want)
		}
	}
	runCmd(h, "diff HEAD INDEX")
	if !strings.Contains(h.screen(), "Unmerged file") {
		t.Errorf("staged pair:\n%s", h.screen())
	}
	if h.message() != "" {
		t.Errorf("message %q", h.message())
	}
	h.keys("yf")
	if got := h.copied(); len(got) != 1 || got[0] != "a.txt" {
		t.Errorf("copied %q", got)
	}
}

func TestReadErrorNestedRepository(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	r.Write("sub/x.txt", "1\n")
	r.Git("-C", "sub", "init", "-q")
	r.Git("-C", "sub", "add", ".")
	r.Git("-C", "sub", "-c", "user.name=a", "-c", "user.email=a@b.invalid", "commit", "-qm", "x")
	h := newHarness(t, r, 120, 30)
	if !strings.Contains(h.screen(), "Nested repository") || h.diff().tr.Current() != "sub" {
		t.Errorf("screen:\n%s", h.screen())
	}
	h.keys("yf")
	if got := h.copied(); len(got) != 1 || got[0] != "sub" {
		t.Errorf("copied %q", got)
	}
}

func TestReadErrorFileBecomesEmpty(t *testing.T) {
	slow(t)
	t.Parallel()
	r := fileRepo(t, "a.txt", "1\n2\n", "")
	h := newHarness(t, r, 120, 30)
	s := h.screen()
	if !strings.Contains(s, "- 1") || !strings.Contains(s, "- 2") || strings.Contains(s, "No changes") {
		t.Errorf("screen:\n%s", s)
	}
	goTo(t, h, "1")
	yankEq(t, h, "yr", "a.txt")
	yankEq(t, h, "yy", "1")

	r2 := testutil.NewRepo(t)
	r2.Write("a.txt", "x\n")
	r2.Commit("first")
	r2.Write("e.txt", "")
	h2 := newHarness(t, r2, 120, 30)
	if !strings.Contains(h2.screen(), "No changes") || h2.diff().tr.Current() != "e.txt" {
		t.Errorf("empty new file:\n%s", h2.screen())
	}
	yankEq(t, h2, "yf", "e.txt")
}

func TestReadErrorBinaryFile(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("b.bin", "\x00\x01\x02")
	r.Commit("first")
	r.Write("b.bin", "\x00\x01\x03")
	h := newHarness(t, r, 120, 30)
	if !strings.Contains(h.screen(), "Binary file") {
		t.Errorf("screen:\n%s", h.screen())
	}
	if !h.diff().dv.File().Binary {
		t.Error("the file is not binary")
	}
}

func TestReadErrorFileDeletedWhileOpen(t *testing.T) {
	slow(t)
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 30)
	if h.diff().tr.Current() != "a.go" {
		t.Fatalf("current %q", h.diff().tr.Current())
	}
	if err := os.Remove(filepath.Join(r.Dir, "a.go")); err != nil {
		t.Fatal(err)
	}
	h.poll()
	s := h.screen()
	if !strings.Contains(s, "a.go D") && !strings.Contains(squash(s), "a.go D") {
		t.Errorf("tree after the delete:\n%s", s)
	}
	if strings.Contains(h.message(), "fatal") || h.top().name() != "changes" {
		t.Errorf("message %q top %s", h.message(), h.top().name())
	}
	if f := h.diff().dv.File(); f.Status != 'D' || len(f.Lines) == 0 || f.Lines[0].Kind != diff.Removed {
		t.Errorf("open file after the delete: status %q, %d lines", f.Status, len(f.Lines))
	}
	os.Remove(filepath.Join(r.Dir, "b.go"))
	os.Remove(filepath.Join(r.Dir, "new.txt"))
	h.poll()
	h.keys("<Tab>", "j", "<CR>")
	h.poll()
	h.raw()
}

func TestReadErrorOpenFileDisappearsFromList(t *testing.T) {
	t.Parallel()
	r := dirtyRepo(t)
	h := newHarness(t, r, 120, 30)
	r.Git("checkout", "--", "a.go")
	h.poll()
	if h.diff().tr.Current() == "a.go" || len(h.diff().files) != 3 {
		t.Errorf("current %q files %d", h.diff().tr.Current(), len(h.diff().files))
	}
	if strings.Contains(h.message(), "fatal") {
		t.Errorf("message %q", h.message())
	}
}
