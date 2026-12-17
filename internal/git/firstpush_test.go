package git

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func twoRemotes(t *testing.T) (f *remoteFixture, second string) {
	t.Helper()
	f = newRemoteFixture(t)
	return f, f.newBare(t, "second")
}

func (f *remoteFixture) refCount(t *testing.T, bare string) int {
	t.Helper()
	out := f.tr.Git("--git-dir", bare, "for-each-ref")
	if out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

func (f *remoteFixture) branchRemote(t *testing.T) string {
	t.Helper()
	out, _ := f.tr.GitErr("config", "--get", "branch.main.remote")
	return strings.TrimSpace(out)
}

func TestFirstPushToTheSecondRemote(t *testing.T) {
	f, second := twoRemotes(t)
	out, err := f.r.PushSetUpstream(bg, "second", "main")
	mustOK(t, out, err)
	if got := f.tr.Git("--git-dir", second, "rev-parse", "main"); got != f.tr.Git("rev-parse", "HEAD") {
		t.Errorf("second main = %s", got)
	}
	if n := f.refCount(t, f.bare); n != 0 {
		t.Errorf("origin has %d refs", n)
	}
	info, err := f.r.PushInfo(bg)
	if err != nil || info.Upstream != "second/main" || info.Remote != "second" {
		t.Errorf("info = %+v, %v", info, err)
	}
}

func TestFirstPushRefusals(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name     string
		remote   string
		branch   string
		setup    func(f *remoteFixture, second string)
		check    func(err error) bool
		wantText string
		// trap is a bare repository at the place where git reads the remote as a path. rawPushes says that raw git pushes to a watched repository.
		trap      string
		rawPushes bool
	}{
		{name: "empty remote", remote: "", branch: "main", check: isType[*BadPushNameError]},
		{name: "dash remote", remote: "-x", branch: "main", check: isType[*BadPushNameError]},
		{name: "colon remote", remote: "a:b", branch: "main", check: isType[*BadPushNameError]},
		{name: "space remote", remote: "a b", branch: "main", check: isType[*BadPushNameError], trap: "a b", rawPushes: true},
		{name: "dash branch", remote: "second", branch: "-b", check: isType[*BadPushNameError]},
		{name: "dotdot branch", remote: "second", branch: "a..b", check: isType[*BadPushNameError]},
		{name: "empty branch", remote: "second", branch: "", check: isType[*BadPushNameError]},
		{name: "directory", remote: dir, branch: "main", check: isType[*RemoteNotFoundError], trap: dir, rawPushes: true},
		{name: "unknown name", remote: "nope", branch: "main", check: isType[*RemoteNotFoundError], trap: "nope", rawPushes: true},
		{name: "no url", remote: "nourl", branch: "main", check: isType[*PushNoURLError], trap: "nourl", rawPushes: true,
			setup: func(f *remoteFixture, _ string) {
				f.tr.Git("config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*")
			}},
		{name: "push refspec", remote: "second", branch: "main", check: isType[*PushRefspecError],
			wantText: "The remote second has a push refspec. g9t does not use it. Push with !push.", rawPushes: true,
			setup: func(f *remoteFixture, _ string) {
				f.tr.Git("config", "remote.second.push", "refs/heads/main:refs/heads/x")
			}},
		{name: "mirror", remote: "second", branch: "main", check: isType[*PushMirrorError],
			wantText: "The remote second is a mirror. g9t does not push to it. Push with !push.",
			setup:    func(f *remoteFixture, _ string) { f.tr.Git("config", "remote.second.mirror", "true") }},
		{name: "has upstream", remote: "second", branch: "main", check: isType[*HasUpstreamError],
			setup: func(f *remoteFixture, _ string) {
				f.tr.Git("config", "branch.main.remote", "origin")
				f.tr.Git("config", "branch.main.merge", "refs/heads/main")
			}},
		{name: "other branch is current", remote: "second", branch: "side", check: func(err error) bool { return errors.Is(err, ErrPushTargetChanged) },
			setup: func(f *remoteFixture, _ string) { f.tr.Git("branch", "side") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, second := twoRemotes(t)
			if c.setup != nil {
				c.setup(f, second)
			}
			watch := []string{f.bare, second}
			if c.trap != "" {
				trap := c.trap
				if !filepath.IsAbs(trap) {
					trap = filepath.Join(f.tr.Dir, trap)
				}
				f.tr.Git("init", "-q", "--bare", "-b", "main", trap)
				watch = append(watch, trap)
			}
			if c.rawPushes {
				if _, err := f.tr.GitErr("push", "--set-upstream", "--end-of-options", c.remote, "refs/heads/main:refs/heads/main"); err != nil {
					t.Fatalf("raw git does not push: %v", err)
				}
				pushed := 0
				for _, w := range watch {
					pushed += f.refCount(t, w)
					f.tr.Git("--git-dir", w, "update-ref", "-d", "refs/heads/main")
				}
				if pushed == 0 {
					t.Fatal("raw git pushed nowhere")
				}
				f.tr.Git("config", "--unset-all", "branch.main.remote")
				f.tr.Git("config", "--unset-all", "branch.main.merge")
			}
			err := f.r.FirstPushCheck(bg, c.remote, c.branch)
			if err == nil || !c.check(err) {
				t.Fatalf("check: %T %v", err, err)
			}
			if c.wantText != "" && err.Error() != c.wantText {
				t.Errorf("text = %q", err.Error())
			}
			if err.Error() == "" {
				t.Error("empty text")
			}
			out, err2 := f.r.PushSetUpstream(bg, c.remote, c.branch)
			if err2 == nil || out != "" {
				t.Errorf("run: out = %q, err = %v", out, err2)
			}
			for _, b := range watch {
				if n := f.refCount(t, b); n != 0 {
					t.Errorf("%s has %d refs", b, n)
				}
			}
		})
	}
}

func TestFirstPushRefusalLeavesAPathUntouched(t *testing.T) {
	f, _ := twoRemotes(t)
	path := filepath.Join(t.TempDir(), "path.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", path)
	if _, err := f.r.PushSetUpstream(bg, path, "main"); !isType[*RemoteNotFoundError](err) {
		t.Fatalf("err = %v", err)
	}
	if n := f.refCount(t, path); n != 0 || f.branchRemote(t) != "" {
		t.Errorf("path refs = %d, branch remote = %q", n, f.branchRemote(t))
	}
}

func isType[T error](err error) bool {
	var target T
	return errors.As(err, &target)
}

// Probe: git treats a name that is not a remote, but is a path, as a URL. It pushes there and writes the path as branch.<name>.remote.
func TestFirstPushGitPushesToAPathName(t *testing.T) {
	f, _ := twoRemotes(t)
	path := filepath.Join(t.TempDir(), "path.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", path)
	f.tr.Git("push", "-q", "--set-upstream", "--end-of-options", path, "refs/heads/main:refs/heads/main")
	if f.tr.Git("--git-dir", path, "rev-parse", "main") != f.tr.Git("rev-parse", "HEAD") {
		t.Error("git did not push to the path")
	}
	if got := f.branchRemote(t); got != path {
		t.Errorf("branch.main.remote = %q, want the path", got)
	}
}

// Probe: with two push URLs, git pushes to each URL in order and sets the upstream after the first success.
// A failure of the second URL leaves the upstream set and the first URL pushed. A failure of the first URL stops git before the second.
func TestFirstPushGitWithTwoPushURLs(t *testing.T) {
	withURLs := func(t *testing.T, pick func(first, second, missing string) []string) (f *remoteFixture, second string) {
		f = newRemoteFixture(t)
		second = filepath.Join(t.TempDir(), "second.git")
		f.tr.Git("init", "-q", "--bare", "-b", "main", second)
		for _, u := range pick(f.bare, second, filepath.Join(t.TempDir(), "missing.git")) {
			f.tr.Git("config", "--add", "remote.origin.pushurl", u)
		}
		return f, second
	}
	t.Run("both work", func(t *testing.T) {
		f, second := withURLs(t, func(a, b, _ string) []string { return []string{a, b} })
		out, err := f.r.PushSetUpstream(bg, "origin", "main")
		mustOK(t, out, err)
		head := f.tr.Git("rev-parse", "HEAD")
		if f.remoteHead(t) != head || f.tr.Git("--git-dir", second, "rev-parse", "main") != head {
			t.Error("a URL lacks the commit")
		}
		if info, _ := f.r.PushInfo(bg); info.Upstream != "origin/main" {
			t.Errorf("upstream = %q", info.Upstream)
		}
	})
	t.Run("second fails", func(t *testing.T) {
		f, _ := withURLs(t, func(a, _, missing string) []string { return []string{a, missing} })
		if _, err := f.r.PushSetUpstream(bg, "origin", "main"); err == nil {
			t.Fatal("want an error")
		}
		if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
			t.Error("first URL lacks the commit")
		}
		if got := f.branchRemote(t); got != "origin" {
			t.Errorf("branch remote = %q", got)
		}
	})
	t.Run("first fails", func(t *testing.T) {
		f, second := withURLs(t, func(_, b, missing string) []string { return []string{missing, b} })
		if _, err := f.r.PushSetUpstream(bg, "origin", "main"); err == nil {
			t.Fatal("want an error")
		}
		if n := f.refCount(t, second); n != 0 {
			t.Errorf("second URL has %d refs", n)
		}
		if got := f.branchRemote(t); got != "" {
			t.Errorf("branch remote = %q", got)
		}
	})
}

func TestPushRemotesList(t *testing.T) {
	f, second := twoRemotes(t)
	f.tr.Git("config", "remote.second.url", "https://user:secret@example.com/team/repo.git")
	f.tr.Git("config", "remote.second.pushurl", second)
	f.tr.Git("config", "--add", "remote.second.pushurl", f.bare)
	f.tr.Git("config", "remote.mirror.url", f.bare)
	f.tr.Git("config", "remote.mirror.mirror", "true")
	f.tr.Git("config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*")
	f.tr.Git("config", "remote.spec.url", f.bare)
	f.tr.Git("config", "remote.spec.push", "refs/heads/main:refs/heads/x")
	for _, bad := range []string{"-x", "a b", "a:b"} {
		f.tr.Git("config", "remote."+bad+".url", f.bare)
	}
	emptyURLRemote(t, f)
	got, err := f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	names := f.tr.Git("remote")
	var order []string
	for _, p := range got {
		order = append(order, p.Name)
	}
	if !slices.Equal(order, lines(names)) {
		t.Fatalf("order = %v, git remote = %v", order, names)
	}
	by := map[string]PushRemote{}
	for _, p := range got {
		by[p.Name] = p
	}
	if p := by["origin"]; p.URL != f.bare || p.MoreURLs != 0 || p.Problem != "" {
		t.Errorf("origin = %+v", p)
	}
	if p := by["second"]; p.URL != second || p.MoreURLs != 1 || p.Problem != "" {
		t.Errorf("second = %+v", p)
	}
	if p := by["mirror"]; p.Problem != "The remote mirror is a mirror. g9t does not push to it. Push with !push." || p.URL != f.bare {
		t.Errorf("mirror = %+v", p)
	}
	if p := by["nourl"]; p.URL != "" || p.MoreURLs != 0 || p.Problem != (&PushNoURLError{Remote: "nourl"}).Error() || p.Problem == "" {
		t.Errorf("nourl = %+v", p)
	}
	if p := by["spec"]; p.Problem != "The remote spec has a push refspec. g9t does not use it. Push with !push." {
		t.Errorf("spec = %+v", p)
	}
	for _, bad := range []string{"-x", "a b", "a:b"} {
		if p, ok := by[bad]; !ok || p.Problem != (&BadPushNameError{Name: bad}).Error() {
			t.Errorf("%s = %+v", bad, p)
		}
	}
	if p := by["X"]; p.Problem != (&PushNoURLError{Remote: "X"}).Error() || p.URL != "" {
		t.Errorf("X = %+v", p)
	}
	for name, p := range by {
		err := f.r.FirstPushCheck(bg, name, "main")
		if (err == nil) != (p.Problem == "") || err != nil && err.Error() != p.Problem {
			t.Errorf("%s: check = %v, problem = %q", name, err, p.Problem)
		}
	}
}

func TestPushRemotesPasswordRemoved(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Git("config", "remote.origin.url", "https://user:secret@example.com/team/repo.git")
	got, err := f.r.PushRemotes(bg)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	if strings.Contains(got[0].URL, "secret") || !strings.Contains(got[0].URL, "example.com/team/repo.git") {
		t.Errorf("url = %q", got[0].URL)
	}
	if got[0].URL != DisplayURL("https://user:secret@example.com/team/repo.git") {
		t.Errorf("url = %q", got[0].URL)
	}
}

func TestPushRemotesNone(t *testing.T) {
	_, r := newWriteRepo(t)
	got, err := r.PushRemotes(bg)
	if err != nil || len(got) != 0 {
		t.Errorf("%v, %v", got, err)
	}
}

// Document: after PushSetUpstream to another remote, a plain push goes to the push remote that remote.pushDefault or branch.<name>.pushRemote names.
// PushInfo shows that remote and the same branch name, with no problem and no remote-tracking ref. The upstream is on the other remote.
func TestFirstPushWithAPushRemoteConfigured(t *testing.T) {
	for _, key := range []string{"remote.pushDefault", "branch.main.pushRemote"} {
		t.Run(key, func(t *testing.T) {
			f, second := twoRemotes(t)
			f.tr.Git("config", key, "origin")
			out, err := f.r.PushSetUpstream(bg, "second", "main")
			mustOK(t, out, err)
			info, err := f.r.PushInfo(bg)
			if err != nil {
				t.Fatal(err)
			}
			if info.Upstream != "second/main" || info.PushRemote != "origin" || info.PushRef != "refs/heads/main" || info.PushProblem != "" || info.PushTracking != "" || info.AutoSetup {
				t.Errorf("info = %+v", info)
			}
			d, err := f.r.pushDestination(bg, "main")
			if err != nil || d.remote != "origin" || d.ref != "refs/heads/main" || d.problem != "" || d.tracking != "" || d.autoSetup {
				t.Errorf("destination = %+v, %v", d, err)
			}
			if f.refCount(t, second) != 1 || f.refCount(t, f.bare) != 0 {
				t.Error("the first push did not go to the second remote only")
			}
		})
	}
}

// emptyURLRemote makes the remote X with one url and then an empty url (git 2.46 clears the earlier values).
// A bare repository ./X in the work tree is the place where git reads the name X as a path.
func emptyURLRemote(t *testing.T, f *remoteFixture) (asPath, shown string) {
	t.Helper()
	asPath = filepath.Join(f.tr.Dir, "X")
	f.tr.Git("init", "-q", "--bare", "-b", "main", asPath)
	shown = filepath.Join(t.TempDir(), "shown.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", shown)
	f.tr.Git("config", "--add", "remote.X.url", shown)
	f.tr.Git("config", "--add", "remote.X.url", "")
	return asPath, shown
}

func legacyRemoteFile(t *testing.T, f *remoteFixture, name string) (target string) {
	t.Helper()
	target = filepath.Join(t.TempDir(), "legacy.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", target)
	dir := filepath.Join(f.tr.Dir, ".git", "remotes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("URL: "+target+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return target
}

// Probe: an empty url value clears the earlier values. git config --get-all still prints them, but git remote has no URL and git push reads the name as a path.
func TestFirstPushGitWithAnEmptyURL(t *testing.T) {
	f := newRemoteFixture(t)
	asPath, shown := emptyURLRemote(t, f)
	if got := f.tr.Git("remote", "get-url", "X"); got != "X" {
		t.Errorf("get-url = %q", got)
	}
	f.tr.Git("push", "-q", "--set-upstream", "--end-of-options", "X", "refs/heads/main:refs/heads/main")
	if f.refCount(t, asPath) != 1 || f.refCount(t, shown) != 0 {
		t.Errorf("refs: path %d, shown %d", f.refCount(t, asPath), f.refCount(t, shown))
	}
}

// Probe: with an empty url value, a legacy file .git/remotes/<name> gives the URL that git pushes to.
func TestFirstPushGitWithAnEmptyURLAndALegacyFile(t *testing.T) {
	f := newRemoteFixture(t)
	emptyURLRemote(t, f)
	target := legacyRemoteFile(t, f, "X")
	f.tr.Git("push", "-q", "--end-of-options", "X", "refs/heads/main:refs/heads/main")
	if f.refCount(t, target) != 1 {
		t.Errorf("legacy target has %d refs", f.refCount(t, target))
	}
}

func TestFirstPushRefusesAnEmptyURL(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, f *remoteFixture) (watch []string)
	}{
		{"empty value alone", func(t *testing.T, f *remoteFixture) []string { return nil }},
		{"empty value and a legacy file", func(t *testing.T, f *remoteFixture) []string {
			return []string{legacyRemoteFile(t, f, "X")}
		}},
		{"empty value in an included file", func(t *testing.T, f *remoteFixture) []string {
			f.tr.Git("config", "--unset-all", "remote.X.url")
			shown := filepath.Join(t.TempDir(), "shown.git")
			f.tr.Git("init", "-q", "--bare", "-b", "main", shown)
			f.tr.Git("config", "--add", "remote.X.url", shown)
			inc := filepath.Join(t.TempDir(), "inc")
			if err := os.WriteFile(inc, []byte("[remote \"X\"]\n\turl =\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			f.tr.Git("config", "include.path", inc)
			return []string{shown}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newRemoteFixture(t)
			asPath, shown := emptyURLRemote(t, f)
			watch := append(c.setup(t, f), asPath, shown)
			err := f.r.FirstPushCheck(bg, "X", "main")
			if !isType[*PushNoURLError](err) {
				t.Fatalf("check = %T %v", err, err)
			}
			if out, err := f.r.PushSetUpstream(bg, "X", "main"); err == nil || out != "" {
				t.Errorf("run: %q, %v", out, err)
			}
			for _, w := range watch {
				if n := f.refCount(t, w); n != 0 {
					t.Errorf("%s has %d refs", w, n)
				}
			}
			if f.branchRemote(t) != "" {
				t.Errorf("branch remote = %q", f.branchRemote(t))
			}
			list, err := f.r.PushRemotes(bg)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range list {
				if p.Name == "X" && (p.Problem != err0(f.r.FirstPushCheck(bg, "X", "main")) || p.Problem == "" || p.URL != "") {
					t.Errorf("row = %+v", p)
				}
			}
		})
	}
}

func err0(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Probe: a remote with a pushurl and no url pushes to the pushurl. After an empty pushurl value it has no URL, and git reads the name as a path.
func TestFirstPushGitWithAPushURLOnly(t *testing.T) {
	f, second := twoRemotes(t)
	asPath := filepath.Join(f.tr.Dir, "po")
	f.tr.Git("init", "-q", "--bare", "-b", "main", asPath)
	f.tr.Git("config", "remote.po.pushurl", second)
	f.tr.Git("push", "-q", "--end-of-options", "po", "refs/heads/main:refs/heads/main")
	if f.refCount(t, second) != 1 || f.refCount(t, asPath) != 0 {
		t.Errorf("refs: pushurl %d, path %d", f.refCount(t, second), f.refCount(t, asPath))
	}
	f.tr.Git("config", "--add", "remote.po.pushurl", "")
	f.tr.Git("push", "-q", "--end-of-options", "po", "refs/heads/main:refs/heads/main")
	if f.refCount(t, asPath) != 1 {
		t.Errorf("path has %d refs", f.refCount(t, asPath))
	}
}

func TestFirstPushPushURLOnly(t *testing.T) {
	f, second := twoRemotes(t)
	asPath := filepath.Join(f.tr.Dir, "po")
	f.tr.Git("init", "-q", "--bare", "-b", "main", asPath)
	f.tr.Git("config", "remote.po.pushurl", second)
	list, err := f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Name == "po" && (p.URL != second || p.Problem != "" || p.State == "") {
			t.Errorf("row = %+v", p)
		}
	}
	out, err := f.r.PushSetUpstream(bg, "po", "main")
	mustOK(t, out, err)
	if f.refCount(t, second) != 1 || f.refCount(t, asPath) != 0 || f.branchRemote(t) != "po" {
		t.Errorf("refs: pushurl %d, path %d, remote %q", f.refCount(t, second), f.refCount(t, asPath), f.branchRemote(t))
	}
}

func TestFirstPushRefusesAnEmptyPushURLOnly(t *testing.T) {
	f, second := twoRemotes(t)
	asPath := filepath.Join(f.tr.Dir, "po")
	f.tr.Git("init", "-q", "--bare", "-b", "main", asPath)
	f.tr.Git("config", "remote.po.pushurl", second)
	f.tr.Git("config", "--add", "remote.po.pushurl", "")
	if err := f.r.FirstPushCheck(bg, "po", "main"); !isType[*PushNoURLError](err) {
		t.Fatalf("check = %v", err)
	}
	if _, err := f.r.PushSetUpstream(bg, "po", "main"); err == nil {
		t.Error("want an error")
	}
	if f.refCount(t, second) != 0 || f.refCount(t, asPath) != 0 {
		t.Error("a push went out")
	}
}

// A branch with branch.<name>.remote and branch.<name>.merge but no fetch refspec has no upstream for git: PushInfo says so, and the check must agree.
func TestFirstPushWithAMergeAndNoFetchRefspec(t *testing.T) {
	f, second := twoRemotes(t)
	f.tr.Git("config", "--unset-all", "remote.origin.fetch")
	f.tr.Git("config", "branch.main.remote", "origin")
	f.tr.Git("config", "branch.main.merge", "refs/heads/main")
	info, err := f.r.PushInfo(bg)
	if err != nil || info.HasUpstream {
		t.Fatalf("info = %+v, %v", info, err)
	}
	if err := f.r.FirstPushCheck(bg, "second", "main"); err != nil {
		t.Fatalf("check = %v", err)
	}
	out, err := f.r.PushSetUpstream(bg, "second", "main")
	mustOK(t, out, err)
	if f.refCount(t, second) != 1 || f.branchRemote(t) != "second" {
		t.Errorf("refs = %d, remote = %q", f.refCount(t, second), f.branchRemote(t))
	}
}

// The upstream refusal follows PushInfo: a branch whose upstream ref is gone still has an upstream.
func TestFirstPushRefusesAnUpstreamWithAGoneRef(t *testing.T) {
	f, _ := twoRemotes(t)
	f.tr.Git("config", "branch.main.remote", "origin")
	f.tr.Git("config", "branch.main.merge", "refs/heads/main")
	info, err := f.r.PushInfo(bg)
	if err != nil || !info.HasUpstream {
		t.Fatalf("info = %+v, %v", info, err)
	}
	if err := f.r.FirstPushCheck(bg, "second", "main"); !isType[*HasUpstreamError](err) {
		t.Errorf("check = %v", err)
	}
}

func stateOf(t *testing.T, f *remoteFixture, name string) string {
	t.Helper()
	list, err := f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Name == name {
			return p.State
		}
	}
	t.Fatalf("no remote %s", name)
	return ""
}

func TestPushSetUpstreamAtComparesTheRemoteState(t *testing.T) {
	changes := map[string]func(f *remoteFixture, second, other string){
		"url":     func(f *remoteFixture, _, other string) { f.tr.Git("config", "remote.second.url", other) },
		"pushurl": func(f *remoteFixture, _, other string) { f.tr.Git("config", "remote.second.pushurl", other) },
		"insteadOf": func(f *remoteFixture, second, other string) {
			f.tr.Git("config", "url."+other+".insteadOf", second)
		},
		"pushInsteadOf": func(f *remoteFixture, second, other string) {
			f.tr.Git("config", "url."+other+".pushInsteadOf", second)
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f, second := twoRemotes(t)
			other := f.newBare(t, "other")
			state := stateOf(t, f, "second")
			if state == "" || state != stateOf(t, f, "second") {
				t.Fatalf("state = %q", state)
			}
			change(f, second, other)
			out, err := f.r.PushSetUpstreamAt(bg, "second", "main", state)
			if !errors.Is(err, ErrPushRemoteChanged) || out != "" {
				t.Fatalf("run = %q, %v", out, err)
			}
			for _, b := range []string{f.bare, second, other} {
				if n := f.refCount(t, b); n != 0 {
					t.Errorf("%s has %d refs", b, n)
				}
			}
			if f.branchRemote(t) != "" {
				t.Errorf("branch remote = %q", f.branchRemote(t))
			}
		})
	}
}

func TestPushSetUpstreamAtPushesWhenTheStateIsTheSame(t *testing.T) {
	f, second := twoRemotes(t)
	state := stateOf(t, f, "second")
	out, err := f.r.PushSetUpstreamAt(bg, "second", "main", state)
	mustOK(t, out, err)
	if f.refCount(t, second) != 1 || f.branchRemote(t) != "second" {
		t.Errorf("refs = %d, remote = %q", f.refCount(t, second), f.branchRemote(t))
	}
}

func TestPushSetUpstreamAtRefusesFirst(t *testing.T) {
	f, _ := twoRemotes(t)
	state := stateOf(t, f, "second")
	f.tr.Git("config", "remote.second.mirror", "true")
	if _, err := f.r.PushSetUpstreamAt(bg, "second", "main", state); !isType[*PushMirrorError](err) {
		t.Errorf("err = %v", err)
	}
	if _, err := f.r.PushSetUpstreamAt(bg, "origin", "main", ""); !errors.Is(err, ErrPushRemoteChanged) {
		t.Errorf("empty state: err = %v", err)
	}
}

func TestPushInfoPushRemoteSet(t *testing.T) {
	cases := []struct {
		name   string
		config [][2]string
		want   string
	}{
		{"none", nil, ""},
		{"pushDefault", [][2]string{{"remote.pushDefault", "origin"}}, "origin"},
		{"branch pushRemote", [][2]string{{"branch.main.pushRemote", "second"}}, "second"},
		{"branch wins", [][2]string{{"remote.pushDefault", "origin"}, {"branch.main.pushRemote", "second"}}, "second"},
		{"not a remote", [][2]string{{"remote.pushDefault", "nope"}}, "nope"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, _ := twoRemotes(t)
			for _, kv := range c.config {
				f.tr.Git("config", kv[0], kv[1])
			}
			info, err := f.r.PushInfo(bg)
			if err != nil || info.PushRemoteSet != c.want {
				t.Errorf("PushRemoteSet = %q, %v; want %q", info.PushRemoteSet, err, c.want)
			}
		})
	}
}

// Probe: an invalid remote.<n>.mirror value makes git stop on each remote command of the repository, for each remote, also for a good one.
func TestFirstPushGitWithAnInvalidMirrorValue(t *testing.T) {
	f, _ := twoRemotes(t)
	f.tr.Git("config", "remote.second.mirror", "maybe")
	for _, args := range [][]string{{"remote"}, {"remote", "-v"}, {"remote", "get-url", "--push", "origin"}, {"push", "origin", "main"}} {
		_, err := f.tr.GitErr(args...)
		if err == nil || !strings.Contains(err.Error(), "bad boolean config value 'maybe' for 'remote.second.mirror'") {
			t.Errorf("git %v: err %v", args, err)
		}
	}
	if _, err := f.tr.GitErr("config", "--get-regexp", `^remote\..+\.mirror$`); err != nil {
		t.Errorf("git config cannot read the value: %v", err)
	}
}

func TestPushRemotesInvalidMirrorValueGivesProblemRows(t *testing.T) {
	f, _ := twoRemotes(t)
	f.tr.Git("config", "remote.second.mirror", "maybe")
	got, err := f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got {
		names = append(names, p.Name)
		if p.Problem != (&PushMirrorValueError{Remote: "second"}).Error() || p.State != "" {
			t.Errorf("%s = %+v", p.Name, p)
		}
	}
	if !slices.Equal(names, []string{"origin", "second"}) {
		t.Errorf("names = %v", names)
	}
	for _, name := range names {
		var perr *PushMirrorValueError
		if err := f.r.FirstPushCheck(bg, name, "main"); !errors.As(err, &perr) || perr.Remote != "second" {
			t.Errorf("%s: check = %v", name, err)
		}
	}
	for _, v := range []string{"1", "yes", "0", "off", ""} {
		f.tr.Git("config", "remote.second.mirror", v)
		if _, err := f.r.PushRemotes(bg); err != nil {
			t.Errorf("value %q: %v", v, err)
		}
	}
}

// Probe: with remote.<n>.vcs set, git remote get-url --push still prints the URL, but git push runs the helper git-remote-<vcs>.
func TestFirstPushGitWithTheVcsSetting(t *testing.T) {
	f, second := twoRemotes(t)
	f.tr.Git("config", "remote.second.vcs", "g9tnohelper")
	if got := strings.TrimSpace(f.tr.Git("remote", "get-url", "--push", "second")); got != second {
		t.Errorf("get-url = %q, want %q", got, second)
	}
	_, err := f.tr.GitErr("push", "second", "main")
	if err == nil || !strings.Contains(err.Error(), "remote-g9tnohelper") {
		t.Errorf("push: %v", err)
	}
}

func TestFirstPushRefusesTheVcsSetting(t *testing.T) {
	f, _ := twoRemotes(t)
	f.tr.Git("config", "remote.second.vcs", "g9tnohelper")
	var perr *PushHelperError
	if err := f.r.FirstPushCheck(bg, "second", "main"); !errors.As(err, &perr) || perr.Remote != "second" {
		t.Errorf("check = %v", err)
	}
	if _, err := f.r.PushSetUpstream(bg, "second", "main"); !errors.As(err, &perr) {
		t.Errorf("push = %v", err)
	}
	list, err := f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if (p.Name == "second") != (p.Problem == (&PushHelperError{Remote: "second"}).Error()) || (p.Name == "second") != p.FirstPushOnly || p.State == "" {
			t.Errorf("%+v", p)
		}
	}
}

// upstreamFixture pushes main with an upstream to origin, then adds a commit that a plain push can send.
func upstreamFixture(t *testing.T) *remoteFixture {
	t.Helper()
	f := newRemoteFixture(t)
	f.tr.Git("push", "-q", "--set-upstream", "origin", "main")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "next")
	return f
}

// Probe: with remote.<n>.vcs=ext and an ext:: URL, git runs its own ext helper and pushes to a local bare repository.
func TestPushWithAnUpstreamAllowsTheVcsSetting(t *testing.T) {
	f := upstreamFixture(t)
	f.tr.Git("config", "remote.origin.vcs", "ext")
	f.tr.Git("config", "protocol.ext.allow", "always")
	f.tr.Git("config", "remote.origin.url", "ext::git %s "+f.bare)
	info, err := f.r.PushInfo(bg)
	if err != nil || info.PushProblem != "" || !info.HasUpstream {
		t.Fatalf("info = %+v, %v", info, err)
	}
	target := f.target(t)
	if _, err := f.r.checkTarget(bg, target); err != nil {
		t.Fatalf("checkTarget = %v", err)
	}
	out, err := f.r.Push(bg, target)
	mustOK(t, out, err)
	if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
		t.Error("the push did not reach the bare repository")
	}
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "again")
	out, err = f.r.ForcePush(bg, f.target(t))
	mustOK(t, out, err)
	if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
		t.Error("the force push did not reach the bare repository")
	}
}

func TestPushWithAnUpstreamAllowsAColonInTheRemoteName(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Git("remote", "rename", "origin", "o")
	f.tr.Git("push", "-q", "--set-upstream", "o", "main")
	f.tr.Git("config", "--rename-section", "remote.o", "remote.a:b")
	f.tr.Git("config", "branch.main.remote", "a:b")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "next")
	info, err := f.r.PushInfo(bg)
	if err != nil || info.PushProblem != "" || info.PushRemote != "a:b" {
		t.Fatalf("info = %+v, %v", info, err)
	}
	out, err := f.r.Push(bg, f.target(t))
	mustOK(t, out, err)
	if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
		t.Error("the push did not reach the bare repository")
	}
}

func TestPushWithAnUpstreamRefusesAnEmptyURL(t *testing.T) {
	f := newRemoteFixture(t)
	asPath, shown := emptyURLRemote(t, f)
	f.tr.Git("config", "remote.X.fetch", "+refs/heads/*:refs/remotes/X/*")
	f.tr.Git("update-ref", "refs/remotes/X/main", "HEAD")
	f.tr.Git("config", "branch.main.remote", "X")
	f.tr.Git("config", "branch.main.merge", "refs/heads/main")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "next")
	info, err := f.r.PushInfo(bg)
	if err != nil || !info.HasUpstream || info.PushProblem != (&PushNoURLError{Remote: "X"}).Error() {
		t.Fatalf("info = %+v, %v", info, err)
	}
	target := PushTarget{Branch: "main", Remote: "X", RemoteRef: "refs/heads/main"}
	if out, err := f.r.Push(bg, target); !errors.Is(err, ErrPushTargetChanged) || out != "" {
		t.Errorf("push = %q, %v", out, err)
	}
	if out, err := f.r.ForcePush(bg, target); !errors.Is(err, ErrPushTargetChanged) || out != "" {
		t.Errorf("force push = %q, %v", out, err)
	}
	for _, w := range []string{asPath, shown} {
		if n := f.refCount(t, w); n != 0 {
			t.Errorf("%s has %d refs", w, n)
		}
	}
}

func TestPushSetUpstreamErrorWithNoFetchRefspec(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Git("remote", "remove", "origin")
	missing := filepath.Join(t.TempDir(), "missing.git")
	f.tr.Git("config", "remote.o.url", f.bare)
	f.tr.Git("config", "--add", "remote.o.pushurl", f.bare)
	f.tr.Git("config", "--add", "remote.o.pushurl", missing)
	_, err := f.r.PushSetUpstream(bg, "o", "main")
	var set *PushUpstreamSetError
	if !errors.As(err, &set) || set.Upstream != "o/main" {
		t.Fatalf("err = %T %v", err, err)
	}
	if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
		t.Error("first URL lacks the commit")
	}
}

func TestPushRemotesFirstPushOnly(t *testing.T) {
	f, _ := twoRemotes(t)
	f.tr.Git("config", "remote.vcsr.url", f.bare)
	f.tr.Git("config", "remote.vcsr.vcs", "g9tnohelper")
	f.tr.Git("config", "remote.a:b.url", f.bare)
	f.tr.Git("config", "remote.mirror.url", f.bare)
	f.tr.Git("config", "remote.mirror.mirror", "true")
	f.tr.Git("config", "remote.spec.url", f.bare)
	f.tr.Git("config", "remote.spec.push", "refs/heads/main:refs/heads/x")
	f.tr.Git("config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*")
	list, err := f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct{ problem, firstOnly, state bool }{
		"origin": {false, false, true},
		"second": {false, false, true},
		"vcsr":   {true, true, true},
		"a:b":    {true, true, true},
		"mirror": {true, false, false},
		"spec":   {true, false, false},
		"nourl":  {true, false, false},
	}
	for _, p := range list {
		w, ok := want[p.Name]
		if !ok {
			t.Fatalf("unexpected remote %q", p.Name)
		}
		got := struct{ problem, firstOnly, state bool }{p.Problem != "", p.FirstPushOnly, p.State != ""}
		if got != w {
			t.Errorf("%s: problem/firstOnly/state = %v, want %v", p.Name, got, w)
		}
		delete(want, p.Name)
	}
	if len(want) != 0 {
		t.Errorf("missing rows: %v", want)
	}
}

func TestPushRemotesInvalidMirrorValueIsNotFirstPushOnly(t *testing.T) {
	f, _ := twoRemotes(t)
	f.tr.Git("config", "remote.second.mirror", "maybe")
	list, err := f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.FirstPushOnly || p.State != "" || p.Problem == "" {
			t.Errorf("%+v", p)
		}
	}
}

// The state of a remote with the setting vcs is fit for PushAt, which a branch with an upstream uses.
func TestPushRemotesStateOfAVcsRemoteFitsPushAt(t *testing.T) {
	f := upstreamFixture(t)
	f.tr.Git("config", "remote.origin.vcs", "ext")
	f.tr.Git("config", "protocol.ext.allow", "always")
	f.tr.Git("config", "remote.origin.url", "ext::git %s "+f.bare)
	list, err := f.r.PushRemotes(bg)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v, %v", list, err)
	}
	row := list[0]
	if !row.FirstPushOnly || row.Problem == "" || row.State == "" {
		t.Fatalf("row = %+v", row)
	}
	out, err := f.r.PushAt(bg, f.target(t), row.State)
	mustOK(t, out, err)
	if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
		t.Error("the push did not reach the bare repository")
	}
	f.tr.Git("config", "remote.origin.url", "ext::git %s "+f.bare+"-other")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "again")
	if _, err := f.r.PushAt(bg, f.target(t), row.State); !errors.Is(err, ErrPushRemoteChanged) {
		t.Errorf("after a change: %v", err)
	}
}
