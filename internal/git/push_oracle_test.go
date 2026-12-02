package git

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type gitPush struct {
	exit   int
	stderr string
	lines  []gitPushLine
}

type gitPushLine struct {
	flag, src, dst, remote string
}

// dryRunPush runs the plain git push without arguments with --dry-run and parses the porcelain output.
func dryRunPush(t *testing.T, f *remoteFixture) gitPush {
	t.Helper()
	urls := map[string]string{".": "."}
	for _, name := range strings.Fields(f.tr.Git("remote")) {
		urls[f.tr.Git("remote", "get-url", "--push", name)] = name
	}
	cmd := exec.Command("git", "push", "--dry-run", "--porcelain")
	cmd.Dir = f.tr.Dir
	cmd.Env = f.tr.Env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	res := gitPush{}
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		res.exit = ee.ExitCode()
	}
	res.stderr = strings.TrimSpace(stderr.String())
	remote := ""
	for _, line := range strings.Split(stdout.String(), "\n") {
		if url, ok := strings.CutPrefix(line, "To "); ok {
			remote = urls[url]
			if remote == "" {
				t.Fatalf("git names an unknown url %q", url)
			}
			continue
		}
		if len(line) < 2 || line[1] != '\t' {
			continue
		}
		refs, _, _ := strings.Cut(line[2:], "\t")
		src, dst, _ := strings.Cut(refs, ":")
		res.lines = append(res.lines, gitPushLine{flag: line[:1], src: src, dst: dst, remote: remote})
	}
	return res
}

type oracleCase struct {
	name string
	// mayRefuse allows g9t to refuse on purpose although git pushes the current branch.
	mayRefuse bool
	setup     func(t *testing.T, f *remoteFixture)
}

type oracleKind func(t *testing.T, f *remoteFixture, branch string)

func kindSame(t *testing.T, f *remoteFixture, branch string) {
	f.tr.Git("checkout", "-q", "-b", branch)
	f.tr.Write("f.txt", "1\n")
	f.tr.Commit("f1")
	f.tr.Git("push", "-q", "-u", "origin", branch)
	f.tr.Write("f.txt", "2\n")
	f.tr.Commit("f2")
}

func kindOther(t *testing.T, f *remoteFixture, branch string) {
	f.tr.Git("checkout", "-q", "-b", branch, "origin/main")
	f.tr.Write("f.txt", "1\n")
	f.tr.Commit("f1")
}

func kindNone(t *testing.T, f *remoteFixture, branch string) {
	f.tr.Git("checkout", "-q", "-b", branch, "main")
	f.tr.Write("f.txt", "1\n")
	f.tr.Commit("f1")
}

var oracleKinds = []struct {
	name string
	kind oracleKind
}{{"up-same", kindSame}, {"up-other", kindOther}, {"no-up", kindNone}}

// newOracleRepo makes a repository with the remotes origin and fork, both with a branch main.
func newOracleRepo(t *testing.T, branch string, kind oracleKind) *remoteFixture {
	t.Helper()
	f := newRemoteFixture(t)
	f.addFork(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("push", "-q", "fork", "main")
	kind(t, f, branch)
	return f
}

func describeGit(g gitPush, branch string) string {
	var pushes []string
	for _, l := range g.lines {
		if l.src == "refs/heads/"+branch {
			pushes = append(pushes, fmt.Sprintf("%s %s:%s", l.remote, l.src, l.dst))
		}
	}
	if len(pushes) > 0 {
		return "pushes " + strings.Join(pushes, ", ")
	}
	first, _, _ := strings.Cut(g.stderr, "\n")
	return fmt.Sprintf("nothing for the branch (exit %d) %s", g.exit, first)
}

// checkOracle compares g9t with git push --dry-run in the same repository.
func checkOracle(t *testing.T, f *remoteFixture, mayRefuse bool, table *[]string, name string) {
	t.Helper()
	g := dryRunPush(t, f)
	info, err := f.r.PushInfo(bg)
	if err != nil {
		if g.exit == 0 || len(g.lines) > 0 {
			t.Fatalf("g9t fails (%v) where git works", err)
		}
		*table = append(*table, fmt.Sprintf("%-46s | git %s | g9t error: %v", name, describeGit(g, ""), err))
		return
	}
	branch := info.Branch
	var mine []gitPushLine
	for _, l := range g.lines {
		if branch != "" && l.src == "refs/heads/"+branch {
			mine = append(mine, l)
		}
	}
	target, ok := info.Target()
	result := "no target: " + info.PushProblem
	if ok {
		result = fmt.Sprintf("target %s %s", target.Remote, target.RemoteRef)
	}
	*table = append(*table, fmt.Sprintf("%-46s | git %s | g9t %s", name, describeGit(g, branch), result))
	switch {
	case len(mine) == 1 && ok:
		if target != (PushTarget{Branch: branch, Remote: mine[0].remote, RemoteRef: mine[0].dst}) {
			t.Errorf("g9t pushes elsewhere: git %s, g9t %+v", describeGit(g, branch), target)
		}
	case len(mine) == 1 && !ok:
		if !mayRefuse || info.PushProblem == "" {
			t.Errorf("g9t refuses where git pushes (%s): problem %q, may refuse %v", describeGit(g, branch), info.PushProblem, mayRefuse)
		}
	default:
		if ok || info.PushProblem == "" {
			t.Errorf("git pushes nothing exactly once for the branch (%s), g9t: target %v, problem %q", describeGit(g, branch), ok, info.PushProblem)
		}
	}
}

func TestPushTargetOracle(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	var table []string
	modes := []string{"", "simple", "current", "upstream", "tracking", "matching", "nothing"}
	pushCfgs := []struct {
		name  string
		apply func(f *remoteFixture)
	}{
		{"origin", func(f *remoteFixture) {}},
		{"pushDefault=fork", func(f *remoteFixture) { f.tr.Git("config", "remote.pushDefault", "fork") }},
		{"pushRemote=fork", func(f *remoteFixture) { f.tr.Git("config", "branch.feature.pushRemote", "fork") }},
	}
	for _, k := range oracleKinds {
		for _, pc := range pushCfgs {
			for _, mode := range modes {
				name := fmt.Sprintf("%s/%s/default=%s", k.name, pc.name, mode)
				t.Run(name, func(t *testing.T) {
					f := newOracleRepo(t, "feature", k.kind)
					pc.apply(f)
					if mode != "" {
						f.tr.Git("config", "push.default", mode)
					}
					checkOracle(t, f, false, &table, name)
				})
			}
		}
	}
	special := []struct {
		name      string
		branch    string
		kind      oracleKind
		modes     []string
		mayRefuse bool
		setup     func(t *testing.T, f *remoteFixture)
	}{
		{name: "pull refspec first", branch: "pr/1", kind: kindNone, modes: []string{"", "current", "upstream", "matching"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("push", "-q", "origin", "main:refs/pull/1/head")
				f.tr.Git("config", "--unset-all", "remote.origin.fetch")
				f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/pull/*/head:refs/remotes/origin/pr/*")
				f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
				f.tr.Git("fetch", "-q", "origin")
				f.tr.Git("branch", "--set-upstream-to=origin/pr/1")
			}},
		{name: "push refspec on fork", branch: "feature", kind: kindOther, modes: []string{"", "current", "upstream", "matching"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "remote.pushDefault", "fork")
				f.tr.Git("config", "remote.fork.push", "refs/heads/*:refs/for/*")
			}},
		{name: "push refspec on origin", branch: "feature", kind: kindSame, modes: []string{"", "current", "upstream", "matching"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "remote.origin.push", "refs/heads/*:refs/heads/*")
			}},
		{name: "single-branch clone", branch: "feature", kind: kindSame, modes: []string{"", "current", "upstream", "matching"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "--replace-all", "remote.origin.fetch", "+refs/heads/main:refs/remotes/origin/main")
				f.tr.Git("update-ref", "-d", "refs/remotes/origin/feature")
			}},
		{name: "remote with a slash", branch: "feature", kind: kindSame, modes: []string{"", "current", "upstream", "matching"},
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("remote", "rename", "origin", "team/up") }},
		{name: "branch with a slash", branch: "topic/x", kind: kindSame, modes: []string{"", "current", "upstream", "matching"}},
		{name: "branch with a slash, other upstream", branch: "topic/x", kind: kindOther, modes: []string{"", "current", "upstream", "matching"}},
		{name: "merge is a tag", branch: "feature", kind: kindOther, modes: []string{"", "current", "upstream"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("push", "-q", "origin", "main:refs/tags/v1")
				f.tr.Git("config", "branch.feature.merge", "refs/tags/v1")
			}},
		{name: "remote with pushurl", branch: "feature", kind: kindSame, modes: []string{"", "current", "upstream", "matching"},
			setup: func(t *testing.T, f *remoteFixture) {
				other := filepath.Join(t.TempDir(), "other.git")
				f.tr.Git("init", "-q", "--bare", "-b", "main", other)
				f.tr.Git("push", "-q", other, "main")
				f.tr.Git("config", "remote.origin.pushurl", other)
			}},
		{name: "mirror origin", branch: "feature", kind: kindSame, modes: []string{"", "current"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("config", "remote.origin.mirror", "true") }},
		{name: "mirror fork", branch: "feature", kind: kindSame, modes: []string{"", "current"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "remote.pushDefault", "fork")
				f.tr.Git("config", "remote.fork.mirror", "true")
			}},
		{name: "detached head", branch: "feature", kind: kindSame, modes: []string{"", "current"},
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("checkout", "-q", "--detach") }},
		{name: "local upstream", branch: "feature", kind: kindNone, modes: []string{"", "current", "upstream", "matching"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("branch", "--set-upstream-to=main") }},
		{name: "matching, fork has the branch", branch: "feature", kind: kindSame, modes: []string{"matching"},
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "remote.pushDefault", "fork")
				f.tr.Git("push", "-q", "fork", "feature")
			}},
		{name: "matching, tracking ref missing", branch: "feature", kind: kindSame, modes: []string{"matching"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("update-ref", "-d", "refs/remotes/origin/feature") }},
		{name: "no remote", branch: "feature", kind: kindNone, modes: []string{"", "current"},
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("remote", "remove", "origin")
				f.tr.Git("remote", "remove", "fork")
			}},
		{name: "push remote does not exist", branch: "feature", kind: kindSame, modes: []string{"", "current"},
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("config", "remote.pushDefault", "nope") }},
		{name: "unknown push.default", branch: "feature", kind: kindSame, modes: []string{"bogus", "Current"}},
		{name: "autoSetupRemote, no upstream", branch: "feature", kind: kindNone, modes: []string{"", "simple", "current", "upstream", "tracking", "matching", "nothing"},
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("config", "push.autoSetupRemote", "true") }},
		{name: "autoSetupRemote, pushDefault=fork", branch: "feature", kind: kindNone, modes: []string{"", "simple", "current", "upstream"},
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "push.autoSetupRemote", "true")
				f.tr.Git("config", "remote.pushDefault", "fork")
			}},
		{name: "autoSetupRemote, pushRemote=fork", branch: "feature", kind: kindNone, modes: []string{"", "simple", "current", "upstream"},
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "push.autoSetupRemote", "true")
				f.tr.Git("config", "branch.feature.pushRemote", "fork")
			}},
		{name: "autoSetupRemote, upstream elsewhere", branch: "feature", kind: kindOther, modes: []string{"", "simple"},
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("config", "push.autoSetupRemote", "true") }},
		{name: "autoSetupRemote, no origin, one remote", branch: "feature", kind: kindNone, modes: []string{"", "simple"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "push.autoSetupRemote", "true")
				f.tr.Git("remote", "rename", "origin", "up")
				f.tr.Git("remote", "remove", "fork")
			}},
		{name: "autoSetupRemote, no origin, two remotes", branch: "feature", kind: kindNone, modes: []string{"", "simple"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) {
				f.tr.Git("config", "push.autoSetupRemote", "true")
				f.tr.Git("remote", "rename", "origin", "up")
			}},
		{name: "no origin, one remote", branch: "feature", kind: kindNone, modes: []string{"", "current"}, mayRefuse: true,
			setup: func(t *testing.T, f *remoteFixture) { f.tr.Git("remote", "rename", "origin", "up") }},
	}
	for _, s := range special {
		for _, mode := range s.modes {
			name := fmt.Sprintf("%s/default=%s", s.name, mode)
			t.Run(name, func(t *testing.T) {
				f := newOracleRepo(t, s.branch, s.kind)
				if s.setup != nil {
					s.setup(t, f)
				}
				if mode != "" {
					f.tr.Git("config", "push.default", mode)
				}
				checkOracle(t, f, s.mayRefuse, &table, name)
			})
		}
	}
	t.Log("\n" + strings.Join(table, "\n"))
}
