// Package testutil builds temporary git repositories and compares golden files in tests.
package testutil

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Repo is a temporary git repository with a fixed environment.
type Repo struct {
	Dir string

	t       testing.TB
	home    string
	commits int
}

var firstCommitTime = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// NewRepo creates a temporary repository on the branch main.
func NewRepo(t testing.TB) *Repo {
	t.Helper()
	r := &Repo{Dir: t.TempDir(), t: t, home: t.TempDir()}
	r.Git("init", "-q", "-b", "main", "--object-format=sha1")
	return r
}

// Env returns the environment of each git call of the helper.
func (r *Repo) Env() []string {
	date := firstCommitTime.Add(time.Duration(r.commits) * time.Minute).Format("2006-01-02T15:04:05+0000")
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch {
		case strings.HasPrefix(name, "GIT_"), strings.HasPrefix(name, "LC_"):
		case name == "LANG", name == "LANGUAGE", name == "XDG_CONFIG_HOME", name == "HOME":
		default:
			env = append(env, entry)
		}
	}
	return append(env,
		"LC_ALL=C",
		"TZ=UTC",
		"HOME="+r.home,
		"XDG_CONFIG_HOME="+filepath.Join(r.home, ".config"),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Test User",
		"GIT_COMMITTER_NAME=Test User",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE="+date,
		"GIT_COMMITTER_DATE="+date,
	)
}

// GitErr runs git and returns the trimmed stdout and the error.
func (r *Repo) GitErr(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	cmd.Env = r.Env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil && stderr.Len() > 0 {
		err = &gitError{err: err, stderr: strings.TrimSpace(stderr.String())}
	}
	return strings.TrimSpace(stdout.String()), err
}

type gitError struct {
	err    error
	stderr string
}

func (e *gitError) Error() string { return e.err.Error() + ": " + e.stderr }
func (e *gitError) Unwrap() error { return e.err }

// Git runs git, fails the test on error, and returns the trimmed stdout.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	out, err := r.GitErr(args...)
	if err != nil {
		r.t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return out
}

// Write writes a file and creates its parent directories.
func (r *Repo) Write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.Dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *Repo) Remove(path string) {
	r.t.Helper()
	if err := os.RemoveAll(filepath.Join(r.Dir, path)); err != nil {
		r.t.Fatal(err)
	}
}

// Commit stages everything, commits, and returns the hash. Each commit is one minute later than the last.
func (r *Repo) Commit(message string) string {
	r.t.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "-m", message)
	r.commits++
	return r.head()
}

// head returns the hash of HEAD. It reads the files of a loose ref, which saves one git process for each commit.
func (r *Repo) head() string {
	if data, err := os.ReadFile(filepath.Join(r.Dir, ".git", "HEAD")); err == nil {
		content := strings.TrimSpace(string(data))
		ref, symbolic := strings.CutPrefix(content, "ref: ")
		if !symbolic {
			return content
		}
		if hash, err := os.ReadFile(filepath.Join(r.Dir, ".git", ref)); err == nil {
			return strings.TrimSpace(string(hash))
		}
	}
	return r.Git("rev-parse", "HEAD")
}
