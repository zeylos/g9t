package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func newWriteRepo(t *testing.T) (*testutil.Repo, *Repo) {
	t.Helper()
	t.Setenv("LC_ALL", "C")
	tr, r := newRepo(t)
	tr.Git("config", "user.name", "Test User")
	tr.Git("config", "user.email", "test@example.invalid")
	tr.Git("config", "commit.gpgsign", "false")
	return tr, r
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func indexFiles(tr *testutil.Repo) []string {
	return lines(tr.Git("-c", "core.quotePath=false", "ls-files"))
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	return err == nil
}

func mustOK(t *testing.T, out string, err error) string {
	t.Helper()
	if err != nil {
		t.Fatalf("error: %v\noutput: %s", err, out)
	}
	return out
}

func TestWriteStagePaths(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"new.txt", "with space.txt", "-dash.txt", "star*.txt", "é-ü.txt", "dir/sub/deep.txt", ":colon.txt", "[x].txt", "q?.txt", ":(top)x.txt"} {
		t.Run(name, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Write(name, "x\n")
			tr.Write("starX.txt", "y\n")
			out, err := r.Stage(ctx, []string{name})
			mustOK(t, out, err)
			got := indexFiles(tr)
			if !slices.Contains(got, name) || slices.Contains(got, "starX.txt") {
				t.Errorf("index = %v", got)
			}
		})
	}
}

func TestWriteStageStates(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("d/mod.txt", "1\n")
	tr.Write("d/del.txt", "1\n")
	tr.Commit("d")
	tr.Write("d/mod.txt", "2\n")
	tr.Remove("d/del.txt")
	tr.Write("d/new.txt", "n\n")
	tr.Write("d/n/deep.txt", "n\n")
	out, err := r.Stage(ctx, []string{"d"})
	mustOK(t, out, err)
	if got := tr.Git("status", "--porcelain=v1", "-uall"); got != "M  d/mod.txt\nD  d/del.txt\nA  d/n/deep.txt\nA  d/new.txt" && got != "D  d/del.txt\nM  d/mod.txt\nA  d/n/deep.txt\nA  d/new.txt" {
		t.Errorf("status:\n%s", got)
	}
	if _, err := r.Stage(ctx, nil); err == nil {
		t.Error("no path: want an error")
	}
	var ge *Error
	if _, err := r.Stage(ctx, []string{"missing.txt"}); !asError(err, &ge) {
		t.Errorf("missing path: err = %v", err)
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}

func TestWriteUnstage(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("mod.txt", "1\n")
	tr.Commit("m")
	tr.Write("mod.txt", "2\n")
	tr.Write("new.txt", "n\n")
	tr.Git("add", "-A")
	out, err := r.Unstage(ctx, []string{"mod.txt", "new.txt"})
	mustOK(t, out, err)
	if got := tr.Git("status", "--porcelain=v1"); got != "M mod.txt\n?? new.txt" {
		t.Errorf("status:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "new.txt")); string(b) != "n\n" {
		t.Errorf("new.txt = %q", b)
	}
}

func TestWriteUnstageNoCommit(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LC_ALL", "C")
	isolate(t)
	tr := testutil.NewRepo(t)
	r := open(t, tr.Dir)
	tr.Write("a.txt", "a\n")
	tr.Write("d/b b.txt", "b\n")
	tr.Write("d/c.txt", "c\n")
	tr.Git("add", "-A")
	tr.Write("a.txt", "a changed\n")
	out, err := r.Unstage(ctx, []string{"a.txt", "d"})
	mustOK(t, out, err)
	if got := indexFiles(tr); len(got) != 0 {
		t.Errorf("index = %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "a.txt")); string(b) != "a changed\n" {
		t.Errorf("a.txt = %q", b)
	}
	if !exists(t, filepath.Join(tr.Dir, "d", "b b.txt")) {
		t.Error("file removed from the disk")
	}
	has, err := r.HasStaged(ctx)
	if err != nil || has {
		t.Errorf("HasStaged = %v, %v", has, err)
	}
	tr.Git("add", "a.txt")
	if has, err := r.HasStaged(ctx); err != nil || !has {
		t.Errorf("HasStaged with an entry and no commit = %v, %v", has, err)
	}
}

func TestWriteHasStaged(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	if has, err := r.HasStaged(ctx); err != nil || has {
		t.Fatalf("clean: %v, %v", has, err)
	}
	tr.Write("seed.txt", "changed\n")
	if has, _ := r.HasStaged(ctx); has {
		t.Error("an unstaged change counts as staged")
	}
	tr.Git("add", "seed.txt")
	if has, err := r.HasStaged(ctx); err != nil || !has {
		t.Errorf("staged: %v, %v", has, err)
	}
}

func TestWriteDiscardTracked(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("mod.txt", "1\n2\n")
	tr.Write("del.txt", "d\n")
	tr.Commit("m")
	tr.Write("mod.txt", "x\n")
	tr.Remove("del.txt")
	out, err := r.Discard(ctx, []string{"mod.txt", "del.txt"})
	mustOK(t, out, err)
	if got := tr.Git("status", "--porcelain=v1"); got != "" {
		t.Errorf("status:\n%s", got)
	}
}

func TestWriteDiscardDirectory(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write(".gitignore", "*.log\n")
	tr.Write("d/mod.txt", "1\n2\n3\n")
	tr.Write("d/del.txt", "d\n")
	tr.Write("keep/k.txt", "k\n")
	tr.Commit("m")
	tr.Write("d/mod.txt", "1\nTWO\n3\n4\n")
	tr.Remove("d/del.txt")
	tr.Write("d/new.txt", "n\n")
	tr.Write("d/n1/n2/deep.txt", "n\n")
	tr.Write("d/n1/n2/n3/deeper.txt", "n\n")
	tr.Write("d/only/x.txt", "n\n")
	tr.Write("keep/other.txt", "o\n")
	tr.Write("d/ignored.log", "log\n")

	info, err := r.DiscardInfo(ctx, []string{"d"})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(info.Tracked)
	slices.Sort(info.Untracked)
	if info.ChangedLines != 4 || !slices.Equal(info.Tracked, []string{"d/del.txt", "d/mod.txt"}) {
		t.Errorf("info = %+v", info)
	}
	wantUntracked := []string{"d/n1/n2/deep.txt", "d/n1/n2/n3/deeper.txt", "d/new.txt", "d/only/x.txt"}
	if !slices.Equal(info.Untracked, wantUntracked) {
		t.Errorf("untracked = %v", info.Untracked)
	}

	out, err := r.Discard(ctx, []string{"d"})
	mustOK(t, out, err)
	for _, f := range info.Untracked {
		if exists(t, filepath.Join(tr.Dir, f)) {
			t.Errorf("%s still exists", f)
		}
	}
	for _, dir := range []string{"d/n1", "d/only"} {
		if exists(t, filepath.Join(tr.Dir, dir)) {
			t.Errorf("empty directory %s stays", dir)
		}
	}
	if !exists(t, filepath.Join(tr.Dir, "d", "ignored.log")) || !exists(t, filepath.Join(tr.Dir, "keep", "other.txt")) {
		t.Error("an ignored file or a file outside the path is gone")
	}
	if got := tr.Git("status", "--porcelain=v1", "-uall"); got != "?? keep/other.txt" {
		t.Errorf("status:\n%s", got)
	}
	after, err := r.DiscardInfo(ctx, []string{"d"})
	if err != nil || after.ChangedLines != 0 || len(after.Tracked)+len(after.Untracked) != 0 {
		t.Errorf("info after = %+v, %v", after, err)
	}
}

func TestWriteDiscardSymlinks(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("d/tracked.txt", "t\n")
	tr.Commit("m")
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(target, []byte("s\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(tr.Dir, "d", "filelink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(tr.Dir, "d", "dirlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(tr.Dir, "toplink")); err != nil {
		t.Fatal(err)
	}

	if out, err := r.Discard(ctx, []string{"d/dirlink/secret.txt"}); err != nil {
		t.Logf("a path beyond a link: %v %q", err, out)
	}
	if !exists(t, target) {
		t.Fatal("the target is gone")
	}

	info, err := r.DiscardInfo(ctx, []string{"d"})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(info.Untracked)
	if !slices.Equal(info.Untracked, []string{"d/dirlink", "d/filelink"}) {
		t.Errorf("untracked = %v", info.Untracked)
	}
	out, err := r.Discard(ctx, []string{"d", "toplink"})
	mustOK(t, out, err)
	for _, l := range []string{"d/filelink", "d/dirlink", "toplink"} {
		if exists(t, filepath.Join(tr.Dir, l)) {
			t.Errorf("%s stays", l)
		}
	}
	if !exists(t, target) {
		t.Error("the target of a link is gone")
	}
}

func TestWriteDiscardRefusesOutside(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	outside := t.TempDir()
	file := filepath.Join(outside, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr.Write("in.txt", "in\n")
	for _, p := range []string{"../" + filepath.Base(outside), "d/../../x", "..", file, outside, ""} {
		if _, err := r.Discard(ctx, []string{"in.txt", p}); err == nil {
			t.Errorf("Discard(%q): want an error", p)
		}
		if _, err := r.DiscardInfo(ctx, []string{p}); err == nil {
			t.Errorf("DiscardInfo(%q): want an error", p)
		}
		if _, err := r.Stage(ctx, []string{p}); err == nil {
			t.Errorf("Stage(%q): want an error", p)
		}
	}
	if !exists(t, file) || !exists(t, filepath.Join(tr.Dir, "in.txt")) {
		t.Error("a file is gone although the call failed")
	}
	if out, err := r.Discard(ctx, []string{filepath.Join(tr.Dir, "in.txt")}); err != nil {
		t.Errorf("absolute path inside the root: %v %s", err, out)
	}
	if exists(t, filepath.Join(tr.Dir, "in.txt")) {
		t.Error("in.txt stays")
	}
}

func parsedDiff(t *testing.T, tr *testutil.Repo, cached bool, path string) diff.File {
	t.Helper()
	args := []string{"diff", "-U2147483647"}
	if cached {
		args = append(args, "--cached")
	}
	f, err := diff.Parse([]byte(tr.Git(append(args, "--", path)...) + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString("l" + itoa(i) + "\n")
	}
	return b.String()
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func twoHunks(t *testing.T) (*testutil.Repo, *Repo) {
	t.Helper()
	tr, r := newWriteRepo(t)
	tr.Write("f.txt", numbered(30))
	tr.Commit("f")
	content := strings.Replace(numbered(30), "l2\n", "TWO\n", 1)
	content = strings.Replace(content, "l28\n", "TWENTY-EIGHT\n", 1)
	tr.Write("f.txt", content)
	return tr, r
}

func TestWriteApplyPatchHunks(t *testing.T) {
	ctx := context.Background()
	tr, r := twoHunks(t)
	f := parsedDiff(t, tr, false, "f.txt")
	if len(f.Hunks) != 2 {
		t.Fatalf("hunks = %d", len(f.Hunks))
	}
	p, err := diff.HunkPatch(f, 0, diff.Forward)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.ApplyPatch(ctx, p, true, false)
	mustOK(t, out, err)
	staged := tr.Git("diff", "--cached")
	if !strings.Contains(staged, "+TWO") || strings.Contains(staged, "TWENTY-EIGHT") {
		t.Errorf("staged:\n%s", staged)
	}
	if _, err := r.ApplyPatch(ctx, p, true, false); err == nil {
		t.Error("the same patch twice: want an error")
	}

	p, err = diff.HunkPatch(f, 1, diff.Forward)
	if err != nil {
		t.Fatal(err)
	}
	mustOK(t, "", func() error { _, err := r.ApplyPatch(ctx, p, true, false); return err }())
	sf := parsedDiff(t, tr, true, "f.txt")
	p, err = diff.HunkPatch(sf, 1, diff.Reverse)
	if err != nil {
		t.Fatal(err)
	}
	out, err = r.ApplyPatch(ctx, p, true, true)
	mustOK(t, out, err)
	staged = tr.Git("diff", "--cached")
	if !strings.Contains(staged, "+TWO") || strings.Contains(staged, "TWENTY-EIGHT") {
		t.Errorf("staged after unstage:\n%s", staged)
	}

	uf := parsedDiff(t, tr, false, "f.txt")
	if len(uf.Hunks) != 1 {
		t.Fatalf("unstaged hunks = %d", len(uf.Hunks))
	}
	p, err = diff.HunkPatch(uf, 0, diff.Reverse)
	if err != nil {
		t.Fatal(err)
	}
	out, err = r.ApplyPatch(ctx, p, false, true)
	mustOK(t, out, err)
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "f.txt")); strings.Contains(string(b), "TWENTY-EIGHT") || !strings.Contains(string(b), "l28\n") {
		t.Error("the hunk is not discarded")
	}
	if tr.Git("diff") != "" {
		t.Errorf("unstaged diff:\n%s", tr.Git("diff"))
	}
}

func TestWriteApplyPatchLines(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("f.txt", numbered(20))
	tr.Commit("f")
	tr.Write("f.txt", strings.Replace(numbered(20), "l10\n", "a\nb\nc\n", 1))
	f := parsedDiff(t, tr, false, "f.txt")
	var added []int
	for i, l := range f.Lines {
		if l.Kind == diff.Added {
			added = append(added, i)
		}
	}
	if len(added) != 3 {
		t.Fatalf("added lines = %d", len(added))
	}
	p, err := diff.Patch(f, diff.Range{Start: added[0], End: added[0] + 1}, diff.Forward)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.ApplyPatch(ctx, p, true, false)
	mustOK(t, out, err)
	if got := tr.Git("diff", "--cached", "--numstat"); got != "1\t0\tf.txt" {
		t.Errorf("numstat = %q", got)
	}
}

func TestWriteApplyPatchError(t *testing.T) {
	ctx := context.Background()
	_, r := newWriteRepo(t)
	out, err := r.ApplyPatch(ctx, "not a patch\n", true, false)
	if err == nil || out == "" || !strings.Contains(out, "patch") {
		t.Errorf("err = %v, out = %q", err, out)
	}
	bad := "--- a/seed.txt\n+++ b/seed.txt\n@@ -1 +1 @@\n-other\n+x\n"
	out, err = r.ApplyPatch(ctx, bad, false, false)
	if err == nil || !strings.Contains(out, "does not apply") {
		t.Errorf("err = %v, out = %q", err, out)
	}
}

func hook(t *testing.T, tr *testutil.Repo, name, script string) {
	t.Helper()
	dir := filepath.Join(tr.Dir, ".git", "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestWriteCommit(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	msg := "Subject é\n\nBody line\n# not a comment\n\nLast line\n"
	out, err := r.Commit(ctx, msg)
	mustOK(t, out, err)
	if got := tr.Git("log", "-1", "--format=%B"); got != strings.TrimSpace(msg) {
		t.Errorf("message = %q, want %q", got, strings.TrimSpace(msg))
	}
	if out, err := r.Commit(ctx, "again"); err == nil || out == "" {
		t.Errorf("nothing staged: err = %v, out = %q", err, out)
	}
	if got := tr.Git("rev-list", "--count", "HEAD"); got != "2" {
		t.Errorf("commits = %s", got)
	}
	tr.Write("b.txt", "b\n")
	tr.Git("add", "b.txt")
	if _, err := r.Commit(ctx, ""); err == nil {
		t.Error("empty message: want an error")
	}
}

func TestWriteCommitHooks(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	hook(t, tr, "pre-commit", "echo hook output text >&2\nexit 1")
	out, err := r.Commit(ctx, "msg")
	if err == nil || !strings.Contains(out, "hook output text") {
		t.Errorf("err = %v, out = %q", err, out)
	}
	if got := tr.Git("rev-list", "--count", "HEAD"); got != "1" {
		t.Errorf("a commit exists: %s", got)
	}
	hook(t, tr, "pre-commit", "exit 0")
	hook(t, tr, "commit-msg", `echo "Added by hook" >> "$1"`)
	out, err = r.Commit(ctx, "msg")
	mustOK(t, out, err)
	if got := tr.Git("log", "-1", "--format=%B"); got != "msg\n\nAdded by hook" && got != "msg\nAdded by hook" {
		t.Errorf("message = %q", got)
	}
}

func TestWriteEnvironment(t *testing.T) {
	ctx := context.Background()
	t.Setenv("G9T_HOOK_OUT", filepath.Join(t.TempDir(), "env.txt"))
	t.Setenv("GIT_OPTIONAL_LOCKS", "")
	os.Unsetenv("GIT_OPTIONAL_LOCKS")
	tr, r := newWriteRepo(t)
	t.Setenv("LC_ALL", "C.UTF-8")
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	hook(t, tr, "pre-commit", `{
echo "prompt=$GIT_TERMINAL_PROMPT"
echo "lc=$LC_ALL"
echo "literal=${GIT_LITERAL_PATHSPECS-unset}"
echo "params=${GIT_CONFIG_PARAMETERS-unset}"
echo "locks=${GIT_OPTIONAL_LOCKS-unset}"
if sh -c ': </dev/tty' 2>/dev/null; then echo tty; else echo notty; fi
} > "$G9T_HOOK_OUT"`)
	out, err := r.Commit(ctx, "msg")
	mustOK(t, out, err)
	b, err := os.ReadFile(os.Getenv("G9T_HOOK_OUT"))
	if err != nil {
		t.Fatal(err)
	}
	want := "prompt=0\nlc=" + os.Getenv("LC_ALL") + "\nliteral=unset\nparams=unset\nlocks=unset\nnotty\n"
	if string(b) != want {
		t.Errorf("hook environment:\n%s\nwant:\n%s", b, want)
	}
}

func TestWriteEnvironmentDropsGitDir(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	other := t.TempDir()
	t.Setenv("GIT_DIR", filepath.Join(other, "nope"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, "idx"))
	tr.Write("a.txt", "a\n")
	out, err := r.Stage(ctx, []string{"a.txt"})
	mustOK(t, out, err)
	if exists(t, filepath.Join(other, "idx")) {
		t.Error("GIT_INDEX_FILE was used")
	}
	os.Unsetenv("GIT_DIR")
	os.Unsetenv("GIT_INDEX_FILE")
	if got := indexFiles(tr); !slices.Contains(got, "a.txt") {
		t.Errorf("index = %v", got)
	}
}

type remoteFixture struct {
	tr   *testutil.Repo
	r    *Repo
	bare string
}

func newRemoteFixture(t *testing.T) *remoteFixture {
	t.Helper()
	tr, r := newWriteRepo(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	tr.Git("init", "-q", "--bare", "-b", "main", bare)
	tr.Git("remote", "add", "origin", bare)
	return &remoteFixture{tr: tr, r: r, bare: bare}
}

// amend rewrites HEAD with a reflog date after the last push: git ignores older reflog entries for --force-if-includes.
func amend(t *testing.T, tr *testutil.Repo) {
	t.Helper()
	cmd := exec.Command("git", "commit", "-q", "--amend", "-m", "amended")
	cmd.Dir = tr.Dir
	date := time.Now().Add(time.Minute).Format("2006-01-02T15:04:05+0000")
	cmd.Env = append(tr.Env(), "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("amend: %v: %s", err, out)
	}
}

func (f *remoteFixture) remoteHead(t *testing.T) string {
	t.Helper()
	return f.tr.Git("--git-dir", f.bare, "rev-parse", "main")
}

// other returns a second clone that has the commits of the remote.
func (f *remoteFixture) other(t *testing.T) *testutil.Repo {
	t.Helper()
	o := testutil.NewRepo(t)
	o.Git("remote", "add", "origin", f.bare)
	o.Git("fetch", "-q", "origin")
	o.Git("checkout", "-q", "-B", "main", "origin/main")
	return o
}

func TestWritePushFirst(t *testing.T) {
	ctx := context.Background()
	f := newRemoteFixture(t)
	info, err := f.r.PushInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Branch != "main" || info.Detached || info.HasUpstream || info.Upstream != "" || info.Remote != "origin" || !slices.Equal(info.Remotes, []string{"origin"}) {
		t.Errorf("info = %+v", info)
	}
	if set, upstream, err := f.r.PushState(ctx, "", 10); err != nil || upstream || len(set) != 0 {
		t.Errorf("unpushed without upstream = %v, %v", set, err)
	}
	if _, ok := info.Target(); ok || info.PushProblem != "The branch main has no upstream. git does not push it with push.default=simple." {
		t.Errorf("no upstream: target ok = %v, problem = %q", ok, info.PushProblem)
	}
	out, err := f.r.PushSetUpstream(ctx, "origin", "main")
	mustOK(t, out, err)
	if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
		t.Error("remote has not the commit")
	}
	info, err = f.r.PushInfo(ctx)
	if err != nil || !info.HasUpstream || info.Upstream != "origin/main" || info.Remote != "origin" {
		t.Errorf("info = %+v, %v", info, err)
	}
	if _, err := f.r.PushSetUpstream(ctx, "-bad", "main"); err == nil {
		t.Error("a remote that starts with - must fail")
	}
}

func TestWritePushUnpushed(t *testing.T) {
	ctx := context.Background()
	f := newRemoteFixture(t)
	mustOK(t, "", func() error { _, err := f.r.PushSetUpstream(ctx, "origin", "main"); return err }())
	f.tr.Write("a.txt", "a\n")
	c1 := f.tr.Commit("c1")
	f.tr.Write("b.txt", "b\n")
	c2 := f.tr.Commit("c2")
	set, upstream, err := f.r.PushState(ctx, "", 10)
	if err != nil || !upstream || len(set) != 2 || !set[c1] || !set[c2] {
		t.Errorf("unpushed = %v, %v", set, err)
	}
	if set, _, _ := f.r.PushState(ctx, "", 1); len(set) != 1 || !set[c2] {
		t.Errorf("limited unpushed = %v", set)
	}
	out, err := f.r.Push(ctx, f.target(t))
	mustOK(t, out, err)
	if f.remoteHead(t) != c2 {
		t.Error("remote head differs")
	}
	if set, upstream, err := f.r.PushState(ctx, "", 10); err != nil || !upstream || len(set) != 0 {
		t.Errorf("unpushed after push = %v, %v", set, err)
	}
}

func TestWritePushRejected(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	ctx := context.Background()
	f := newRemoteFixture(t)
	mustOK(t, "", func() error { _, err := f.r.PushSetUpstream(ctx, "origin", "main"); return err }())
	o := f.other(t)
	o.Write("o.txt", "o\n")
	o.Commit("other")
	o.Git("push", "-q", "origin", "main")
	f.tr.Write("l.txt", "l\n")
	f.tr.Commit("local")
	out, err := f.r.Push(ctx, f.target(t))
	if err == nil || !strings.Contains(out, "rejected") {
		t.Errorf("err = %v, out = %q", err, out)
	}
	if f.remoteHead(t) != o.Git("rev-parse", "HEAD") {
		t.Error("remote changed")
	}
}

func TestWriteForcePush(t *testing.T) {
	ctx := context.Background()
	f := newRemoteFixture(t)
	mustOK(t, "", func() error { _, err := f.r.PushSetUpstream(ctx, "origin", "main"); return err }())
	amend(t, f.tr)
	if out, err := f.r.Push(ctx, f.target(t)); err == nil {
		t.Errorf("push after amend: want an error, got %q", out)
	}
	out, err := f.r.ForcePush(ctx, f.target(t))
	mustOK(t, out, err)
	if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
		t.Error("remote has not the amended commit")
	}
}

func TestWriteForcePushLeaseFails(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	ctx := context.Background()
	f := newRemoteFixture(t)
	mustOK(t, "", func() error { _, err := f.r.PushSetUpstream(ctx, "origin", "main"); return err }())
	o := f.other(t)
	o.Write("o.txt", "o\n")
	o.Commit("other")
	o.Git("push", "-q", "origin", "main")
	otherHead := o.Git("rev-parse", "HEAD")
	amend(t, f.tr)
	out, err := f.r.ForcePush(ctx, f.target(t))
	if err == nil || out == "" {
		t.Errorf("stale lease: err = %v, out = %q", err, out)
	}
	t.Logf("lease failure text: %s", out)
	if f.remoteHead(t) != otherHead {
		t.Error("remote lost its commit")
	}
}

func TestWriteForcePushIfIncludes(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	ctx := context.Background()
	f := newRemoteFixture(t)
	mustOK(t, "", func() error { _, err := f.r.PushSetUpstream(ctx, "origin", "main"); return err }())
	o := f.other(t)
	o.Write("o.txt", "o\n")
	o.Commit("other")
	o.Git("push", "-q", "origin", "main")
	otherHead := o.Git("rev-parse", "HEAD")
	out, err := f.r.Fetch(ctx)
	mustOK(t, out, err)
	amend(t, f.tr)
	out, err = f.r.ForcePush(ctx, f.target(t))
	if err == nil {
		t.Errorf("fetched but not integrated: want an error, got %q", out)
	}
	t.Logf("force-if-includes text: %s", out)
	if f.remoteHead(t) != otherHead {
		t.Error("remote lost its commit")
	}
}

func TestWriteFetch(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	ctx := context.Background()
	f := newRemoteFixture(t)
	mustOK(t, "", func() error { _, err := f.r.PushSetUpstream(ctx, "origin", "main"); return err }())
	o := f.other(t)
	o.Write("o.txt", "o\n")
	o.Commit("other")
	o.Git("push", "-q", "origin", "main")
	out, err := f.r.Fetch(ctx)
	mustOK(t, out, err)
	if got := f.tr.Git("rev-parse", "origin/main"); got != o.Git("rev-parse", "HEAD") {
		t.Errorf("origin/main = %s", got)
	}
}

func TestWritePushInfoShapes(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	info, err := r.PushInfo(ctx)
	if err != nil || info.Branch != "main" || info.Remote != "" || len(info.Remotes) != 0 || info.HasUpstream {
		t.Errorf("no remote: %+v, %v", info, err)
	}
	bare1 := filepath.Join(t.TempDir(), "one.git")
	bare2 := filepath.Join(t.TempDir(), "two.git")
	tr.Git("init", "-q", "--bare", "-b", "main", bare1)
	tr.Git("init", "-q", "--bare", "-b", "main", bare2)
	tr.Git("remote", "add", "origin", bare1)
	tr.Git("remote", "add", "other", bare2)
	info, err = r.PushInfo(ctx)
	if err != nil || info.Remote != "" || !slices.Equal(info.Remotes, []string{"origin", "other"}) {
		t.Errorf("two remotes: %+v, %v", info, err)
	}
	if out, err := r.PushSetUpstream(ctx, "other", "main"); err != nil {
		t.Fatal(out, err)
	}
	info, _ = r.PushInfo(ctx)
	if info.Remote != "other" || info.Upstream != "other/main" {
		t.Errorf("upstream on other: %+v", info)
	}
	tr.Git("checkout", "-q", "--detach")
	info, err = r.PushInfo(ctx)
	if err != nil || !info.Detached || info.Branch != "" || info.HasUpstream {
		t.Errorf("detached: %+v, %v", info, err)
	}
	if set, upstream, err := r.PushState(ctx, "", 5); err != nil || upstream || len(set) != 0 {
		t.Errorf("detached unpushed = %v, %v", set, err)
	}
}
