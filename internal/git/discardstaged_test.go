package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

const stagedAddPatch = "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -2,3 +2,4 @@\n b\n+X\n c\n d\n"

// stagedAddWorktreePatch removes the staged X from the working tree: the working tree patch of the same rows.
const stagedAddWorktreePatch = "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -2,4 +2,3 @@\n b\n-X\n c\n d\n"

var stagedAddRevert = diff.Revert{Worktree: stagedAddWorktreePatch, Index: stagedAddPatch, N: 1, Path: "f.txt", HeadPath: "f.txt"}

func discardStagedRepo(t *testing.T) (tr *testutil.Repo, r *Repo, work func() string, index func() string) {
	t.Helper()
	tr, r = newWriteRepo(t)
	tr.Write("f.txt", "a\nb\nc\nd\ne\n")
	tr.Git("add", "f.txt")
	tr.Git("commit", "-q", "-m", "first")
	tr.Write("f.txt", "a\nb\nX\nc\nd\ne\n")
	tr.Git("add", "f.txt")
	work = func() string { b, _ := os.ReadFile(filepath.Join(tr.Dir, "f.txt")); return string(b) }
	index = func() string { return tr.Git("show", ":f.txt") + "\n" }
	return tr, r, work, index
}

func TestDiscardStagedRemovesTheLinesFromBothSides(t *testing.T) {
	_, r, work, index := discardStagedRepo(t)
	if _, err := r.DiscardStaged(context.Background(), stagedAddRevert); err != nil {
		t.Fatal(err)
	}
	if got := work(); got != "a\nb\nc\nd\ne\n" {
		t.Errorf("working tree %q", got)
	}
	if got := index(); got != "a\nb\nc\nd\ne\n" {
		t.Errorf("index %q", got)
	}
}

// The patch fits the working tree but not the index. No write may happen: the check of the index runs before the first write.
func TestDiscardStagedChecksTheIndexBeforeTheFirstWrite(t *testing.T) {
	tr, r, work, index := discardStagedRepo(t)
	tr.Write("f.txt", "a\nb\nX\nZ\nd\ne\n")
	tr.Git("add", "f.txt")
	tr.Write("f.txt", "a\nb\nX\nc\nd\ne\n")
	if _, err := r.DiscardStaged(context.Background(), stagedAddRevert); err == nil {
		t.Fatal("no error")
	}
	if got := work(); got != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("the working tree changed: %q", got)
	}
	if got := index(); got != "a\nb\nX\nZ\nd\ne\n" {
		t.Errorf("the index changed: %q", got)
	}
}

func TestDiscardStagedChecksTheWorkingTreeBeforeTheFirstWrite(t *testing.T) {
	tr, r, work, index := discardStagedRepo(t)
	tr.Write("f.txt", "a\nb\nX\nZ\nd\ne\n")
	if _, err := r.DiscardStaged(context.Background(), stagedAddRevert); err == nil {
		t.Fatal("no error")
	}
	if got := work(); got != "a\nb\nX\nZ\nd\ne\n" {
		t.Errorf("the working tree changed: %q", got)
	}
	if got := index(); got != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("the index changed: %q", got)
	}
}

func TestDiscardStagedRefusesAWorkingTreeThatDiffersFromTheLines(t *testing.T) {
	tr, r, work, index := discardStagedRepo(t)
	tr.Write("f.txt", "a\nb\nX\nZ\nd\ne\n")
	_, err := r.DiscardStaged(context.Background(), stagedAddRevert)
	if !errors.Is(err, ErrFileChanged) {
		t.Fatalf("error %v", err)
	}
	if work() != "a\nb\nX\nZ\nd\ne\n" || index() != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("a write happened: %q %q", work(), index())
	}
}

// git applies a hunk at another place when the lines at its numbers differ, and it has no option to refuse that.
// The first X is the unstaged copy of the staged X: the patch names the second one, and a shifted copy must not be taken for it.
func TestDiscardStagedRefusesALineThatGitWouldFindElsewhere(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("f.txt", "a\nb\nc\nd\ne\nf\ng\nh\na\nb\nc\nd\ne\nf\n")
	tr.Git("add", "f.txt")
	tr.Git("commit", "-q", "-m", "first")
	tr.Write("f.txt", "a\nb\nc\nd\ne\nf\ng\nh\na\nb\nc\nX\nd\ne\nf\n")
	tr.Git("add", "f.txt")
	moved := "a\nb\nc\nX\nd\ne\nf\ng\nh\na\nb\nc\nd\ne\nf\n"
	tr.Write("f.txt", moved)
	patch := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -10,5 +10,4 @@\n b\n c\n-X\n d\n e\n"
	rv := diff.Revert{Worktree: patch, Index: "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -10,5 +10,6 @@\n b\n c\n+X\n d\n e\n", N: 1, Path: "f.txt", HeadPath: "f.txt"}
	if _, err := r.DiscardStaged(context.Background(), rv); !errors.Is(err, ErrFileChanged) {
		t.Fatalf("error %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "f.txt")); string(b) != moved {
		t.Errorf("the working tree changed: %q", b)
	}
}

func TestDiscardStagedRefusesBeforeTheFirstWriteWhenTheIndexIsLocked(t *testing.T) {
	tr, r, work, _ := discardStagedRepo(t)
	if err := os.WriteFile(filepath.Join(tr.Dir, ".git", "index.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := r.DiscardStaged(context.Background(), stagedAddRevert)
	if err == nil || !strings.Contains(err.Error(), "index.lock") {
		t.Fatalf("error %v", err)
	}
	if got := work(); got != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("the working tree changed: %q", got)
	}
}

func TestDiscardStagedSaysThatTheWorkingTreeChangedWhenTheIndexWriteFails(t *testing.T) {
	tr, r, work, index := discardStagedRepo(t)
	r.sleep = func(context.Context, time.Duration) error { return nil }
	r.betweenDiscardWrites = func() {
		if err := os.WriteFile(filepath.Join(tr.Dir, ".git", "index.lock"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := r.DiscardStaged(context.Background(), stagedAddRevert)
	if err == nil || !strings.HasPrefix(err.Error(), "The working tree changed, but the index did not: ") || !strings.Contains(err.Error(), "index.lock") {
		t.Fatalf("error %v", err)
	}
	if got := work(); got != "a\nb\nc\nd\ne\n" {
		t.Errorf("working tree %q", got)
	}
	if got := index(); got != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("index %q", got)
	}
}

// A file that git converts (an eol attribute) is not the raw text that the line check reads: git alone checks it.
func TestDiscardStagedOnAFileThatGitConverts(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write(".gitattributes", "f.txt text eol=crlf\n")
	tr.Write("f.txt", "a\r\nb\r\nc\r\nd\r\ne\r\n")
	tr.Git("add", ".")
	tr.Git("commit", "-q", "-m", "first")
	tr.Write("f.txt", "a\r\nb\r\nX\r\nc\r\nd\r\ne\r\n")
	tr.Git("add", "f.txt")
	if _, err := r.DiscardStaged(context.Background(), stagedAddRevert); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "f.txt")); string(b) != "a\r\nb\r\nc\r\nd\r\ne\r\n" {
		t.Errorf("working tree %q", b)
	}
}

func executableRepo(t *testing.T) (*testutil.Repo, *Repo) {
	t.Helper()
	tr, r := newWriteRepo(t)
	tr.Write("x.sh", "one\ntwo\nthree\n")
	if err := os.Chmod(filepath.Join(tr.Dir, "x.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	tr.Git("add", "x.sh")
	tr.Git("commit", "-q", "-m", "first")
	tr.Git("rm", "-q", "x.sh")
	return tr, r
}

func restoreRevert(rows string) diff.Revert {
	count := strings.Count(rows, "\n")
	return diff.Revert{
		Worktree: "diff --git a/x.sh b/x.sh\nnew file mode 100644\n--- /dev/null\n+++ b/x.sh\n@@ -0,0 +1," + strconv.Itoa(count) + " @@\n" + strings.ReplaceAll(rows, "-", "+"),
		Index:    "diff --git a/x.sh b/x.sh\ndeleted file mode 100644\n--- a/x.sh\n+++ /dev/null\n@@ -1," + strconv.Itoa(count) + " +0,0 @@\n" + rows,
		N:        count, Path: "x.sh", HeadPath: "x.sh", WorktreeCreates: true, IndexCreates: true,
	}
}

// A file with the mode 100755 comes back with that mode in the index and in the working tree, for all its rows or for some of them.
func TestDiscardStagedRestoresAnExecutableWithItsMode(t *testing.T) {
	for _, tc := range []struct{ name, rows, want string }{
		{"all rows", "-one\n-two\n-three\n", "one\ntwo\nthree\n"},
		{"one row", "-two\n", "two\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr, r := executableRepo(t)
			if _, err := r.DiscardStaged(context.Background(), restoreRevert(tc.rows)); err != nil {
				t.Fatal(err)
			}
			if got := tr.Git("ls-files", "-s", "x.sh"); !strings.HasPrefix(got, "100755 ") {
				t.Errorf("index entry %q", got)
			}
			fi, err := os.Lstat(filepath.Join(tr.Dir, "x.sh"))
			if err != nil || fi.Mode().Perm()&0o100 == 0 {
				t.Errorf("working tree file %v, %v", fi, err)
			}
			if b, _ := os.ReadFile(filepath.Join(tr.Dir, "x.sh")); string(b) != tc.want {
				t.Errorf("working tree %q", b)
			}
		})
	}
}

func TestDiscardStagedRestoresARegularFileWithTheModeOfHead(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("n.txt", "one\ntwo\n")
	tr.Git("add", "n.txt")
	tr.Git("commit", "-q", "-m", "first")
	tr.Git("rm", "-q", "n.txt")
	rv := restoreRevert("-one\n-two\n")
	rv.Worktree, rv.Index = strings.ReplaceAll(rv.Worktree, "x.sh", "n.txt"), strings.ReplaceAll(rv.Index, "x.sh", "n.txt")
	rv.Path, rv.HeadPath = "n.txt", "n.txt"
	if _, err := r.DiscardStaged(context.Background(), rv); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("ls-files", "-s", "n.txt"); !strings.HasPrefix(got, "100644 ") {
		t.Errorf("index entry %q", got)
	}
}

func TestDiscardStagedRefusesToRestoreASpecialFile(t *testing.T) {
	tr, r := newWriteRepo(t)
	if err := os.Symlink("target", filepath.Join(tr.Dir, "ln")); err != nil {
		t.Fatal(err)
	}
	tr.Git("add", "ln")
	tr.Git("commit", "-q", "-m", "first")
	tr.Git("rm", "-q", "ln")
	rv := restoreRevert("-target\n")
	rv.Worktree, rv.Index = strings.ReplaceAll(rv.Worktree, "x.sh", "ln"), strings.ReplaceAll(rv.Index, "x.sh", "ln")
	rv.Path, rv.HeadPath = "ln", "ln"
	_, err := r.DiscardStaged(context.Background(), rv)
	if err == nil || err.Error() != "No restore of a file with a special mode." {
		t.Fatalf("error %v", err)
	}
	if _, err := os.Lstat(filepath.Join(tr.Dir, "ln")); err == nil {
		t.Error("the file exists again")
	}
}

func TestDiscardStagedSaysThatTheWorkingTreeChangedWhenTheUserStopsBetweenTheWrites(t *testing.T) {
	_, r, work, index := discardStagedRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.betweenDiscardWrites = cancel
	_, err := r.DiscardStaged(ctx, stagedAddRevert)
	if !errors.Is(err, ErrWorktreeOnly) || err.Error() != "The working tree changed, but the index did not: stopped" {
		t.Fatalf("error %v", err)
	}
	if got := work(); got != "a\nb\nc\nd\ne\n" {
		t.Errorf("working tree %q", got)
	}
	if got := index(); got != "a\nb\nX\nc\nd\ne\n" {
		t.Errorf("index %q", got)
	}
}

// The check reads the clean content, reads it back through the filters of git, then predicts the file after the patch: five commands in a file with no conversion.
func TestDiscardStagedReadsBeforeTheFirstWrite(t *testing.T) {
	_, r, work, _ := discardStagedRepo(t)
	var seen []string
	run := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		if i := slices.IndexFunc(args, func(a string) bool { return a == "hash-object" || a == "cat-file" }); i >= 0 {
			seen = append(seen, strings.Join(args[i:], " "))
		}
		return run(ctx, dir, args)
	}
	if _, err := r.DiscardStaged(context.Background(), stagedAddRevert); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 5 || seen[0] != "hash-object -w --stdin --path=f.txt" || !strings.HasPrefix(seen[1], "cat-file blob ") || !strings.HasPrefix(seen[2], "cat-file --filters --path=f.txt ") ||
		seen[3] != "hash-object -w --no-filters --stdin" || !strings.HasPrefix(seen[4], "cat-file --filters --path=f.txt ") {
		t.Errorf("commands %q", seen)
	}
	if got := work(); got != "a\nb\nc\nd\ne\n" {
		t.Errorf("working tree %q", got)
	}
}
