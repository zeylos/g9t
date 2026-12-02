package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func addRemote(t *testing.T, tr *testutil.Repo, name string) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "r.git")
	tr.Git("init", "-q", "--bare", "-b", "main", bare)
	tr.Git("push", "-q", bare, "main")
	tr.Git("remote", "add", name, bare)
	tr.Git("fetch", "-q", name)
	return bare
}

func remoteNamesOf(tr *testutil.Repo) []string { return lines(tr.Git("remote")) }

func rowOf(t *testing.T, r *Repo, name string) RemoteInfo {
	t.Helper()
	rows, err := r.Remotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Name == name {
			return row
		}
	}
	t.Fatalf("no row %q in %+v", name, rows)
	return RemoteInfo{}
}

func wantFor(t *testing.T, r *Repo, names ...string) []RemoteWant {
	t.Helper()
	var want []RemoteWant
	for _, name := range names {
		want = append(want, RemoteWant{Name: name, State: rowOf(t, r, name).State})
	}
	return want
}

func checkRemotes(t *testing.T, r *Repo, names ...string) []RemoteItem {
	t.Helper()
	items, err := r.RemoteRemoveCheck(bg, wantFor(t, r, names...))
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestRemotesListOrderAndKinds(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "origin")
	addRemote(t, tr, "a.b")
	addRemote(t, tr, "a-b")
	addRemote(t, tr, "team/fork")
	tr.Git("config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*")
	rows, err := r.Remotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, row := range rows {
		names = append(names, row.Name)
	}
	if want := remoteNamesOf(tr); !slices.Equal(names, want) {
		t.Fatalf("names = %v, git remote = %v", names, want)
	}
	if want := []string{"a-b", "a.b", "nourl", "origin", "team/fork"}; !slices.Equal(names, want) {
		t.Fatalf("names = %v", names)
	}
	for _, row := range rows {
		switch row.Name {
		case "nourl":
			if len(row.URLs) != 0 || len(row.PushURLs) != 0 || row.Branches != 0 {
				t.Errorf("nourl = %+v", row)
			}
		default:
			if len(row.URLs) != 1 || len(row.PushURLs) != 0 || row.Branches != 1 || row.State == "" {
				t.Errorf("%s = %+v", row.Name, row)
			}
		}
	}
}

func TestRemotesListNoRemote(t *testing.T) {
	_, r := newWriteRepo(t)
	rows, err := r.Remotes(bg)
	if err != nil || len(rows) != 0 {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
}

func TestRemotesListTwoURLsPushURLAndInsteadOf(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "two")
	tr.Git("config", "--add", "remote.two.url", "https://user:secret@example.invalid/second.git")
	addRemote(t, tr, "pu")
	tr.Git("config", "remote.pu.pushurl", "https://user:secret@example.invalid/push.git")
	tr.Git("config", "url.https://example.invalid/.insteadOf", "EX:")
	tr.Git("remote", "add", "ins", "EX:ins.git")

	two := rowOf(t, r, "two")
	if len(two.URLs) != 2 || two.URLs[1] != "https://example.invalid/second.git" || len(two.PushURLs) != 0 {
		t.Errorf("two = %+v", two)
	}
	pu := rowOf(t, r, "pu")
	if len(pu.URLs) != 1 || !reflect.DeepEqual(pu.PushURLs, []string{"https://example.invalid/push.git"}) {
		t.Errorf("pu = %+v", pu)
	}
	ins := rowOf(t, r, "ins")
	if !reflect.DeepEqual(ins.URLs, []string{"https://example.invalid/ins.git"}) || len(ins.PushURLs) != 0 {
		t.Errorf("ins = %+v", ins)
	}
	tr.Git("config", "url.ssh://example.invalid/.pushInsteadOf", "EX:")
	if ins := rowOf(t, r, "ins"); !reflect.DeepEqual(ins.PushURLs, []string{"ssh://example.invalid/ins.git"}) {
		t.Errorf("ins with pushInsteadOf = %+v", ins)
	}
}

func TestRemotesStateSeesHiddenCredentialAndRefspec(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("remote", "add", "x", "https://user:one@example.invalid/x.git")
	before := rowOf(t, r, "x")
	tr.Git("config", "remote.x.url", "https://user:two@example.invalid/x.git")
	after := rowOf(t, r, "x")
	if !slices.Equal(before.URLs, after.URLs) || before.State == after.State {
		t.Errorf("credential: urls %v %v, state equal %v", before.URLs, after.URLs, before.State == after.State)
	}
	tr.Git("config", "remote.x.fetch", "+refs/heads/main:refs/remotes/x/m")
	if rowOf(t, r, "x").State == after.State {
		t.Error("a new fetch line does not change the state")
	}
	tr.Git("config", "remote.x.pushurl", "https://example.invalid/p.git")
	if rowOf(t, r, "x").State == after.State {
		t.Error("a push URL does not change the state")
	}
	first, second := rowOf(t, r, "x"), rowOf(t, r, "x")
	if first.State != second.State {
		t.Error("two reads in one process give two states")
	}
	if strings.Contains(first.State, "example") || len(first.State) != 64 {
		t.Errorf("state = %q", first.State)
	}
}

func TestRemotesPushURLShowsTwoFileURLsWithAtSign(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("remote", "add", "x", "file:///x@b")
	tr.Git("config", "remote.x.pushurl", "file:///y@b")
	got := rowOf(t, r, "x")
	if !slices.Equal(got.URLs, []string{"file:///x@b"}) || !slices.Equal(got.PushURLs, []string{"file:///y@b"}) {
		t.Errorf("urls %v, push urls %v", got.URLs, got.PushURLs)
	}
}

func TestRemotesListProcessCount(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "a")
	addRemote(t, tr, "b")
	addRemote(t, tr, "c")
	count := 0
	real := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		count++
		return real(ctx, dir, args)
	}
	if _, err := r.Remotes(bg); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Errorf("processes = %d, want 3", count)
	}
	tr.Git("config", "--add", "remote.b.url", "/nowhere/second.git")
	count = 0
	if _, err := r.Remotes(bg); err != nil {
		t.Fatal(err)
	}
	if count != 4 {
		t.Errorf("processes with one multi-URL remote = %d, want 4", count)
	}
}

func TestRemoteBranchesOwnerRule(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "origin")
	tr.Git("branch", "other")
	tr.Git("push", "-q", "origin", "other")
	tr.Git("fetch", "-q", "origin")
	tr.Git("remote", "set-head", "origin", "main")
	tr.Git("update-ref", "refs/remotes/nobody/branch", "HEAD")
	got, err := r.RemoteBranches(bg, "origin")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"refs/remotes/origin/main", "refs/remotes/origin/other"}
	if !slices.Equal(got, want) {
		t.Errorf("default refspec: %v", got)
	}
	if n := rowOf(t, r, "origin").Branches; n != len(got) {
		t.Errorf("count %d, set %d", n, len(got))
	}
	refs, err := r.RemoteBranches(bg, "missing")
	if err != nil || len(refs) != 0 {
		t.Errorf("missing remote owns %v, err %v", refs, err)
	}
}

func TestRemoteBranchesNonDefaultRefspec(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "x")
	tr.Git("branch", "feat/a")
	tr.Git("branch", "feat/b")
	tr.Git("branch", "other")
	tr.Git("push", "-q", "x", "feat/a", "feat/b", "other")
	tr.Git("config", "--unset-all", "remote.x.fetch")
	tr.Git("config", "--add", "remote.x.fetch", "+refs/heads/feat/*:refs/remotes/x/f/*")
	tr.Git("config", "--add", "remote.x.fetch", "+refs/heads/main:refs/remotes/x/m")
	tr.Git("config", "--add", "remote.x.fetch", "^refs/heads/feat/b")
	tr.Git("update-ref", "refs/remotes/x/f/b", "HEAD")
	tr.Git("fetch", "-q", "x")
	got, err := r.RemoteBranches(bg, "x")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"refs/remotes/x/f/a", "refs/remotes/x/m"}; !slices.Equal(got, want) {
		t.Errorf("owned = %v, want %v", got, want)
	}
	if n := rowOf(t, r, "x").Branches; n != 2 {
		t.Errorf("count = %d", n)
	}
}

func TestRemoteBranchesOwnerRuleAgainstGit(t *testing.T) {
	cases := []struct {
		name  string
		setup func(g func(...string) string)
	}{
		{"default refspec", func(g func(...string) string) {
			g("branch", "other")
			g("push", "-q", "x", "other")
			g("fetch", "-q", "x")
		}},
		{"custom refspec", func(g func(...string) string) {
			g("config", "--unset-all", "remote.x.fetch")
			g("config", "--add", "remote.x.fetch", "+refs/heads/main:refs/remotes/x/m")
			g("config", "--add", "remote.x.fetch", "+refs/tags/*:refs/remotes/x/t/*")
			g("update-ref", "refs/remotes/x/m", "HEAD")
			g("update-ref", "refs/remotes/x/t/v1", "HEAD")
			g("update-ref", "refs/remotes/x/stray", "HEAD")
		}},
		{"negative refspec", func(g func(...string) string) {
			g("config", "--add", "remote.x.fetch", "^refs/heads/skip")
			g("update-ref", "refs/remotes/x/skip", "HEAD")
		}},
		{"two sources give one ref, the first is excluded", func(g func(...string) string) {
			g("config", "--unset-all", "remote.x.fetch")
			g("config", "--add", "remote.x.fetch", "+refs/heads/skip:refs/remotes/x/m")
			g("config", "--add", "remote.x.fetch", "+refs/heads/main:refs/remotes/x/m")
			g("config", "--add", "remote.x.fetch", "^refs/heads/skip")
			g("update-ref", "refs/remotes/x/m", "HEAD")
		}},
		{"two sources give one ref, the second is excluded", func(g func(...string) string) {
			g("config", "--unset-all", "remote.x.fetch")
			g("config", "--add", "remote.x.fetch", "+refs/heads/main:refs/remotes/x/m")
			g("config", "--add", "remote.x.fetch", "+refs/heads/skip:refs/remotes/x/m")
			g("config", "--add", "remote.x.fetch", "^refs/heads/skip")
			g("update-ref", "refs/remotes/x/m", "HEAD")
		}},
		{"two sources give one ref", func(g func(...string) string) {
			g("config", "--unset-all", "remote.x.fetch")
			g("config", "--add", "remote.x.fetch", "+refs/heads/main:refs/remotes/x/m")
			g("config", "--add", "remote.x.fetch", "+refs/heads/other:refs/remotes/x/m")
			g("update-ref", "refs/remotes/x/m", "HEAD")
		}},
		{"a second remote gives the same ref", func(g func(...string) string) {
			g("config", "remote.x/fork.url", "/nowhere/fork.git")
			g("config", "remote.x/fork.fetch", "+refs/heads/*:refs/remotes/x/fork/*")
			g("update-ref", "refs/remotes/x/fork/main", "HEAD")
		}},
		{"a second remote gives the ref with an excluded source", func(g func(...string) string) {
			g("config", "remote.y.url", "/nowhere/y.git")
			g("config", "remote.y.fetch", "+refs/heads/*:refs/remotes/x/*")
			g("config", "--add", "remote.y.fetch", "^refs/heads/main")
		}},
		{"a branch named feat/HEAD", func(g func(...string) string) {
			g("update-ref", "refs/remotes/x/feat/HEAD", "HEAD")
		}},
		{"a HEAD that is not symbolic", func(g func(...string) string) {
			g("update-ref", "refs/remotes/x/HEAD", "HEAD")
		}},
		{"a symbolic HEAD", func(g func(...string) string) {
			g("remote", "set-head", "x", "main")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			addRemote(t, tr, "x")
			c.setup(tr.Git)
			owned, err := r.RemoteBranches(bg, "x")
			if err != nil {
				t.Fatal(err)
			}
			if n := rowOf(t, r, "x").Branches; n != len(owned) {
				t.Errorf("count %d, set %v", n, owned)
			}
			symbolic := lines(tr.Git("for-each-ref", "--format=%(if)%(symref)%(then)%(refname)%(end)", "refs/remotes"))
			before := lines(tr.Git("for-each-ref", "--format=%(refname)", "refs/remotes"))
			tr.Git("remote", "remove", "--end-of-options", "x")
			after := lines(tr.Git("for-each-ref", "--format=%(refname)", "refs/remotes"))
			var removed []string
			for _, ref := range before {
				if !slices.Contains(after, ref) && !slices.Contains(symbolic, ref) {
					removed = append(removed, ref)
				}
			}
			slices.Sort(removed)
			sorted := slices.Sorted(slices.Values(owned))
			if !slices.Equal(sorted, removed) {
				t.Errorf("owned %v, git removed %v", sorted, removed)
			}
		})
	}
}

func TestRemoteRemoveCheckItems(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "origin")
	addRemote(t, tr, "team/fork")
	tr.Git("branch", "feat", "origin/main")
	tr.Git("branch", "--set-upstream-to=origin/main", "feat")
	tr.Git("branch", "--set-upstream-to=origin/main", "main")
	tr.Git("config", "branch.ghost.remote", "origin")
	before := tr.Git("config", "--list")
	items := checkRemotes(t, r, "origin", "team/fork")
	if len(items) != 2 || items[0].Name != "origin" || items[1].Name != "team/fork" {
		t.Fatalf("items = %+v", items)
	}
	if !slices.Equal(items[0].LocalBranches, []string{"feat", "main"}) || items[0].Branches != 1 || len(items[0].URLs) != 1 || items[0].State == "" {
		t.Errorf("origin = %+v", items[0])
	}
	if len(items[1].LocalBranches) != 0 {
		t.Errorf("team/fork = %+v", items[1])
	}
	if tr.Git("config", "--list") != before || !slices.Equal(remoteNamesOf(tr), []string{"origin", "team/fork"}) {
		t.Error("the check changed the repository")
	}
}

func TestRemoteRemoveCheckRefusals(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "origin")
	good := wantFor(t, r, "origin")
	var bad *BadRemoteNameError
	cases := []struct {
		name string
		want []RemoteWant
		test func(error) bool
	}{
		{"empty", nil, func(e error) bool { return errors.Is(e, ErrNothingToRemove) }},
		{"invalid", []RemoteWant{{Name: "-x"}}, func(e error) bool { return errors.As(e, &bad) && bad.Name == "-x" }},
		{"colon", []RemoteWant{{Name: "a:b"}}, func(e error) bool { return errors.As(e, &bad) }},
		{"duplicate", append(slices.Clone(good), good...), func(e error) bool { return errors.Is(e, ErrRemoveDuplicate) }},
		{"gone", []RemoteWant{{Name: "other", State: "x"}}, func(e error) bool { return e == ErrRemotesChanged }},
		{"state", []RemoteWant{{Name: "origin", State: "x"}}, func(e error) bool { return e == ErrRemotesChanged }},
	}
	for _, c := range cases {
		items, err := r.RemoteRemoveCheck(bg, c.want)
		if err == nil || items != nil || !c.test(err) {
			t.Errorf("%s: items %v, err %v", c.name, items, err)
		}
	}
	if ErrRemotesChanged.Error() != "The remotes changed. Try again." {
		t.Error("text of ErrRemotesChanged")
	}
	texts := map[error]string{
		&BadRemoteNameError{Name: "-x"}:      `The remote name "-x" is not valid. g9t does not remove it.`,
		ErrNothingToRemove:                   "Nothing is selected. g9t removes nothing.",
		ErrRemoveDuplicate:                   "The same remote is selected two times. g9t removes nothing.",
		&RemoteOutsideConfigError{Name: "g"}: "A part of the remote g is not in the configuration file of the repository. g9t does not remove it.",
	}
	for err, want := range texts {
		if err.Error() != want {
			t.Errorf("text = %q, want %q", err.Error(), want)
		}
	}
}

func TestRemoteRemoveRunRemovesAndReports(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "origin")
	addRemote(t, tr, "keep")
	addRemote(t, tr, "team/fork")
	tr.Git("branch", "--set-upstream-to=origin/main", "main")
	items := checkRemotes(t, r, "team/fork", "origin")
	done, _, err := r.RemoteRemoveRun(bg, items)
	if err != nil || len(done) != 2 || done[0].Name != "team/fork" || done[1].Name != "origin" {
		t.Fatalf("done = %+v, err = %v", done, err)
	}
	if got := remoteNamesOf(tr); !slices.Equal(got, []string{"keep"}) {
		t.Errorf("remotes = %v", got)
	}
	if refs := tr.Git("for-each-ref", "--format=%(refname)", "refs/remotes/origin", "refs/remotes/team", "refs/remotes/keep/main"); refs != "refs/remotes/keep/main" {
		t.Errorf("refs = %q", refs)
	}
	if _, err := tr.GitErr("config", "branch.main.remote"); err == nil {
		t.Error("branch.main.remote stays")
	}
}

func TestRemoteRemoveRunRefusesAChangeAfterCheck(t *testing.T) {
	changes := map[string]func(tr *testutil.Repo){
		"url changed": func(tr *testutil.Repo) {
			tr.Git("config", "remote.two.url", "/elsewhere.git")
		},
		"hidden credential changed": func(tr *testutil.Repo) {
			tr.Git("config", "remote.one.url", "https://u:p@example.invalid/x.git")
		},
		"fetch line changed": func(tr *testutil.Repo) {
			tr.Git("config", "--add", "remote.two.fetch", "+refs/tags/*:refs/remotes/two/tags/*")
		},
		"remote removed": func(tr *testutil.Repo) {
			tr.Git("remote", "remove", "two")
		},
		"remote branch arrived": func(tr *testutil.Repo) {
			tr.Git("update-ref", "refs/remotes/two/new", "HEAD")
		},
		"local branch follows the remote": func(tr *testutil.Repo) {
			tr.Git("branch", "--set-upstream-to=two/main", "main")
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Git("remote", "add", "one", "https://example.invalid/x.git")
			addRemote(t, tr, "two")
			items := checkRemotes(t, r, "one", "two")
			change(tr)
			before := remoteNamesOf(tr)
			done, _, err := r.RemoteRemoveRun(bg, items)
			if err != ErrRemotesChanged || len(done) != 0 {
				t.Fatalf("done = %+v, err = %v", done, err)
			}
			if got := remoteNamesOf(tr); !slices.Equal(got, before) {
				t.Errorf("remotes = %v, before %v", got, before)
			}
		})
	}
}

func TestRemoteRemoveRunStopBetweenTwoRemoves(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "first")
	addRemote(t, tr, "second")
	items := checkRemotes(t, r, "first", "second")
	ctx := &cancelAfterPush{Context: context.Background(), gone: func() bool { return !slices.Contains(remoteNamesOf(tr), "first") }}
	done, _, err := r.RemoteRemoveRun(ctx, items)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if len(done) != 1 || done[0].Name != "first" {
		t.Errorf("done = %+v", done)
	}
	if got := remoteNamesOf(tr); !slices.Equal(got, []string{"second"}) {
		t.Errorf("remotes = %v", got)
	}
}

func TestRemoteRemoveRunStopBeforeTheFirstRemove(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "first")
	items := checkRemotes(t, r, "first")
	ctx, cancel := context.WithCancel(bg)
	cancel()
	done, _, err := r.RemoteRemoveRun(ctx, items)
	if !errors.Is(err, context.Canceled) || len(done) != 0 || !slices.Equal(remoteNamesOf(tr), []string{"first"}) {
		t.Errorf("done = %+v, err = %v", done, err)
	}
}

func TestRemoteRemoveRunFailureReportsWhatIsRemoved(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "first")
	addRemote(t, tr, "second")
	items := checkRemotes(t, r, "first", "second")
	done, _, err := r.RemoteRemoveRun(&lockAfterRemove{Context: bg, tr: tr}, items)
	var failed *RemoteRemoveError
	if !errors.As(err, &failed) || failed.Name != "second" || errors.Is(err, ErrRemotesChanged) {
		t.Fatalf("err = %v", err)
	}
	if len(done) != 1 || done[0].Name != "first" {
		t.Errorf("done = %+v", done)
	}
	if !slices.Equal(remoteNamesOf(tr), []string{"second"}) {
		t.Errorf("remotes = %v", remoteNamesOf(tr))
	}
	if refs := tr.Git("for-each-ref", "--format=%(refname)", "refs/remotes"); refs != "" {
		t.Errorf("git keeps the refs %q after the failed remove", refs)
	}
}

func TestRemoteRemoveRunFailureAfterRefsAndUpstreamAreGone(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "x")
	tr.Git("pack-refs", "--all")
	tr.Git("branch", "--set-upstream-to=x/main", "main")
	items := checkRemotes(t, r, "x")
	lock := filepath.Join(tr.Dir, ".git", "packed-refs.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	done, _, err := r.RemoteRemoveRun(bg, items)
	var failed *RemoteRemoveError
	if !errors.As(err, &failed) || failed.Name != "x" || len(done) != 0 {
		t.Fatalf("done = %+v, err = %v", done, err)
	}
	if !slices.Equal(remoteNamesOf(tr), []string{"x"}) {
		t.Errorf("remotes = %v", remoteNamesOf(tr))
	}
	if _, err := tr.GitErr("config", "branch.main.remote"); err == nil {
		t.Error("the upstream setting stays after the failed remove")
	}
	if refs := tr.Git("for-each-ref", "--format=%(refname)", "refs/remotes/x/main"); refs == "" {
		t.Error("the packed-refs lock must keep the remote branch")
	}
}

func TestRemoteRemoveRunChangeAfterSomeRemoves(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "first")
	addRemote(t, tr, "second")
	items := checkRemotes(t, r, "first", "second")
	ctx := &changeAfterFirst{Context: bg, tr: tr}
	done, _, err := r.RemoteRemoveRun(ctx, items)
	if !errors.Is(err, ErrRemotesChanged) {
		t.Fatalf("err = %v", err)
	}
	if len(done) != 1 || done[0].Name != "first" {
		t.Errorf("done = %+v", done)
	}
	if !slices.Equal(remoteNamesOf(tr), []string{"second"}) {
		t.Errorf("remotes = %v", remoteNamesOf(tr))
	}
}

type changeAfterFirst struct {
	context.Context
	tr      *testutil.Repo
	changed bool
}

func (c *changeAfterFirst) Err() error {
	if !c.changed && !slices.Contains(remoteNamesOf(c.tr), "first") {
		c.changed = true
		c.tr.Git("config", "remote.second.url", "https://u:new@example.invalid/s.git")
	}
	return nil
}

func TestRemoteRemoveRunRemoteBackAfterExitZero(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "first")
	addRemote(t, tr, "second")
	items := checkRemotes(t, r, "first", "second")
	real := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		if args[len(args)-1] == "remote" && !slices.Contains(remoteNamesOf(tr), "second") {
			tr.Git("remote", "add", "second", "/nowhere/second.git")
		}
		return real(ctx, dir, args)
	}
	done, _, err := r.RemoteRemoveRun(bg, items)
	var failed *RemoteRemoveError
	if !errors.As(err, &failed) || failed.Name != "second" || !errors.Is(err, ErrRemoteStillThere) {
		t.Fatalf("err = %v", err)
	}
	if len(done) != 1 || done[0].Name != "first" {
		t.Errorf("done = %+v", done)
	}
}

// lockAfterRemove locks the configuration file when the first remote is gone, so that the second remove fails.
type lockAfterRemove struct {
	context.Context
	tr     *testutil.Repo
	locked bool
}

func (c *lockAfterRemove) Err() error {
	if !c.locked && !slices.Contains(remoteNamesOf(c.tr), "first") {
		c.locked = true
		if err := os.WriteFile(filepath.Join(c.tr.Dir, ".git", "config.lock"), nil, 0o644); err != nil {
			panic(err)
		}
	}
	return nil
}

func TestFetchRemotes(t *testing.T) {
	tr, r := newWriteRepo(t)
	bareA := addRemote(t, tr, "a")
	bareB := addRemote(t, tr, "b")
	addRemote(t, tr, "c")
	tr.Git("branch", "gone")
	tr.Git("push", "-q", "a", "gone")
	tr.Git("fetch", "-q", "a")
	tr.Git("--git-dir", bareA, "update-ref", "-d", "refs/heads/gone")
	tr.Git("--git-dir", bareA, "update-ref", "refs/heads/newa", "main")
	tr.Git("--git-dir", bareB, "update-ref", "refs/heads/newb", "main")
	if _, err := r.FetchRemotes(bg, "a"); err != nil {
		t.Fatal(err)
	}
	has := func(ref string) bool { _, err := tr.GitErr("rev-parse", "--verify", "-q", ref); return err == nil }
	if !has("refs/remotes/a/newa") || has("refs/remotes/b/newb") {
		t.Error("one name must fetch only that remote")
	}
	if !has("refs/remotes/a/gone") {
		t.Error("the fetch pruned")
	}
	if _, err := r.FetchRemotes(bg, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if !has("refs/remotes/b/newb") {
		t.Error("--multiple did not fetch b")
	}
}

func TestFetchRemotesRefusals(t *testing.T) {
	_, r := newWriteRepo(t)
	if out, err := r.FetchRemotes(bg); !errors.Is(err, ErrNoRemoteSelected) || out != "" {
		t.Errorf("empty: out %q, err %v", out, err)
	}
	for _, names := range [][]string{{"-x"}, {"a", "b:c"}, {"a", ""}, {"a b"}} {
		var bad *BadFetchRemoteNameError
		if out, err := r.FetchRemotes(bg, names...); !errors.As(err, &bad) || out != "" {
			t.Errorf("%q: out %q, err %v", names, out, err)
		}
	}
	if got := (&BadFetchRemoteNameError{Name: "-x"}).Error(); got != `The remote name "-x" is not valid. g9t does not fetch it.` {
		t.Errorf("text = %q", got)
	}
	if got := ErrNoRemoteSelected.Error(); got != "No remote is selected. g9t fetches nothing." {
		t.Errorf("text = %q", got)
	}
}

func TestFetchRemotesNameThatIsNotARemoteFetchesNothing(t *testing.T) {
	tr, r := newWriteRepo(t)
	bare := addRemote(t, tr, "a")
	tr.Git("remote", "remove", "a")
	if err := os.Symlink(bare, filepath.Join(tr.Dir, "a")); err != nil {
		t.Fatal(err)
	}
	fetchHead := filepath.Join(tr.Dir, ".git", "FETCH_HEAD")
	before, _ := os.ReadFile(fetchHead)
	if out, err := r.FetchRemotes(bg, "a"); err == nil {
		t.Errorf("out %q: a name that is not a remote must fail", out)
	}
	if after, _ := os.ReadFile(fetchHead); string(after) != string(before) {
		t.Error("git fetched from the directory with the name")
	}
}

func TestFetchRemotesBadNameAmongGoodNamesFetchesNothing(t *testing.T) {
	tr, r := newWriteRepo(t)
	bareA := addRemote(t, tr, "a")
	bareB := addRemote(t, tr, "b")
	tr.Git("--git-dir", bareA, "update-ref", "refs/heads/newa", "main")
	tr.Git("--git-dir", bareB, "update-ref", "refs/heads/newb", "main")
	for _, names := range [][]string{{"a", "nonexistent", "b"}, {"a", "-x", "b"}} {
		if _, err := r.FetchRemotes(bg, names...); err == nil {
			t.Errorf("%q: no error", names)
		}
	}
	if refs := tr.Git("for-each-ref", "--format=%(refname)", "refs/remotes/a/newa", "refs/remotes/b/newb"); refs != "" {
		t.Errorf("fetched %q", refs)
	}
}

func TestFetchRemotesSendsANameOneTime(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "a")
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	if _, err := r.FetchRemotes(bg, "a", "a"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "--end-of-options a"); n != 1 {
		t.Errorf("the name is in %d commands:\n%s", n, data)
	}
}

func countProcesses(r *Repo) *int {
	count := new(int)
	real := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		*count++
		return real(ctx, dir, args)
	}
	return count
}

func TestRemoteRemoveCheckGivesTheOwnedRefsWithOneSnapshot(t *testing.T) {
	tr, r := newWriteRepo(t)
	for _, name := range []string{"a", "b", "c"} {
		addRemote(t, tr, name)
	}
	wantOne, wantThree := wantFor(t, r, "a"), wantFor(t, r, "a", "b", "c")
	count := countProcesses(r)
	one, err := r.RemoteRemoveCheck(bg, wantOne)
	if err != nil {
		t.Fatal(err)
	}
	oneCount := *count
	*count = 0
	three, err := r.RemoteRemoveCheck(bg, wantThree)
	if err != nil {
		t.Fatal(err)
	}
	if *count != oneCount {
		t.Errorf("processes = %d for 3 remotes, %d for 1", *count, oneCount)
	}
	for _, it := range append(one, three...) {
		want, err := r.RemoteBranches(bg, it.Name)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(it.Owned, want) || len(it.Owned) != it.Branches || len(want) != 1 {
			t.Errorf("%s: owned %v, RemoteBranches %v, count %d", it.Name, it.Owned, want, it.Branches)
		}
	}
}

func TestRemoteRemoveRunComparesTheSetOfRefs(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "a")
	items := checkRemotes(t, r, "a")
	head := tr.Git("rev-parse", "HEAD")
	tr.Git("update-ref", "-d", "refs/remotes/a/main")
	tr.Git("update-ref", "refs/remotes/a/other", head)
	done, _, err := r.RemoteRemoveRun(bg, items)
	if !errors.Is(err, ErrRemotesChanged) || len(done) != 0 {
		t.Errorf("done %v, err %v: the count is equal but the refs differ", done, err)
	}
	if !slices.Equal(remoteNamesOf(tr), []string{"a"}) {
		t.Errorf("remotes = %v", remoteNamesOf(tr))
	}
}

func TestGitConfigVariableDoesNotHideARemoteOutsideTheRepositoryFile(t *testing.T) {
	tr, r := newWriteRepo(t)
	extra := filepath.Join(tr.Dir, ".git", "extra.cfg")
	if err := os.WriteFile(extra, []byte("[remote \"inc\"]\n\turl = https://example.invalid/i.git\n\tfetch = +refs/heads/*:refs/remotes/inc/*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr.Git("config", "include.path", "extra.cfg")
	empty := filepath.Join(t.TempDir(), "empty.cfg")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG", empty)
	want := []RemoteWant{{Name: "inc", State: rowOf(t, r, "inc").State}}
	var outside *RemoteOutsideConfigError
	if _, err := r.RemoteRemoveCheck(bg, want); !errors.As(err, &outside) {
		t.Errorf("err = %v, want RemoteOutsideConfigError", err)
	}
}

func TestRemoteRemoveRunListErrorGivesTheTriedNames(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "first")
	addRemote(t, tr, "second")
	items := checkRemotes(t, r, "first", "second")
	real := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		if len(remoteNamesOf(tr)) == 0 && args[len(args)-1] == "remote" {
			return execResult{ExitCode: 128, Stderr: []byte("fatal: broken")}, nil
		}
		return real(ctx, dir, args)
	}
	done, _, err := r.RemoteRemoveRun(bg, items)
	var list *RemoteListError
	if !errors.As(err, &list) || len(done) != 0 {
		t.Fatalf("done %v, err %v", done, err)
	}
	if !slices.Equal(list.Tried, []string{"first", "second"}) || list.Run != nil || !strings.Contains(err.Error(), "fatal: broken") {
		t.Errorf("list error %+v, text %q", list, err.Error())
	}
	if len(remoteNamesOf(tr)) != 0 {
		t.Errorf("remotes = %v", remoteNamesOf(tr))
	}
}

func TestRemotesPushURLIsEmptyWhenOnlyTheCredentialDiffers(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Git("remote", "add", "x", "https://user:one@example.invalid/x.git")
	tr.Git("remote", "set-url", "--push", "x", "https://user:two@example.invalid/x.git")
	if row := rowOf(t, r, "x"); len(row.PushURLs) != 0 || row.URLs[0] != "https://example.invalid/x.git" {
		t.Errorf("row %+v", row)
	}
	tr.Git("remote", "set-url", "--push", "x", "https://example.invalid/other.git")
	if row := rowOf(t, r, "x"); len(row.PushURLs) != 1 {
		t.Errorf("row %+v", row)
	}
}

func TestRemoteRemoveRunStopAfterTheReadAndBeforeTheRemoveIsNoFailureOfAnyRemote(t *testing.T) {
	tr, r := newWriteRepo(t)
	addRemote(t, tr, "first")
	addRemote(t, tr, "second")
	items := checkRemotes(t, r, "first", "second")
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	real := r.exec
	r.exec = func(c context.Context, dir string, args []string) (execResult, error) {
		res, err := real(c, dir, args)
		if slices.Contains(args, "--get-regexp") && !slices.Contains(remoteNamesOf(tr), "first") {
			cancel()
		}
		return res, err
	}
	done, _, err := r.RemoteRemoveRun(ctx, items)
	var failed *RemoteRemoveError
	if !errors.Is(err, context.Canceled) || errors.As(err, &failed) {
		t.Fatalf("err = %v, want a stop with no RemoteRemoveError", err)
	}
	if len(done) != 1 || done[0].Name != "first" {
		t.Errorf("done = %+v", done)
	}
	if !slices.Equal(remoteNamesOf(tr), []string{"second"}) {
		t.Errorf("remotes = %v", remoteNamesOf(tr))
	}
}
