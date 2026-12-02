package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// prRemote makes a bare repository with main and a pull request head at refs/pull/7/head, and gives the test repository a remote origin for it.
func prRemote(t *testing.T) (*testutil.Repo, *Repo, string) {
	t.Helper()
	tr, r := newWriteRepo(t)
	tr.Write("a.txt", "one\n")
	tr.Commit("first")
	bare := t.TempDir()
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = tr.Env()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run(bare, "init", "-q", "--bare", "-b", "main")
	tr.Git("remote", "add", "origin", bare)
	tr.Git("push", "-q", "origin", "main")
	tr.Git("checkout", "-q", "-b", "feature")
	tr.Write("b.txt", "two\n")
	head := tr.Commit("second")
	tr.Git("push", "-q", "origin", "feature")
	run(bare, "update-ref", "refs/pull/7/head", head)
	tr.Git("checkout", "-q", "main")
	tr.Git("branch", "-q", "-D", "feature")
	tr.Git("update-ref", "-d", "refs/remotes/origin/feature")
	return tr, r, head
}

func TestRemoteURL(t *testing.T) {
	tr, r := newWriteRepo(t)
	ctx := context.Background()
	_, err := r.RemoteURL(ctx, "origin")
	var nf *RemoteNotFoundError
	if !errors.As(err, &nf) || nf.Name != "origin" || err.Error() != "No remote named origin" {
		t.Fatalf("missing remote: %v", err)
	}
	tr.Git("remote", "add", "origin", "https://github.com/acme/tool.git")
	tr.Git("config", "url./tmp/elsewhere/.insteadOf", "https://github.com/acme/")
	got, err := r.RemoteURL(ctx, "origin")
	if err != nil || got != "https://github.com/acme/tool.git" {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "-x", "a b", "a:b"} {
		if _, err := r.RemoteURL(ctx, bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestFetchRefs(t *testing.T) {
	tr, r, head := prRemote(t)
	ctx := context.Background()
	out, err := r.FetchRefs(ctx, "origin", "+refs/pull/7/head:refs/g9t/pr/origin/7", "+refs/heads/main:refs/remotes/origin/main")
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := tr.Git("rev-parse", "refs/g9t/pr/origin/7"); got != head {
		t.Errorf("pr ref = %s, want %s", got, head)
	}
	if got := tr.Git("rev-parse", "refs/remotes/origin/main"); got == "" {
		t.Error("no remote-tracking ref")
	}
	if got := tr.Git("branch", "--list", "feature"); got != "" {
		t.Errorf("a local branch appeared: %q", got)
	}
}

func TestFetchRefsMissingRef(t *testing.T) {
	_, r, _ := prRemote(t)
	out, err := r.FetchRefs(context.Background(), "origin", "+refs/pull/9/head:refs/g9t/pr/origin/9")
	if err == nil || !strings.Contains(out, "couldn't find remote ref") {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestFetchRefsInvalid(t *testing.T) {
	_, r, _ := prRemote(t)
	ctx := context.Background()
	for _, tc := range []struct {
		remote string
		specs  []string
	}{
		{"-origin", []string{"+a:b"}},
		{"or igin", []string{"+a:b"}},
		{"origin", nil},
		{"origin", []string{"--upload-pack=x"}},
		{"origin", []string{"+refs/heads/a b:refs/x"}},
		{"origin", []string{"-a"}},
	} {
		if out, err := r.FetchRefs(ctx, tc.remote, tc.specs...); err == nil {
			t.Errorf("%q %q: want an error, got %q", tc.remote, tc.specs, out)
		}
	}
}

func TestValidBranchName(t *testing.T) {
	for name, want := range map[string]bool{
		"main": true, "feat/x-1": true, "a.b": true,
		"": false, "-x": false, "a b": false, "a:b": false, "a..b": false, "a/": false, "a^": false,
	} {
		if got := ValidBranchName(name); got != want {
			t.Errorf("%q: got %v", name, got)
		}
	}
}

func TestCommitsRange(t *testing.T) {
	tr, r, _ := prRemote(t)
	ctx := context.Background()
	if _, err := r.FetchRefs(ctx, "origin", "+refs/pull/7/head:refs/g9t/pr/origin/7"); err != nil {
		t.Fatal(err)
	}
	all, err := r.CommitsRange(ctx, "", "refs/g9t/pr/origin/7", 0, 10)
	if err != nil || len(all) != 3 {
		t.Fatalf("all: %v, %v", all, err)
	}
	only, err := r.CommitsRange(ctx, "main", "refs/g9t/pr/origin/7", 0, 10)
	if err != nil || len(only) != 1 || only[0].Subject != "second" {
		t.Fatalf("range: %v, %v", only, err)
	}
	if _, err := r.CommitsRange(ctx, "nope", "refs/g9t/pr/origin/7", 0, 10); !isNotFound(err, "nope") {
		t.Errorf("exclude: %v", err)
	}
	_ = tr
}

func TestFetchRefsKeepsFetchHead(t *testing.T) {
	tr, r, head := prRemote(t)
	path := filepath.Join(r.GitDir(), "FETCH_HEAD")
	const mine = "1111111111111111111111111111111111111111\t\tbranch 'x' of elsewhere\n"
	if err := os.WriteFile(path, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := r.FetchRefs(context.Background(), "origin", "+refs/pull/7/head:refs/g9t/pr/origin/7"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != mine {
		t.Errorf("FETCH_HEAD = %q, %v", got, err)
	}
	if tr.Git("rev-parse", "refs/g9t/pr/origin/7") != head {
		t.Error("the fetch did not write the ref")
	}
}

func TestFetchRefsOldGit(t *testing.T) {
	_, r, _ := prRemote(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = --no-write-fetch-head ]; then\n    echo \"error: unknown option \\`no-write-fetch-head'\" >&2\n    exit 129\n  fi\ndone\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := r.FetchRefs(context.Background(), "origin", "+refs/pull/7/head:refs/g9t/pr/origin/7")
	var ge *Error
	if !errors.As(err, &ge) || ge.FirstLine() != oldGitText || !strings.HasPrefix(out, oldGitText) {
		t.Fatalf("got %q, %v", out, err)
	}
}
