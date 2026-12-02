package git

import (
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

func remoteState(f *remoteFixture, branch string) string {
	var parts []string
	for _, name := range strings.Fields(f.tr.Git("remote")) {
		url := strings.TrimSpace(f.tr.Git("remote", "get-url", "--push", name))
		heads := strings.Fields(f.tr.Git("ls-remote", "--heads", url))
		parts = append(parts, name+"="+strings.Join(heads, ","))
	}
	sort.Strings(parts)
	cmd := exec.Command("git", "config", "--get-all", "branch."+branch+".remote")
	cmd.Dir, cmd.Env = f.tr.Dir, f.tr.Env()
	rem, _ := cmd.Output()
	cmd = exec.Command("git", "config", "--get-all", "branch."+branch+".merge")
	cmd.Dir, cmd.Env = f.tr.Dir, f.tr.Env()
	mer, _ := cmd.Output()
	up := strings.TrimSpace(string(rem)) + "|" + strings.TrimSpace(string(mer))
	return strings.Join(parts, ";") + " up=" + up
}

// g9tPush does what pushBranch does in the UI.
func g9tPush(t *testing.T, f *remoteFixture) (acted bool, desc string) {
	t.Helper()
	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	branch := info.Branch
	switch {
	case info.HasUpstream:
		target, ok := info.Target()
		if !ok {
			return false, "refuse: " + info.PushProblem
		}
		_, err = f.r.Push(bg, target)
		return true, fmt.Sprintf("Push %+v err=%v", target, err)
	case info.AutoSetup && info.PushRemote != "":
		_, err = f.r.PushSetUpstream(bg, info.PushRemote, branch)
		return true, fmt.Sprintf("autosetup -u %s err=%v", info.PushRemote, err)
	case len(info.Remotes) == 1:
		_, err = f.r.PushSetUpstream(bg, info.Remotes[0], branch)
		return true, fmt.Sprintf("first -u %s err=%v", info.Remotes[0], err)
	}
	return false, "warn remotes=" + fmt.Sprint(info.Remotes)
}

func gitPlainPush(f *remoteFixture) {
	cmd := exec.Command("git", "push")
	cmd.Dir, cmd.Env = f.tr.Dir, f.tr.Env()
	_ = cmd.Run()
}

func TestAutoSetupMatchesGit(t *testing.T) {
	type cfg struct {
		name  string
		kind  oracleKind
		setup func(f *remoteFixture)
	}
	auto := func(v string) func(f *remoteFixture) {
		return func(f *remoteFixture) { f.tr.Git("config", "push.autoSetupRemote", v) }
	}
	var cases []cfg
	for _, v := range []string{"true", "yes", "on", "1"} {
		cases = append(cases, cfg{"bool-" + v, kindNone, auto(v)})
	}
	for _, mode := range []string{"simple", "current", "upstream", "nothing", "matching"} {
		for _, extra := range []string{"none", "pushDefault", "pushRemote"} {
			mode, extra := mode, extra
			cases = append(cases, cfg{"mode-" + mode + "-" + extra, kindNone, func(f *remoteFixture) {
				f.tr.Git("config", "push.autoSetupRemote", "true")
				f.tr.Git("config", "push.default", mode)
				switch extra {
				case "pushDefault":
					f.tr.Git("config", "remote.pushDefault", "fork")
				case "pushRemote":
					f.tr.Git("config", "branch.feature.pushRemote", "fork")
				}
			}})
		}
	}
	cases = append(cases,
		cfg{"remote-no-merge", kindNone, func(f *remoteFixture) {
			f.tr.Git("config", "push.autoSetupRemote", "true")
			f.tr.Git("config", "branch.feature.remote", "origin")
		}},
		cfg{"remote-fork-no-merge", kindNone, func(f *remoteFixture) {
			f.tr.Git("config", "push.autoSetupRemote", "true")
			f.tr.Git("config", "branch.feature.remote", "fork")
		}},
		cfg{"merge-no-remote", kindNone, func(f *remoteFixture) {
			f.tr.Git("config", "push.autoSetupRemote", "true")
			f.tr.Git("config", "branch.feature.merge", "refs/heads/feature")
		}},
		cfg{"upstream-exists", kindOther, auto("true")},
		cfg{"no-origin-two-remotes", kindNone, func(f *remoteFixture) {
			f.tr.Git("config", "push.autoSetupRemote", "true")
			f.tr.Git("remote", "rename", "origin", "up")
		}},
		cfg{"no-origin-pushDefault-fork", kindNone, func(f *remoteFixture) {
			f.tr.Git("config", "push.autoSetupRemote", "true")
			f.tr.Git("remote", "rename", "origin", "up")
			f.tr.Git("config", "remote.pushDefault", "fork")
		}},
		cfg{"false", kindNone, auto("false")},
	)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newOracleRepo(t, "feature", c.kind)
			c.setup(a)
			gitPlainPush(a)
			want := remoteState(a, "feature")

			b := newOracleRepo(t, "feature", c.kind)
			c.setup(b)
			before := remoteState(b, "feature")
			acted, desc := g9tPush(t, b)
			if !acted {
				t.Skipf("g9t refuses (%s); git ends: %s", desc, want)
			}
			if got := remoteState(b, "feature"); got != want {
				t.Errorf("%s\n before: %s\n git:    %s\n g9t:    %s", desc, before, want, got)
			}
		})
	}
}

func TestAutoSetupFlagNotSetForMatchingOrNothing(t *testing.T) {
	for _, mode := range []string{"matching", "nothing"} {
		t.Run(mode, func(t *testing.T) {
			f := newOracleRepo(t, "feature", kindNone)
			f.tr.Git("config", "push.autoSetupRemote", "true")
			f.tr.Git("config", "push.default", mode)
			info, err := f.r.PushInfo(bg)
			if err != nil {
				t.Fatal(err)
			}
			if info.AutoSetup {
				t.Errorf("AutoSetup true with push.default=%s", mode)
			}
		})
	}
}
