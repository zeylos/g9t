package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
)

func gitApplyCheck(t *testing.T, r *testutil.Repo, patch string, args ...string) error {
	t.Helper()
	cmd := exec.Command("git", append(append([]string{"apply"}, args...), "-")...)
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	cmd.Stdin = strings.NewReader(patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

func wantChanged(t *testing.T, name string, err error) {
	t.Helper()
	if !errors.Is(err, errFileChanged) {
		t.Errorf("%s: check = %v, want errFileChanged", name, err)
	}
}

func TestChangeStampPassesWhenNothingChanged(t *testing.T) {
	t.Parallel()
	h := changesView(t, changesRepo(t))
	for _, p := range []string{"f.txt", "s.txt", "w.txt"} {
		h.openBody(p)
		if st := h.diff().stamp; st == nil || st.kind != stampDiffs {
			t.Fatalf("%s: stamp %+v", p, st)
		}
		if err := h.diff().changesCheck(h.a)(context.Background()); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestChangeStampRefusesEachStaleCase(t *testing.T) {
	t.Parallel()
	editF := func(r *testutil.Repo, m map[int]string) { r.Write("f.txt", stageLines(30, m)) }
	for _, c := range []struct {
		name    string
		setup   func(r *testutil.Repo)
		change  func(r *testutil.Repo)
		path    string
		unstage bool // the stale UnstagePatch still applies to the new index
	}{
		{"index only", nil, func(r *testutil.Repo) { r.Git("add", "f.txt") }, "f.txt", false},
		{"working tree only", nil, func(r *testutil.Repo) { editF(r, map[int]string{3: "S3", 25: "W25", 27: "more"}) }, "f.txt", false},
		{"commit of the staged part", nil, func(r *testutil.Repo) { r.Git("commit", "-q", "-m", "x") }, "f.txt", true},
		{"amend with the staged part", nil, func(r *testutil.Repo) { r.Git("commit", "-q", "--amend", "-m", "x") }, "f.txt", true},
		{"commit of another file", nil, func(r *testutil.Repo) { r.Git("commit", "-q", "-m", "other", "--", "s.txt") }, "f.txt", false},
		{"untracked then added", func(r *testutil.Repo) { r.Write("n.txt", "n1\nn2\n") }, func(r *testutil.Repo) { r.Git("add", "n.txt") }, "n.txt", false},
		{"staged only then a new edit", nil, func(r *testutil.Repo) { r.Write("s.txt", "staged new\nmore\n") }, "s.txt", false},
		{"missing entry", nil, func(r *testutil.Repo) { r.Git("reset", "-q", "--hard") }, "f.txt", false},
		{"reset soft", func(r *testutil.Repo) {
			editF(r, map[int]string{3: "S3", 10: "C10"})
			r.Git("add", "f.txt")
			r.Git("commit", "-q", "-m", "c10")
			editF(r, map[int]string{3: "S3", 10: "C10", 25: "W25"})
		}, func(r *testutil.Repo) { r.Git("reset", "-q", "--soft", "HEAD~") }, "f.txt", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := changesRepo(t)
			configRepo(t, r)
			if c.setup != nil {
				c.setup(r)
			}
			h := changesView(t, r)
			h.openBody(c.path)
			d := h.diff()
			st, m := d.stamp, d.merged
			if st == nil || m == nil {
				t.Fatalf("stamp %v merged %v", st != nil, m != nil)
			}
			c.change(r)
			wantChanged(t, c.name, d.changesCheck(h.a)(context.Background()))
			if !c.unstage {
				return
			}
			// Without the check, the stale patch of the whole file would still apply.
			p, _, _ := m.UnstagePatch(diff.Range{Start: 0, End: len(m.File.Lines)})
			if p == "" {
				t.Fatal("no unstage patch")
			}
			if err := gitApplyCheck(t, r, p, "--cached", "--reverse", "--check"); err != nil {
				t.Errorf("the stale patch does not apply: %v", err)
			}
		})
	}
}

func TestChangeStampIgnoresANewBranch(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	h := changesView(t, r)
	h.openBody("f.txt")
	d := h.diff()
	r.Git("update-ref", "refs/heads/other", "HEAD")
	if err := d.changesCheck(h.a)(context.Background()); err != nil {
		t.Errorf("a new branch that does not move HEAD: %v", err)
	}
}

func TestChangeStampReturnsTheContextError(t *testing.T) {
	t.Parallel()
	h := changesView(t, changesRepo(t))
	h.openBody("f.txt")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.diff().changesCheck(h.a)(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("check = %v, want context.Canceled", err)
	}
}

func TestChangeStampComparesHeadFirstThenTheEntry(t *testing.T) {
	t.Parallel()
	h := changesView(t, changesRepo(t))
	h.openBody("f.txt")
	st := *h.diff().stamp
	rd := h.a.changeReads()
	real := rd.changes
	calls := 0
	rd.diff = func(context.Context, git.Changes, git.ChangeEntry, int) (git.ChangeDiff, error) {
		calls++
		return git.ChangeDiff{}, nil
	}
	if err := st.check(context.Background(), rd); !errors.Is(err, errFileChanged) || calls != 1 {
		t.Errorf("a different diff: %v after %d reads", err, calls)
	}
	rd.changes = func(ctx context.Context) (git.Changes, error) {
		c, err := real(ctx)
		c.Entries = nil
		return c, err
	}
	calls = 0
	if err := st.check(context.Background(), rd); !errors.Is(err, errFileChanged) || calls != 0 {
		t.Errorf("a missing entry: %v after %d reads", err, calls)
	}
}

func TestChangeStampOnAnUnbornHead(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	configRepo(t, r)
	r.Write("a.txt", "a\n")
	r.Git("add", "a.txt")
	r.Write("a.txt", "a\nmore\n")
	h := changesView(t, r)
	h.openBody("a.txt")
	d := h.diff()
	if err := d.changesCheck(h.a)(context.Background()); err != nil {
		t.Fatalf("unchanged: %v", err)
	}
	r.Git("commit", "-q", "--allow-empty", "--only", "-m", "empty")
	if r.Git("rev-parse", "--verify", "-q", "HEAD") == "" {
		t.Fatal("HEAD is still unborn")
	}
	wantChanged(t, "first commit", d.changesCheck(h.a)(context.Background()))
}

func mergeConflictRepo(t *testing.T) (*testutil.Repo, string) {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("c.txt", "1\n2\n3\n")
	r.Commit("base")
	r.Git("checkout", "-q", "-b", "side")
	r.Write("c.txt", "1\nside\n3\n")
	r.Commit("side")
	side := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	r.Git("checkout", "-q", "main")
	r.Write("c.txt", "1\nmain\n3\n")
	r.Commit("main")
	if _, err := r.GitErr("merge", "side"); err == nil {
		t.Fatal("the merge did not conflict")
	}
	return r, side
}

func TestChangeStampOfAConflict(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		change func(r *testutil.Repo, side string)
		want   bool
	}{
		{"nothing", func(*testutil.Repo, string) {}, false},
		{"file content", func(r *testutil.Repo, _ string) { r.Write("c.txt", "1\nsomething else\n3\n") }, true},
		{"resolved by add", func(r *testutil.Repo, _ string) { r.Write("c.txt", "ok\n"); r.Git("add", "c.txt") }, true},
		{"head moved", func(r *testutil.Repo, side string) { r.Git("update-ref", "HEAD", side) }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, side := mergeConflictRepo(t)
			h := changesView(t, r)
			d := h.diff()
			if d.stamp == nil || d.stamp.kind != stampConflict {
				t.Fatalf("stamp %+v", d.stamp)
			}
			c.change(r, side)
			err := d.changesCheck(h.a)(context.Background())
			if c.want {
				wantChanged(t, c.name, err)
			} else if err != nil {
				t.Errorf("check = %v", err)
			}
		})
	}
}

func TestChangeStampOfAFileWithNoDiffBytes(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "1\n")
	r.Write("big.txt", strings.Repeat("0123456789\n", 30))
	r.Commit("base")
	r.Remove("a.txt")
	symlinkFile(t, r, "a.txt")
	r.Write("big.txt", strings.Repeat("0123456789\n", 31))
	h, start := newHarnessLazy(t, r, 140, 40, testConfig())
	h.a.maxFileBytes = 100
	h.run(start)
	h.openChanges()
	for _, c := range []struct {
		path   string
		change func()
	}{
		{"a.txt", func() {
			r.Remove("a.txt")
			if err := os.Symlink("another-target", filepath.Join(r.Dir, "a.txt")); err != nil {
				t.Fatal(err)
			}
		}},
		{"big.txt", func() { r.Write("big.txt", strings.Repeat("0123456789\n", 32)) }},
	} {
		h.openBody(c.path)
		d := h.diff()
		if d.stamp == nil || d.stamp.kind != stampIdentity || d.merged != nil {
			t.Fatalf("%s: stamp %+v merged %v", c.path, d.stamp, d.merged != nil)
		}
		check := d.changesCheck(h.a)
		if err := check(context.Background()); err != nil {
			t.Errorf("%s: unchanged: %v", c.path, err)
		}
		c.change()
		wantChanged(t, c.path+" after a change of the file", check(context.Background()))
	}
	r.Git("add", "a.txt")
	h.openBody("a.txt")
	r.Git("commit", "-q", "-m", "move", "--", "a.txt")
	wantChanged(t, "a.txt after a commit", h.diff().changesCheck(h.a)(context.Background()))
}

func TestChangeStampOfANestedRepository(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	sub := filepath.Join(r.Dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@b.invalid", "commit", "-q", "--allow-empty", "-m", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = sub
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	h := changesView(t, r)
	h.openBody("sub")
	d := h.diff()
	if !strings.Contains(h.screen(), "Nested repository") {
		t.Skipf("the screen shows no nested repository:\n%s", h.screen())
	}
	if d.stamp == nil || d.stamp.kind != stampIdentity {
		t.Fatalf("stamp %+v", d.stamp)
	}
	if err := d.changesCheck(h.a)(context.Background()); err != nil {
		t.Errorf("unchanged: %v", err)
	}
	r.Git("add", "sub")
	wantChanged(t, "after add", d.changesCheck(h.a)(context.Background()))
}

func TestChangeStampOfABinaryFileIsTheSumOfTheDiffs(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("bin.dat", "a\x00b\n")
	r.Commit("base")
	r.Write("bin.dat", "a\x00c\n")
	h := changesView(t, r)
	d := h.diff()
	if d.stamp == nil || d.stamp.kind != stampDiffs {
		t.Fatalf("stamp %+v", d.stamp)
	}
	r.Write("bin.dat", "a\x00d\n")
	wantChanged(t, "binary", d.changesCheck(h.a)(context.Background()))
}

func TestChangesFileWithNoStampAlwaysFailsTheCheck(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	h := newHarness(t, r, 140, 40)
	calls := 0
	read := splitReader(t, r, h.a.repo, &calls, 100)
	h.openChanges()
	d := h.diff()
	e, _ := changeEntry(d.chg, "s.txt")
	ctx := context.Background()
	if res := h.a.readChangeWith(ctx, d.rp, d.chg, e, 3, read); res.stamp != nil || res.msg != fileChangedText {
		t.Errorf("mismatch: stamp %v msg %q", res.stamp, res.msg)
	}
	empty := func(context.Context, git.Changes, git.ChangeEntry, int) (git.ChangeDiff, error) {
		return git.ChangeDiff{}, nil
	}
	if res := h.a.readChangeWith(ctx, d.rp, d.chg, e, 3, empty); res.stamp != nil || res.msg != noChanges {
		t.Errorf("no changes: stamp %v msg %q", res.stamp, res.msg)
	}
	bare := &diffScreen{pair: changesPair()}
	check := bare.changesCheck(h.a)
	if check == nil {
		t.Fatal("the check is nil")
	}
	wantChanged(t, "no stamp", check(ctx))
}

func TestChangesExtraFileHasNoStamp(t *testing.T) {
	t.Parallel()
	r := sixKindsRepo(t)
	r.Write("n.txt", "n1\nn2\n")
	r.Git("add", "n.txt")
	r.Git("commit", "-q", "-m", "n", "--", "n.txt")
	h := changesView(t, r)
	h.seed(review.Comment{Path: "n.txt", Source: review.Source{Kind: review.SourceIndex}, StartLine: 2, EndLine: 2, Body: "index"})
	h.openBody("k.txt")
	if h.diff().stamp == nil {
		t.Fatal("no stamp for a merged file")
	}
	h.openBody("n.txt")
	d := h.diff()
	if d.stamp != nil || d.merged != nil {
		t.Errorf("stamp %+v merged %v", d.stamp, d.merged != nil)
	}
	wantChanged(t, "extra file", d.changesCheck(h.a)(context.Background()))
}

func TestChangesScreenKeepsNoMarkOfAPlainScreen(t *testing.T) {
	t.Parallel()
	r := mergeConflictPlus(t)
	h := changesView(t, r)
	for _, p := range []string{"c.txt", "m.txt", "t.txt"} {
		h.openBody(p)
		if d := h.diff(); d.stamp == nil || d.stamp.kind == stampDiffs && d.merged == nil {
			t.Errorf("%s: stamp %+v", p, d.stamp)
		}
	}
}

func mergeConflictPlus(t *testing.T) *testutil.Repo {
	t.Helper()
	r, _ := mergeConflictRepo(t)
	r.Write("m.txt", "m\n")
	r.Write("t.txt", "t\n")
	r.Git("add", "m.txt")
	r.Write("m.txt", "m\nmore\n")
	return r
}

func TestChangesSizeRuleOfAStagedRenameReadsHeadUnderTheOldName(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, old, renamed string, maxBytes int64) fileResult {
		t.Helper()
		r := testutil.NewRepo(t)
		r.Write("a.txt", old)
		r.Commit("base")
		r.Git("mv", "a.txt", "b.txt")
		r.Write("b.txt", renamed)
		r.Git("add", "b.txt")
		h := changesView(t, r)
		h.a.maxFileBytes = maxBytes
		d := h.diff()
		e, ok := changeEntry(d.chg, "b.txt")
		if !ok || e.Staged == nil || e.Staged.Status != 'R' {
			t.Fatalf("entry %+v", e)
		}
		return h.a.readChange(context.Background(), d.rp, d.chg, e, 3)
	}
	t.Run("larger than the limit", func(t *testing.T) {
		t.Parallel()
		res := read(t, strings.Repeat("0123456789\n", 12), strings.Repeat("0123456789\n", 8), 100)
		if res.msg != "Large file (132 B)" || res.merged != nil {
			t.Errorf("msg %q merged %v", res.msg, res.merged != nil)
		}
	})
	t.Run("larger than the highlight limit", func(t *testing.T) {
		t.Parallel()
		line := strings.Repeat("x", 999) + "\n"
		res := read(t, strings.Repeat(line, 1200), strings.Repeat(line, 700), 1<<40)
		if res.merged == nil || !res.file.Partial || res.ctxArg != 3 {
			t.Errorf("merged %v partial %v ctx %d msg %q", res.merged != nil, res.file.Partial, res.ctxArg, res.msg)
		}
	})
}

func TestChangesHeadOfTheScreenFollowsTheList(t *testing.T) {
	t.Parallel()
	r := changesRepo(t)
	configRepo(t, r)
	h := changesView(t, r)
	d := h.diff()
	old := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	r.Git("commit", "-q", "-m", "move", "--", "s.txt")
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	c, err := h.a.repo.Changes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h.run(d.onChanges(h.a, loaded[git.Changes]{value: c}))
	if d.rp.BaseRev != head || c.Head() != head {
		t.Errorf("BaseRev %q, list HEAD %q, want %q", d.rp.BaseRev, c.Head(), head)
	}
	com := func(hash string) review.Comment {
		return review.Comment{Path: "f.txt", Source: review.Source{Kind: review.SourceCommit, Hash: hash}, StartLine: 1, EndLine: 1}
	}
	if !h.a.commentShown(d.rp, com(head)) || h.a.commentShown(d.rp, com(old)) {
		t.Error("the comments of the screen use another HEAD than the list")
	}
}

func TestShowFilesOfAnEmptyListDropsTheFileInFlight(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"changes", "unstaged"} {
		t.Run(name, func(t *testing.T) {
			r := changesRepo(t)
			h := changesView(t, r)
			if name == "unstaged" {
				h.command("diff INDEX WORKTREE")
			}
			d := h.diff()
			late := d.openFile(h.a, "f.txt")
			if late == nil {
				t.Fatal("no read started")
			}
			h.run(d.showFiles(h.a, nil))
			h.run(late)
			if d.hasFile || d.path != "" || d.merged != nil || d.stamp != nil || len(d.dv.File().Lines) != 0 {
				t.Errorf("the late file shows: path %q merged %v stamp %v", d.path, d.merged != nil, d.stamp != nil)
			}
			if d.fileBusy {
				t.Error("fileBusy stays set")
			}
		})
	}
}
