package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func rawMessage(t *testing.T, tr *testutil.Repo) string {
	t.Helper()
	cmd := exec.Command("git", "cat-file", "commit", "HEAD")
	cmd.Dir = tr.Dir
	cmd.Env = tr.Env()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	_, msg, _ := strings.Cut(string(out), "\n\n")
	return msg
}

func commitVerbatim(t *testing.T, tr *testutil.Repo, msg string) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "msg")
	if err := os.WriteFile(f, []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	tr.Git("commit", "-q", "--cleanup=verbatim", "-F", f)
}

func TestAmendKeepsTheMessageByteForByte(t *testing.T) {
	ctx := context.Background()
	msgs := map[string]string{
		"trailing spaces":  "Subject with spaces   \n\nBody line  \t\n",
		"blank lines":      "Subject\n\n\n\nBody after three blank lines\n\n\n",
		"hash line":        "Subject\n\n# not a comment\n#another\n",
		"trailer":          "Subject\n\nBody\n\nSigned-off-by: A B <a@example.invalid>\nCo-authored-by: C D <c@example.invalid>\n",
		"no final newline": "Subject only",
		"carriage return":  "Subject\r\n\r\nBody\r\n",
	}
	for name, msg := range msgs {
		t.Run(name, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Write("a.txt", "a\n")
			tr.Git("add", "a.txt")
			commitVerbatim(t, tr, msg)
			before := rawMessage(t, tr)
			tr.Write("b.txt", "b\n")
			tr.Git("add", "b.txt")
			out, err := r.Amend(ctx)
			mustOK(t, out, err)
			if got := rawMessage(t, tr); got != before {
				t.Errorf("message changed:\n got %q\nwant %q", got, before)
			}
		})
	}
}

func TestAmendTreeAuthorAndDate(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("-c", "user.name=First Author", "-c", "user.email=first@example.invalid", "commit", "-q", "--allow-empty", "-m", "base")
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	tr.Git("-c", "user.name=First Author", "-c", "user.email=first@example.invalid", "commit", "-q", "-m", "work")
	oldHash := tr.Git("rev-parse", "HEAD")
	oldAuthor := tr.Git("log", "-1", "--format=%an <%ae> %aI")
	oldCommitter := tr.Git("log", "-1", "--format=%cI")
	parent := tr.Git("rev-parse", "HEAD^")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	out, err := r.Amend(ctx)
	mustOK(t, out, err)
	if got := tr.Git("rev-parse", "HEAD"); got == oldHash {
		t.Error("HEAD did not change")
	}
	if got := tr.Git("rev-parse", "HEAD^"); got != parent {
		t.Errorf("parent = %s, want %s", got, parent)
	}
	if got := tr.Git("ls-tree", "-r", "--name-only", "HEAD"); got != "a.txt\nb.txt\nseed.txt" {
		t.Errorf("tree = %q", got)
	}
	if got := tr.Git("log", "-1", "--format=%an <%ae> %aI"); got != oldAuthor {
		t.Errorf("author = %q, want %q", got, oldAuthor)
	}
	if got := tr.Git("log", "-1", "--format=%cI"); got == oldCommitter {
		t.Errorf("committer date stayed %q", got)
	}
	if got := tr.Git("status", "--porcelain"); got != "" {
		t.Errorf("status = %q", got)
	}
}

func TestAmendHooks(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	tr.Git("commit", "-q", "-m", "first")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	old := tr.Git("rev-parse", "HEAD")
	marker := filepath.Join(t.TempDir(), "ran")
	hook(t, tr, "pre-commit", "echo ran > "+marker+"\necho hook output text >&2\nexit 1")
	out, err := r.Amend(ctx)
	if err == nil || !strings.Contains(out, "hook output text") {
		t.Errorf("err = %v, out = %q", err, out)
	}
	if _, serr := os.Stat(marker); serr != nil {
		t.Error("the pre-commit hook did not run")
	}
	if got := tr.Git("rev-parse", "HEAD"); got != old {
		t.Errorf("HEAD changed to %s after a hook failure", got)
	}
	if got := tr.Git("diff", "--cached", "--name-only"); got != "b.txt" {
		t.Errorf("index = %q", got)
	}
}

func TestAmendCheck(t *testing.T) {
	ctx := context.Background()
	isolate(t)
	empty := testutil.NewRepo(t)
	empty.Write("x.txt", "x\n")
	empty.Git("add", "x.txt")
	if _, err := open(t, empty.Dir).AmendCheck(ctx); !errors.Is(err, ErrNoCommitToAmend) {
		t.Errorf("no commit: err = %v", err)
	}
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	tr.Git("commit", "-q", "-m", "first subject")
	if _, err := r.AmendCheck(ctx); !errors.Is(err, ErrNothingStaged) {
		t.Errorf("nothing staged: err = %v", err)
	}
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	info, err := r.AmendCheck(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Head != tr.Git("rev-parse", "HEAD") || info.Short != tr.Git("rev-parse", "--short", "HEAD") ||
		info.Subject != "first subject" || info.OnUpstream {
		t.Errorf("info = %+v", info)
	}
	tr.Git("checkout", "-q", "--detach")
	if _, err := r.AmendCheck(ctx); err != nil {
		t.Errorf("detached HEAD: err = %v", err)
	}
}

func TestAmendCheckMergeCommit(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("base")
	tr.Git("checkout", "-q", "-b", "side")
	tr.Write("s.txt", "s\n")
	tr.Commit("side")
	tr.Git("checkout", "-q", "main")
	tr.Write("m.txt", "m\n")
	tr.Commit("main")
	tr.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	if _, err := r.AmendCheck(ctx); !errors.Is(err, ErrAmendMerge) {
		t.Errorf("err = %v", err)
	}
}

func TestAmendCheckOperations(t *testing.T) {
	ctx := context.Background()
	for _, name := range stateFiles {
		t.Run(name, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Write("a.txt", "a\n")
			tr.Commit("first")
			tr.Write("b.txt", "b\n")
			tr.Git("add", "b.txt")
			if err := os.WriteFile(filepath.Join(tr.Dir, ".git", name), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := r.AmendCheck(ctx); !errors.Is(err, ErrOperationRunning) {
				t.Errorf("check: err = %v", err)
			}
			if _, err := r.AmendRun(ctx, AmendInfo{Head: tr.Git("rev-parse", "HEAD")}); !errors.Is(err, ErrOperationRunning) {
				t.Errorf("run: err = %v", err)
			}
		})
	}
}

func TestAmendCheckUpstream(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	tr.Git("init", "-q", "--bare", "-b", "main", bare)
	tr.Git("remote", "add", "origin", bare)
	tr.Write("a.txt", "a\n")
	tr.Commit("pushed")
	tr.Git("push", "-q", "-u", "origin", "main")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	info, err := r.AmendCheck(ctx)
	if err != nil || !info.OnUpstream {
		t.Fatalf("pushed commit: info = %+v, err = %v", info, err)
	}
	tr.Git("commit", "-q", "-m", "local")
	tr.Write("c.txt", "c\n")
	tr.Git("add", "c.txt")
	info, err = r.AmendCheck(ctx)
	if err != nil || info.OnUpstream {
		t.Fatalf("local commit: info = %+v, err = %v", info, err)
	}
}

func TestAmendRunHeadChanged(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("first")
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	info, err := r.AmendCheck(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tr.Git("commit", "-q", "-m", "second")
	tr.Write("c.txt", "c\n")
	tr.Git("add", "c.txt")
	head := tr.Git("rev-parse", "HEAD")
	if _, err := r.AmendRun(ctx, info); !errors.Is(err, ErrHistoryChanged) {
		t.Fatalf("err = %v", err)
	}
	if got := tr.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD changed to %s", got)
	}
	if got := tr.Git("diff", "--cached", "--name-only"); got != "c.txt" {
		t.Errorf("index = %q", got)
	}
	info, err = r.AmendCheck(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.AmendRun(ctx, info)
	mustOK(t, out, err)
	if got := tr.Git("rev-parse", "HEAD"); got == head {
		t.Error("HEAD did not change")
	}
}
