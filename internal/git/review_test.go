package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func TestLiteralPathspecs(t *testing.T) {
	tr, r := newRepo(t)
	for _, p := range []string{"a*", "abc", ":x"} {
		tr.Write(p, "1\n")
	}
	tr.Commit("c")
	for _, p := range []string{"a*", "abc", ":x"} {
		tr.Write(p, "2\n")
	}
	for _, p := range []string{"a*", ":x"} {
		d := fileDiff(t, r, sides(Index(), Worktree()), p, -1)
		if !strings.Contains(d, "diff --git a/"+p+" b/"+p) || strings.Contains(d, "abc") || !strings.Contains(d, "+2") {
			t.Errorf("diff of %q:\n%s", p, d)
		}
	}
}

func TestUserConfigDoesNotChangeOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	isolate(t)
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	conf := "[color]\n\tdiff = always\n\tui = always\n[diff]\n\tsrcPrefix = SRC/\n\tdstPrefix = DST/\n\tsubmodule = log\n[diff \"up\"]\n\ttextconv = tr a-z A-Z\n"
	if err := os.WriteFile(cfg, []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := testutil.NewRepo(t)
	tr.Write(".gitattributes", "*.up diff=up\n")
	tr.Write("t.up", "abc\n")
	tr.Write("a.txt", "one\n")
	tr.Commit("c")
	tr.Write("t.up", "abd\n")
	tr.Write("a.txt", "two\n")
	tr.Write("new.txt", "n\n")
	r := open(t, tr.Dir)
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	for _, path := range []string{"t.up", "a.txt", "new.txt"} {
		d := fileDiff(t, r, sides(Index(), Worktree()), path, -1)
		if !strings.HasPrefix(d, "diff --git a/"+path+" b/"+path+"\n") || strings.Contains(d, "\x1b") || strings.Contains(d, "DST/") {
			t.Errorf("diff of %s:\n%q", path, d)
		}
	}
	if d := fileDiff(t, r, sides(Index(), Worktree()), "t.up", -1); !strings.Contains(d, "-abc\n+abd\n") {
		t.Errorf("textconv changed the diff:\n%s", d)
	}
	msg, err := r.CommitMessage(context.Background(), "HEAD")
	if err != nil || strings.Contains(msg, "\x1b") {
		t.Errorf("CommitMessage %q, %v", msg, err)
	}
}

func TestSeparatorBytesInText(t *testing.T) {
	isolate(t)
	const odd = "a\x1fb\x1ec"
	tr := testutil.NewRepo(t)
	tr.Write("x", "1\n")
	tr.Git("add", "x")
	tr.Git("commit", "-q", "-m", odd)
	tr.Git("tag", "-a", "v1", "-m", "tag subject\n\nbody "+odd)
	tr.Write("x", "2\n")
	tr.Git("stash", "push", "-q", "-m", odd)
	r := open(t, tr.Dir)
	ctx := context.Background()

	commits, err := r.Commits(ctx, "", 0, 0)
	if err != nil || len(commits) != 1 || commits[0].Subject != odd {
		t.Fatalf("commits = %+v, %v", commits, err)
	}
	branches, err := r.Branches(ctx)
	if err != nil || len(branches) != 1 || branches[0].Subject != odd {
		t.Fatalf("branches = %+v, %v", branches, err)
	}
	tags, err := r.Tags(ctx)
	if err != nil || len(tags) != 1 || tags[0].Subject != "tag subject" {
		t.Fatalf("tags = %+v, %v", tags, err)
	}
	msg, err := r.TagMessage(ctx, tags[0])
	if err != nil || !strings.Contains(msg, "\nbody "+odd+"\n") {
		t.Errorf("TagMessage = %q, %v", msg, err)
	}
	stashes, err := r.Stashes(ctx)
	if err != nil || len(stashes) != 1 || stashes[0].Subject != "On main: "+odd || stashes[0].Branch != "main" {
		t.Fatalf("stashes = %+v, %v", stashes, err)
	}
}

func TestMergeConflictFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	tr, r := newRepo(t)
	tr.Write("c.txt", "base\n")
	tr.Commit("base")
	tr.Git("switch", "-q", "-c", "other")
	tr.Write("c.txt", "other\n")
	tr.Commit("other")
	tr.Git("switch", "-q", "main")
	tr.Write("c.txt", "mine\n")
	tr.Commit("mine")
	if _, err := tr.GitErr("merge", "other"); err == nil {
		t.Fatal("merge did not conflict")
	}
	ctx := context.Background()
	rp := resolve(t, r, sides(Index(), Worktree()))
	files, err := r.Files(ctx, rp)
	if err != nil || len(files) != 1 || files[0].Path != "c.txt" || files[0].Status != 'U' {
		t.Fatalf("files = %+v, %v", files, err)
	}
	raw, err := r.FileDiff(ctx, rp, files[0], -1)
	if err != nil {
		t.Fatal(err)
	}
	d := string(raw)
	if !strings.HasPrefix(d, "diff --git a/c.txt b/c.txt\n") || !strings.Contains(d, "+<<<<<<< HEAD\n") || strings.Contains(d, "Unmerged") {
		t.Errorf("diff:\n%s", d)
	}
	for _, p := range []Pair{sides(Ref("HEAD"), Index()), sides(Ref("HEAD"), Worktree()), sides(Worktree(), Index())} {
		rp := resolve(t, r, p)
		files, err := r.Files(ctx, rp)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.Status == 'U' {
				if _, err := r.FileDiff(ctx, rp, f, -1); !errors.Is(err, ErrUnmerged) {
					t.Errorf("pair %v: err = %v", p, err)
				}
			}
		}
	}
}

func TestMergeConflictDeletedFile(t *testing.T) {
	for _, weDelete := range []bool{false, true} {
		tr, r := newRepo(t)
		tr.Write("c.txt", "1\n2\n3\n")
		tr.Commit("base")
		tr.Git("switch", "-q", "-c", "other")
		if weDelete {
			tr.Write("c.txt", "1\nother\n3\n")
		} else {
			tr.Remove("c.txt")
		}
		tr.Commit("other")
		tr.Git("switch", "-q", "main")
		if weDelete {
			tr.Remove("c.txt")
		} else {
			tr.Write("c.txt", "1\nmine\n3\n")
		}
		tr.Commit("mine")
		if _, err := tr.GitErr("merge", "other"); err == nil {
			t.Fatal("merge did not conflict")
		}
		ctx := context.Background()
		rp := resolve(t, r, sides(Index(), Worktree()))
		files, err := r.Files(ctx, rp)
		if err != nil || len(files) != 1 || files[0].Status != 'U' {
			t.Fatalf("files = %+v, %v", files, err)
		}
		raw, err := r.FileDiff(ctx, rp, files[0], -1)
		if weDelete {
			if err != nil || !strings.Contains(string(raw), "+1\n+other\n+3\n") {
				t.Errorf("we deleted: diff %q, err %v", raw, err)
			}
		} else if !errors.Is(err, ErrUnmerged) {
			t.Errorf("they deleted: diff %q, err %v", raw, err)
		}
	}
}

func TestAmbiguousName(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	tr, r := newRepo(t)
	ctx := context.Background()
	tr.Git("switch", "-q", "-c", "same")
	tr.Write("a", "1\n")
	tagged := tr.Commit("tagged")
	tr.Git("tag", "same")
	tr.Write("a", "2\n")
	branched := tr.Commit("branched")

	h, err := r.Head(ctx)
	if err != nil || h.Branch != "same" {
		t.Fatalf("Head = %+v, %v", h, err)
	}
	for ref, want := range map[string]string{"refs/heads/same": branched, "refs/tags/same": tagged} {
		if got, err := r.ResolveRef(ctx, ref); err != nil || got != want {
			t.Errorf("ResolveRef(%q) = %q, %v; want %q", ref, got, err, want)
		}
		commits, err := r.Commits(ctx, ref, 0, 1)
		if err != nil || len(commits) != 1 || commits[0].Hash != want {
			t.Errorf("Commits(%q) = %+v, %v", ref, commits, err)
		}
	}
	rp := resolve(t, r, sides(Ref("refs/tags/same"), Ref("refs/heads/same")))
	if rp.BaseRev != tagged || rp.CompareRev != branched {
		t.Errorf("Resolve = %+v", rp)
	}
	tr.Git("update-ref", "refs/remotes/o/same", tagged)
	if got, err := r.ResolveRef(ctx, "refs/remotes/o/same"); err != nil || got != tagged {
		t.Errorf("remote = %q, %v", got, err)
	}
}

func TestCommitRange(t *testing.T) {
	tr, r := newRepo(t)
	ctx := context.Background()
	root := tr.Git("rev-parse", "HEAD")
	tr.Write("a", "1\n")
	c1 := tr.Commit("c1")
	tr.Write("a", "2\n")
	c2 := tr.Commit("c2")
	tr.Write("a", "3\n")
	c3 := tr.Commit("c3")

	rp := resolve(t, r, Pair{Kind: PairCommit, Compare: Ref(c3)})
	if rp.BaseRev != c2 || rp.CompareRev != c3 {
		t.Errorf("single = %+v", rp)
	}
	rp = resolve(t, r, Pair{Kind: PairCommit, Base: Ref(c2), Compare: Ref(c3)})
	if rp.BaseRev != c1 || rp.CompareRev != c3 {
		t.Errorf("range = %+v", rp)
	}
	empty, err := r.EmptyTree(ctx)
	if err != nil || empty != "4b825dc642cb6eb9a060e54bf8d69288fbee4904" {
		t.Errorf("EmptyTree = %q, %v", empty, err)
	}
	rp = resolve(t, r, Pair{Kind: PairCommit, Base: Ref(root), Compare: Ref(c3)})
	if rp.BaseRev != empty {
		t.Errorf("root range base = %q, want the empty tree", rp.BaseRev)
	}
	files, err := r.Files(ctx, rp)
	if err != nil || len(files) != 2 {
		t.Errorf("files = %+v, %v", files, err)
	}
}

func TestBlobIndexLiteralName(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("foo", "plain\n")
	tr.Write("1:foo", "colon\n")
	tr.Git("add", "foo", "1:foo")
	got, err := r.Blob(context.Background(), Index(), "", "1:foo")
	if err != nil || string(got) != "colon\n" {
		t.Errorf("Blob = %q, %v", got, err)
	}
	if n, err := r.BlobSize(context.Background(), Index(), "", "1:foo"); err != nil || n != 6 {
		t.Errorf("BlobSize = %d, %v", n, err)
	}
}

func TestNestedRepository(t *testing.T) {
	tr, r := newRepo(t)
	nested := filepath.Join(tr.Dir, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	tr.Git("init", "-q", nested)
	tr.Write("nested/n", "n\n")
	ctx := context.Background()
	rp := resolve(t, r, sides(Index(), Worktree()))
	files, err := r.Files(ctx, rp)
	if err != nil || len(files) != 1 || files[0].Path != "nested/" || files[0].Status != '?' {
		t.Fatalf("files = %+v, %v", files, err)
	}
	if _, err := r.FileDiff(ctx, rp, files[0], -1); !errors.Is(err, ErrNestedRepository) {
		t.Errorf("err = %v", err)
	}
}

func TestLockFailureMatch(t *testing.T) {
	cases := []struct {
		stderr string
		want   bool
	}{
		{"fatal: Unable to create '/r/.git/index.lock': File exists.", true},
		{"error: cannot lock ref 'refs/heads/x'", true},
		{"fatal: pathspec 'index.lock' did not match any files", false},
		{"fatal: bad revision 'x.index.lock'", false},
	}
	for _, c := range cases {
		if got := isLockFailure(execResult{ExitCode: 128, Stderr: []byte(c.stderr)}); got != c.want {
			t.Errorf("%q = %t, want %t", c.stderr, got, c.want)
		}
	}
}

func TestResolveSameCommit(t *testing.T) {
	tr, r := newRepo(t)
	tr.Git("branch", "twin")
	tr.Git("tag", "also")
	for _, p := range []Pair{sides(Ref("main"), Ref("twin")), sides(Ref("also"), Ref("twin"))} {
		if _, err := r.Resolve(context.Background(), p); !errors.Is(err, ErrSameSides) {
			t.Errorf("%v: err = %v", p, err)
		}
	}
}

func TestOpenBareAndGitDir(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a", "a\n")
	tr.Commit("c")
	bare := t.TempDir()
	tr.Git("init", "-q", "--bare", bare)
	for _, dir := range []string{bare, filepath.Join(tr.Dir, ".git")} {
		if _, err := Open(context.Background(), dir); !errors.Is(err, ErrNotRepository) {
			t.Errorf("Open(%q): err = %v", dir, err)
		}
	}
}
