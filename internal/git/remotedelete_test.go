package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// delFixture makes a repository with the remote origin (a bare repository) that holds main.
func delFixture(t *testing.T) *remoteFixture {
	t.Helper()
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "origin", "main")
	return f
}

// branchOn makes the branch name on the remote and in the local repository, with its own commit.
func branchOn(t *testing.T, tr *testutil.Repo, remote, name string) {
	t.Helper()
	tr.Git("checkout", "-q", "-b", name, "main")
	tr.Write("f.txt", name+"\n")
	tr.Commit("commit of " + name)
	tr.Git("push", "-q", remote, name)
	tr.Git("checkout", "-q", "main")
}

func wantOf(t *testing.T, tr *testutil.Repo, names ...string) []RefAt {
	t.Helper()
	var want []RefAt
	for _, name := range names {
		ref := "refs/remotes/" + name
		want = append(want, RefAt{Ref: ref, Hash: tr.Git("rev-parse", ref)})
	}
	return want
}

func checkOK(t *testing.T, f *remoteFixture, names ...string) []RemoteBranch {
	t.Helper()
	got, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, names...))
	if err != nil {
		t.Fatalf("check %v: %v", names, err)
	}
	return got
}

func (f *remoteFixture) newBare(t *testing.T, remote string) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), remote+".git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", bare)
	f.tr.Git("config", "remote."+remote+".url", bare)
	f.tr.Git("config", "remote."+remote+".fetch", "+refs/heads/*:refs/remotes/"+remote+"/*")
	return bare
}

// otherClone makes a second repository that follows the remote.
func (f *remoteFixture) otherClone(t *testing.T, branch string) *testutil.Repo {
	t.Helper()
	o := testutil.NewRepo(t)
	o.Git("remote", "add", "origin", f.bare)
	o.Git("fetch", "-q", "origin")
	o.Git("checkout", "-q", "-b", branch, "origin/"+branch)
	return o
}

func (f *remoteFixture) hasTracking(ref string) bool {
	_, err := f.tr.GitErr("rev-parse", "--verify", "-q", ref)
	return err == nil
}

func writeGitHook(t *testing.T, gitDir, name, body string) {
	t.Helper()
	dir := filepath.Join(gitDir, "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteBranchDeleteOne(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "y")
	got := checkOK(t, f, "origin/x")
	hash := f.tr.Git("rev-parse", "origin/x")
	want := RemoteBranch{Tracking: "refs/remotes/origin/x", Name: "origin/x", Remote: "origin", Ref: "refs/heads/x", Hash: hash, Short: hash[:7], Subject: "commit of x"}
	if len(got) != 1 || got[0].Tracking != want.Tracking || got[0].Name != want.Name || got[0].Remote != want.Remote ||
		got[0].Ref != want.Ref || got[0].Hash != want.Hash || got[0].Subject != want.Subject || got[0].Short == "" || !strings.HasPrefix(hash, got[0].Short) {
		t.Fatalf("check = %+v, want %+v", got, want)
	}
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err != nil {
		t.Fatalf("run: %v: %s", err, out)
	}
	if len(done) != 1 || done[0].Name != "origin/x" {
		t.Errorf("done = %+v", done)
	}
	if f.has(t, f.bare, "refs/heads/x") {
		t.Error("the branch stays on the remote")
	}
	if !f.has(t, f.bare, "refs/heads/y") {
		t.Error("the other branch is gone on the remote")
	}
	if f.hasTracking("refs/remotes/origin/x") {
		t.Error("the remote-tracking ref stays")
	}
	if !f.hasTracking("refs/remotes/origin/y") {
		t.Error("the other remote-tracking ref is gone")
	}
	if f.tr.Git("rev-parse", "x") != hash {
		t.Error("the local branch changed")
	}
}

func TestRemoteBranchDeleteCheckNeedsNoNetwork(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("config", "remote.origin.url", filepath.Join(t.TempDir(), "missing.git"))
	got := checkOK(t, f, "origin/x")
	if len(got) != 1 {
		t.Errorf("check = %+v", got)
	}
}

func TestRemoteBranchDeleteOrderOfRequest(t *testing.T) {
	f := delFixture(t)
	for _, n := range []string{"a", "b", "c"} {
		branchOn(t, f.tr, "origin", n)
	}
	got := checkOK(t, f, "origin/c", "origin/a", "origin/b")
	if got[0].Name != "origin/c" || got[1].Name != "origin/a" || got[2].Name != "origin/b" {
		t.Errorf("order = %+v", got)
	}
}

func TestRemoteBranchDeleteLeaseRefusesMovedBranch(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	other := f.otherClone(t, "x")
	other.Write("g.txt", "more\n")
	moved := other.Commit("moved")
	other.Git("push", "-q", "origin", "x")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil || len(done) != 0 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if !strings.Contains(out, "stale info") {
		t.Errorf("output = %q", out)
	}
	if pushed(f, "x") != moved {
		t.Error("the branch changed on the remote")
	}
	if !f.hasTracking("refs/remotes/origin/x") {
		t.Error("the remote-tracking ref is gone")
	}
}

func TestRemoteBranchDeleteAlreadyGoneOnRemote(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	f.tr.Git("--git-dir", f.bare, "branch", "-q", "-D", "x")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	t.Logf("git on a branch that is already gone: err=%v out=%q", err, out)
	if err == nil || len(done) != 0 {
		t.Fatalf("run = %v, %v", done, err)
	}
	if !strings.Contains(out, "stale info") {
		t.Errorf("output = %q", out)
	}
	if !f.hasTracking("refs/remotes/origin/x") {
		t.Error("the stale remote-tracking ref is gone")
	}
}

func TestRemoteBranchDeleteAtomicThree(t *testing.T) {
	f := delFixture(t)
	for _, n := range []string{"a", "b", "c", "keep"} {
		branchOn(t, f.tr, "origin", n)
	}
	got := checkOK(t, f, "origin/a", "origin/b", "origin/c")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err != nil || len(done) != 3 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	for _, n := range []string{"a", "b", "c"} {
		if f.has(t, f.bare, "refs/heads/"+n) || f.hasTracking("refs/remotes/origin/"+n) {
			t.Errorf("%s is not deleted", n)
		}
	}
	if !f.has(t, f.bare, "refs/heads/keep") {
		t.Error("keep is gone")
	}
}

func TestRemoteBranchDeleteAtomicOneMoved(t *testing.T) {
	f := delFixture(t)
	for _, n := range []string{"a", "b", "c"} {
		branchOn(t, f.tr, "origin", n)
	}
	got := checkOK(t, f, "origin/a", "origin/b", "origin/c")
	other := f.otherClone(t, "b")
	other.Write("g.txt", "more\n")
	other.Commit("moved")
	other.Git("push", "-q", "origin", "b")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil || len(done) != 0 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	for _, n := range []string{"a", "b", "c"} {
		if !f.has(t, f.bare, "refs/heads/"+n) {
			t.Errorf("%s is deleted on the remote", n)
		}
	}
}

func TestRemoteBranchDeleteTwoRemotesSecondFails(t *testing.T) {
	f := delFixture(t)
	second := f.newBare(t, "second")
	branchOn(t, f.tr, "origin", "a")
	branchOn(t, f.tr, "origin", "b")
	branchOn(t, f.tr, "second", "c")
	writeGitHook(t, second, "pre-receive", "exit 1")
	got := checkOK(t, f, "origin/a", "second/c", "origin/b")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil {
		t.Fatalf("no error: %s", out)
	}
	if len(done) != 2 || done[0].Name != "origin/a" || done[1].Name != "origin/b" {
		t.Errorf("done = %+v", done)
	}
	if f.has(t, f.bare, "refs/heads/a") || f.has(t, f.bare, "refs/heads/b") {
		t.Error("the first remote keeps a branch")
	}
	if !f.has(t, second, "refs/heads/c") || !f.hasTracking("refs/remotes/second/c") {
		t.Error("the second remote lost the branch")
	}
}

func TestRemoteBranchDeleteTwoRemotesInOrderOfFirstBranch(t *testing.T) {
	f := delFixture(t)
	second := f.newBare(t, "second")
	branchOn(t, f.tr, "origin", "a")
	branchOn(t, f.tr, "second", "c")
	writeGitHook(t, f.bare, "pre-receive", "exit 1")
	got := checkOK(t, f, "second/c", "origin/a")
	done, _, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil || len(done) != 1 || done[0].Name != "second/c" {
		t.Fatalf("done = %+v, err = %v", done, err)
	}
	if f.has(t, second, "refs/heads/c") {
		t.Error("second/c stays")
	}
}

func TestRemoteBranchDeleteNameWithSlashes(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "feature/a/b")
	got := checkOK(t, f, "origin/feature/a/b")
	if got[0].Remote != "origin" || got[0].Ref != "refs/heads/feature/a/b" {
		t.Fatalf("check = %+v", got)
	}
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err != nil || len(done) != 1 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if f.has(t, f.bare, "refs/heads/feature/a/b") || f.hasTracking("refs/remotes/origin/feature/a/b") {
		t.Error("the branch stays")
	}
}

func TestRemoteBranchDeleteRemoteNameWithSlash(t *testing.T) {
	f := delFixture(t)
	up := f.newBare(t, "up")
	stream := f.newBare(t, "up/stream")
	branchOn(t, f.tr, "up", "y")
	branchOn(t, f.tr, "up/stream", "x")

	got := checkOK(t, f, "up/y")
	if got[0].Remote != "up" || got[0].Ref != "refs/heads/y" {
		t.Fatalf("check up/y = %+v", got)
	}
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "up/stream/x"))
	var ue *UnknownRemoteError
	if !errors.As(err, &ue) || err.Error() != "g9t cannot find the remote of up/stream/x." {
		t.Errorf("ambiguous ref: err = %v", err)
	}
	if done, _, err := f.r.RemoteBranchDeleteRun(bg, got); err != nil || len(done) != 1 {
		t.Fatalf("run = %v, %v", done, err)
	}
	if f.has(t, up, "refs/heads/y") || !f.has(t, stream, "refs/heads/x") {
		t.Error("the wrong remote lost a branch")
	}

	f.tr.Git("remote", "remove", "up")
	got = checkOK(t, f, "up/stream/x")
	if got[0].Remote != "up/stream" || got[0].Ref != "refs/heads/x" {
		t.Fatalf("check up/stream/x = %+v", got)
	}
	if done, out, err := f.r.RemoteBranchDeleteRun(bg, got); err != nil || len(done) != 1 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if f.has(t, stream, "refs/heads/x") || f.hasTracking("refs/remotes/up/stream/x") {
		t.Error("the branch stays")
	}
}

func TestRemoteBranchDeleteNonStandardRefspec(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("config", "--unset-all", "remote.origin.fetch")
	f.tr.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/mirror/*")
	f.tr.Git("fetch", "-q", "origin")
	got := checkOK(t, f, "origin/mirror/x")
	if got[0].Remote != "origin" || got[0].Ref != "refs/heads/x" {
		t.Fatalf("check = %+v", got)
	}
	if _, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/x")); !errors.As(err, new(*UnknownRemoteError)) {
		t.Errorf("a stale standard ref: err = %v", err)
	}
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err != nil || len(done) != 1 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if f.has(t, f.bare, "refs/heads/x") || f.hasTracking("refs/remotes/origin/mirror/x") {
		t.Error("the branch or its remote-tracking ref stays")
	}
}

func TestRemoteBranchDeleteTwoFetchRefspecs(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "y")
	f.tr.Git("config", "--unset-all", "remote.origin.fetch")
	f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/heads/x:refs/remotes/origin/only-x")
	f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/heads/y:refs/remotes/origin/other/y")
	f.tr.Git("fetch", "-q", "origin")
	got := checkOK(t, f, "origin/only-x", "origin/other/y")
	if got[0].Ref != "refs/heads/x" || got[1].Ref != "refs/heads/y" {
		t.Fatalf("check = %+v", got)
	}
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err != nil || len(done) != 2 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if f.has(t, f.bare, "refs/heads/x") || f.has(t, f.bare, "refs/heads/y") {
		t.Error("a branch stays")
	}
}

func TestRemoteBranchDeleteRefusesDisagreeingRefspecs(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "only-x")
	f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/heads/x:refs/remotes/origin/only-x")
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/only-x"))
	if !errors.As(err, new(*UnknownRemoteError)) {
		t.Errorf("err = %v", err)
	}
}

func TestRemoteBranchDeleteRefspecOutsideHeads(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("tag", "v1", "x")
	f.tr.Git("push", "-q", "origin", "v1")
	f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/tags/*:refs/remotes/origin/tags/*")
	f.tr.Git("fetch", "-q", "origin")
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/tags/v1"))
	if !errors.As(err, new(*UnknownRemoteError)) {
		t.Errorf("err = %v", err)
	}
}

func TestRemoteBranchDeleteNegativeRefspec(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("config", "--add", "remote.origin.fetch", "^refs/heads/x")
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/x"))
	if !errors.As(err, new(*UnknownRemoteError)) {
		t.Errorf("err = %v", err)
	}
}

func TestRemoteBranchDeleteTwoRefsOneTarget(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("config", "--add", "remote.origin.fetch", "+refs/heads/x:refs/remotes/origin/copy")
	f.tr.Git("fetch", "-q", "origin")
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/x", "origin/copy"))
	if err == nil || errors.Is(err, ErrBranchesChanged) {
		t.Errorf("err = %v", err)
	}
}

func TestRemoteBranchDeleteRefusesHEAD(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("remote", "set-head", "origin", "main")
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/HEAD"))
	var ne *NotBranchError
	if !errors.As(err, &ne) || err.Error() != "origin/HEAD is not a branch. g9t does not delete it." {
		t.Errorf("HEAD: err = %v", err)
	}
	_, err = f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/main"))
	var de *DefaultBranchError
	if !errors.As(err, &de) || err.Error() != "origin/main is the default branch of the remote. g9t does not delete it." {
		t.Errorf("default: err = %v", err)
	}
	if got := checkOK(t, f, "origin/x"); len(got) != 1 {
		t.Errorf("other branch: %+v", got)
	}
	if _, _, err := f.r.RemoteBranchDeleteRun(bg, []RemoteBranch{{Tracking: "refs/remotes/origin/main", Name: "origin/main", Remote: "origin", Ref: "refs/heads/main", Hash: f.tr.Git("rev-parse", "origin/main")}}); !errors.As(err, &de) {
		t.Errorf("run of default: err = %v", err)
	}
	if !f.has(t, f.bare, "refs/heads/main") {
		t.Error("main is gone on the remote")
	}
}

func TestRemoteBranchDeleteWithoutOriginHEAD(t *testing.T) {
	f := delFixture(t)
	if f.hasTracking("refs/remotes/origin/HEAD") {
		t.Fatal("origin/HEAD exists")
	}
	got := checkOK(t, f, "origin/main")
	if len(got) != 1 || got[0].Ref != "refs/heads/main" {
		t.Errorf("check = %+v", got)
	}
}

func TestRemoteBranchDeleteRefusesLocalAndBadRequests(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	hash := f.tr.Git("rev-parse", "origin/x")
	tracking := "refs/remotes/origin/x"
	for name, want := range map[string][]RefAt{
		"local branch": {{Ref: "refs/heads/x", Hash: hash}},
		"tag":          {{Ref: "refs/tags/v1", Hash: hash}},
		"bare prefix":  {{Ref: "refs/remotes/", Hash: hash}},
		"empty":        nil,
		"duplicate":    {{Ref: tracking, Hash: hash}, {Ref: tracking, Hash: hash}},
	} {
		got, err := f.r.RemoteBranchDeleteCheck(bg, want)
		if err == nil || got != nil || errors.Is(err, ErrBranchesChanged) {
			t.Errorf("%s: got %v, err %v", name, got, err)
		}
	}
	for name, want := range map[string][]RefAt{
		"missing":    {{Ref: "refs/remotes/origin/none", Hash: hash}},
		"other hash": {{Ref: tracking, Hash: f.tr.Git("rev-parse", "main")}},
		"no hash":    {{Ref: tracking}},
		"short hash": {{Ref: tracking, Hash: hash[:7]}},
	} {
		if _, err := f.r.RemoteBranchDeleteCheck(bg, want); !errors.Is(err, ErrBranchesChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestRemoteBranchDeleteRefusesBadRemoteName(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("config", "remote.-evil.url", f.bare)
	f.tr.Git("config", "remote.-evil.fetch", "+refs/heads/*:refs/remotes/-evil/*")
	f.tr.Git("fetch", "-q", "origin")
	f.tr.Git("update-ref", "refs/remotes/-evil/x", f.tr.Git("rev-parse", "origin/x"))
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "-evil/x"))
	if !errors.As(err, new(*UnknownRemoteError)) {
		t.Errorf("err = %v", err)
	}
}

func TestRemoteBranchDeleteMovedBetweenCheckAndRun(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "y")
	got := checkOK(t, f, "origin/x", "origin/y")
	other := f.otherClone(t, "y")
	other.Write("g.txt", "more\n")
	other.Commit("moved")
	other.Git("push", "-q", "origin", "y")
	f.tr.Git("fetch", "-q", "origin")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if !errors.Is(err, ErrBranchesChanged) || len(done) != 0 || out != "" {
		t.Fatalf("run = %v, %v, %q", done, err, out)
	}
	if !f.has(t, f.bare, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/y") {
		t.Error("a branch is deleted")
	}
}

func TestRemoteBranchDeleteGoneBetweenCheckAndRun(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	f.tr.Git("update-ref", "-d", "refs/remotes/origin/x")
	if _, _, err := f.r.RemoteBranchDeleteRun(bg, got); !errors.Is(err, ErrBranchesChanged) {
		t.Errorf("err = %v", err)
	}
	if !f.has(t, f.bare, "refs/heads/x") {
		t.Error("the branch is deleted")
	}
}

func TestRemoteBranchDeleteMappingChangedBetweenCheckAndRun(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	f.tr.Git("config", "--unset-all", "remote.origin.fetch")
	f.tr.Git("config", "remote.origin.fetch", "+refs/heads/other/*:refs/remotes/origin/*")
	if _, _, err := f.r.RemoteBranchDeleteRun(bg, got); !errors.Is(err, ErrBranchesChanged) && !errors.As(err, new(*UnknownRemoteError)) {
		t.Errorf("err = %v", err)
	}
	f.tr.Git("config", "--unset-all", "remote.origin.fetch")
	f.tr.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	got[0].Ref = "refs/heads/main"
	if _, _, err := f.r.RemoteBranchDeleteRun(bg, got); !errors.Is(err, ErrBranchesChanged) {
		t.Errorf("forged ref: err = %v", err)
	}
	if !f.has(t, f.bare, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/main") {
		t.Error("a branch is deleted")
	}
}

func TestRemoteBranchDeletePrePushHookBlocks(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	writeGitHook(t, filepath.Join(f.tr.Dir, ".git"), "pre-push", "echo blocked by hook >&2\nexit 1")
	got := checkOK(t, f, "origin/x")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil || len(done) != 0 || !strings.Contains(out, "blocked by hook") {
		t.Fatalf("run = %v, %v, %q", done, err, out)
	}
	if !f.has(t, f.bare, "refs/heads/x") || !f.hasTracking("refs/remotes/origin/x") {
		t.Error("the hook did not block the delete")
	}
}

func TestRemoteBranchDeleteMirrorConfigIsRefused(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "y")
	f.tr.Git("config", "remote.origin.mirror", "true")
	got := checkOK(t, f, "origin/x")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil || len(done) != 0 || !strings.Contains(out, "mirror") {
		t.Fatalf("run = %v, %v, %q", done, err, out)
	}
	if !f.has(t, f.bare, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/y") || !f.has(t, f.bare, "refs/heads/main") {
		t.Error("the remote lost a branch")
	}
}

func TestRemoteBranchDeletePushConfigDoesNotWiden(t *testing.T) {
	f := delFixture(t)
	for _, n := range []string{"x", "y", "z"} {
		branchOn(t, f.tr, "origin", n)
	}
	f.tr.Git("tag", "-a", "-m", "release", "v1", "y")
	f.tr.Git("config", "remote.origin.push", "+refs/heads/*:refs/heads/*")
	f.tr.Git("config", "push.default", "matching")
	f.tr.Git("config", "push.followTags", "true")
	f.tr.Git("config", "remote.pushDefault", "origin")
	f.tr.Git("checkout", "-q", "y")
	f.tr.Write("f.txt", "local only\n")
	f.tr.Commit("local work")
	f.tr.Git("checkout", "-q", "main")
	remoteY := pushed(f, "refs/heads/y")
	got := checkOK(t, f, "origin/x")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err != nil || len(done) != 1 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if f.has(t, f.bare, "refs/heads/x") {
		t.Error("x stays")
	}
	if pushed(f, "refs/heads/y") != remoteY || !f.has(t, f.bare, "refs/heads/z") {
		t.Error("the push config widened the push")
	}
	if f.has(t, f.bare, "refs/tags/v1") {
		t.Error("a tag went to the remote")
	}
}

func TestRemoteBranchDeletePushurlLeaseProtectsOtherRepository(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", elsewhere)
	f.tr.Git("push", "-q", elsewhere, "main")
	f.tr.Git("checkout", "-q", "-b", "tmp", "main")
	f.tr.Write("f.txt", "different x\n")
	f.tr.Commit("different x")
	f.tr.Git("push", "-q", elsewhere, "tmp:x")
	f.tr.Git("checkout", "-q", "main")
	f.tr.Git("config", "remote.origin.pushurl", elsewhere)
	got := checkOK(t, f, "origin/x")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil || len(done) != 0 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if !f.has(t, elsewhere, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/x") {
		t.Error("a branch is deleted")
	}
}

func TestRemoteBranchDeletePushurlWithSameCommitDeletesThere(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	elsewhere := filepath.Join(t.TempDir(), "copy.git")
	f.tr.Git("clone", "-q", "--bare", f.bare, elsewhere)
	f.tr.Git("config", "remote.origin.pushurl", elsewhere)
	got := checkOK(t, f, "origin/x")
	if got[0].URL != f.bare || got[0].PushURL != elsewhere {
		t.Errorf("URL = %q, PushURL = %q", got[0].URL, got[0].PushURL)
	}
	if _, out, err := f.r.RemoteBranchDeleteRun(bg, got); err != nil {
		t.Fatalf("run: %v: %s", err, out)
	}
	if f.has(t, elsewhere, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/x") {
		t.Error("git did not follow pushurl")
	}
}

func TestRemoteBranchDeletePushInsteadOfLeaseProtects(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
	f.tr.Git("init", "-q", "--bare", "-b", "main", elsewhere)
	f.tr.Git("push", "-q", elsewhere, "main")
	f.tr.Git("push", "-q", elsewhere, "main:x")
	f.tr.Git("config", "url."+elsewhere+".pushInsteadOf", f.bare)
	got := checkOK(t, f, "origin/x")
	done, out, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil || len(done) != 0 {
		t.Fatalf("run = %v, %v: %s", done, err, out)
	}
	if !f.has(t, elsewhere, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/x") {
		t.Error("a branch is deleted")
	}
}

func TestRemoteBranchDeleteRefusesRemoteWithoutURL(t *testing.T) {
	f := delFixture(t)
	vendor := filepath.Join(f.tr.Dir, "vendor")
	f.tr.Git("init", "-q", "--bare", "-b", "main", vendor)
	f.tr.Git("push", "-q", vendor, "main", "main:x")
	f.tr.Git("config", "remote.vendor.fetch", "+refs/heads/*:refs/remotes/vendor/*")
	f.tr.Git("update-ref", "refs/remotes/vendor/x", "main")
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "vendor/x"))
	var ne *NoRemoteURLError
	if !errors.As(err, &ne) || ne.Remote != "vendor" {
		t.Fatalf("check = %v", err)
	}
	if want := "The remote vendor has no URL. g9t does not delete a branch on it."; err.Error() != want {
		t.Errorf("text = %q", err.Error())
	}
	b := RemoteBranch{Tracking: "refs/remotes/vendor/x", Name: "vendor/x", Remote: "vendor", Ref: "refs/heads/x", Hash: f.tr.Git("rev-parse", "vendor/x")}
	done, _, err := f.r.RemoteBranchDeleteRun(bg, []RemoteBranch{b})
	if !errors.As(err, &ne) || len(done) != 0 {
		t.Errorf("run = %v, %v", done, err)
	}
	if !f.has(t, vendor, "refs/heads/x") {
		t.Errorf("the push went to the directory %s", vendor)
	}
}

func TestRemoteBranchDeleteRefusesTwoPushURLs(t *testing.T) {
	for _, key := range []string{"pushurl", "url"} {
		t.Run(key, func(t *testing.T) {
			f := delFixture(t)
			branchOn(t, f.tr, "origin", "x")
			other := filepath.Join(t.TempDir(), "other.git")
			f.tr.Git("init", "-q", "--bare", "-b", "main", other)
			f.tr.Git("push", "-q", other, "main")
			f.tr.Git("config", "--add", "remote.origin."+key, other)
			if key == "pushurl" {
				f.tr.Git("config", "--add", "remote.origin.pushurl", f.bare)
			}
			_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "origin/x"))
			var pe *PushURLCountError
			if !errors.As(err, &pe) || pe.Remote != "origin" {
				t.Fatalf("check = %v", err)
			}
			if want := "The remote origin has more than one push URL. g9t does not delete a branch on it."; err.Error() != want {
				t.Errorf("text = %q", err.Error())
			}
			b := RemoteBranch{Tracking: "refs/remotes/origin/x", Name: "origin/x", Remote: "origin", Ref: "refs/heads/x", Hash: f.tr.Git("rev-parse", "origin/x")}
			if done, _, err := f.r.RemoteBranchDeleteRun(bg, []RemoteBranch{b}); !errors.As(err, &pe) || len(done) != 0 {
				t.Errorf("run = %v, %v", done, err)
			}
			if !f.has(t, f.bare, "refs/heads/x") || !f.hasTracking("refs/remotes/origin/x") {
				t.Error("something is deleted")
			}
		})
	}
}

func TestRemoteBranchDeleteURLChangedBetweenCheckAndRun(t *testing.T) {
	for _, key := range []string{"url", "pushurl"} {
		t.Run(key, func(t *testing.T) {
			f := delFixture(t)
			branchOn(t, f.tr, "origin", "x")
			if key == "pushurl" {
				f.tr.Git("config", "remote.origin.pushurl", f.bare)
			}
			got := checkOK(t, f, "origin/x")
			copyOf := filepath.Join(t.TempDir(), "copy.git")
			f.tr.Git("clone", "-q", "--bare", f.bare, copyOf)
			f.tr.Git("config", "remote.origin."+key, copyOf)
			done, _, err := f.r.RemoteBranchDeleteRun(bg, got)
			if !errors.Is(err, ErrBranchesChanged) || len(done) != 0 {
				t.Fatalf("run = %v, %v", done, err)
			}
			if !f.has(t, f.bare, "refs/heads/x") || !f.has(t, copyOf, "refs/heads/x") {
				t.Error("a branch is deleted")
			}
		})
	}
}

func TestRemoteBranchDeletePushInsteadOfShowsPushURL(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	copyOf := filepath.Join(t.TempDir(), "copy.git")
	f.tr.Git("clone", "-q", "--bare", f.bare, copyOf)
	f.tr.Git("config", "url."+copyOf+".pushInsteadOf", f.bare)
	got := checkOK(t, f, "origin/x")
	if got[0].URL != f.bare || got[0].PushURL != copyOf {
		t.Errorf("URL = %q, PushURL = %q", got[0].URL, got[0].PushURL)
	}
	if _, out, err := f.r.RemoteBranchDeleteRun(bg, got); err != nil {
		t.Fatalf("run: %v: %s", err, out)
	}
	if f.has(t, copyOf, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/x") {
		t.Error("the push did not follow pushInsteadOf")
	}
}

func TestRemoteBranchDeleteSameURLHasNoPushURL(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	if got[0].URL != f.bare || got[0].PushURL != "" {
		t.Errorf("URL = %q, PushURL = %q", got[0].URL, got[0].PushURL)
	}
}

func TestRemoteBranchDeleteURLsHaveNoCredentials(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	f.tr.Git("config", "remote.origin.url", "https://user:secret-token@example.invalid/p.git")
	f.tr.Git("config", "remote.origin.pushurl", "ssh://deploy:secret-pass@example.invalid/p.git")
	got := checkOK(t, f, "origin/x")
	if got[0].URL != "https://example.invalid/p.git" || got[0].PushURL != "ssh://deploy@example.invalid/p.git" {
		t.Errorf("URL = %q, PushURL = %q", got[0].URL, got[0].PushURL)
	}
	if text := fmt.Sprintf("%+v %#v", got, got); strings.Contains(text, "secret") {
		t.Errorf("the branch shows a credential: %s", text)
	}
}

func TestDisplayURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://user:token@host/path":               "https://host/path",
		"https://token@host:8443/path":               "https://host:8443/path",
		"https://host/path@2":                        "https://2",
		"ssh://git:pw@host/path":                     "ssh://git@host/path",
		"ssh://git@host/path":                        "ssh://git@host/path",
		"git@host:owner/repo.git":                    "git@host:owner/repo.git",
		"/srv/git/repo.git":                          "/srv/git/repo.git",
		"../repo@1":                                  "../repo@1",
		"https://host":                               "https://host",
		"https://user:p@ss@host/path":                "https://host/path",
		"https://user:pw@host?x=a@b":                 "https://b",
		"ssh+git://git:pw@host:22/p":                 "ssh+git://git@host:22/p",
		"file:///srv/repo.git":                       "file:///srv/repo.git",
		"https://user:pw@[::1]:8443/a/b.git":         "https://[::1]:8443/a/b.git",
		"https://user:pa#ss@host/x":                  "https://host/x",
		"https://user:pa?ss@host/x":                  "https://host/x",
		"https://user:pa/ss@host/x":                  "https://host/x",
		"https://user:p@ss@host/x":                   "https://host/x",
		"https://user%40x:to%2Fk@host/x":             "https://host/x",
		"https://tok:x-oauth@[::1]:8080/x":           "https://[::1]:8080/x",
		"https://[::1]:8080/x":                       "https://[::1]:8080/x",
		"ssh://user:pass@host/x":                     "ssh://user@host/x",
		"ssh://user:pa#ss@host/x":                    "ssh://user@host/x",
		"https://host/p.git?private_token=abc":       "https://host/p.git",
		"https://host/p.git#frag":                    "https://host/p.git",
		"https://host/p.git?a=b#c":                   "https://host/p.git",
		"https://user:pw@host/p.git?private_token=x": "https://host/p.git",
		"ssh://git@host/p.git?x=y":                   "ssh://git@host/p.git?x=y",
		"https://host?token=abc":                     "https://host",
		"https://host/p?x=a@b":                       "https://host/p",
		"git@host:owner/repo.git?x=1":                "git@host:owner/repo.git?x=1",
		"/srv/git/repo.git?x#y":                      "/srv/git/repo.git?x#y",
		"file:///srv/a#1.git":                        "file:///srv/a#1.git",
		"file:///srv/a?b.git":                        "file:///srv/a?b.git",
		"ssh://host/r?x":                             "ssh://host/r?x",
		"ssh://user:pw@host/r#f":                     "ssh://user@host/r#f",
		"foo::https://host/p?token=x":                "foo::https://host/p",
		"HTTPS://host/p?x":                           "HTTPS://host/p",
		"ftp://host/p#f":                             "ftp://host/p",
		"persistent-https://h/p?private_token=x":     "persistent-https://h/p",
		"sso://h/p?token=x":                          "sso://h/p",
		"s3://bucket/p?key=x":                        "s3://bucket/p",
		"git://host/r?x":                             "git://host/r?x",
		"foo::ssh://u:p@h/r?x":                       "foo::ssh://u@h/r?x",
		"SSH://u:p@h/p":                              "SSH://u@h/p",
		"file:///a@b?c":                              "file:///a@b?c",
		"file:///srv/x@y.git":                        "file:///srv/x@y.git",
		// The path has an @ and the URL has no user-info: the second safety removes the host. A wrong host is better than a password.
		"https://host/a@b": "https://b",
	} {
		if got := displayURL(in); got != want {
			t.Errorf("displayURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRemoteBranchDeleteRunStopAfterThePushRemovedTheBranch(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "y")
	got := checkOK(t, f, "origin/x")
	ctx, cancel := context.WithCancel(context.Background())
	sig := stopAfterCommit(t, filepath.Join(f.tr.Dir, ".git"))
	ch := make(chan runRemote, 1)
	go func() {
		d, _, e := f.r.RemoteBranchDeleteRun(ctx, got)
		ch <- runRemote{d, e}
	}()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	cancel()
	res := <-ch
	if !errors.Is(res.err, context.Canceled) {
		t.Errorf("err = %v", res.err)
	}
	if len(res.done) != 1 || res.done[0].Name != "origin/x" {
		t.Errorf("done = %+v", res.done)
	}
	if refs := f.tr.Git("for-each-ref", "refs/remotes/origin/x"); refs != "" {
		t.Errorf("the remote-tracking ref exists: %q", refs)
	}
}

type runRemote struct {
	done []RemoteBranch
	err  error
}

func TestRemoteBranchDeleteRunStopDuringThePushNamesTheRemote(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	ctx, cancel := context.WithCancel(context.Background())
	sig := blockingHook(t, filepath.Join(f.tr.Dir, ".git"), "pre-push", "")
	ch := make(chan runRemote, 1)
	go func() {
		d, _, e := f.r.RemoteBranchDeleteRun(ctx, got)
		ch <- runRemote{d, e}
	}()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	cancel()
	res := <-ch
	var pe *PushInterruptedError
	if !errors.As(res.err, &pe) || pe.Remote != "origin" || !errors.Is(res.err, context.Canceled) {
		t.Errorf("err = %v", res.err)
	}
	if len(res.done) != 0 {
		t.Errorf("done = %+v", res.done)
	}
}

func TestRemoteBranchDeleteRunStopBeforeThePushNamesNoRemote(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done, _, err := f.r.RemoteBranchDeleteRun(ctx, got)
	var pe *PushInterruptedError
	if errors.As(err, &pe) || !errors.Is(err, context.Canceled) || len(done) != 0 {
		t.Errorf("run = %+v, %v", done, err)
	}
}

func TestRemoteBranchDeleteRunStopInAtomicPushKeepsOnlyTheGoneBranches(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "y")
	got := checkOK(t, f, "origin/x", "origin/y")
	ctx, cancel := context.WithCancel(context.Background())
	sig := stopAfterCommit(t, filepath.Join(f.tr.Dir, ".git"))
	ch := make(chan runRemote, 1)
	go func() {
		d, _, e := f.r.RemoteBranchDeleteRun(ctx, got)
		ch <- runRemote{d, e}
	}()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	cancel()
	res := <-ch
	var pe *PushInterruptedError
	if !errors.As(res.err, &pe) || pe.Remote != "origin" {
		t.Errorf("err = %v", res.err)
	}
	if len(res.done) != 1 || res.done[0].Name != "origin/x" {
		t.Errorf("done = %+v", res.done)
	}
}

const procReceiveScript = `#!/usr/bin/env python3
import sys, subprocess
r = sys.stdin.buffer
w = sys.stdout.buffer
def rd():
    n = r.read(4)
    if not n:
        return None
    n = int(n, 16)
    return b"" if n == 0 else r.read(n - 4)
def wr(s):
    w.write(b"0000" if s is None else b"%04x" % (len(s) + 4) + s)
    w.flush()
while rd():
    pass
wr(b"version=1\0")
wr(None)
cmds = []
while True:
    p = rd()
    if not p:
        break
    cmds.append(p.decode().split())
for old, new, ref in cmds:
    if ref.endswith("/x"):
        subprocess.run(["git", "update-ref", "-d", ref, old])
        wr(b"ok " + ref.encode() + b"\n")
    else:
        wr(b"ng " + ref.encode() + b" refused by proc-receive\n")
wr(None)
`

func TestRemoteBranchDeleteRunStopAfterAServerAcceptedOnlyOneAtomicDelete(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	branchOn(t, f.tr, "origin", "y")
	got := checkOK(t, f, "origin/x", "origin/y")
	hook := filepath.Join(f.bare, "hooks", "proc-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte(procReceiveScript), 0o755); err != nil {
		t.Fatal(err)
	}
	f.tr.Git("--git-dir", f.bare, "config", "receive.procReceiveRefs", "refs/heads")
	ctx, cancel := context.WithCancel(context.Background())
	sig := stopAfterCommit(t, filepath.Join(f.tr.Dir, ".git"))
	ch := make(chan runRemote, 1)
	go func() {
		d, _, e := f.r.RemoteBranchDeleteRun(ctx, got)
		ch <- runRemote{d, e}
	}()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	cancel()
	res := <-ch
	var pe *PushInterruptedError
	if !errors.As(res.err, &pe) || pe.Remote != "origin" {
		t.Errorf("err = %v", res.err)
	}
	if len(res.done) != 1 || res.done[0].Name != "origin/x" {
		t.Errorf("done = %+v", res.done)
	}
	if f.has(t, f.bare, "refs/heads/x") || !f.has(t, f.bare, "refs/heads/y") {
		t.Error("the server must lose x and keep y")
	}
}

func TestRemoteBranchDeleteRunFailedPushWithoutStopDoesNotClaimADelete(t *testing.T) {
	f := delFixture(t)
	branchOn(t, f.tr, "origin", "x")
	got := checkOK(t, f, "origin/x")
	writeGitHook(t, filepath.Join(f.tr.Dir, ".git"), "pre-push", "cat >/dev/null\ngit update-ref -d refs/remotes/origin/x\nexit 1")
	done, _, err := f.r.RemoteBranchDeleteRun(bg, got)
	if err == nil {
		t.Fatal("no error")
	}
	if len(done) != 0 {
		t.Errorf("done = %+v", done)
	}
	if !f.has(t, f.bare, "refs/heads/x") {
		t.Error("the remote lost the branch")
	}
}

// cancelAfterPush is a context that reports a stop after the first push has ended.
// The call that sees the removed tracking ref comes after git exits, and it still says nil.
type cancelAfterPush struct {
	context.Context
	gone func() bool
	seen bool
}

func (c *cancelAfterPush) Err() error {
	if c.seen {
		return context.Canceled
	}
	c.seen = c.gone()
	return nil
}

func TestRemoteBranchDeleteRunStopBetweenTwoPushesNamesNoRemote(t *testing.T) {
	f := delFixture(t)
	second := f.newBare(t, "second")
	branchOn(t, f.tr, "origin", "a")
	branchOn(t, f.tr, "second", "c")
	got := checkOK(t, f, "origin/a", "second/c")
	ctx := &cancelAfterPush{Context: context.Background(), gone: func() bool { return !f.hasTracking("refs/remotes/origin/a") }}
	done, _, err := f.r.RemoteBranchDeleteRun(ctx, got)
	var pe *PushInterruptedError
	if errors.As(err, &pe) || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if len(done) != 1 || done[0].Name != "origin/a" {
		t.Errorf("done = %+v", done)
	}
	if f.has(t, f.bare, "refs/heads/a") {
		t.Error("origin keeps the branch")
	}
	if !f.has(t, second, "refs/heads/c") || !f.hasTracking("refs/remotes/second/c") {
		t.Error("the second remote lost the branch")
	}
}

func TestRemoteBranchDeleteRefusesRemoteWithAnEmptyURL(t *testing.T) {
	f := delFixture(t)
	vendor := filepath.Join(f.tr.Dir, "vendor")
	f.tr.Git("init", "-q", "--bare", "-b", "main", vendor)
	f.tr.Git("push", "-q", vendor, "main", "main:x")
	f.tr.Git("config", "--add", "remote.vendor.url", f.bare)
	f.tr.Git("config", "--add", "remote.vendor.url", "")
	f.tr.Git("config", "remote.vendor.fetch", "+refs/heads/*:refs/remotes/vendor/*")
	f.tr.Git("update-ref", "refs/remotes/vendor/x", "main")
	_, err := f.r.RemoteBranchDeleteCheck(bg, wantOf(t, f.tr, "vendor/x"))
	var ne *NoRemoteURLError
	if !errors.As(err, &ne) || ne.Remote != "vendor" {
		t.Fatalf("check = %v", err)
	}
	b := RemoteBranch{Tracking: "refs/remotes/vendor/x", Name: "vendor/x", Remote: "vendor", Ref: "refs/heads/x", Hash: f.tr.Git("rev-parse", "vendor/x")}
	if done, _, err := f.r.RemoteBranchDeleteRun(bg, []RemoteBranch{b}); !errors.As(err, &ne) || len(done) != 0 {
		t.Errorf("run = %v, %v", done, err)
	}
	if !f.has(t, vendor, "refs/heads/x") {
		t.Errorf("the push went to the directory %s", vendor)
	}
}
