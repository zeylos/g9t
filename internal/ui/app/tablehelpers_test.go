package app

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/testutil"
)

var tableClock = time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC)

// branchRepo has main with three commits, the branch feature with one more commit, and one uncommitted change.
func branchRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Write("dir/b.txt", "bee\n")
	r.Commit("first commit")
	r.Write("a.txt", "one\ntwo\n")
	r.Write("c2.txt", "second\n")
	r.Commit("second commit")
	r.Git("checkout", "-q", "-b", "feature")
	r.Write("f.txt", "feature file\n")
	r.Commit("feature commit")
	r.Git("checkout", "-q", "main")
	r.Write("a.txt", "one\ntwo\nthree\n")
	r.Commit("third commit")
	r.Write("a.txt", "one\ntwo\nthree\nunstaged\n")
	r.Write("s.txt", "staged\n")
	r.Git("add", "s.txt")
	return r
}

func newTableHarness(t *testing.T, r *testutil.Repo, w, h int) *harness {
	t.Helper()
	hn := newHarness(t, r, w, h)
	hn.a.now = func() time.Time { return tableClock }
	return hn
}

func (h *harness) command(line string) {
	h.t.Helper()
	h.keys(":")
	h.typeText(line)
	h.keys("<CR>")
}

func (h *harness) table() *tableScreen {
	h.t.Helper()
	s, ok := h.a.top().(*tableScreen)
	if !ok {
		h.t.Fatalf("top screen is %s", h.a.top().name())
	}
	return s
}

func (h *harness) cursorID() string {
	h.t.Helper()
	r, _ := h.table().tb.Cursor()
	return r.ID
}

func (h *harness) moveTo(id string) {
	h.t.Helper()
	h.keys("gg")
	for n := 0; h.cursorID() != id; n++ {
		if n > 400 {
			h.t.Fatalf("no row %q", id)
		}
		h.keys("j")
	}
	h.settle()
}

func (h *harness) bodyLines() []string {
	ls := h.lines()
	if len(ls) < 7 {
		return ls
	}
	return ls[h.a.geo.bodyY : len(ls)-h.a.geo.msgRows]
}

func (h *harness) has(want ...string) {
	h.t.Helper()
	s, c := squash(h.screen()), h.confirmText()
	for _, w := range want {
		if !strings.Contains(s, w) && !strings.Contains(c, w) {
			h.t.Errorf("screen has no %q:\n%s", w, h.screen())
		}
	}
}

func (h *harness) hasNot(bad ...string) {
	h.t.Helper()
	s, c := squash(h.screen()), h.confirmText()
	for _, w := range bad {
		if strings.Contains(s, w) || strings.Contains(c, w) {
			h.t.Errorf("screen has %q:\n%s", w, h.screen())
		}
	}
}

func (h *harness) legendHas(want ...string) {
	h.t.Helper()
	l := squash(h.legend())
	for _, w := range want {
		if !strings.Contains(l, w) {
			h.t.Errorf("legend has no %q: %s", w, l)
		}
	}
}

// many adds n commits on the current branch. The first one is a normal commit, so it takes the changes of the worktree; one git fast-import builds the others.
func many(t *testing.T, r *testutil.Repo, n int) {
	t.Helper()
	if n <= 0 {
		return
	}
	r.Write("many.txt", "line 0\n")
	r.Commit("many 0")
	if n == 1 {
		return
	}
	branch := r.Git("symbolic-ref", "HEAD")
	head := r.Git("rev-parse", "HEAD")
	const base = 1767268800 + 100*60
	var b strings.Builder
	for i := 1; i < n; i++ {
		msg := fmt.Sprintf("many %d", i)
		content := fmt.Sprintf("line %d\n", i)
		fmt.Fprintf(&b, "commit %s\ncommitter Test User <test@example.invalid> %d +0000\ndata %d\n%s\n", branch, base+i*60, len(msg), msg)
		if i == 1 {
			fmt.Fprintf(&b, "from %s\n", head)
		}
		fmt.Fprintf(&b, "M 100644 inline many.txt\ndata %d\n%s\n", len(content), content)
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	cmd.Stdin = strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}
	r.Git("reset", "-q", "--hard")
}

func (h *harness) diffPaths() []string {
	h.t.Helper()
	var out []string
	for _, f := range h.diff().files {
		out = append(out, f.Path)
	}
	return out
}

func has(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// newEmptyRepo is a repository with no commit and one staged file.
func newEmptyRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("staged.txt", "staged\n")
	r.Git("add", "staged.txt")
	return r
}

// tableText is the left part of the body: the table without the preview.
func (h *harness) tableText() string {
	var out []string
	for _, l := range h.bodyLines() {
		left, _, _ := strings.Cut(l, "│")
		out = append(out, left)
	}
	return strings.Join(out, "\n")
}
