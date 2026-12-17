package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pushToFixture has the branch main with the upstream origin/main and a new commit that no remote has.
func pushToFixture(t *testing.T) (f *remoteFixture, second string) {
	t.Helper()
	f = newRemoteFixture(t)
	f.tr.Git("push", "-q", "--set-upstream", "origin", "main")
	f.tr.Write("next.txt", "next\n")
	f.tr.Git("add", "next.txt")
	f.tr.Git("commit", "-q", "-m", "next")
	return f, f.newBare(t, "second")
}

func (f *remoteFixture) refOn(t *testing.T, bare, ref string) string {
	t.Helper()
	out, _ := f.tr.GitErr("--git-dir", bare, "rev-parse", "--verify", "--quiet", ref)
	return out
}

func (f *remoteFixture) configBytes(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.tr.Dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const mainRefspec = "refs/heads/main:refs/heads/main"

// Probe: with an explicit refspec, no push setting changes where the push goes.
func TestPushToProbeExplicitRefspecIgnoresPushSettings(t *testing.T) {
	settings := map[string][2]string{
		"push.default=nothing":    {"push.default", "nothing"},
		"push.default=current":    {"push.default", "current"},
		"push.default=upstream":   {"push.default", "upstream"},
		"push.default=simple":     {"push.default", "simple"},
		"push.default=matching":   {"push.default", "matching"},
		"remote.second.push":      {"remote.second.push", "refs/heads/main:refs/heads/x"},
		"remote.second.push glob": {"remote.second.push", "+refs/heads/*:refs/heads/z/*"},
		"branch.main.pushRemote":  {"branch.main.pushRemote", "origin"},
		"remote.pushDefault":      {"remote.pushDefault", "origin"},
	}
	for name, kv := range settings {
		t.Run(name, func(t *testing.T) {
			f, second := pushToFixture(t)
			oldOrigin := f.remoteHead(t)
			f.tr.Git("config", kv[0], kv[1])
			if _, err := f.tr.GitErr("push", "--end-of-options", "second", mainRefspec); err != nil {
				t.Fatalf("raw git: %v", err)
			}
			if got := f.refOn(t, second, "refs/heads/main"); got != f.tr.Git("rev-parse", "HEAD") {
				t.Errorf("second main = %q", got)
			}
			if n := f.refCount(t, second); n != 1 {
				t.Errorf("second has %d refs", n)
			}
			if f.remoteHead(t) != oldOrigin {
				t.Error("origin changed")
			}
		})
	}
}

func TestPushBranchToAtIgnoresPushSettings(t *testing.T) {
	for _, kv := range [][2]string{
		{"push.default", "nothing"}, {"push.default", "current"}, {"push.default", "upstream"},
		{"push.default", "simple"}, {"push.default", "matching"},
		{"branch.main.pushRemote", "origin"}, {"remote.pushDefault", "origin"},
	} {
		t.Run(kv[0]+"="+kv[1], func(t *testing.T) {
			f, second := pushToFixture(t)
			oldOrigin := f.remoteHead(t)
			f.tr.Git("config", kv[0], kv[1])
			out, err := f.r.PushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
			mustOK(t, out, err)
			if f.refOn(t, second, "refs/heads/main") != f.tr.Git("rev-parse", "HEAD") || f.refCount(t, second) != 1 {
				t.Error("second lacks the branch")
			}
			if f.remoteHead(t) != oldOrigin {
				t.Error("origin changed")
			}
		})
	}
}

// Probe: push.followTags=true adds the annotated tags that the pushed commits reach, also with an explicit refspec.
// Push does not pass --no-follow-tags, so PushBranchToAt behaves the same.
func TestPushToProbeFollowTags(t *testing.T) {
	setup := func(t *testing.T) (*remoteFixture, string) {
		f, second := pushToFixture(t)
		f.tr.Git("tag", "-a", "-m", "annotated", "v1")
		f.tr.Git("tag", "light")
		f.tr.Git("config", "push.followTags", "true")
		return f, second
	}
	t.Run("raw git", func(t *testing.T) {
		f, second := setup(t)
		if _, err := f.tr.GitErr("push", "--end-of-options", "second", mainRefspec); err != nil {
			t.Fatal(err)
		}
		if f.refOn(t, second, "refs/tags/v1") == "" || f.refOn(t, second, "refs/tags/light") != "" {
			t.Errorf("tags on second: v1=%q light=%q", f.refOn(t, second, "refs/tags/v1"), f.refOn(t, second, "refs/tags/light"))
		}
	})
	t.Run("PushBranchToAt", func(t *testing.T) {
		f, second := setup(t)
		out, err := f.r.PushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
		mustOK(t, out, err)
		if f.refOn(t, second, "refs/tags/v1") == "" || f.refOn(t, second, "refs/tags/light") != "" {
			t.Error("PushBranchToAt does not push the annotated tag like raw git")
		}
	})
}

func TestPushBranchToAtKeepsTheUpstream(t *testing.T) {
	f, second := pushToFixture(t)
	before := f.configBytes(t)
	out, err := f.r.PushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
	mustOK(t, out, err)
	if f.refOn(t, second, "refs/heads/main") != f.tr.Git("rev-parse", "HEAD") {
		t.Fatal("nothing pushed")
	}
	if f.configBytes(t) != before {
		t.Errorf("config changed:\n%s", f.configBytes(t))
	}
	if info, _ := f.r.PushInfo(bg); info.Upstream != "origin/main" {
		t.Errorf("upstream = %q", info.Upstream)
	}
}

// Probe: git updates the remote-tracking ref through the fetch refspec of the remote, and does nothing when the remote has none.
func TestPushBranchToAtUpdatesTheTrackingRef(t *testing.T) {
	t.Run("fetch refspec", func(t *testing.T) {
		f, _ := pushToFixture(t)
		if f.tr.Git("for-each-ref", "refs/remotes/second") != "" {
			t.Fatal("tracking ref exists before")
		}
		out, err := f.r.PushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
		mustOK(t, out, err)
		if got := f.tr.Git("rev-parse", "refs/remotes/second/main"); got != f.tr.Git("rev-parse", "HEAD") {
			t.Errorf("tracking = %s", got)
		}
	})
	t.Run("no fetch refspec", func(t *testing.T) {
		f, _ := pushToFixture(t)
		bare := f.newBare(t, "bare")
		f.tr.Git("config", "--unset", "remote.bare.fetch")
		out, err := f.r.PushBranchToAt(bg, "bare", "main", stateOf(t, f, "bare"))
		mustOK(t, out, err)
		if f.refOn(t, bare, "refs/heads/main") == "" || f.tr.Git("for-each-ref", "refs/remotes/bare") != "" {
			t.Error("the push failed or git made a tracking ref")
		}
	})
}

// Probe: a push that is not a fast-forward ends with exit code 1, and the remote keeps its commit.
func TestPushBranchToAtRejectsANonFastForward(t *testing.T) {
	f, second := pushToFixture(t)
	f.tr.Git("push", "-q", "second", mainRefspec)
	other := f.tr.Dir + "-other"
	f.tr.Git("clone", "-q", "--branch", "main", second, other)
	cmd := exec.Command("git", "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", "theirs")
	cmd.Dir = other
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if out, err := exec.Command("git", "-C", other, "push", "-q", "origin", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	theirs := f.refOn(t, second, "refs/heads/main")
	f.tr.Git("reset", "-q", "--hard", "HEAD~1")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "mine")

	_, rawErr := f.tr.GitErr("push", "--end-of-options", "second", mainRefspec)
	var exit *exec.ExitError
	if !errors.As(rawErr, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("raw git: %v", rawErr)
	}
	out, err := f.r.PushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
	var gitErr *Error
	if !errors.As(err, &gitErr) || gitErr.ExitCode != 1 {
		t.Fatalf("err = %T %v", err, err)
	}
	if !strings.Contains(out, "rejected") {
		t.Errorf("output = %q", out)
	}
	if f.refOn(t, second, "refs/heads/main") != theirs {
		t.Error("the remote changed")
	}
}

// Document: with two push URLs where the second fails, the first URL has the branch.
// The caller gets the git error, and the output text has the update line of the first URL.
func TestPushBranchToAtWithTwoPushURLsWhereTheSecondFails(t *testing.T) {
	f, second := pushToFixture(t)
	missing := filepath.Join(t.TempDir(), "missing.git")
	f.tr.Git("config", "--add", "remote.second.pushurl", second)
	f.tr.Git("config", "--add", "remote.second.pushurl", missing)
	out, err := f.r.PushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
	var gitErr *Error
	if !errors.As(err, &gitErr) {
		t.Fatalf("err = %T %v", err, err)
	}
	var set *PushUpstreamSetError
	if errors.As(err, &set) {
		t.Error("the error says that an upstream was set")
	}
	if !strings.Contains(out, "[new branch]") {
		t.Errorf("output = %q", out)
	}
	if f.refOn(t, second, "refs/heads/main") != f.tr.Git("rev-parse", "HEAD") {
		t.Error("first URL lacks the commit")
	}
	if info, _ := f.r.PushInfo(bg); info.Upstream != "origin/main" {
		t.Errorf("upstream = %q", info.Upstream)
	}
}

// Probe: a lease with no value and no remote-tracking ref makes git reject the push. It does not push.
func TestForcePushToProbeLeaseWithNoTrackingRef(t *testing.T) {
	f, second := pushToFixture(t)
	f.tr.Git("push", "-q", "second", mainRefspec)
	f.tr.Git("update-ref", "-d", "refs/remotes/second/main")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "more")
	before := f.refOn(t, second, "refs/heads/main")
	_, err := f.tr.GitErr("push", "--force-with-lease=refs/heads/main", "--force-if-includes", "--end-of-options", "second", mainRefspec)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("raw git: %v", err)
	}
	if f.refOn(t, second, "refs/heads/main") != before {
		t.Error("raw git pushed")
	}
}

func TestForcePushBranchToAtRefusesWithNoTrackingRef(t *testing.T) {
	f, second := pushToFixture(t)
	f.tr.Git("push", "-q", "second", mainRefspec)
	f.tr.Git("update-ref", "-d", "refs/remotes/second/main")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "more")
	before := f.refOn(t, second, "refs/heads/main")
	out, err := f.r.ForcePushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
	var want *NoTrackingError
	if !errors.As(err, &want) || out != "" || want.Remote != "second" {
		t.Fatalf("run = %q, %T %v", out, err, err)
	}
	if err.Error() != NoTrackingText("second/main") {
		t.Errorf("text = %q", err.Error())
	}
	if f.refOn(t, second, "refs/heads/main") != before {
		t.Error("the remote changed")
	}
}

func TestForcePushBranchToAtLease(t *testing.T) {
	f, second := pushToFixture(t)
	f.tr.Git("push", "-q", "second", mainRefspec)
	f.tr.Git("fetch", "-q", "second")
	other := f.tr.Dir + "-other"
	f.tr.Git("clone", "-q", "--branch", "main", second, other)
	for _, args := range [][]string{
		{"-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", "theirs"},
		{"push", "-q", "origin", "main"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", other}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	theirs := f.refOn(t, second, "refs/heads/main")
	amend(t, f.tr)
	before := f.configBytes(t)
	state := stateOf(t, f, "second")

	out, err := f.r.ForcePushBranchToAt(bg, "second", "main", state)
	if err == nil || !strings.Contains(out, "stale info") {
		t.Fatalf("run = %q, %v", out, err)
	}
	if f.refOn(t, second, "refs/heads/main") != theirs {
		t.Fatal("the lease did not protect the remote")
	}

	f.tr.Git("fetch", "-q", "second")
	f.tr.Git("merge", "-q", "-s", "ours", "-m", "merge", "second/main")
	out, err = f.r.ForcePushBranchToAt(bg, "second", "main", state)
	mustOK(t, out, err)
	if f.refOn(t, second, "refs/heads/main") != f.tr.Git("rev-parse", "HEAD") {
		t.Error("nothing pushed after the fetch")
	}
	if f.configBytes(t) != before {
		t.Error("config changed")
	}
}

func TestForcePushBranchToAtReplacesTheRemoteCommit(t *testing.T) {
	f, second := pushToFixture(t)
	f.tr.Git("push", "-q", "second", mainRefspec)
	amend(t, f.tr)
	out, err := f.r.ForcePushBranchToAt(bg, "second", "main", stateOf(t, f, "second"))
	mustOK(t, out, err)
	if f.refOn(t, second, "refs/heads/main") != f.tr.Git("rev-parse", "HEAD") {
		t.Error("the force push did not replace the commit")
	}
	if info, _ := f.r.PushInfo(bg); info.Upstream != "origin/main" {
		t.Errorf("upstream = %q", info.Upstream)
	}
}

func TestPushAtAndForcePushAt(t *testing.T) {
	t.Run("push", func(t *testing.T) {
		f, _ := pushToFixture(t)
		out, err := f.r.PushAt(bg, f.target(t), stateOf(t, f, "origin"))
		mustOK(t, out, err)
		if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
			t.Error("nothing pushed")
		}
	})
	t.Run("force push", func(t *testing.T) {
		f, _ := pushToFixture(t)
		f.tr.Git("push", "-q")
		amend(t, f.tr)
		out, err := f.r.ForcePushAt(bg, f.target(t), stateOf(t, f, "origin"))
		mustOK(t, out, err)
		if f.remoteHead(t) != f.tr.Git("rev-parse", "HEAD") {
			t.Error("nothing pushed")
		}
	})
	t.Run("empty state", func(t *testing.T) {
		f, _ := pushToFixture(t)
		old := f.remoteHead(t)
		for name, run := range map[string]func() (string, error){
			"push":  func() (string, error) { return f.r.PushAt(bg, f.target(t), "") },
			"force": func() (string, error) { return f.r.ForcePushAt(bg, f.target(t), "") },
		} {
			if out, err := run(); !errors.Is(err, ErrPushRemoteChanged) || out != "" {
				t.Errorf("%s = %q, %v", name, out, err)
			}
		}
		if f.remoteHead(t) != old {
			t.Error("the remote changed")
		}
	})
	t.Run("target changed", func(t *testing.T) {
		f, _ := pushToFixture(t)
		target := f.target(t)
		state := stateOf(t, f, "origin")
		old := f.remoteHead(t)
		f.tr.Git("checkout", "-q", "-b", "side")
		if out, err := f.r.PushAt(bg, target, state); !errors.Is(err, ErrPushTargetChanged) || out != "" {
			t.Errorf("push = %q, %v", out, err)
		}
		if f.remoteHead(t) != old {
			t.Error("the remote changed")
		}
	})
	t.Run("no tracking ref", func(t *testing.T) {
		f, _ := pushToFixture(t)
		target := f.target(t)
		state := stateOf(t, f, "origin")
		f.tr.Git("update-ref", "-d", "refs/remotes/origin/main")
		out, err := f.r.ForcePushAt(bg, target, state)
		var want *NoTrackingError
		if !errors.As(err, &want) || out != "" {
			t.Errorf("run = %q, %T %v", out, err, err)
		}
	})
}

// Each case changes the URLs of the chosen remote after PushRemotes read the state. Raw git would push to the other repository.
func TestPushToFunctionsCompareTheRemoteState(t *testing.T) {
	changes := map[string]func(f *remoteFixture, remote, path, other string){
		"url": func(f *remoteFixture, remote, _, other string) { f.tr.Git("config", "remote."+remote+".url", other) },
		"pushurl": func(f *remoteFixture, remote, _, other string) {
			f.tr.Git("config", "remote."+remote+".pushurl", other)
		},
		"insteadOf": func(f *remoteFixture, _, path, other string) {
			f.tr.Git("config", "url."+other+".insteadOf", path)
		},
		"pushInsteadOf": func(f *remoteFixture, _, path, other string) {
			f.tr.Git("config", "url."+other+".pushInsteadOf", path)
		},
	}
	forceLease := []string{"--force-with-lease=refs/heads/main", "--force-if-includes"}
	funcs := []struct {
		name   string
		remote string
		flags  []string
		run    func(f *remoteFixture, target PushTarget, state string) (string, error)
	}{
		{"PushAt", "origin", nil, func(f *remoteFixture, t PushTarget, s string) (string, error) { return f.r.PushAt(bg, t, s) }},
		{"ForcePushAt", "origin", forceLease, func(f *remoteFixture, t PushTarget, s string) (string, error) { return f.r.ForcePushAt(bg, t, s) }},
		{"PushBranchToAt", "second", nil, func(f *remoteFixture, _ PushTarget, s string) (string, error) {
			return f.r.PushBranchToAt(bg, "second", "main", s)
		}},
		{"ForcePushBranchToAt", "second", forceLease, func(f *remoteFixture, _ PushTarget, s string) (string, error) {
			return f.r.ForcePushBranchToAt(bg, "second", "main", s)
		}},
	}
	for _, fn := range funcs {
		for name, change := range changes {
			t.Run(fn.name+"/"+name, func(t *testing.T) {
				f, second := pushToFixture(t)
				f.tr.Git("push", "-q", "second", mainRefspec)
				f.tr.Git("fetch", "-q", "second")
				other := f.newBare(t, "other")
				f.tr.Git("push", "-q", other, "refs/remotes/"+fn.remote+"/main:refs/heads/main")
				f.tr.Git("commit", "-q", "--allow-empty", "-m", "newer")
				path := map[string]string{"origin": f.bare, "second": second}[fn.remote]
				target := f.target(t)
				state := stateOf(t, f, fn.remote)
				heads := []string{f.remoteHead(t), f.refOn(t, second, "refs/heads/main"), f.refOn(t, other, "refs/heads/main")}

				change(f, fn.remote, path, other)
				args := append([]string{"push", "--porcelain", "--dry-run"}, fn.flags...)
				raw, err := f.tr.GitErr(append(args, "--end-of-options", fn.remote, mainRefspec)...)
				if err != nil || !strings.Contains(raw, other) {
					t.Fatalf("raw git does not push to the other repository: %q, %v", raw, err)
				}
				out, err := fn.run(f, target, state)
				if !errors.Is(err, ErrPushRemoteChanged) || out != "" {
					t.Fatalf("run = %q, %v", out, err)
				}
				got := []string{f.remoteHead(t), f.refOn(t, second, "refs/heads/main"), f.refOn(t, other, "refs/heads/main")}
				for i := range heads {
					if heads[i] != got[i] {
						t.Errorf("repository %d changed", i)
					}
				}
			})
		}
	}
}

func TestPushBranchToAtRefusals(t *testing.T) {
	cases := []struct {
		name      string
		remote    string
		branch    string
		trap      string
		rawPushes bool
		setup     func(f *remoteFixture)
		check     func(err error) bool
	}{
		{name: "push refspec", remote: "second", branch: "main", rawPushes: true, check: isType[*PushRefspecError],
			setup: func(f *remoteFixture) { f.tr.Git("config", "remote.second.push", "refs/heads/main:refs/heads/x") }},
		{name: "mirror", remote: "second", branch: "main", check: isType[*PushMirrorError],
			setup: func(f *remoteFixture) { f.tr.Git("config", "remote.second.mirror", "true") }},
		{name: "vcs", remote: "second", branch: "main", check: isType[*PushHelperError],
			setup: func(f *remoteFixture) { f.tr.Git("config", "remote.second.vcs", "nonexistent") }},
		{name: "no url", remote: "nourl", branch: "main", trap: "nourl", rawPushes: true, check: isType[*PushNoURLError],
			setup: func(f *remoteFixture) {
				f.tr.Git("config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*")
			}},
		{name: "unknown name", remote: "nope", branch: "main", trap: "nope", rawPushes: true, check: isType[*RemoteNotFoundError]},
		{name: "dash remote", remote: "-x", branch: "main", check: isType[*BadPushNameError]},
		{name: "dotdot branch", remote: "second", branch: "a..b", check: isType[*BadPushNameError]},
		{name: "other branch is current", remote: "second", branch: "side", rawPushes: true, check: func(err error) bool { return errors.Is(err, ErrPushTargetChanged) },
			setup: func(f *remoteFixture) { f.tr.Git("branch", "side") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, second := pushToFixture(t)
			f.tr.Git("push", "-q", "second", mainRefspec)
			f.tr.Git("fetch", "-q", "second")
			f.tr.Git("commit", "-q", "--allow-empty", "-m", "newer")
			if c.setup != nil {
				c.setup(f)
			}
			watch := []string{f.bare, second}
			if c.trap != "" {
				trap := filepath.Join(f.tr.Dir, c.trap)
				f.tr.Git("init", "-q", "--bare", "-b", "main", trap)
				watch = append(watch, trap)
			}
			if c.rawPushes {
				raw := c.branch
				if raw == "side" {
					raw = "main"
				}
				if out, err := f.tr.GitErr("push", "--porcelain", "--dry-run", "--end-of-options", c.remote, "refs/heads/"+raw+":refs/heads/"+raw); err != nil || !strings.Contains(out, "refs/heads/"+raw) {
					t.Fatalf("raw git does not push: %q, %v", out, err)
				}
			}
			var before []string
			for _, w := range watch {
				before = append(before, f.tr.Git("--git-dir", w, "for-each-ref"))
			}
			for name, run := range map[string]func() (string, error){
				"PushBranchToAt":      func() (string, error) { return f.r.PushBranchToAt(bg, c.remote, c.branch, "x") },
				"ForcePushBranchToAt": func() (string, error) { return f.r.ForcePushBranchToAt(bg, c.remote, c.branch, "x") },
			} {
				if out, err := run(); err == nil || !c.check(err) || out != "" {
					t.Errorf("%s = %q, %T %v", name, out, err, err)
				}
			}
			for i, w := range watch {
				if got := f.tr.Git("--git-dir", w, "for-each-ref"); got != before[i] {
					t.Errorf("%s changed", w)
				}
			}
		})
	}
}

func TestPushRemotesForTracking(t *testing.T) {
	f, _ := pushToFixture(t)
	f.newBare(t, "mapped")
	f.tr.Git("config", "remote.mapped.fetch", "+refs/heads/*:refs/remotes/elsewhere/*")
	f.tr.Git("update-ref", "refs/remotes/elsewhere/main", "HEAD")
	f.tr.Git("config", "remote.decoy.url", f.bare)
	f.tr.Git("update-ref", "refs/remotes/decoy/main", "HEAD")
	f.newBare(t, "none")
	list, err := f.r.PushRemotesFor(bg, "main")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, p := range list {
		got[p.Name] = p.HasTracking
	}
	want := map[string]bool{"origin": true, "mapped": true, "decoy": false, "none": false, "second": false}
	if len(got) != len(want) {
		t.Fatalf("remotes = %v", got)
	}
	for name, v := range want {
		if got[name] != v {
			t.Errorf("%s: HasTracking = %v", name, got[name])
		}
	}
	list, err = f.r.PushRemotes(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.HasTracking {
			t.Errorf("%s: PushRemotes sets HasTracking", p.Name)
		}
	}
}
