package git

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/testutil"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
}

func open(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func newRepo(t *testing.T) (*testutil.Repo, *Repo) {
	t.Helper()
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("seed.txt", "seed\n")
	tr.Commit("seed")
	return tr, open(t, tr.Dir)
}

type fixture struct {
	tr         *testutil.Repo
	r          *Repo
	c1, c2, s1 string
}

// newFixture: main has c1 and c2; side has c1 and s1; the index and the working tree have changes.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a.txt", "1\n2\n3\n")
	tr.Write("b.txt", "b\n")
	tr.Write("dir/c.txt", "c\n")
	c1 := tr.Commit("one")
	tr.Git("switch", "-q", "-c", "side")
	tr.Write("side.txt", "side\n")
	s1 := tr.Commit("side one")
	tr.Git("switch", "-q", "main")
	tr.Write("a.txt", "1\n2\n3\n4\n")
	c2 := tr.Commit("two")
	tr.Write("b.txt", "b staged\n")
	tr.Git("add", "b.txt")
	tr.Write("a.txt", "1\n2\n3\n4\n5\n")
	tr.Write("u.txt", "untracked\n")
	return &fixture{tr: tr, r: open(t, tr.Dir), c1: c1, c2: c2, s1: s1}
}

func sides(base, compare Side) Pair { return Pair{Kind: PairSides, Base: base, Compare: compare} }

func fileMap(files []FileChange) map[string]byte {
	m := map[string]byte{}
	for _, f := range files {
		m[f.Path] = f.Status
	}
	return m
}

func TestOpen(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("sub/deep/x.txt", "x\n")
	root, err := filepath.EvalSymlinks(tr.Dir)
	if err != nil {
		t.Fatal(err)
	}
	r := open(t, filepath.Join(tr.Dir, "sub", "deep"))
	if r.Root() != root {
		t.Errorf("Root = %q, want %q", r.Root(), root)
	}
	if r.GitDir() != filepath.Join(root, ".git") || r.CommonDir() != filepath.Join(root, ".git") {
		t.Errorf("GitDir = %q, CommonDir = %q", r.GitDir(), r.CommonDir())
	}
	tr.Write("f.txt", "f\n")
	tr.Commit("c")
	wt := filepath.Join(t.TempDir(), "wt")
	tr.Git("worktree", "add", "-q", "-b", "wtb", wt)
	linked := open(t, wt)
	if linked.CommonDir() != filepath.Join(root, ".git") || linked.GitDir() == linked.CommonDir() {
		t.Errorf("linked GitDir = %q, CommonDir = %q", linked.GitDir(), linked.CommonDir())
	}
}

func TestOpenOutsideRepository(t *testing.T) {
	isolate(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	_, err := Open(context.Background(), t.TempDir())
	if !errors.Is(err, ErrNotRepository) {
		t.Fatalf("err = %v", err)
	}
}

func TestHead(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	r := open(t, tr.Dir)
	h, err := r.Head(context.Background())
	if err != nil || !h.Unborn || h.Branch != "main" || h.Hash != "" || h.Detached {
		t.Fatalf("unborn: %+v, %v", h, err)
	}
	tr.Write("a", "a\n")
	c := tr.Commit("one")
	h, err = r.Head(context.Background())
	if err != nil || h.Branch != "main" || h.Hash != c || h.Short == "" || !strings.HasPrefix(c, h.Short) || h.Detached || h.Unborn {
		t.Fatalf("normal: %+v, %v", h, err)
	}
	tr.Git("checkout", "-q", "-b", "topic/with-slash")
	h, err = r.Head(context.Background())
	if err != nil || h.Branch != "topic/with-slash" || h.Hash != c || h.Detached {
		t.Fatalf("branch with a slash: %+v, %v", h, err)
	}
	tr.Git("checkout", "-q", "--detach")
	h, err = r.Head(context.Background())
	if err != nil || !h.Detached || h.Branch != "" || h.Hash != c || h.Unborn {
		t.Fatalf("detached: %+v, %v", h, err)
	}
}

func TestStatusReal(t *testing.T) {
	f := newFixture(t)
	f.tr.Write("dir with space/é.txt", "x\n")
	f.tr.Git("mv", "dir/c.txt", "dir/renamed.txt")
	entries, err := f.r.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]StatusEntry{}
	for _, e := range entries {
		got[e.Path] = e
	}
	if e := got["a.txt"]; e.X != '.' || e.Y != 'M' {
		t.Errorf("a.txt = %+v", e)
	}
	if e := got["b.txt"]; e.X != 'M' || e.Y != '.' {
		t.Errorf("b.txt = %+v", e)
	}
	if e := got["dir with space/é.txt"]; !e.Untracked {
		t.Errorf("é.txt = %+v", e)
	}
	if e := got["dir/renamed.txt"]; e.OldPath != "dir/c.txt" || e.X != 'R' {
		t.Errorf("renamed = %+v", e)
	}
}

func TestPendingChangesReal(t *testing.T) {
	tr, r := newRepo(t)
	ctx := context.Background()
	check := func(name string, wantUnstaged, wantStaged bool) {
		t.Helper()
		unstaged, staged, err := r.PendingChanges(ctx)
		if err != nil || unstaged != wantUnstaged || staged != wantStaged {
			t.Fatalf("%s: got %v, %v, %v, want %v, %v", name, unstaged, staged, err, wantUnstaged, wantStaged)
		}
	}
	check("clean", false, false)
	tr.Write("seed.txt", "changed\n")
	tr.Git("add", "seed.txt")
	check("staged", false, true)
	tr.Write("seed.txt", "changed again\n")
	check("staged and unstaged", true, false)
	tr.Git("add", "seed.txt")
	tr.Write("new.txt", "x\n")
	check("untracked", true, true)
}

func TestPendingChangesSubmodule(t *testing.T) {
	tr, r := newRepo(t)
	sub := testutil.NewRepo(t)
	sub.Write("f.txt", "f\n")
	sub.Commit("sub")
	tr.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", sub.Dir, "sm")
	tr.Commit("add submodule")
	ctx := context.Background()
	check := func(name string, wantUnstaged bool) {
		t.Helper()
		unstaged, staged, err := r.PendingChanges(ctx)
		if err != nil || unstaged != wantUnstaged || staged {
			t.Fatalf("%s: got %v, %v, %v, want %v, false", name, unstaged, staged, err, wantUnstaged)
		}
		if listed := tr.Git("diff", "--name-status") != ""; listed != wantUnstaged {
			t.Fatalf("%s: git diff lists the change = %v, want %v", name, listed, wantUnstaged)
		}
	}
	check("clean", false)
	tr.Write("sm/untracked.txt", "u\n")
	check("untracked in submodule", false)
	tr.Write("sm/f.txt", "changed\n")
	check("modified file in submodule", true)
	tr.Git("-C", "sm", "checkout", "-q", "f.txt")
	check("restored", false)
	tr.Write("sm/f.txt", "changed\n")
	tr.Git("-C", "sm", "commit", "-q", "-am", "next")
	check("new commit in submodule", true)
}

func TestStatusConflict(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	tr, r := newRepo(t)
	tr.Write("x.txt", "base\n")
	tr.Commit("base")
	tr.Git("switch", "-q", "-c", "other")
	tr.Write("x.txt", "other\n")
	tr.Commit("other")
	tr.Git("switch", "-q", "main")
	tr.Write("x.txt", "main\n")
	tr.Commit("main")
	if _, err := tr.GitErr("merge", "other"); err == nil {
		t.Fatal("merge did not conflict")
	}
	entries, err := r.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].Unmerged || entries[0].X != 'U' || entries[0].Y != 'U' || entries[0].Path != "x.txt" {
		t.Fatalf("entries = %+v", entries)
	}
	if paths, err := r.Unmerged(context.Background()); err != nil || len(paths) != 1 || paths[0] != "x.txt" {
		t.Fatalf("unmerged = %v, %v", paths, err)
	}
}

func TestUnmergedOfCleanRepository(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("x.txt", "one\n")
	tr.Commit("first")
	if paths, err := r.Unmerged(context.Background()); err != nil || len(paths) != 0 {
		t.Fatalf("unmerged = %v, %v", paths, err)
	}
}

func TestStatusSignature(t *testing.T) {
	tr, r := newRepo(t)
	ctx := context.Background()
	sig := func() string {
		t.Helper()
		s, err := r.StatusSignature(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	clean := sig()
	if sig() != clean {
		t.Fatal("signature of an unchanged repository changes")
	}
	tr.Write("seed.txt", "x1\n")
	first := sig()
	if first == clean {
		t.Fatal("signature does not change after a first edit")
	}
	if sig() != first {
		t.Fatal("signature changes with no edit")
	}
	tr.Write("seed.txt", "y22\n")
	second := sig()
	if second == first {
		t.Fatal("signature does not change after a second edit of another size")
	}
	path := filepath.Join(tr.Dir, "seed.txt")
	tr.Write("seed.txt", "abc\n")
	same := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, same, same); err != nil {
		t.Fatal(err)
	}
	third := sig()
	tr.Write("seed.txt", "abd\n")
	if err := os.Chtimes(path, same.Add(5*time.Second), same.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if sig() == third {
		t.Fatal("signature does not change after an edit of the same size")
	}
}

func TestRefSnapshot(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	tr, r := newRepo(t)
	ctx := context.Background()
	snap := func() string {
		t.Helper()
		s, err := r.RefSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s0 := snap()
	if snap() != s0 {
		t.Fatal("snapshot changes with no action")
	}
	tr.Write("n.txt", "n\n")
	tr.Commit("two")
	s1 := snap()
	if s1 == s0 {
		t.Fatal("snapshot does not change after a commit")
	}
	tr.Git("branch", "topic")
	s2 := snap()
	if s2 == s1 {
		t.Fatal("snapshot does not change after a new branch")
	}
	tr.Git("checkout", "-q", "topic")
	s3 := snap()
	if s3 == s2 {
		t.Fatal("snapshot does not change after a checkout")
	}
	tr.Git("tag", "v1")
	s4 := snap()
	if s4 == s3 {
		t.Fatal("snapshot does not change after a tag")
	}
	tr.Write("n.txt", "changed\n")
	tr.Git("stash", "push", "-q")
	s5 := snap()
	if s5 == s4 || !strings.Contains(s5, "refs/stash") {
		t.Fatalf("snapshot does not show the stash: %q", s5)
	}
	tr.Write("n.txt", "changed again\n")
	tr.Git("stash", "push", "-q")
	tr.Git("stash", "drop", "-q", "stash@{1}")
	if snap() == s5 {
		t.Fatal("snapshot does not change after a drop below the top of the stash")
	}
}

func TestBranchesTagsCommitsStashes(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a", "1\n")
	c1 := tr.Commit("first")
	tr.Git("tag", "light")
	tr.Write("a", "2\n")
	c2 := tr.Commit("second")
	tr.Git("tag", "-a", "-m", "release subject\n\nrelease body line", "v1")
	tr.Git("branch", "old", c1)
	tr.Git("update-ref", "refs/remotes/origin/main", c1)
	tr.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	tr.Write("a", "3\n")
	tr.Git("stash", "push", "-q", "-m", "my note")
	r := open(t, tr.Dir)
	ctx := context.Background()

	branches, err := r.Branches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range branches {
		names = append(names, b.Name)
	}
	if !reflect.DeepEqual(names, []string{"main", "old", "origin/main"}) {
		t.Fatalf("branches = %v", names)
	}
	if b := branches[0]; !b.Current || b.Hash != c2 || b.Subject != "second" || b.Remote || b.Ref != "refs/heads/main" || b.Time.IsZero() {
		t.Errorf("main = %+v", b)
	}
	if !branches[2].Remote {
		t.Errorf("origin/main = %+v", branches[2])
	}

	tags, err := r.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 || tags[0].Name != "v1" || tags[1].Name != "light" {
		t.Fatalf("tags = %+v", tags)
	}
	if !tags[0].Annotated || tags[0].Hash != c2 || tags[0].Subject != "release subject" || !strings.HasPrefix(c2, tags[0].Short) {
		t.Errorf("v1 = %+v", tags[0])
	}
	if tags[1].Annotated || tags[1].Hash != c1 {
		t.Errorf("light = %+v", tags[1])
	}

	msg, err := r.TagMessage(ctx, tags[0])
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(msg, "\n")
	if lines[0] != "Tag: v1" || lines[1] != "Tagger: Test User <test@example.invalid>" || !strings.HasPrefix(lines[2], "Date: ") ||
		lines[3] != "" || lines[4] != "release subject" || lines[5] != "" || lines[6] != "release body line" {
		t.Errorf("tag message = %q", msg)
	}
	if _, err := r.TagMessage(ctx, tags[1]); !errors.Is(err, ErrNoTagMessage) {
		t.Errorf("light tag message err = %v", err)
	}

	commits, err := r.Commits(ctx, "", 0, 0)
	if err != nil || len(commits) != 2 || commits[0].Hash != c2 || commits[0].Subject != "second" ||
		!reflect.DeepEqual(commits[0].Parents, []string{c1}) || commits[1].Parents != nil || commits[0].Author != "Test User" {
		t.Fatalf("commits = %+v, %v", commits, err)
	}
	commits, err = r.Commits(ctx, "old", 0, 10)
	if err != nil || len(commits) != 1 || commits[0].Hash != c1 {
		t.Fatalf("commits of old = %+v, %v", commits, err)
	}
	commits, err = r.Commits(ctx, "", 1, 1)
	if err != nil || len(commits) != 1 || commits[0].Hash != c1 {
		t.Fatalf("skipped commits = %+v, %v", commits, err)
	}
	if _, err := r.Commits(ctx, "nope", 0, 10); !isNotFound(err, "nope") {
		t.Errorf("err = %v", err)
	}

	stashes, err := r.Stashes(ctx)
	if err != nil || len(stashes) != 1 || stashes[0].Name != "stash@{0}" || stashes[0].Branch != "main" ||
		stashes[0].Subject != "On main: my note" || stashes[0].Hash == "" {
		t.Fatalf("stashes = %+v, %v", stashes, err)
	}

	refNames, err := r.RefNames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(refNames, []string{"main", "old", "origin/main", "light", "v1"}) {
		t.Errorf("RefNames = %v", refNames)
	}
}

func isNotFound(err error, name string) bool {
	var nf *RefNotFoundError
	return errors.As(err, &nf) && nf.Name == name
}

func TestCommitsUnborn(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	r := open(t, tr.Dir)
	commits, err := r.Commits(context.Background(), "", 0, 100)
	if err != nil || len(commits) != 0 {
		t.Fatalf("commits = %v, err = %v", commits, err)
	}
	for name, fn := range map[string]func() (any, error){
		"branches": func() (any, error) { return r.Branches(context.Background()) },
		"tags":     func() (any, error) { return r.Tags(context.Background()) },
		"stashes":  func() (any, error) { return r.Stashes(context.Background()) },
	} {
		if _, err := fn(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.RefSnapshot(context.Background()); err != nil {
		t.Errorf("snapshot: %v", err)
	}
}

func TestResolveRefAndFullRefName(t *testing.T) {
	tr, r := newRepo(t)
	ctx := context.Background()
	head := tr.Git("rev-parse", "HEAD")
	tr.Git("tag", "-a", "-m", "m", "v1")
	got, err := r.ResolveRef(ctx, "v1")
	if err != nil || got != head {
		t.Errorf("annotated tag = %q, %v", got, err)
	}
	if got, err := r.ResolveRef(ctx, "main"); err != nil || got != head {
		t.Errorf("main = %q, %v", got, err)
	}
	if _, err := r.ResolveRef(ctx, "nope"); !isNotFound(err, "nope") {
		t.Errorf("err = %v", err)
	}
	if _, err := r.ResolveRef(ctx, "--help"); !isNotFound(err, "--help") {
		t.Errorf("option-like name: err = %v", err)
	}
	for name, want := range map[string]string{"main": "refs/heads/main", "v1": "refs/tags/v1", head: "", head[:8]: ""} {
		if got, err := r.FullRefName(ctx, name); err != nil || got != want {
			t.Errorf("FullRefName(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
	if _, err := r.FullRefName(ctx, "nope"); !isNotFound(err, "nope") {
		t.Errorf("err = %v", err)
	}
}

func resolve(t *testing.T, r *Repo, p Pair) Resolved {
	t.Helper()
	rp, err := r.Resolve(context.Background(), p)
	if err != nil {
		t.Fatalf("Resolve(%v): %v", p, err)
	}
	return rp
}

func TestPairTable(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	f := newFixture(t)
	tests := []struct {
		name      string
		pair      Pair
		args      []string
		baseRev   string
		compare   string
		untracked bool
		files     map[string]byte
	}{
		{"index and worktree", sides(Index(), Worktree()), nil, "", "", true, map[string]byte{"a.txt": 'M', "u.txt": '?'}},
		{"head and index", sides(Ref("HEAD"), Index()), []string{"--cached", f.c2}, f.c2, "", false, map[string]byte{"b.txt": 'M'}},
		{"branch and index", sides(Ref("side"), Index()), []string{"--cached", f.c1}, f.c1, "", false, map[string]byte{"a.txt": 'M', "b.txt": 'M'}},
		{"branch and worktree", sides(Ref("side"), Worktree()), []string{f.c1}, f.c1, "", true, map[string]byte{"a.txt": 'M', "b.txt": 'M', "u.txt": '?'}},
		{"head and worktree", sides(Ref("HEAD"), Worktree()), []string{f.c2}, f.c2, "", true, map[string]byte{"a.txt": 'M', "b.txt": 'M', "u.txt": '?'}},
		{"ref and ref", sides(Ref("side"), Ref("main")), []string{f.c1, f.c2}, f.c1, f.c2, false, map[string]byte{"a.txt": 'M'}},
		{"ref and ref other way", sides(Ref("main"), Ref("side")), []string{f.c1, f.s1}, f.c1, f.s1, false, map[string]byte{"side.txt": 'A'}},
		{"worktree and index", sides(Worktree(), Index()), []string{"-R"}, "", "", false, map[string]byte{"a.txt": 'M'}},
		{"worktree and ref", sides(Worktree(), Ref("main")), []string{"-R", f.c2}, "", f.c2, false, map[string]byte{"a.txt": 'M', "b.txt": 'M'}},
		{"index and ref", sides(Index(), Ref("main")), []string{"-R", "--cached", f.c2}, "", f.c2, false, map[string]byte{"b.txt": 'M'}},
		{"commit", Pair{Kind: PairCommit, Compare: Ref(f.c2)}, []string{f.c1, f.c2}, f.c1, f.c2, false, map[string]byte{"a.txt": 'M'}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rp := resolve(t, f.r, tt.pair)
			if !reflect.DeepEqual(rp.Args, tt.args) || rp.BaseRev != tt.baseRev || rp.CompareRev != tt.compare || rp.Untracked != tt.untracked {
				t.Errorf("got Args %v BaseRev %q CompareRev %q Untracked %v", rp.Args, rp.BaseRev, rp.CompareRev, rp.Untracked)
			}
			files, err := f.r.Files(context.Background(), rp)
			if err != nil {
				t.Fatal(err)
			}
			if got := fileMap(files); !reflect.DeepEqual(got, tt.files) {
				t.Errorf("files = %v, want %v", got, tt.files)
			}
		})
	}
}

func TestPairErrors(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, p := range []Pair{
		sides(Worktree(), Worktree()),
		sides(Index(), Index()),
		sides(Ref("main"), Ref("main")),
	} {
		if _, err := f.r.Resolve(ctx, p); !errors.Is(err, ErrSameSides) {
			t.Errorf("Resolve(%v) err = %v", p, err)
		}
	}
	if _, err := f.r.Resolve(ctx, sides(Ref("main"), Ref("HEAD"))); !errors.Is(err, ErrSameCommit) || !errors.Is(err, ErrSameSides) {
		t.Errorf("two refs at one commit: err = %v", err)
	}
	if _, err := f.r.Resolve(ctx, sides(Ref("main"), Ref("main"))); errors.Is(err, ErrSameCommit) {
		t.Errorf("the same ref is not ErrSameCommit: %v", err)
	}
	notFound := []struct {
		pair Pair
		name string
	}{
		{sides(Ref("nope"), Worktree()), "nope"},
		{sides(Worktree(), Ref("nope")), "nope"},
		{sides(Ref("main"), Ref("nope")), "nope"},
		{Pair{Kind: PairCommit, Compare: Ref("nope")}, "nope"},
		{Pair{Kind: PairStash, Compare: Ref("stash@{0}")}, "stash@{0}"},
	}
	for _, tt := range notFound {
		if _, err := f.r.Resolve(ctx, tt.pair); !isNotFound(err, tt.name) {
			t.Errorf("Resolve(%v) err = %v", tt.pair, err)
		}
	}
}

func TestNoMergeBase(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	f := newFixture(t)
	empty := f.tr.Git("hash-object", "-t", "tree", "/dev/null")
	f.tr.Git("branch", "island", f.tr.Git("commit-tree", empty, "-m", "island"))
	ctx := context.Background()
	if _, err := f.r.Resolve(ctx, sides(Ref("island"), Ref("main"))); !errors.Is(err, ErrNoMergeBase) {
		t.Errorf("ref pair err = %v", err)
	}
	if _, err := f.r.Resolve(ctx, sides(Ref("island"), Worktree())); !errors.Is(err, ErrNoMergeBase) {
		t.Errorf("worktree pair err = %v", err)
	}
}

func TestUnbornPairs(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	r := open(t, tr.Dir)
	ctx := context.Background()
	empty := tr.Git("hash-object", "-t", "tree", "/dev/null")
	rp := resolve(t, r, sides(Ref("HEAD"), Index()))
	if rp.BaseRev != empty || !reflect.DeepEqual(rp.Args, []string{"--cached", empty}) {
		t.Fatalf("resolved = %+v", rp)
	}
	files, err := r.Files(ctx, rp)
	if err != nil || !reflect.DeepEqual(fileMap(files), map[string]byte{"a.txt": 'A'}) {
		t.Fatalf("files = %+v, %v", files, err)
	}
	diff, err := r.FileDiff(ctx, rp, files[0], -1)
	if err != nil || !bytes.Contains(diff, []byte("+a\n")) {
		t.Fatalf("diff = %q, %v", diff, err)
	}
	rp = resolve(t, r, sides(Index(), Worktree()))
	if files, err := r.Files(ctx, rp); err != nil || len(files) != 0 {
		t.Fatalf("files = %+v, %v", files, err)
	}
}

func fileDiff(t *testing.T, r *Repo, p Pair, path string, ctxLines int) string {
	t.Helper()
	rp := resolve(t, r, p)
	files, err := r.Files(context.Background(), rp)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == path {
			out, err := r.FileDiff(context.Background(), rp, f, ctxLines)
			if err != nil {
				t.Fatal(err)
			}
			return string(out)
		}
	}
	t.Fatalf("file %q not in %+v", path, files)
	return ""
}

func TestFileDiffModified(t *testing.T) {
	f := newFixture(t)
	full := fileDiff(t, f.r, sides(Index(), Worktree()), "a.txt", -1)
	for _, want := range []string{"diff --git a/a.txt b/a.txt", "--- a/a.txt", "+++ b/a.txt", "+5\n", " 1\n"} {
		if !strings.Contains(full, want) {
			t.Errorf("full diff lacks %q:\n%s", want, full)
		}
	}
	none := fileDiff(t, f.r, sides(Index(), Worktree()), "a.txt", 0)
	if strings.Contains(none, " 1\n") || !strings.Contains(none, "+5\n") {
		t.Errorf("diff with no context:\n%s", none)
	}
	rev := fileDiff(t, f.r, sides(Worktree(), Index()), "a.txt", -1)
	if !strings.Contains(rev, "-5\n") {
		t.Errorf("reverse diff:\n%s", rev)
	}
}

func TestFileDiffRename(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	var lines []string
	for i := 0; i < 30; i++ {
		lines = append(lines, "line "+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	body := strings.Join(lines, "\n") + "\n"
	tr.Write("old.txt", body)
	tr.Commit("base")
	tr.Git("mv", "old.txt", "new name.txt")
	tr.Write("new name.txt", body+"extra\n")
	tr.Git("add", "-A")
	r := open(t, tr.Dir)
	rp := resolve(t, r, sides(Ref("HEAD"), Index()))
	files, err := r.Files(context.Background(), rp)
	if err != nil || len(files) != 1 || files[0].Status != 'R' || files[0].OldPath != "old.txt" || files[0].Path != "new name.txt" {
		t.Fatalf("files = %+v, %v", files, err)
	}
	diff, err := r.FileDiff(context.Background(), rp, files[0], -1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(diff, []byte("rename from old.txt")) || !bytes.Contains(diff, []byte("+extra")) {
		t.Errorf("diff:\n%s", diff)
	}
}

func TestFileDiffUntrackedDeletedBinaryAndNames(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	f := newFixture(t)
	f.tr.Remove("dir/c.txt")
	f.tr.Write("dir with space/in dir.txt", "spaced\n")
	f.tr.Write("café.txt", "latte\n")
	f.tr.Write("sub/new.txt", "deep\n")
	f.tr.Write("bin.dat", "a\x00b\x00c")
	p := sides(Index(), Worktree())

	if d := fileDiff(t, f.r, p, "u.txt", -1); !strings.Contains(d, "new file mode") || !strings.Contains(d, "+++ b/u.txt") || !strings.Contains(d, "+untracked") {
		t.Errorf("untracked:\n%s", d)
	}
	if d := fileDiff(t, f.r, p, "dir/c.txt", -1); !strings.Contains(d, "deleted file mode") || !strings.Contains(d, "-c\n") {
		t.Errorf("deleted:\n%s", d)
	}
	if d := fileDiff(t, f.r, p, "bin.dat", -1); !strings.Contains(d, "Binary files") {
		t.Errorf("binary:\n%s", d)
	}
	if d := fileDiff(t, f.r, p, "dir with space/in dir.txt", -1); !strings.Contains(d, "+spaced") {
		t.Errorf("space:\n%s", d)
	}
	if d := fileDiff(t, f.r, p, "café.txt", -1); !strings.Contains(d, "b/café.txt") || !strings.Contains(d, "+latte") {
		t.Errorf("accent:\n%s", d)
	}
	if d := fileDiff(t, f.r, p, "sub/new.txt", -1); !strings.Contains(d, "b/sub/new.txt") {
		t.Errorf("subdirectory:\n%s", d)
	}
}

func TestFileDiffUntrackedMissing(t *testing.T) {
	f := newFixture(t)
	rp := resolve(t, f.r, sides(Index(), Worktree()))
	_, err := f.r.FileDiff(context.Background(), rp, FileChange{Path: "gone.txt", Status: '?'}, -1)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v", err)
	}
}

func TestFileDiffRootCommit(t *testing.T) {
	f := newFixture(t)
	p := Pair{Kind: PairCommit, Compare: Ref(f.c1)}
	rp := resolve(t, f.r, p)
	empty := f.tr.Git("hash-object", "-t", "tree", "/dev/null")
	if rp.BaseRev != empty {
		t.Errorf("BaseRev = %q", rp.BaseRev)
	}
	files, err := f.r.Files(context.Background(), rp)
	if err != nil || !reflect.DeepEqual(fileMap(files), map[string]byte{"a.txt": 'A', "b.txt": 'A', "dir/c.txt": 'A'}) {
		t.Fatalf("files = %+v, %v", files, err)
	}
	if d := fileDiff(t, f.r, p, "a.txt", -1); !strings.Contains(d, "new file mode") || !strings.Contains(d, "+1\n") {
		t.Errorf("diff:\n%s", d)
	}
}

func TestStashWithUntracked(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a.txt", "1\n")
	tr.Commit("one")
	tr.Write("a.txt", "1\n2\n")
	tr.Write("n.txt", "fresh\n")
	tr.Git("stash", "push", "-q", "-u")
	r := open(t, tr.Dir)
	p := Pair{Kind: PairStash, Compare: Ref("stash@{0}")}
	rp := resolve(t, r, p)
	if rp.Untracked || rp.BaseRev == "" || rp.CompareRev == "" || rp.BaseRev == rp.CompareRev {
		t.Fatalf("resolved = %+v", rp)
	}
	files, err := r.Files(context.Background(), rp)
	if err != nil || !reflect.DeepEqual(fileMap(files), map[string]byte{"a.txt": 'M', "n.txt": '?'}) {
		t.Fatalf("files = %+v, %v", files, err)
	}
	if d := fileDiff(t, r, p, "a.txt", -1); !strings.Contains(d, "+2\n") {
		t.Errorf("tracked:\n%s", d)
	}
	if d := fileDiff(t, r, p, "n.txt", -1); !strings.Contains(d, "new file mode") || !strings.Contains(d, "+fresh") {
		t.Errorf("untracked:\n%s", d)
	}

	tr.Write("a.txt", "1\n2\n3\n")
	tr.Git("stash", "push", "-q")
	rp2 := resolve(t, r, p)
	files, err = r.Files(context.Background(), rp2)
	if err != nil || !reflect.DeepEqual(fileMap(files), map[string]byte{"a.txt": 'M'}) {
		t.Fatalf("files with no third parent = %+v, %v", files, err)
	}
}

func TestBlob(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	f := newFixture(t)
	ctx := context.Background()
	cases := []struct {
		name string
		side Side
		rev  string
		path string
		want string
	}{
		{"worktree", Worktree(), "", "b.txt", "b staged\n"},
		{"index", Index(), "", "b.txt", "b staged\n"},
		{"index old", Index(), "", "a.txt", "1\n2\n3\n4\n"},
		{"ref", Ref("main"), f.c1, "b.txt", "b\n"},
		{"nested", Ref("main"), f.c2, "dir/c.txt", "c\n"},
	}
	for _, c := range cases {
		got, err := f.r.Blob(ctx, c.side, c.rev, c.path)
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
		size, err := f.r.BlobSize(ctx, c.side, c.rev, c.path)
		if err != nil || size != int64(len(c.want)) {
			t.Errorf("%s size: %d, %v", c.name, size, err)
		}
	}
	missing := []struct {
		name string
		side Side
		rev  string
		path string
	}{
		{"worktree", Worktree(), "", "none.txt"},
		{"index", Index(), "", "none.txt"},
		{"index file on disk only", Index(), "", "u.txt"},
		{"ref", Ref("main"), f.c1, "none.txt"},
		{"ref file in later commit", Ref("main"), f.c1, "side.txt"},
	}
	for _, m := range missing {
		if _, err := f.r.Blob(ctx, m.side, m.rev, m.path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Blob %s: err = %v", m.name, err)
		}
		if _, err := f.r.BlobSize(ctx, m.side, m.rev, m.path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("BlobSize %s: err = %v", m.name, err)
		}
	}
}

func TestCommitMessage(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("m.txt", "m\n")
	c := tr.Commit("subject line\n\nbody line")
	msg, err := r.CommitMessage(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"commit " + c, "AuthorDate:", "CommitDate:", "    subject line", "    body line", "\n\n m.txt | 1 +", "1 file changed"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if _, err := r.CommitMessage(context.Background(), "nope"); err == nil {
		t.Error("no error for an unknown commit")
	}
}

func TestHostileUserConfig(t *testing.T) {
	isolate(t)
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	conf := "[color]\n\tui = always\n[diff]\n\tmnemonicPrefix = true\n\tnoprefix = true\n[core]\n\tquotePath = true\n[status]\n\tshowUntrackedFiles = no\n"
	if err := os.WriteFile(cfg, []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := testutil.NewRepo(t)
	tr.Write("café.txt", "one\n")
	tr.Commit("c")
	tr.Write("café.txt", "two\n")
	tr.Write("é.txt", "new\n")
	r := open(t, tr.Dir)
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("LC_ALL", "fr_FR.UTF-8")
	t.Setenv("LANGUAGE", "fr")

	d := fileDiff(t, r, sides(Index(), Worktree()), "café.txt", -1)
	if strings.Contains(d, "\x1b") || !strings.Contains(d, "diff --git a/café.txt b/café.txt") {
		t.Errorf("diff:\n%q", d)
	}
	entries, err := r.Status(context.Background())
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries = %+v, %v", entries, err)
	}
}

func TestContextCancelled(t *testing.T) {
	_, r := newRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Head(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestErrorFromFailedCommand(t *testing.T) {
	_, r := newRepo(t)
	_, err := r.run(context.Background(), "log", "--bogus-option")
	var gitErr *Error
	if !errors.As(err, &gitErr) || gitErr.ExitCode == 0 || gitErr.FirstLine() == "" || gitErr.Args[0] != "log" {
		t.Fatalf("err = %#v", err)
	}
}

func TestResolveHeadBaseOnUnbornHead(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("a.txt", "one\n")
	tr.Commit("root")
	tr.Git("branch", "-m", "other")
	tr.Git("symbolic-ref", "HEAD", "refs/heads/main")
	r := open(t, tr.Dir)
	if _, err := r.Resolve(context.Background(), sides(Ref("HEAD"), Ref("other"))); !errors.Is(err, ErrNoMergeBase) {
		t.Errorf("err = %v, want ErrNoMergeBase", err)
	}
}
