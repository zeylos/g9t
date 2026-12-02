package git

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func (f *remoteFixture) target(t *testing.T) PushTarget {
	t.Helper()
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	target, ok := info.Target()
	if !ok {
		t.Fatalf("no push target: %+v", info)
	}
	return target
}

func (f *remoteFixture) addFork(t *testing.T) string {
	t.Helper()
	fork := filepath.Join(t.TempDir(), "fork.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", fork)
	f.tr.Git("remote", "add", "fork", fork)
	return fork
}

func (f *remoteFixture) has(t *testing.T, bare, ref string) bool {
	t.Helper()
	_, err := f.tr.GitErr("--git-dir", bare, "rev-parse", "--verify", "-q", ref)
	return err == nil
}

// featureFromOriginMain makes the branch feature with the upstream origin/main and one commit.
func featureFromOriginMain(t *testing.T) *remoteFixture {
	t.Helper()
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("checkout", "-q", "-b", "feature", "origin/main")
	f.tr.Write("f.txt", "wip\n")
	f.tr.Commit("wip")
	return f
}

func TestPushFeatureFromOriginMainIsRefused(t *testing.T) {
	f := featureFromOriginMain(t)
	mainBefore := pushed(f, "main")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasUpstream || info.Upstream != "origin/main" {
		t.Errorf("info = %+v", info)
	}
	if _, ok := info.Target(); ok || info.PushRemote != "" || info.PushRef != "" {
		t.Errorf("a push target exists: %+v", info)
	}
	want := "The upstream of feature has a different name (origin/main). git does not push there with push.default=simple."
	if info.PushProblem != want {
		t.Errorf("problem = %q", info.PushProblem)
	}
	_, gitErr := f.tr.GitErr("push", "--dry-run")
	if gitErr == nil {
		t.Error("plain git push must refuse")
	}
	if got := pushed(f, "main"); got != mainBefore {
		t.Error("remote main moved")
	}
}

func TestPushFeatureFromOriginMainWithPushDefaultUpstream(t *testing.T) {
	f := featureFromOriginMain(t)
	f.tr.Git("config", "push.default", "upstream")
	f.tr.Git("checkout", "-q", "main")
	f.tr.Git("checkout", "-q", "feature")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.PushRemote != "origin" || info.PushRef != "refs/heads/main" || info.PushTracking != "refs/remotes/origin/main" || info.PushDisplay != "origin/main" || info.PushProblem != "" {
		t.Errorf("info = %+v", info)
	}
	out, err := f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if got, want := pushed(f, "main"), f.tr.Git("rev-parse", "feature"); got != want {
		t.Errorf("remote main = %s, want %s", got, want)
	}
}

func TestPushFeatureFromOriginMainWithPushDefaultCurrent(t *testing.T) {
	f := featureFromOriginMain(t)
	f.tr.Git("config", "push.default", "current")
	mainBefore := pushed(f, "main")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.PushRemote != "origin" || info.PushRef != "refs/heads/feature" || info.PushTracking != "" || info.PushDisplay != "origin/feature" {
		t.Errorf("info = %+v", info)
	}
	out, err := f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if got, want := pushed(f, "feature"), f.tr.Git("rev-parse", "feature"); got != want {
		t.Errorf("remote feature = %s, want %s", got, want)
	}
	if got := pushed(f, "main"); got != mainBefore {
		t.Error("remote main moved")
	}
}

func TestPushTriangularWithPushDefault(t *testing.T) {
	f := newRemoteFixture(t)
	fork := f.addFork(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("config", "remote.pushDefault", "fork")
	f.tr.Write("m.txt", "2\n")
	c2 := f.tr.Commit("m2")
	originBefore := pushed(f, "main")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.Remote != "origin" || info.Upstream != "origin/main" || info.PushRemote != "fork" || info.PushRef != "refs/heads/main" || info.PushDisplay != "fork/main" || info.PushProblem != "" {
		t.Errorf("info = %+v", info)
	}
	out, err := f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if got := f.tr.Git("--git-dir", fork, "rev-parse", "main"); got != c2 {
		t.Errorf("fork main = %s, want %s", got, c2)
	}
	if got := pushed(f, "main"); got != originBefore {
		t.Error("origin main moved")
	}
}

func TestPushTriangularWithPushRemote(t *testing.T) {
	f := newRemoteFixture(t)
	fork := f.addFork(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("config", "remote.pushDefault", "origin")
	f.tr.Git("config", "branch.main.pushRemote", "fork")
	f.tr.Write("m.txt", "2\n")
	c2 := f.tr.Commit("m2")
	if got := f.target(t); got.Remote != "fork" {
		t.Errorf("target = %+v", got)
	}
	out, err := f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if got := f.tr.Git("--git-dir", fork, "rev-parse", "main"); got != c2 {
		t.Errorf("fork main = %s, want %s", got, c2)
	}
	if got := pushed(f, "main"); got == c2 {
		t.Error("origin main moved")
	}
}

func TestPushTriangularForcePushUsesTheForkLease(t *testing.T) {
	f := newRemoteFixture(t)
	fork := f.addFork(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("config", "remote.pushDefault", "fork")
	f.tr.Git("push", "-q", "fork", "main")
	amend(t, f.tr)
	out, err := f.r.ForcePush(bg, f.target(t))
	mustOK(t, out, err)
	if got, want := f.tr.Git("--git-dir", fork, "rev-parse", "main"), f.tr.Git("rev-parse", "main"); got != want {
		t.Errorf("fork main = %s, want %s", got, want)
	}
}

func TestPushTriangularWithPushDefaultCurrentAndNoUpstream(t *testing.T) {
	f := newRemoteFixture(t)
	fork := f.addFork(t)
	f.tr.Write("m.txt", "1\n")
	c1 := f.tr.Commit("m1")
	f.tr.Git("config", "remote.pushDefault", "fork")
	f.tr.Git("config", "push.default", "current")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.HasUpstream || info.PushRemote != "fork" || info.PushRef != "refs/heads/main" {
		t.Errorf("info = %+v", info)
	}
	out, err := f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if got := f.tr.Git("--git-dir", fork, "rev-parse", "main"); got != c1 {
		t.Errorf("fork main = %s, want %s", got, c1)
	}
}

func TestPushRemoteNameWithSlash(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Git("remote", "rename", "origin", "team/up")
	f.tr.Write("m.txt", "1\n")
	c1 := f.tr.Commit("m1")
	out, err := f.r.PushSetUpstream(bg, "team/up", "main")
	mustOK(t, out, err)
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.PushRemote != "team/up" || info.PushRef != "refs/heads/main" || info.PushDisplay != "team/up/main" {
		t.Errorf("info = %+v", info)
	}
	f.tr.Write("m.txt", "2\n")
	c2 := f.tr.Commit("m2")
	out, err = f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if got := pushed(f, "main"); got != c2 || got == c1 {
		t.Errorf("remote main = %s", got)
	}
}

func TestPushNothingAndLocalUpstreamGiveAProblem(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("config", "push.default", "nothing")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := info.Target(); ok || !strings.Contains(info.PushProblem, "push.default is nothing") {
		t.Errorf("nothing: %+v", info)
	}
	f.tr.Git("config", "--unset", "push.default")
	f.tr.Git("checkout", "-q", "-b", "local", "main")
	f.tr.Git("branch", "--set-upstream-to=main", "local")
	info, err = f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := info.Target(); ok || info.PushRemote != "" || !strings.Contains(info.PushProblem, "local branch") {
		t.Errorf("local upstream: %+v", info)
	}
	for _, mode := range []string{"simple", "current", "upstream"} {
		f.tr.Git("config", "push.default", mode)
		info, err = f.r.PushInfo(bg)
		if err != nil {
			t.Fatal(err)
		}
		if info.PushRemote != "" || !strings.Contains(info.PushProblem, "local branch") {
			t.Errorf("local upstream with %s: %+v", mode, info)
		}
	}
}

func TestPushRefusesAfterABranchSwitch(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("checkout", "-q", "-b", "other")
	f.tr.Git("push", "-q", "-u", "origin", "other")
	f.tr.Git("checkout", "-q", "main")
	f.tr.Write("m.txt", "2\n")
	f.tr.Commit("m2")
	target := f.target(t)
	f.tr.Git("checkout", "-q", "other")
	f.tr.Write("o.txt", "o\n")
	f.tr.Commit("o1")
	before := pushed(f, "other")
	for name, run := range map[string]func() (string, error){
		"push":  func() (string, error) { return f.r.Push(bg, target) },
		"force": func() (string, error) { return f.r.ForcePush(bg, target) },
	} {
		if out, err := run(); !errors.Is(err, ErrPushTargetChanged) || out != "" {
			t.Errorf("%s: err = %v, out = %q", name, err, out)
		}
	}
	if pushed(f, "other") != before || f.has(t, f.bare, "refs/heads/o1") {
		t.Error("a branch moved")
	}
	if _, err := f.r.PushSetUpstream(bg, "origin", "main"); !errors.Is(err, ErrPushTargetChanged) {
		t.Errorf("set upstream for another branch: %v", err)
	}
	f.tr.Git("checkout", "-q", "--detach")
	if _, err := f.r.Push(bg, target); !errors.Is(err, ErrPushTargetChanged) {
		t.Errorf("push on detached head: %v", err)
	}
}

func TestPushRefusesWhenTheDestinationChanged(t *testing.T) {
	f := newRemoteFixture(t)
	f.addFork(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	target := f.target(t)
	f.tr.Git("config", "remote.pushDefault", "fork")
	f.tr.Write("m.txt", "2\n")
	c2 := f.tr.Commit("m2")
	if out, err := f.r.Push(bg, target); !errors.Is(err, ErrPushTargetChanged) || out != "" {
		t.Errorf("err = %v, out = %q", err, out)
	}
	if pushed(f, "main") == c2 {
		t.Error("origin main moved")
	}
}

func TestPushPullRefspecDoesNotChangeTheDestination(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("push", "-q", "origin", "main:refs/pull/1/head")
	f.tr.Git("config", "--unset-all", "remote.origin.fetch")
	f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/pull/*/head:refs/remotes/origin/pr/*")
	f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	f.tr.Git("fetch", "-q", "origin")
	f.tr.Git("checkout", "-q", "-b", "pr/1", "origin/pr/1")
	f.tr.Write("p.txt", "p\n")
	f.tr.Commit("p1")
	pullBefore := f.tr.Git("--git-dir", f.bare, "rev-parse", "refs/pull/1/head")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := info.Target(); ok || info.PushProblem == "" {
		t.Errorf("info = %+v", info)
	}
	if _, gitErr := f.tr.GitErr("push", "--dry-run"); gitErr == nil {
		t.Error("plain git push must refuse")
	}
	if got := f.tr.Git("--git-dir", f.bare, "rev-parse", "refs/pull/1/head"); got != pullBefore {
		t.Error("the pull ref moved")
	}
}

func TestPushRefspecOfTheRemoteIsRefused(t *testing.T) {
	for _, remote := range []string{"fork", "origin"} {
		f := newRemoteFixture(t)
		f.addFork(t)
		f.tr.Write("m.txt", "1\n")
		f.tr.Commit("m1")
		f.tr.Git("push", "-q", "-u", "origin", "main")
		f.tr.Git("config", "remote.pushDefault", remote)
		f.tr.Git("config", "remote."+remote+".push", "refs/heads/*:refs/for/*")
		info, err := f.r.PushInfo(bg)
		if err != nil {
			t.Fatal(err)
		}
		want := "The remote " + remote + " has a push refspec. g9t does not use it. Push with !push."
		if _, ok := info.Target(); ok || info.PushProblem != want {
			t.Errorf("%s: %+v", remote, info)
		}
	}
}

func TestPushMatchingWithoutRemoteBranchIsRefused(t *testing.T) {
	f := featureFromOriginMain(t)
	f.tr.Git("config", "push.default", "matching")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	want := "The remote origin has no branch feature. With push.default=matching git does not push it."
	if _, ok := info.Target(); ok || info.PushProblem != want {
		t.Errorf("info = %+v", info)
	}
}

func TestForcePushWithoutTrackingRefIsRefused(t *testing.T) {
	f := newRemoteFixture(t)
	f.addFork(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("config", "remote.pushDefault", "fork")
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.PushTracking != "" || info.PushDisplay != "fork/main" {
		t.Fatalf("info = %+v", info)
	}
	amend(t, f.tr)
	var noTracking *NoTrackingError
	out, err := f.r.ForcePush(bg, f.target(t))
	if !errors.As(err, &noTracking) || out != "" || err.Error() != "g9t does not know the state of fork/main. Fetch first." {
		t.Errorf("err = %v, out = %q", err, out)
	}
	if f.has(t, f.tr.Git("config", "remote.fork.url"), "refs/heads/main") {
		t.Error("the fork has main")
	}
}

func TestMapRefspec(t *testing.T) {
	specs := []string{"+refs/pull/*/head:refs/remotes/origin/pr/*", "+refs/heads/*:refs/remotes/origin/*", "refs/tags/v1:refs/rtags/v1", "^refs/heads/x"}
	for _, c := range []struct {
		ref  string
		want string
		ok   bool
	}{
		{"refs/heads/a/b", "refs/remotes/origin/a/b", true},
		{"refs/heads/pr/1", "refs/remotes/origin/pr/1", true},
		{"refs/pull/1/head", "refs/remotes/origin/pr/1", true},
		{"refs/tags/v1", "refs/rtags/v1", true},
		{"refs/notes/a", "", false},
	} {
		got, ok := mapRefspec(specs, c.ref)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %q %v", c.ref, got, ok)
		}
	}
}

func TestOtherSource(t *testing.T) {
	specs := []string{"+refs/pull/*/head:refs/remotes/origin/pr/*", "+refs/heads/*:refs/remotes/origin/*", "refs/tags/v1:refs/rtags/v1"}
	for _, c := range []struct {
		tracking, ref string
		want          bool
	}{
		{"refs/remotes/origin/pr/1", "refs/heads/pr/1", true},
		{"refs/remotes/origin/pr/1", "refs/pull/1/head", true},
		{"refs/remotes/origin/main", "refs/heads/main", false},
		{"refs/rtags/v1", "refs/heads/v1", true},
		{"refs/rtags/v1", "refs/tags/v1", false},
	} {
		if got := otherSource(specs, c.tracking, c.ref); got != c.want {
			t.Errorf("%s %s: %v", c.tracking, c.ref, got)
		}
	}
}
