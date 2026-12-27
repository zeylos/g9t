package git

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zeylos/g9t/internal/diff"
)

const killDelay = 2 * time.Second

var (
	errNoPath = errors.New("no path given")

	ErrNoUpstream = errors.New("the branch has no upstream")

	ErrPushTargetChanged = errors.New("The branch or its push destination changed. Try again.")
)

// DiscardInfo describes what a discard of some paths changes.
type DiscardInfo struct {
	ChangedLines int
	Tracked      []string
	Untracked    []string
}

// NoTrackingError means that a force push has no remote-tracking ref for its lease.
type NoTrackingError struct {
	Remote string
	Ref    string
}

func (e *NoTrackingError) Error() string {
	return NoTrackingText(e.Remote + "/" + strings.TrimPrefix(e.Ref, "refs/heads/"))
}

// NoTrackingText is the text of NoTrackingError for a display name such as origin/main.
func NoTrackingText(display string) string {
	return "g9t does not know the state of " + display + ". Fetch first."
}

// PushInfo describes the branch that a push uses.
type PushInfo struct {
	Branch      string
	Detached    bool
	Upstream    string
	Remote      string
	HasUpstream bool
	Remotes     []string

	// PushRemote is empty when git has no single push destination or the branch has no destination yet.
	PushRemote   string
	PushRef      string
	PushTracking string
	PushDisplay  string
	PushProblem  string
	// AutoSetup is true when push.autoSetupRemote makes a plain git push send the branch to PushRemote and set the upstream.
	AutoSetup bool
	// PushRemoteSet is the remote of branch.<name>.pushRemote, else of remote.pushDefault. Empty when neither is set.
	// A set push remote overrides the upstream remote for a plain push.
	PushRemoteSet string
}

// PushTarget is the branch and the destination that a push names.
type PushTarget struct {
	Branch    string
	Remote    string
	RemoteRef string
}

// Target returns the push target of the info. It returns false when the branch has no push destination.
func (i PushInfo) Target() (PushTarget, bool) {
	if i.Detached || i.Branch == "" || i.PushRemote == "" || i.PushRef == "" {
		return PushTarget{}, false
	}
	return PushTarget{Branch: i.Branch, Remote: i.PushRemote, RemoteRef: i.PushRef}, true
}

// writeEnv removes the pathspec variables of the user, also for the hooks that the command runs.
func writeEnv(extra []string) []string {
	env := append(baseEnv(pathspecEnv...), "GIT_TERMINAL_PROMPT=0")
	return append(env, extra...)
}

type noTraceKey struct{}

type noTTYHintKey struct{}

// withoutTTYHint makes the git commands that run with the context start without GPG_TTY.
// A child that has no controlling terminal still opens the terminal that GPG_TTY names: with it, pinentry-curses draws on the terminal of the TUI and waits.
// Without it, gpg fails fast when its key needs a passphrase that gpg-agent does not hold.
func withoutTTYHint(ctx context.Context) context.Context {
	return context.WithValue(ctx, noTTYHintKey{}, true)
}

type noPromptKey struct{}

// WithoutPrompts makes the git commands that run with the context never ask a question through an askpass program.
// An empty GIT_ASKPASS also makes git skip core.askPass and SSH_ASKPASS. A credential helper or an ssh agent that answers with no question still works.
func WithoutPrompts(ctx context.Context) context.Context {
	return context.WithValue(ctx, noPromptKey{}, true)
}

// dropTraceEnv removes each GIT_TRACE variable: a trace text can show a URL with its password.
func dropTraceEnv(env []string) []string {
	kept := env[:0:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, "GIT_TRACE") {
			kept = append(kept, entry)
		}
	}
	return kept
}

// runWrite runs git in the root with the write environment and returns the combined output. It never runs the command again.
func (r *Repo) runWrite(ctx context.Context, stdin string, extraEnv []string, args ...string) (string, error) {
	out, code, err := r.execWrite(ctx, stdin, extraEnv, args)
	return writeResult(args, out, code, err)
}

func writeResult(args []string, out string, code int, err error) (string, error) {
	text := strings.TrimRight(out, "\r\n")
	if err != nil {
		return text, err
	}
	if code != 0 {
		return text, newError(args, execResult{Stderr: []byte(text), ExitCode: code})
	}
	return text, nil
}

// runIndexWrite runs a command that runs no hook (add, restore, rm, apply) and runs it again on a lock failure.
// It sets LC_ALL=C so that the lock text is English: the check does not depend on the locale of the user, and no hook sees the locale change.
func (r *Repo) runIndexWrite(ctx context.Context, stdin string, args ...string) (string, error) {
	full := append([]string{"-c", "core.quotePath=false", "-c", "color.ui=false"}, args...)
	sleep := r.sleep
	if sleep == nil {
		sleep = sleepContext
	}
	var text string
	res, err := retryLocked(ctx, sleep, func() (execResult, error) {
		out, code, err := r.execWrite(ctx, stdin, []string{"LC_ALL=C"}, full)
		text = out
		return execResult{Stderr: []byte(out), ExitCode: code}, err
	})
	if err != nil {
		return strings.TrimRight(text, "\r\n"), err
	}
	return writeResult(args, text, res.ExitCode, nil)
}

func (r *Repo) execWrite(ctx context.Context, stdin string, extraEnv, args []string) (string, int, error) {
	buf := &limitedBuffer{headMax: outputHead, tailMax: outputTail}
	code, err := r.execWriteTo(ctx, stdin, extraEnv, args, buf, buf)
	return buf.String(), code, err
}

// execWriteTo runs git like execWrite, with the output in the two writers. Equal writers get the output in order.
func (r *Repo) execWriteTo(ctx context.Context, stdin string, extraEnv, args []string, stdout, stderr io.Writer) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = r.root
	cmd.Env = writeEnv(extraEnv)
	if ctx.Value(noTraceKey{}) != nil {
		cmd.Env = dropTraceEnv(cmd.Env)
	}
	if ctx.Value(noTTYHintKey{}) != nil {
		cmd.Env = slices.DeleteFunc(cmd.Env, func(e string) bool { return strings.HasPrefix(e, "GPG_TTY=") })
	}
	if ctx.Value(noPromptKey{}) != nil {
		cmd.Env = append(cmd.Env, "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never", "GCM_INTERACTIVE=never")
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = killDelay + time.Second
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-done:
			return
		case <-ctx.Done():
		}
		select {
		case <-done:
			return
		default:
		}
		terminateGroup(cmd)
		timer := time.NewTimer(killDelay)
		defer timer.Stop()
		select {
		case <-done:
			return
		case <-timer.C:
		}
		killGroup(cmd)
	}()
	err := cmd.Wait()
	close(done)
	<-stopped
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 0, ctxErr
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	// A hook can leave a background child that keeps the pipe open: git itself has ended, so its exit code counts.
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil {
		return cmd.ProcessState.ExitCode(), nil
	}
	return 0, err
}

// cleanPaths turns each path into a clean slash path relative to the root. It refuses a path outside the root.
func (r *Repo) cleanPaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, errNoPath
	}
	roots := []string{filepath.Clean(r.root)}
	if real, err := filepath.EvalSymlinks(r.root); err == nil && real != roots[0] {
		roots = append(roots, real)
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" || strings.ContainsRune(p, 0) {
			return nil, fmt.Errorf("invalid path %q", p)
		}
		rel := filepath.Clean(p)
		if filepath.IsAbs(rel) {
			found := false
			for _, root := range roots {
				if x, err := filepath.Rel(root, rel); err == nil {
					rel, found = x, true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("path %q is outside the worktree", p)
			}
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("path %q is outside the worktree", p)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out, nil
}

func withPaths(args []string, paths []string) []string {
	return append(append(args, "--"), paths...)
}

const literalMagic = ":(literal)"

// literal marks each path as a literal pathspec, so that git reads no wildcard or magic in a file name.
func literal(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = literalMagic + p
	}
	return out
}

// Stage adds the paths to the index.
func (r *Repo) Stage(ctx context.Context, paths []string) (string, error) {
	paths, err := r.cleanPaths(paths)
	if err != nil {
		return "", err
	}
	return r.runIndexWrite(ctx, "", withPaths([]string{"add"}, literal(paths))...)
}

// Unstage resets the paths in the index to HEAD.
func (r *Repo) Unstage(ctx context.Context, paths []string) (string, error) {
	paths, err := r.cleanPaths(paths)
	if err != nil {
		return "", err
	}
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return r.runIndexWrite(ctx, "", withPaths([]string{"rm", "--cached", "-r", "-f", "-q"}, literal(paths))...)
	}
	return r.runIndexWrite(ctx, "", withPaths([]string{"restore", "--staged"}, literal(paths))...)
}

func splitNUL(b []byte) []string {
	var out []string
	for _, s := range bytes.Split(b, []byte{0}) {
		if len(s) > 0 {
			out = append(out, string(s))
		}
	}
	return out
}

// hasGitEntry reports whether the directory has a .git entry of any kind, also a broken one.
func hasGitEntry(root *os.Root, dir string) bool {
	_, err := root.Lstat(path.Join(dir, ".git"))
	return err == nil
}

// nestedUnder returns ErrNestedRepository when a component of the slash path is named .git or is a directory that has a .git entry.
// It stops at the first component that is missing or is not a plain directory.
func nestedUnder(root *os.Root, rel string, cache map[string]bool) error {
	cur := ""
	for _, part := range strings.Split(rel, "/") {
		if strings.EqualFold(part, ".git") {
			return ErrNestedRepository
		}
		cur = path.Join(cur, part)
		nested, ok := cache[cur]
		if !ok {
			fi, err := root.Lstat(filepath.FromSlash(cur))
			if err != nil || !fi.IsDir() {
				return nil
			}
			nested = hasGitEntry(root, filepath.FromSlash(cur))
			cache[cur] = nested
		}
		if nested {
			return ErrNestedRepository
		}
	}
	return nil
}

// untrackedFiles lists the untracked files under the paths. It leaves out ignored files and nested repositories.
func (r *Repo) untrackedFiles(ctx context.Context, root *os.Root, paths []string) ([]string, error) {
	out, err := r.run(ctx, withPaths([]string{"ls-files", "--others", "--exclude-standard", "-z"}, paths)...)
	if err != nil {
		return nil, err
	}
	var files []string
	cache := map[string]bool{}
	for _, f := range splitNUL(out) {
		if strings.HasSuffix(f, "/") || nestedUnder(root, f, cache) != nil {
			continue
		}
		files = append(files, f)
	}
	return files, nil
}

// discardPaths cleans the paths of a discard. It refuses the root of the worktree and a path in a nested repository.
func (r *Repo) discardPaths(root *os.Root, paths []string) ([]string, error) {
	paths, err := r.cleanPaths(paths)
	if err != nil {
		return nil, err
	}
	cache := map[string]bool{}
	for _, p := range paths {
		if p == "." {
			return nil, errors.New("the root of the worktree is not a valid path")
		}
		if err := nestedUnder(root, p, cache); err != nil {
			return nil, fmt.Errorf("%w: %s", err, p)
		}
	}
	return paths, nil
}

// DiscardInfo reports the changes that Discard removes for the paths.
func (r *Repo) DiscardInfo(ctx context.Context, paths []string) (DiscardInfo, error) {
	var info DiscardInfo
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return info, err
	}
	defer root.Close()
	paths, err = r.discardPaths(root, paths)
	if err != nil {
		return info, err
	}
	out, err := r.run(ctx, withPaths([]string{"diff", "--numstat", "--no-renames", "--no-ext-diff", "-z"}, paths)...)
	if err != nil {
		return info, err
	}
	for _, rec := range splitNUL(out) {
		parts := strings.SplitN(rec, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		added, _ := strconv.Atoi(parts[0])
		removed, _ := strconv.Atoi(parts[1])
		info.ChangedLines += added + removed
		info.Tracked = append(info.Tracked, parts[2])
	}
	info.Untracked, err = r.untrackedFiles(ctx, root, paths)
	return info, err
}

// Discard restores the tracked changes under the paths and deletes the untracked files under them.
// It computes the file list again: to discard what the user has seen, use DiscardInfo then DiscardFiles.
func (r *Repo) Discard(ctx context.Context, paths []string) (string, error) {
	info, err := r.DiscardInfo(ctx, paths)
	if err != nil {
		return "", err
	}
	return r.DiscardFiles(ctx, info)
}

// DiscardFiles restores exactly info.Tracked and deletes exactly info.Untracked.
// It skips an untracked file that is gone, that is now a directory or that is now in the index.
// It refuses the whole call, and changes nothing, for a path outside the worktree, the root, a path in a nested repository or a path behind a symbolic link.
func (r *Repo) DiscardFiles(ctx context.Context, info DiscardInfo) (string, error) {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var tracked, untracked []string
	if len(info.Tracked) > 0 {
		if tracked, err = r.discardPaths(root, info.Tracked); err != nil {
			return "", err
		}
	}
	if len(info.Untracked) > 0 {
		if untracked, err = r.discardPaths(root, info.Untracked); err != nil {
			return "", err
		}
	}
	doomed, err := r.checkUntracked(ctx, root, untracked)
	if err != nil {
		return "", err
	}
	var text string
	if len(tracked) > 0 {
		stdin := strings.Join(literal(tracked), "\x00") + "\x00"
		text, err = r.runWrite(ctx, stdin, nil, "restore", "--pathspec-from-file=-", "--pathspec-file-nul")
		if err != nil {
			return text, err
		}
	}
	return text, removeFiles(root, doomed)
}

// checkUntracked returns the files that a discard can delete now.
func (r *Repo) checkUntracked(ctx context.Context, root *os.Root, files []string) ([]string, error) {
	var present []string
	for _, f := range files {
		if err := checkParents(root, path.Dir(f)); err != nil {
			return nil, err
		}
		fi, err := root.Lstat(filepath.FromSlash(f))
		if err != nil || fi.IsDir() {
			continue
		}
		present = append(present, f)
	}
	indexed := map[string]bool{}
	const chunk = 200
	for i := 0; i < len(present); i += chunk {
		out, err := r.run(ctx, withPaths([]string{"ls-files", "--cached", "-z"}, present[i:min(i+chunk, len(present))])...)
		if err != nil {
			return nil, err
		}
		for _, f := range splitNUL(out) {
			indexed[f] = true
		}
	}
	doomed := present[:0]
	for _, f := range present {
		if !indexed[f] {
			doomed = append(doomed, f)
		}
	}
	return doomed, nil
}

func removeFiles(root *os.Root, files []string) error {
	dirs := map[string]bool{}
	for _, f := range files {
		if err := root.Remove(filepath.FromSlash(f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	list := make([]string, 0, len(dirs))
	for d := range dirs {
		list = append(list, d)
	}
	// Deepest first, so that a parent can become empty.
	slices.SortFunc(list, func(a, b string) int { return len(b) - len(a) })
	for _, d := range list {
		_ = root.Remove(filepath.FromSlash(d))
	}
	return nil
}

func checkParents(root *os.Root, dir string) error {
	if dir == "." {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(dir, "/") {
		cur = path.Join(cur, part)
		fi, err := root.Lstat(filepath.FromSlash(cur))
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return fmt.Errorf("%s is not a plain directory", cur)
		}
	}
	return nil
}

// ApplyPatch applies a patch to the index (cached) or to the working tree, in reverse when asked.
func (r *Repo) ApplyPatch(ctx context.Context, patch string, cached, reverse bool) (string, error) {
	return r.runIndexWrite(ctx, patch, applyArgs(cached, reverse)...)
}

func applyArgs(cached, reverse bool, extra ...string) []string {
	args := []string{"apply", "--whitespace=nowarn"}
	if cached {
		args = append(args, "--cached")
	}
	if reverse {
		args = append(args, "--reverse")
	}
	return append(append(args, extra...), "-")
}

// ErrConversion tells that git changes the working tree file outside the lines of a patch when it writes the file.
var ErrConversion = errors.New("No patch for these lines: git changes the line ends or the content of this file when it writes it")

// discardApplyArgs adds to applyArgs the option that stops a configured whitespace match: a hunk goes only to the place that the check found.
func discardApplyArgs(cached, reverse bool, extra ...string) []string {
	return append([]string{"-c", "apply.ignoreWhitespace=no"}, applyArgs(cached, reverse, extra...)...)
}

// ErrSpecialMode tells that a restore would bring back a file with a mode that g9t does not restore.
var ErrSpecialMode = errors.New("No restore of a file with a special mode.")

// ErrFileChanged tells that the working tree file is not as the patch needs.
var ErrFileChanged = errors.New("The file changed. Try again.")

// DiscardStaged reverts the staged rows of a patch pair to HEAD: first in the working tree, then in the index.
// Both applies are checked before the first write, and git must write the working tree file that checkWorktree predicted.
// If the index write fails, the index keeps the rows and the working tree has lost them.
func (r *Repo) DiscardStaged(ctx context.Context, rv diff.Revert) (string, error) {
	mode, err := r.restoreMode(ctx, rv)
	if err != nil {
		return "", err
	}
	if mode != "" {
		rv.Worktree, rv.Index = diff.SetFileMode(rv.Worktree, mode), diff.SetFileMode(rv.Index, mode)
	}
	if err := r.requireWholeLink(ctx, rv); err != nil {
		return "", err
	}
	want, err := r.checkWorktree(ctx, rv)
	if err != nil {
		return "", err
	}
	if out, err := r.runIndexWrite(ctx, rv.Worktree, discardApplyArgs(false, false, "--check")...); err != nil {
		return out, err
	}
	if out, err := r.runIndexWrite(ctx, rv.Index, discardApplyArgs(true, true, "--check")...); err != nil {
		return out, err
	}
	if out, err := r.requireNoIndexLock(ctx); err != nil {
		return out, err
	}
	if out, err := r.writeWorktree(ctx, rv, want); err != nil {
		return out, err
	}
	if r.betweenDiscardWrites != nil {
		r.betweenDiscardWrites()
	}
	if out, err := r.runIndexWrite(ctx, rv.Index, discardApplyArgs(true, true)...); err != nil {
		return out, indexWriteError(err)
	}
	return "", nil
}

// ErrWorktreeOnly tells that DiscardStaged wrote the working tree and did not write the index.
var ErrWorktreeOnly = errors.New("The working tree changed, but the index did not")

func worktreeOnlyError(reason string) error {
	return fmt.Errorf("%w: %s", ErrWorktreeOnly, reason)
}

func indexWriteError(err error) error {
	reason := err.Error()
	var ge *Error
	switch {
	case errors.Is(err, context.Canceled):
		reason = "stopped"
	case errors.As(err, &ge) && ge.FirstLine() != "":
		reason = ge.FirstLine()
	}
	return worktreeOnlyError(reason)
}

// requireNoIndexLock refuses before the first write when a lock holds the index. It waits and tells as the apply does.
func (r *Repo) requireNoIndexLock(ctx context.Context) (string, error) {
	lock := filepath.Join(r.gitDir, "index.lock")
	sleep := r.sleep
	if sleep == nil {
		sleep = sleepContext
	}
	text := "fatal: Unable to create '" + lock + "': File exists.\n\n" +
		"Another git process seems to be running in this repository, e.g.\n" +
		"an editor opened by 'git commit'. Please make sure all processes\n" +
		"are terminated then try again. If it still fails, a git process\n" +
		"may have crashed in this repository earlier:\n" +
		"remove the file manually to continue."
	res, err := retryLocked(ctx, sleep, func() (execResult, error) {
		if _, err := os.Lstat(lock); err != nil {
			return execResult{}, nil
		}
		return execResult{Stderr: []byte(text), ExitCode: 128}, nil
	})
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return text, newError([]string{"apply", "--cached"}, res)
	}
	return "", nil
}

// restoreMode returns the mode of the file that a patch makes come back, or "" when no patch makes a file come back or the mode is 100644.
// Only a regular file comes back: a link or another special entry has a patch with no mode.
func (r *Repo) restoreMode(ctx context.Context, rv diff.Revert) (string, error) {
	if !rv.WorktreeCreates && !rv.IndexCreates {
		return "", nil
	}
	out, err := r.run(ctx, "ls-tree", "-z", "HEAD", "--", rv.HeadPath)
	if err != nil {
		return "", err
	}
	entry := strings.TrimRight(string(out), "\x00")
	if !strings.HasSuffix(entry, "\t"+rv.HeadPath) || !strings.Contains(entry, " blob ") {
		return "", ErrSpecialMode
	}
	switch mode, _, _ := strings.Cut(entry, " "); mode {
	case "100644":
		return "", nil
	case "100755":
		return mode, nil
	}
	return "", ErrSpecialMode
}

// HasStaged reports whether the index differs from HEAD.
func (r *Repo) HasStaged(ctx context.Context) (bool, error) {
	args := []string{"diff", "--cached", "--quiet", "--no-ext-diff"}
	res, err := r.result(ctx, args...)
	if err != nil {
		return false, err
	}
	switch res.ExitCode {
	case 0:
		return false, nil
	case 1:
		return true, nil
	}
	return false, newError(args, res)
}

// Commit commits the index with the message. The hooks run. The message keeps its lines that start with #.
func (r *Repo) Commit(ctx context.Context, message string) (string, error) {
	return r.runWrite(ctx, message, nil, "commit", "--cleanup=whitespace", "-F", "-")
}

var (
	ErrNoCommitToAmend = errors.New("No commit to amend")
	ErrAmendMerge      = errors.New("The last commit is a merge commit. g9t does not amend it.")
	ErrNothingStaged   = errors.New("Nothing staged")
)

// AmendInfo is what AmendCheck saw: the commit that an amend replaces.
type AmendInfo struct {
	Head       string // full hash
	Branch     string // full ref of HEAD; empty when HEAD is detached
	Short      string
	Subject    string
	OnUpstream bool
}

// AmendCheck validates an amend and describes the commit that it replaces. It runs no write command.
func (r *Repo) AmendCheck(ctx context.Context) (AmendInfo, error) {
	var info AmendInfo
	if r.operationRunning() {
		return info, ErrOperationRunning
	}
	res, err := r.result(ctx, "log", "-1", "--no-show-signature", "--format=%H%x00%h%x00%P%x00%s", "HEAD")
	if err != nil {
		return info, err
	}
	if res.ExitCode != 0 {
		unborn, uerr := r.result(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
		if uerr != nil {
			return info, uerr
		}
		if unborn.ExitCode != 0 {
			return info, ErrNoCommitToAmend
		}
		return info, newError([]string{"log", "-1", "HEAD"}, res)
	}
	f := strings.SplitN(strings.TrimRight(string(res.Stdout), "\n"), "\x00", 4)
	if len(f) != 4 {
		return info, fmt.Errorf("unexpected output of git log: %q", res.Stdout)
	}
	info.Head, info.Short, info.Subject = f[0], f[1], f[3]
	if len(strings.Fields(f[2])) > 1 {
		return info, ErrAmendMerge
	}
	if err := r.requireStaged(ctx); err != nil {
		return info, err
	}
	if info.Branch, err = r.headRef(ctx); err != nil {
		return info, err
	}
	info.OnUpstream, err = r.rewritesUpstream(ctx, info.Head)
	return info, err
}

func (r *Repo) requireStaged(ctx context.Context) error {
	staged, err := r.HasStaged(ctx)
	if err != nil {
		return err
	}
	if !staged {
		return ErrNothingStaged
	}
	return nil
}

// headRef returns the full ref that HEAD names, or "" when HEAD is detached.
func (r *Repo) headRef(ctx context.Context) (string, error) {
	args := []string{"symbolic-ref", "--quiet", "HEAD"}
	res, err := r.result(ctx, args...)
	if err != nil {
		return "", err
	}
	switch res.ExitCode {
	case 0:
		return strings.TrimSpace(string(res.Stdout)), nil
	case 1:
		return "", nil
	}
	return "", newError(args, res)
}

// AmendRun amends HEAD with the index. It does the whole check again first: no operation runs, HEAD and its branch are as AmendCheck saw them, and the index still has changes.
func (r *Repo) AmendRun(ctx context.Context, info AmendInfo) (string, error) {
	if r.operationRunning() {
		return "", ErrOperationRunning
	}
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 || strings.TrimSpace(string(res.Stdout)) != info.Head {
		return "", ErrHistoryChanged
	}
	branch, err := r.headRef(ctx)
	if err != nil {
		return "", err
	}
	if branch != info.Branch {
		return "", ErrHistoryChanged
	}
	if err := r.requireStaged(ctx); err != nil {
		return "", err
	}
	return r.Amend(ctx)
}

// Amend replaces HEAD with a commit that has the index and the same message. The hooks run.
// g9t does not edit the message. Git removes blank lines at its start, a prepare-commit-msg or commit-msg hook can change it, and git can encode it again when the encoding settings differ.
func (r *Repo) Amend(ctx context.Context) (string, error) {
	return r.runWrite(ctx, "", nil, "commit", "--amend", "--no-edit", "--cleanup=verbatim")
}

// PushInfo describes the current branch, its upstream, its push destination and the remotes.
// The push destination comes from git: it follows push.default, remote.pushDefault and branch.<name>.pushRemote.
func (r *Repo) PushInfo(ctx context.Context) (PushInfo, error) {
	var info PushInfo
	head, err := r.Head(ctx)
	if err != nil {
		return info, err
	}
	info.Branch, info.Detached = head.Branch, head.Detached
	out, err := r.run(ctx, "remote")
	if err != nil {
		return info, err
	}
	info.Remotes = strings.Fields(string(out))
	if info.Branch != "" {
		info.Upstream, info.Remote, err = r.Upstream(ctx, info.Branch)
		if err != nil {
			return info, err
		}
	}
	info.HasUpstream = info.Upstream != ""
	if info.Detached {
		info.PushProblem = "HEAD is detached. g9t has no branch to push."
	}
	if info.Branch != "" {
		d, err := r.pushDestination(ctx, info.Branch)
		if err != nil {
			return info, err
		}
		info.PushRemote, info.PushRef, info.PushTracking, info.PushProblem = d.remote, d.ref, d.tracking, d.problem
		info.AutoSetup = d.autoSetup
		info.PushRemoteSet = d.pushRemoteSet
		if d.remote != "" {
			info.PushDisplay = d.remote + "/" + strings.TrimPrefix(d.ref, "refs/heads/")
		}
	}
	if info.Remote == "" && len(info.Remotes) == 1 {
		info.Remote = info.Remotes[0]
	}
	return info, nil
}

type pushDest struct {
	remote   string
	ref      string
	tracking string
	problem  string
	// pushRemoteSet is the remote that branch.<name>.pushRemote or remote.pushDefault names. Empty when neither is set.
	pushRemoteSet string
	// autoSetup is true when git pushes a branch with no upstream and sets the upstream.
	autoSetup bool
}

func problem(format string, args ...any) pushDest {
	return pushDest{problem: fmt.Sprintf(format, args...)}
}

// configLookup returns the values that git config prints. It returns none when the key is not set. A key that git cannot read is an error.
func (r *Repo) configLookup(ctx context.Context, args ...string) ([]string, error) {
	res, err := r.result(ctx, append([]string{"config"}, args...)...)
	if err != nil {
		return nil, err
	}
	switch res.ExitCode {
	case 0:
		return strings.Split(strings.TrimRight(string(res.Stdout), "\n"), "\n"), nil
	case 1:
		return nil, nil
	}
	return nil, newError(append([]string{"config"}, args...), res)
}

func (r *Repo) configOne(ctx context.Context, key string) (string, error) {
	v, err := r.configLookup(ctx, "--get-all", key)
	if len(v) == 0 {
		return "", err
	}
	return v[len(v)-1], err
}

// pushDestination follows the rules of git push without arguments. When one rule is not certain, it returns a problem and no remote.
func (r *Repo) pushDestination(ctx context.Context, branch string) (pushDest, error) {
	p, err := r.pushRemotes(ctx, branch)
	if err != nil {
		return pushDest{}, err
	}
	d, err := r.pushDestinationOf(ctx, p)
	d.pushRemoteSet = p.pushRemoteSet
	return d, err
}

func (r *Repo) pushDestinationOf(ctx context.Context, p pushPlan) (pushDest, error) {
	branch := p.branch
	modeValues, err := r.configLookup(ctx, "--get", "push.default")
	if err != nil {
		return pushDest{}, err
	}
	p.mode = "simple"
	if len(modeValues) > 0 {
		p.mode = modeValues[0]
	}
	if d, refused, err := r.pushRefusal(ctx, p); refused || err != nil {
		return d, err
	}
	merges, hasUpstream, autoSetup, err := r.pushUpstreamState(ctx, p)
	if err != nil {
		return pushDest{}, err
	}
	triangular := p.pushRemote != cmp.Or(p.branchRemote, "origin")
	d := pushDest{remote: p.pushRemote}
	ref, bad, err := r.pushRef(ctx, p, merges, hasUpstream, autoSetup, triangular)
	if bad.problem != "" || err != nil {
		return bad, err
	}
	d.ref = ref
	d.autoSetup = autoSetup && p.mode != "matching"
	if d.tracking, err = r.pushTracking(ctx, branch, d); err != nil {
		return pushDest{}, err
	}
	if p.mode == "matching" {
		return r.matchingProblem(ctx, p, d)
	}
	return d, nil
}

func (r *Repo) pushUpstreamState(ctx context.Context, p pushPlan) (merges []string, hasUpstream, autoSetup bool, err error) {
	if merges, err = r.configLookup(ctx, "--get-all", "branch."+p.branch+".merge"); err != nil {
		return nil, false, false, err
	}
	hasUpstream = p.branchRemote != "" && len(merges) > 0
	autoValues, err := r.configLookup(ctx, "--type=bool", "--get", "push.autoSetupRemote")
	if err != nil {
		return nil, false, false, err
	}
	return merges, hasUpstream, len(autoValues) > 0 && autoValues[0] == "true" && !hasUpstream, nil
}

type pushPlan struct {
	branch, mode, branchRemote, pushRemote string
	pushRemoteSet                          string
	remotes                                []string
}

func (r *Repo) pushRemotes(ctx context.Context, branch string) (pushPlan, error) {
	p := pushPlan{branch: branch}
	var err error
	if p.branchRemote, err = r.configOne(ctx, "branch."+branch+".remote"); err != nil {
		return p, err
	}
	if p.pushRemote, err = r.configOne(ctx, "branch."+branch+".pushRemote"); err != nil {
		return p, err
	}
	if p.pushRemote == "" {
		if p.pushRemote, err = r.configOne(ctx, "remote.pushDefault"); err != nil {
			return p, err
		}
	}
	p.pushRemoteSet = p.pushRemote
	if p.pushRemote == "" {
		p.pushRemote = p.branchRemote
	}
	out, err := r.run(ctx, "remote")
	if err != nil {
		return p, err
	}
	p.remotes = strings.Fields(string(out))
	if p.pushRemote == "" && slices.Contains(p.remotes, "origin") {
		p.pushRemote = "origin"
	}
	return p, nil
}

// pushRefusal reports whether the remote or its configuration rules out a push.
func (r *Repo) pushRefusal(ctx context.Context, p pushPlan) (d pushDest, refused bool, err error) {
	switch {
	case p.branchRemote == "." || p.pushRemote == ".":
		upstream, _, err := r.Upstream(ctx, p.branch)
		return problem("The upstream of %s is a local branch (%s). g9t does not push to a local branch.", p.branch, upstream), true, err
	case p.mode == "nothing":
		return problem("push.default is nothing. git does not push without a destination."), true, nil
	case p.pushRemote == "":
		return problem("The branch %s has no push remote.", p.branch), true, nil
	case !slices.Contains(p.remotes, p.pushRemote):
		return problem("The push remote %s is not a configured remote. g9t does not push there.", p.pushRemote), true, nil
	}
	if refusal, err := r.remoteRefusal(ctx, p.pushRemote); err != nil {
		return pushDest{}, false, err
	} else if refusal != nil {
		return problem("%s", refusal), true, nil
	}
	return pushDest{}, false, nil
}

// remoteRefusal returns a typed refusal when the configuration of the remote rules out a push.
func (r *Repo) remoteRefusal(ctx context.Context, remote string) (refusal error, err error) {
	cfg, err := r.readRemoteConfig(ctx)
	if err != nil {
		return nil, err
	}
	return cfg.refusal(remote), nil
}

// pushRef returns the ref that git pushes to.
func (r *Repo) pushRef(ctx context.Context, p pushPlan, merges []string, hasUpstream, autoSetup, triangular bool) (ref string, bad pushDest, err error) {
	current := "refs/heads/" + p.branch
	switch p.mode {
	case "current", "matching":
		return current, pushDest{}, nil
	case "upstream", "tracking", "simple":
		if p.mode == "simple" && triangular {
			return current, pushDest{}, nil
		}
		if autoSetup && !triangular {
			return current, pushDest{}, nil
		}
		bad, err = r.upstreamProblem(ctx, p, merges, hasUpstream, triangular)
		return merges0(merges), bad, err
	}
	return "", problem("push.default has the value %s. g9t does not know it.", p.mode), nil
}

func merges0(merges []string) string {
	if len(merges) == 0 {
		return ""
	}
	return merges[0]
}

func (r *Repo) upstreamProblem(ctx context.Context, p pushPlan, merges []string, hasUpstream, triangular bool) (pushDest, error) {
	branch := p.branch
	upMode := "push.default=" + p.mode
	switch {
	case !hasUpstream:
		return problem("The branch %s has no upstream. git does not push it with %s.", branch, upMode), nil
	case len(merges) != 1:
		return problem("The branch %s has more than one upstream. g9t does not push there.", branch), nil
	case triangular:
		return problem("The upstream of %s is on the remote %s, not on the push remote %s. git does not push it with %s.", branch, p.branchRemote, p.pushRemote, upMode), nil
	case p.mode == "simple" && merges[0] != "refs/heads/"+branch:
		name := strings.TrimPrefix(merges[0], "refs/heads/")
		if upstream, _, err := r.Upstream(ctx, branch); err != nil {
			return pushDest{}, err
		} else if upstream != "" && name != merges[0] {
			name = upstream
		}
		return problem("The upstream of %s has a different name (%s). git does not push there with push.default=simple.", branch, name), nil
	case !strings.HasPrefix(merges[0], "refs/heads/"):
		return problem("The upstream of %s is %s, not a branch. g9t does not push there.", branch, merges[0]), nil
	}
	return pushDest{}, nil
}

func (r *Repo) matchingProblem(ctx context.Context, p pushPlan, d pushDest) (pushDest, error) {
	pushURLs, err := r.configLookup(ctx, "--get-all", "remote."+p.pushRemote+".pushurl")
	if err != nil {
		return pushDest{}, err
	}
	if len(pushURLs) > 0 {
		return problem("The remote %s has a push URL. g9t cannot know if it has the branch %s. With push.default=matching git pushes only existing branches.", p.pushRemote, p.branch), nil
	}
	if d.tracking == "" {
		return problem("The remote %s has no branch %s. With push.default=matching git does not push it.", p.pushRemote, p.branch), nil
	}
	return d, nil
}

// pushTracking returns the remote-tracking ref of the push destination, as the fetch refspecs of the remote map it.
// The result is empty when the ref is unknown, does not exist, is fed from another remote ref, or differs from the answer of git.
func (r *Repo) pushTracking(ctx context.Context, branch string, d pushDest) (string, error) {
	specs, err := r.configLookup(ctx, "--get-all", "remote."+d.remote+".fetch")
	if err != nil {
		return "", err
	}
	tracking, ok := mapRefspec(specs, d.ref)
	if !ok || !strings.HasPrefix(tracking, "refs/") || otherSource(specs, tracking, d.ref) {
		return "", nil
	}
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)%00%(push)", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		// git leaves %(push) empty for push.default=simple with another push remote.
		if name, push, ok := strings.Cut(line, "\x00"); ok && name == "refs/heads/"+branch && push != "" && push != tracking {
			return "", nil
		}
	}
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", tracking+"^{commit}")
	if err != nil || res.ExitCode != 0 {
		return "", err
	}
	return tracking, nil
}

// otherSource tells whether a fetch refspec feeds the tracking ref from a remote ref other than ref. Then the tracking ref does not prove the state of ref.
func otherSource(specs []string, tracking, ref string) bool {
	for _, spec := range specs {
		from, to, ok := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !ok {
			continue
		}
		fromPre, fromSuf, fromGlob := strings.Cut(from, "*")
		toPre, toSuf, toGlob := strings.Cut(to, "*")
		switch {
		case fromGlob && toGlob:
			if len(tracking) >= len(toPre)+len(toSuf) && strings.HasPrefix(tracking, toPre) && strings.HasSuffix(tracking, toSuf) {
				if fromPre+tracking[len(toPre):len(tracking)-len(toSuf)]+fromSuf != ref {
					return true
				}
			}
		case !fromGlob && !toGlob && to == tracking && from != ref:
			return true
		}
	}
	return false
}

// mapRefspec maps a remote ref to its remote-tracking ref through the fetch refspecs.
func mapRefspec(specs []string, ref string) (string, bool) {
	for _, spec := range specs {
		from, to, ok := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !ok {
			continue
		}
		pre, suf, glob := strings.Cut(from, "*")
		if !glob {
			if from == ref {
				return to, true
			}
			continue
		}
		toPre, toSuf, toGlob := strings.Cut(to, "*")
		if !toGlob || len(ref) < len(pre)+len(suf) || !strings.HasPrefix(ref, pre) || !strings.HasSuffix(ref, suf) {
			continue
		}
		return toPre + ref[len(pre):len(ref)-len(suf)] + toSuf, true
	}
	return "", false
}

func (r *Repo) configValue(ctx context.Context, key string) (string, error) {
	res, err := r.result(ctx, "config", "--get", key)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", nil
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

func (r *Repo) currentBranch(ctx context.Context) (string, error) {
	res, err := r.result(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return "", err
	}
	branch, ok := strings.CutPrefix(strings.TrimSpace(string(res.Stdout)), "refs/heads/")
	if res.ExitCode != 0 || !ok {
		return "", ErrDetachedHead
	}
	return branch, nil
}

// checkBranch fails with ErrPushTargetChanged when HEAD is not on the branch.
func (r *Repo) checkBranch(ctx context.Context, branch string) error {
	cur, err := r.currentBranch(ctx)
	if errors.Is(err, ErrDetachedHead) || (err == nil && cur != branch) {
		return ErrPushTargetChanged
	}
	return err
}

// checkTarget fails with ErrPushTargetChanged when the current branch or its push destination differs from the target.
func (r *Repo) checkTarget(ctx context.Context, t PushTarget) (pushDest, error) {
	for _, name := range []string{t.Branch, t.Remote, t.RemoteRef} {
		if name == "" || strings.HasPrefix(name, "-") {
			return pushDest{}, fmt.Errorf("invalid name %q", name)
		}
	}
	if err := r.checkBranch(ctx, t.Branch); err != nil {
		return pushDest{}, err
	}
	d, err := r.pushDestination(ctx, t.Branch)
	if err != nil {
		return pushDest{}, err
	}
	if d.remote != t.Remote || d.ref != t.RemoteRef {
		return pushDest{}, ErrPushTargetChanged
	}
	return d, nil
}

// Push pushes the branch of the target to the ref of the target. It names one refspec, so that push.default cannot widen the push.
// It pushes nothing and returns ErrPushTargetChanged when the current branch or its push destination changed.
func (r *Repo) Push(ctx context.Context, t PushTarget) (string, error) {
	if _, err := r.checkTarget(ctx, t); err != nil {
		return "", err
	}
	return r.runWrite(ctx, "", nil, "push", "--end-of-options", t.Remote, "refs/heads/"+t.Branch+":"+t.RemoteRef)
}

// PushSetUpstream pushes the branch to the remote and sets it as the upstream. The branch must be the current branch.
func (r *Repo) PushSetUpstream(ctx context.Context, remote, branch string) (string, error) {
	if err := r.FirstPushCheck(ctx, remote, branch); err != nil {
		return "", err
	}
	return r.pushSetUpstream(ctx, remote, branch)
}

func (r *Repo) pushSetUpstream(ctx context.Context, remote, branch string) (string, error) {
	ref := "refs/heads/" + branch
	out, err := r.runWrite(ctx, "", nil, "push", "--set-upstream", "--end-of-options", remote, ref+":"+ref)
	if err != nil {
		rctx, cancel := rereadContext(ctx)
		defer cancel()
		if up := r.upstreamAfterFailure(rctx, branch); up != "" {
			err = &PushUpstreamSetError{Upstream: up, Err: err}
		}
	}
	return out, err
}

// upstreamAfterFailure returns the upstream that a failed push set. A remote with no fetch refspec has no short name, so it reads the two settings.
func (r *Repo) upstreamAfterFailure(ctx context.Context, branch string) string {
	if up, _, err := r.Upstream(ctx, branch); err != nil || up != "" {
		return up
	}
	remote, err := r.configOne(ctx, "branch."+branch+".remote")
	if err != nil || remote == "" {
		return ""
	}
	merge, err := r.configOne(ctx, "branch."+branch+".merge")
	if err != nil || merge == "" {
		return ""
	}
	return remote + "/" + strings.TrimPrefix(merge, "refs/heads/")
}

// PushUpstreamSetError says that a push failed after git set the upstream. A remote with more than one push URL can do this.
type PushUpstreamSetError struct {
	Upstream string
	Err      error
}

func (e *PushUpstreamSetError) Error() string { return e.Err.Error() }
func (e *PushUpstreamSetError) Unwrap() error { return e.Err }

// ForcePush pushes like Push with a lease that protects the commits that the user has not seen.
// The lease names the remote ref without a value: git then uses the remote-tracking ref, and --force-if-includes has an effect.
// With an explicit value (--force-with-lease=<ref>:<commit>) git ignores --force-if-includes.
func (r *Repo) ForcePush(ctx context.Context, t PushTarget) (string, error) {
	d, err := r.checkTarget(ctx, t)
	if err != nil {
		return "", err
	}
	if d.tracking == "" {
		return "", &NoTrackingError{Remote: t.Remote, Ref: t.RemoteRef}
	}
	return r.runWrite(ctx, "", nil, "push", "--force-with-lease="+t.RemoteRef, "--force-if-includes", "--end-of-options", t.Remote, "refs/heads/"+t.Branch+":"+t.RemoteRef)
}

var ErrNoRemoteSelected = errors.New("No remote is selected. g9t fetches nothing.")

// BadFetchRemoteNameError means that a fetch request has a name that g9t does not pass to git.
type BadFetchRemoteNameError struct{ Name string }

func (e *BadFetchRemoteNameError) Error() string {
	return "The remote name " + strconv.Quote(e.Name) + " is not valid. g9t does not fetch it."
}

// Fetch runs git fetch.
func (r *Repo) Fetch(ctx context.Context) (string, error) {
	return r.runWrite(ctx, "", nil, "fetch")
}

// FetchRemotes runs git fetch --multiple for the named remotes, also for one name.
// Without --multiple, git reads a name that is not a remote as a path. It sends each name one time and uses no --prune, no --tags and no --all.
func (r *Repo) FetchRemotes(ctx context.Context, names ...string) (string, error) {
	if len(names) == 0 {
		return "", ErrNoRemoteSelected
	}
	var unique []string
	for _, name := range names {
		if !ValidRemoteName(name) {
			return "", &BadFetchRemoteNameError{Name: name}
		}
		if !slices.Contains(unique, name) {
			unique = append(unique, name)
		}
	}
	args := append([]string{"fetch", "--multiple", "--end-of-options"}, unique...)
	return r.runWrite(ctx, "", nil, args...)
}

// PushState returns the hashes of the commits of head that the upstream lacks. An empty head means HEAD.
// The flag is true when the upstream ref exists: only then does the upstream have each commit that is not in the map.
// Without an upstream the map is empty. An upstream that is configured but whose ref is gone lacks every commit.
func (r *Repo) PushState(ctx context.Context, head string, limit int) (set map[string]bool, upstream bool, err error) {
	set = map[string]bool{}
	if head == "" {
		head = "HEAD"
	}
	revs := "@{upstream}.." + head
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", "@{upstream}")
	if err != nil {
		return nil, false, err
	}
	upstream = res.ExitCode == 0
	if !upstream {
		branch, err := r.currentBranch(ctx)
		if errors.Is(err, ErrDetachedHead) {
			return set, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		merge, err := r.configValue(ctx, "branch."+branch+".merge")
		if err != nil {
			return nil, false, err
		}
		if merge == "" {
			return set, false, nil
		}
		revs = head
	}
	args := []string{"rev-list"}
	if limit > 0 {
		args = append(args, "--max-count="+strconv.Itoa(limit))
	}
	res, err = r.result(ctx, append(args, revs)...)
	if err != nil {
		return nil, false, err
	}
	if res.ExitCode != 0 {
		return set, upstream, nil
	}
	for _, h := range strings.Fields(string(res.Stdout)) {
		set[h] = true
	}
	return set, upstream, nil
}
