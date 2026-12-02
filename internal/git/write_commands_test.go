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

	"github.com/zeylos/g9t/internal/testutil"
)

var bg = context.Background()

func pushed(f *remoteFixture, name string) string {
	return f.tr.Git("--git-dir", f.bare, "rev-parse", name)
}

func TestForcePushNamesOneBranch(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("branch", "other")
	f.tr.Git("checkout", "-q", "other")
	f.tr.Write("o.txt", "o1\n")
	f.tr.Commit("o1")
	f.tr.Write("o.txt", "o2\n")
	f.tr.Commit("o2")
	f.tr.Git("push", "-q", "-u", "origin", "other")
	remoteOther := pushed(f, "other")
	f.tr.Git("reset", "-q", "--hard", "HEAD~1")
	f.tr.Git("checkout", "-q", "main")
	f.tr.Git("config", "push.default", "matching")
	amend(t, f.tr)
	out, err := f.r.ForcePush(bg, f.target(t))
	mustOK(t, out, err)
	if got, want := pushed(f, "main"), f.tr.Git("rev-parse", "main"); got != want {
		t.Errorf("remote main = %s, want %s", got, want)
	}
	if got := pushed(f, "other"); got != remoteOther {
		t.Errorf("remote other = %s, want %s: another branch was force-pushed", got, remoteOther)
	}
}

func TestPushNamesOneBranch(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("branch", "wip")
	f.tr.Git("push", "-q", "origin", "wip")
	remoteWip := pushed(f, "wip")
	f.tr.Git("checkout", "-q", "wip")
	f.tr.Write("w.txt", "wip\n")
	f.tr.Commit("wip work")
	f.tr.Git("checkout", "-q", "main")
	f.tr.Write("m.txt", "2\n")
	f.tr.Commit("m2")
	f.tr.Git("config", "push.default", "matching")
	out, err := f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if got, want := pushed(f, "main"), f.tr.Git("rev-parse", "main"); got != want {
		t.Errorf("remote main = %s, want %s", got, want)
	}
	if got := pushed(f, "wip"); got != remoteWip {
		t.Errorf("remote wip = %s, want %s: another branch was pushed", got, remoteWip)
	}
}

func TestPushSetUpstreamWithTagOfSameName(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Git("tag", "main")
	out, err := f.r.PushSetUpstream(bg, "origin", "main")
	mustOK(t, out, err)
	if got := f.tr.Git("rev-parse", "--abbrev-ref", "main@{upstream}"); got != "origin/main" {
		t.Errorf("upstream = %q", got)
	}
	if _, err := f.tr.GitErr("--git-dir", f.bare, "rev-parse", "--verify", "-q", "refs/heads/main"); err != nil {
		t.Errorf("the branch is not on the remote: %v", err)
	}
	if _, err := f.tr.GitErr("--git-dir", f.bare, "rev-parse", "--verify", "-q", "refs/tags/main"); err == nil {
		t.Error("the tag went to the remote")
	}
}

func TestUnpushedUpstreamGone(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Write("n.txt", "n\n")
	c := f.tr.Commit("new")
	f.tr.Git("--git-dir", f.bare, "branch", "-m", "main", "renamed")
	f.tr.Git("fetch", "-q", "--prune", "origin")
	set, upstream, err := f.r.PushState(bg, "", 0)
	if err != nil || upstream {
		t.Fatal(upstream, err)
	}
	if len(set) != 2 || !set[c] {
		t.Errorf("unpushed = %v, want the 2 commits of HEAD", set)
	}
	if set, _, _ := f.r.PushState(bg, "", 1); len(set) != 1 || !set[c] {
		t.Errorf("limited unpushed = %v", set)
	}
}

func TestCommitNeverRunsAgain(t *testing.T) {
	tr, r := newWriteRepo(t)
	counter := filepath.Join(t.TempDir(), "n")
	t.Setenv("G9T_COUNTER", counter)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	hook(t, tr, "pre-commit", `echo x >> "$G9T_COUNTER"; echo "fatal: cannot lock ref 'refs/x'" >&2; exit 1`)
	start := time.Now()
	if _, err := r.Commit(bg, "m"); err == nil {
		t.Fatal("no error")
	}
	b, _ := os.ReadFile(counter)
	if n := strings.Count(string(b), "x"); n != 1 {
		t.Errorf("the hook ran %d times, want 1", n)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v: the command waited for a retry", d)
	}
}

func TestStageRetriesOnIndexLockInAnyLocale(t *testing.T) {
	for _, locale := range []string{"C", "fr_FR.UTF-8"} {
		t.Run(locale, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			t.Setenv("LC_ALL", locale)
			tr.Write("a.txt", "a\n")
			lock := filepath.Join(tr.Dir, ".git", "index.lock")
			if err := os.WriteFile(lock, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			go func() {
				time.Sleep(150 * time.Millisecond)
				os.Remove(lock)
			}()
			out, err := r.Stage(bg, []string{"a.txt"})
			mustOK(t, out, err)
			if got := indexFiles(tr); !slices.Contains(got, "a.txt") {
				t.Errorf("index = %v", got)
			}
		})
	}
}

func TestCommitSucceedsWithBackgroundChild(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	hook(t, tr, "post-commit", "sleep 5 &")
	out, err := r.Commit(bg, "m")
	mustOK(t, out, err)
	if got := tr.Git("log", "-1", "--format=%s"); got != "m" {
		t.Errorf("subject = %q", got)
	}
}

func TestCommitKeepsHashLines(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("config", "commit.cleanup", "strip")
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	msg := "#123 fix\n\nbody\n# keep me"
	out, err := r.Commit(bg, msg)
	mustOK(t, out, err)
	if got := tr.Git("log", "-1", "--format=%B"); got != msg {
		t.Errorf("message = %q, want %q", got, msg)
	}
}

func TestHookSeesNoPathspecSetting(t *testing.T) {
	tr, r := newWriteRepo(t)
	result := filepath.Join(t.TempDir(), "staged")
	t.Setenv("G9T_HOOK_OUT", result)
	tr.Write("a.go", "a\n")
	tr.Write("b.txt", "b\n")
	tr.Git("add", ".")
	hook(t, tr, "pre-commit", `git diff --cached --name-only -- '*.go' > "$G9T_HOOK_OUT"`)
	out, err := r.Commit(bg, "m")
	mustOK(t, out, err)
	b, _ := os.ReadFile(result)
	if got := strings.TrimSpace(string(b)); got != "a.go" {
		t.Errorf("the hook filter found %q, want a.go", got)
	}
}

func TestOddNamesWithPathspecSettings(t *testing.T) {
	for _, env := range []string{"GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"} {
		t.Run(env, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			t.Setenv(env, "1")
			names := []string{":colon.txt", "[x].txt", "q?.txt", "a*b.txt", "-dash.txt", "sp ace.txt", "é.txt"}
			for _, n := range names {
				tr.Write(n, "1\n")
			}
			tr.Write("aXb.txt", "1\n")
			tr.Git("add", "-A")
			tr.Git("commit", "-q", "-m", "all")
			for _, n := range names {
				tr.Write(n, "2\n")
			}
			tr.Write("aXb.txt", "2\n")
			if out, err := r.Stage(bg, names); err != nil {
				t.Fatal(out, err)
			}
			if got := tr.Git("diff", "--cached", "--name-only"); len(lines(got)) != len(names) || strings.Contains(got, "aXb") {
				t.Errorf("staged:\n%s", got)
			}
			if out, err := r.Unstage(bg, names); err != nil {
				t.Fatal(out, err)
			}
			if got := tr.Git("diff", "--cached", "--name-only"); got != "" {
				t.Errorf("still staged:\n%s", got)
			}
			if out, err := r.Discard(bg, names); err != nil {
				t.Fatal(out, err)
			}
			if got := tr.Git("status", "--porcelain=v1"); got != "M aXb.txt" && got != " M aXb.txt" {
				t.Errorf("status after discard:\n%s", got)
			}
		})
	}
}

func TestEveryCommandActsOnTheDirectory(t *testing.T) {
	isolate(t)
	a := newPlain(t, "A")
	b := newPlain(t, "B")
	bGit := filepath.Join(b.Dir, ".git")
	t.Setenv("GIT_DIR", bGit)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(bGit, "index"))
	t.Setenv("GIT_WORK_TREE", b.Dir)
	t.Setenv("GIT_COMMON_DIR", bGit)
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(bGit, "objects"))
	t.Setenv("GIT_NAMESPACE", "other")
	t.Setenv("GIT_PREFIX", "sub/")
	r, err := Open(bg, a.Dir)
	if err != nil {
		t.Fatal(err)
	}
	realA, _ := filepath.EvalSymlinks(a.Dir)
	if got, _ := filepath.EvalSymlinks(r.Root()); got != realA {
		t.Fatalf("root = %s, want %s", r.Root(), a.Dir)
	}
	if got := filepath.Dir(r.GitDir()); got != r.Root() {
		t.Errorf("git dir = %s", r.GitDir())
	}
	out, err := r.run(bg, "log", "-1", "--format=%s")
	if err != nil || strings.TrimSpace(string(out)) != "commit in A" {
		t.Errorf("a read shows %q, %v", out, err)
	}
	head, err := r.Head(bg)
	if err != nil || head.Branch != "main" {
		t.Errorf("head = %+v, %v", head, err)
	}
	a.Write("w.txt", "w\n")
	if out, err := r.Stage(bg, []string{"w.txt"}); err != nil {
		t.Fatal(out, err)
	}
	st, err := r.Status(bg)
	if err != nil || len(st) != 1 || st[0].Path != "w.txt" {
		t.Errorf("status = %+v, %v", st, err)
	}
	os.Unsetenv("GIT_DIR")
	os.Unsetenv("GIT_INDEX_FILE")
	os.Unsetenv("GIT_WORK_TREE")
	os.Unsetenv("GIT_COMMON_DIR")
	if got := a.Git("diff", "--cached", "--name-only"); got != "w.txt" {
		t.Errorf("index of A = %q", got)
	}
	if got := b.Git("diff", "--cached", "--name-only"); got != "" {
		t.Errorf("index of B = %q", got)
	}
}

func TestDiscardFilesTouchesOnlyTheConfirmedFiles(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("d/mod.txt", "1\n")
	tr.Commit("m")
	tr.Write("d/mod.txt", "2\n")
	tr.Write("d/old.txt", "old\n")
	info, err := r.DiscardInfo(bg, []string{"d"})
	if err != nil {
		t.Fatal(err)
	}
	tr.Write("d/new-precious.txt", "work\n")
	tr.Write("d/also-staged.txt", "s\n")
	tr.Git("add", "d/also-staged.txt")
	info.Untracked = append(info.Untracked, "d/also-staged.txt")
	out, err := r.DiscardFiles(bg, info)
	mustOK(t, out, err)
	if !exists(t, filepath.Join(tr.Dir, "d/new-precious.txt")) {
		t.Error("a file created after the confirmation is deleted")
	}
	if !exists(t, filepath.Join(tr.Dir, "d/also-staged.txt")) {
		t.Error("a file staged after the confirmation is deleted")
	}
	if exists(t, filepath.Join(tr.Dir, "d/old.txt")) {
		t.Error("a confirmed file stays")
	}
	if got, _ := os.ReadFile(filepath.Join(tr.Dir, "d/mod.txt")); string(got) != "1\n" {
		t.Errorf("mod.txt = %q", got)
	}
}

func TestDiscardFilesRefusesUnsafePaths(t *testing.T) {
	tr, r := newWriteRepo(t)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(tr.Dir, "ln")); err != nil {
		t.Fatal(err)
	}
	tr.Write("keep.txt", "k\n")
	nested := filepath.Join(tr.Dir, "sub")
	tr.Git("init", "-q", nested)
	tr.Write("sub/work.txt", "w\n")
	tr.Write("sub2/.git", "gitdir: /nonexistent\n")
	tr.Write("sub2/f.txt", "f\n")
	for _, p := range []string{"ln/victim", "sub/work.txt", "sub2/f.txt", "sub2/.git", ".git/config", ".", tr.Dir, "../x"} {
		if _, err := r.DiscardFiles(bg, DiscardInfo{Untracked: []string{"keep.txt", p}}); err == nil {
			t.Errorf("DiscardFiles(%q): want an error", p)
		}
	}
	for _, f := range []string{victim, filepath.Join(tr.Dir, "keep.txt"), filepath.Join(tr.Dir, "sub/work.txt"), filepath.Join(tr.Dir, "sub2/f.txt"), filepath.Join(tr.Dir, "sub2/.git")} {
		if !exists(t, f) {
			t.Errorf("%s is gone", f)
		}
	}
}

func TestDiscardInfoRefusesRootAndSkipsNestedRepositories(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("x/y.txt", "y\n")
	for _, p := range []string{".", tr.Dir} {
		if _, err := r.DiscardInfo(bg, []string{p}); err == nil {
			t.Errorf("DiscardInfo(%q): want an error", p)
		}
		if _, err := r.Discard(bg, []string{p}); err == nil {
			t.Errorf("Discard(%q): want an error", p)
		}
	}
	nested := filepath.Join(tr.Dir, "sub")
	tr.Git("init", "-q", nested)
	tr.Write("sub/work.txt", "w\n")
	tr.Write("plain/.git", "gitdir: /nonexistent\n")
	tr.Write("plain/file.txt", "f\n")
	info, err := r.DiscardInfo(bg, []string{"x", "sub", "plain"})
	if !errors.Is(err, ErrNestedRepository) {
		t.Fatalf("info = %+v, err = %v", info, err)
	}
	for _, p := range []string{"sub/work.txt", "plain/file.txt"} {
		if _, err := r.DiscardInfo(bg, []string{p}); !errors.Is(err, ErrNestedRepository) {
			t.Errorf("DiscardInfo(%q) = %v", p, err)
		}
	}
	info, err = r.DiscardInfo(bg, []string{"x"})
	if err != nil || !slices.Equal(info.Untracked, []string{"x/y.txt"}) {
		t.Errorf("info = %+v, %v", info, err)
	}
}

func TestWriteOutputIsCut(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	hook(t, tr, "pre-commit", "echo first-mark\nhead -c 6000000 /dev/zero | tr '\\0' x\necho\necho last-mark\nexit 1")
	out, err := r.Commit(bg, "m")
	if err == nil {
		t.Fatal("no error")
	}
	if len(out) > outputHead+outputTail+len(cutLine)+2 {
		t.Errorf("output has %d bytes", len(out))
	}
	if !strings.HasPrefix(out, "first-mark\n") || !strings.HasSuffix(out, "last-mark") || !strings.Contains(out, "\n"+cutLine+"\n") {
		t.Errorf("output: %.20q ... %q", out, out[max(len(out)-20, 0):])
	}
}

func TestLimitedBuffer(t *testing.T) {
	write := func(b *limitedBuffer, s string) {
		for i := 0; i < len(s); i += 3 {
			b.Write([]byte(s[i:min(i+3, len(s))]))
		}
	}
	short := &limitedBuffer{headMax: 5, tailMax: 5}
	write(short, "0123456789")
	if got := short.String(); got != "0123456789" {
		t.Errorf("exact size: %q", got)
	}
	long := &limitedBuffer{headMax: 5, tailMax: 5}
	write(long, "0123456789abcdefghij")
	if got, want := long.String(), "01234\n"+cutLine+"\nfghij"; got != want {
		t.Errorf("cut: %q, want %q", got, want)
	}
	lines := &limitedBuffer{headMax: 6, tailMax: 4}
	write(lines, "head1\n"+strings.Repeat("middle\n", 50)+"end\n")
	if got, want := lines.String(), "head1\n"+cutLine+"\nend\n"; got != want {
		t.Errorf("cut after a line: %q, want %q", got, want)
	}
	utf := &limitedBuffer{headMax: 4, tailMax: 4}
	write(utf, "abcé"+strings.Repeat("x", 30)+"éfgh")
	if got := utf.String(); !strings.HasPrefix(got, "abc\n") || !strings.HasSuffix(got, "fgh") {
		t.Errorf("rune cut: %q", got)
	}
	many := &limitedBuffer{headMax: 3, tailMax: 4}
	for i := 0; i < 100; i++ {
		many.Write([]byte(strconv.Itoa(i % 10)))
	}
	if got := many.String(); !strings.HasSuffix(got, "6789") || len(many.tail) > 2*many.tailMax {
		t.Errorf("many writes: %q, tail %d bytes", got, len(many.tail))
	}
}

func newPlain(t *testing.T, name string) *testutil.Repo {
	t.Helper()
	tr := testutil.NewRepo(t)
	tr.Write(name+".txt", name)
	tr.Commit("commit in " + name)
	return tr
}

func TestWriteIgnoresThePathspecVariables(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Write("A.txt", "A\n")
	tr.Commit("two")
	tr.Write("a.txt", "a changed\n")
	tr.Write("A.txt", "A changed\n")
	info, err := r.DiscardInfo(bg, []string{"a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_ICASE_PATHSPECS", "1")
	out, err := r.DiscardFiles(bg, info)
	mustOK(t, out, err)
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "A.txt")); string(b) != "A changed\n" {
		t.Errorf("A.txt = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "a.txt")); string(b) != "a\n" {
		t.Errorf("a.txt = %q", b)
	}
}

func TestWriteIgnoresLiteralPathspecsVariable(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "a\n")
	t.Setenv("GIT_LITERAL_PATHSPECS", "1")
	out, err := r.Stage(bg, []string{"a.txt"})
	mustOK(t, out, err)
	if got := tr.Git("diff", "--cached", "--name-only"); got != "a.txt" {
		t.Errorf("staged = %q", got)
	}
}

func TestPushInfoWithoutUpstreamOrOnDetachedHead(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Git("config", "push.default", "current")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if target, ok := info.Target(); !ok || info.HasUpstream || target.RemoteRef != "refs/heads/main" {
		t.Errorf("without upstream: %+v", info)
	}
	f.tr.Git("checkout", "-q", "--detach")
	info, err = f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := info.Target(); ok || !info.Detached {
		t.Errorf("detached: %+v", info)
	}
}

func TestPushState(t *testing.T) {
	check := func(t *testing.T, f *remoteFixture, limit int, wantUpstream bool, want ...string) {
		t.Helper()
		set, upstream, err := f.r.PushState(bg, "", limit)
		if err != nil {
			t.Fatal(err)
		}
		if upstream != wantUpstream || len(set) != len(want) {
			t.Fatalf("upstream %v, set %v; want upstream %v and %d commits", upstream, set, wantUpstream, len(want))
		}
		for _, h := range want {
			if !set[h] {
				t.Errorf("set %v lacks %s", set, h)
			}
		}
	}
	head := func(f *remoteFixture) string { return f.tr.Git("rev-parse", "HEAD") }

	t.Run("no upstream", func(t *testing.T) {
		f := newRemoteFixture(t)
		check(t, f, 10, false)
	})
	t.Run("detached head", func(t *testing.T) {
		f := newRemoteFixture(t)
		f.tr.Git("push", "-q", "-u", "origin", "main")
		f.tr.Git("checkout", "-q", "--detach")
		check(t, f, 10, false)
	})
	t.Run("each commit pushed", func(t *testing.T) {
		f := newRemoteFixture(t)
		f.tr.Git("push", "-q", "-u", "origin", "main")
		check(t, f, 10, true)
	})
	t.Run("upstream behind by two commits", func(t *testing.T) {
		f := newRemoteFixture(t)
		f.tr.Git("push", "-q", "-u", "origin", "main")
		f.tr.Write("a.txt", "a\n")
		c1 := f.tr.Commit("c1")
		f.tr.Write("b.txt", "b\n")
		c2 := f.tr.Commit("c2")
		check(t, f, 10, true, c1, c2)
	})
	t.Run("upstream ref gone", func(t *testing.T) {
		f := newRemoteFixture(t)
		f.tr.Git("push", "-q", "-u", "origin", "main")
		f.tr.Git("--git-dir", f.bare, "branch", "-m", "main", "renamed")
		f.tr.Git("fetch", "-q", "--prune", "origin")
		set, upstream, err := f.r.PushState(bg, "", 0)
		if err != nil || upstream || !set[head(f)] {
			t.Errorf("set %v, upstream %v, err %v", set, upstream, err)
		}
	})
	t.Run("limit below the number of commits", func(t *testing.T) {
		f := newRemoteFixture(t)
		f.tr.Git("push", "-q", "-u", "origin", "main")
		f.tr.Write("a.txt", "a\n")
		f.tr.Commit("c1")
		f.tr.Write("b.txt", "b\n")
		c2 := f.tr.Commit("c2")
		check(t, f, 1, true, c2)
	})
	t.Run("older head hash", func(t *testing.T) {
		f := newRemoteFixture(t)
		f.tr.Git("push", "-q", "-u", "origin", "main")
		f.tr.Write("a.txt", "a\n")
		c1 := f.tr.Commit("c1")
		f.tr.Write("b.txt", "b\n")
		f.tr.Commit("c2")
		set, upstream, err := f.r.PushState(bg, c1, 10)
		if err != nil || !upstream || len(set) != 1 || !set[c1] {
			t.Errorf("set %v, upstream %v, err %v; want only %s", set, upstream, err, c1)
		}
	})
}
