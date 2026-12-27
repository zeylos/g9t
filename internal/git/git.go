package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotRepository       = errors.New("not a git repository")
	ErrNoMergeBase         = errors.New("no common ancestor")
	ErrSameSides           = errors.New("base and compare are the same side")
	ErrSameCommit    error = sameCommitError{}
	ErrNoTagMessage        = errors.New("tag has no message")
	ErrUnmerged            = errors.New("file has a merge conflict")

	ErrNestedRepository = errors.New("path is a nested repository")
	ErrTooLarge         = errors.New("output is too large")
)

// sameCommitError is a kind of ErrSameSides: two different refs name the same commit.
type sameCommitError struct{}

func (sameCommitError) Error() string        { return "base and compare are at the same commit" }
func (sameCommitError) Is(target error) bool { return target == ErrSameSides }

// RefNotFoundError reports a name that is not a commit.
type RefNotFoundError struct{ Name string }

func (e *RefNotFoundError) Error() string { return "ref not found: " + e.Name }

// Error is a git command that failed.
type Error struct {
	Args     []string
	Stderr   string
	ExitCode int
}

func (e *Error) Error() string {
	msg := e.FirstLine()
	if msg == "" {
		msg = fmt.Sprintf("exit code %d", e.ExitCode)
	}
	return "git " + strings.Join(e.Args, " ") + ": " + msg
}

// FirstLine returns the first non-empty line of Stderr.
func (e *Error) FirstLine() string {
	for _, line := range strings.Split(e.Stderr, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

const (
	// MaxSideBytes is the size of one side of a file above which the app asks for no diff.
	MaxSideBytes = 50 << 20
	// A diff of two sides of MaxSideBytes is about twice that size, plus the headers.
	diffCapBytes = 2*MaxSideBytes + 4<<20
	blobCapBytes = MaxSideBytes

	defaultTimeout = 60 * time.Second
	lockTries      = 7
	lockFirstDelay = 20 * time.Millisecond
)

var fixedOptions = []string{
	"-c", "core.quotePath=false",
	"-c", "color.ui=false",
	"-c", "diff.noprefix=false",
	"-c", "diff.mnemonicPrefix=false",
}

type execResult struct {
	Stdout, Stderr []byte
	ExitCode       int
}

// execFunc runs git. It returns an error only when the command cannot run or the context ends.
type execFunc func(ctx context.Context, dir string, args []string) (execResult, error)

// Repo is a git worktree.
type Repo struct {
	root      string
	gitDir    string
	commonDir string
	exec      execFunc
	sleep     func(ctx context.Context, d time.Duration) error
	diffCap   int64
	blobCap   int64

	// betweenDiscardWrites is a test seam: DiscardStaged calls it after the working tree write.
	betweenDiscardWrites func()
	// afterWorktreeApply is a test seam: DiscardStaged calls it after the working tree apply. It can change the file and the result.
	afterWorktreeApply func(out string, err error) (string, error)

	algoMu   sync.Mutex
	algo     string
	algoRead bool
}

type capKey struct{}

// withOutputCap makes runGit stop a command that writes more than n bytes to stdout.
func withOutputCap(ctx context.Context, n int64) context.Context {
	return context.WithValue(ctx, capKey{}, n)
}

type stdinKey struct{}

// withStdin makes runGit feed text to the standard input of a read command.
func withStdin(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, stdinKey{}, text)
}

type capWriter struct {
	buf  bytes.Buffer
	max  int64
	over bool
	stop context.CancelFunc
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.max > 0 && int64(w.buf.Len()+len(p)) > w.max {
		w.over = true
		w.stop()
		return 0, ErrTooLarge
	}
	return w.buf.Write(p)
}

// redirectEnv lists the variables that point a git command at another repository, index, object store or ref namespace.
var redirectEnv = map[string]bool{
	"GIT_DIR":                          true,
	"GIT_WORK_TREE":                    true,
	"GIT_INDEX_FILE":                   true,
	"GIT_COMMON_DIR":                   true,
	"GIT_OBJECT_DIRECTORY":             true,
	"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
	"GIT_NAMESPACE":                    true,
	"GIT_PREFIX":                       true,
	"GIT_CONFIG":                       true,
}

// pathspecEnv lists the user variables that change how git reads a pathspec. Every command of this package runs without them.
var pathspecEnv = []string{"GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS", "GIT_LITERAL_PATHSPECS"}

// baseEnv returns the environment of each git command of this package: the environment of the process without the redirect variables and without the variables in drop.
func baseEnv(drop ...string) []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if redirectEnv[name] || slices.Contains(drop, name) {
			continue
		}
		env = append(env, entry)
	}
	return env
}

func runGit(ctx context.Context, dir string, args []string) (execResult, error) {
	limit, _ := ctx.Value(capKey{}).(int64)
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(runCtx, "git", args...)
	cmd.Dir = dir
	if text, ok := ctx.Value(stdinKey{}).(string); ok {
		cmd.Stdin = strings.NewReader(text)
	}
	cmd.Env = append(baseEnv(pathspecEnv...),
		"LC_ALL=C",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_LITERAL_PATHSPECS=1",
	)
	cmd.WaitDelay = 5 * time.Second
	stdout := &capWriter{max: limit, stop: stop}
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if stdout.over {
		return execResult{Stderr: stderr.Bytes()}, ErrTooLarge
	}
	res := execResult{Stdout: stdout.buf.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return res, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return res, ctxErr
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, err
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func isLockFailure(res execResult) bool {
	if res.ExitCode == 0 {
		return false
	}
	s := string(res.Stderr)
	return strings.Contains(s, "index.lock': File exists") || strings.Contains(s, "cannot lock ref")
}

// retryLocked runs fn again while it fails on a lock. Only a read, a stage, an unstage, a discard and an apply use it.
func retryLocked(ctx context.Context, sleep func(context.Context, time.Duration) error, fn func() (execResult, error)) (execResult, error) {
	delay := lockFirstDelay
	for try := 1; ; try++ {
		res, err := fn()
		if err != nil || !isLockFailure(res) || try == lockTries {
			return res, err
		}
		if err := sleep(ctx, delay); err != nil {
			return res, err
		}
		delay *= 2
	}
}

// output runs git in dir and returns the result, whatever the exit code.
func (r *Repo) output(ctx context.Context, dir string, args ...string) (execResult, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	full := append(append([]string{}, fixedOptions...), args...)
	return retryLocked(ctx, r.sleep, func() (execResult, error) {
		return r.exec(ctx, dir, full)
	})
}

func (r *Repo) result(ctx context.Context, args ...string) (execResult, error) {
	return r.output(ctx, r.root, args...)
}

// run returns the standard output of a command that must exit with 0.
func (r *Repo) run(ctx context.Context, args ...string) ([]byte, error) {
	res, err := r.result(ctx, args...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, newError(args, res)
	}
	return res.Stdout, nil
}

func newError(args []string, res execResult) *Error {
	return &Error{Args: append([]string{}, args...), Stderr: string(res.Stderr), ExitCode: res.ExitCode}
}

// Open finds the repository that contains dir.
func Open(ctx context.Context, dir string) (*Repo, error) {
	r := &Repo{root: dir, exec: runGit, sleep: sleepContext, diffCap: diffCapBytes, blobCap: blobCapBytes}
	args := []string{"rev-parse", "--path-format=absolute", "--show-toplevel", "--absolute-git-dir", "--git-common-dir"}
	res, err := r.output(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		if stderr := string(res.Stderr); strings.Contains(stderr, "not a git repository") || strings.Contains(stderr, "must be run in a work tree") {
			return nil, ErrNotRepository
		}
		return nil, newError(args, res)
	}
	lines := strings.Split(strings.TrimRight(string(res.Stdout), "\n"), "\n")
	if len(lines) != 3 {
		return nil, fmt.Errorf("git rev-parse: unexpected output %q", res.Stdout)
	}
	r.root, r.gitDir, r.commonDir = lines[0], lines[1], lines[2]
	return r, nil
}

func (r *Repo) Root() string { return r.root }

func (r *Repo) GitDir() string { return r.gitDir }

func (r *Repo) CommonDir() string { return r.commonDir }
