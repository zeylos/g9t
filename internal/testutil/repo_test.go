package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepoCommitsAreStable(t *testing.T) {
	a, b := NewRepo(t), NewRepo(t)
	var hashes [2][]string
	for i, r := range []*Repo{a, b} {
		r.Write("dir/a.txt", "one\n")
		hashes[i] = append(hashes[i], r.Commit("first"))
		r.Write("dir/a.txt", "two\n")
		hashes[i] = append(hashes[i], r.Commit("second"))
	}
	for i := range hashes[0] {
		if hashes[0][i] != hashes[1][i] {
			t.Errorf("commit %d: hashes differ: %s and %s", i, hashes[0][i], hashes[1][i])
		}
	}
	if got := a.Git("log", "-1", "--format=%an <%ae> %aI"); got != "Test User <test@example.invalid> 2026-01-01T12:01:00Z" {
		t.Errorf("unexpected author line: %s", got)
	}
}

func TestRepoWriteRemoveAndError(t *testing.T) {
	r := NewRepo(t)
	r.Write("a/b/c.txt", "x\n")
	if _, err := os.Stat(filepath.Join(r.Dir, "a/b/c.txt")); err != nil {
		t.Fatal(err)
	}
	r.Remove("a")
	if _, err := os.Stat(filepath.Join(r.Dir, "a")); !os.IsNotExist(err) {
		t.Errorf("directory still exists: %v", err)
	}
	if _, err := r.GitErr("rev-parse", "no-such-ref"); err == nil {
		t.Error("expected an error")
	}
}

func TestGolden(t *testing.T) {
	Golden(t, "sample", "hello\n")
}

func TestRepoIgnoresCallerEnvironment(t *testing.T) {
	commit := func() string {
		r := NewRepo(t)
		r.Write("a.txt", "one\n")
		return r.Commit("first")
	}
	want := commit()

	t.Setenv("GIT_DIR", t.TempDir())
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "commit.gpgsign")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	t.Setenv("GIT_DEFAULT_HASH", "sha256")
	if got := commit(); got != want {
		t.Errorf("hash = %s, want %s", got, want)
	}
}
