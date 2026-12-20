package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RebaseKind is the action that the rebase engine runs.
type RebaseKind int

const (
	RebaseResetAuthors RebaseKind = iota + 1
	RebaseReword
)

var (
	ErrNoCommitSelected = errors.New("no commit is selected")
	ErrDetachedHead     = errors.New("HEAD is detached")
	ErrOperationRunning = errors.New("a rebase, a merge, a cherry-pick, a revert or a bisect is in progress")
	ErrNotAncestor      = errors.New("the commit is not an ancestor of HEAD")
	ErrMergeInRange     = errors.New("the range from the oldest selected commit to HEAD contains a merge commit")
	ErrUnknownCommit    = errors.New("unknown commit")
	ErrUnknownRebase    = errors.New("unknown rebase action")
	ErrHistoryChanged   = errors.New("the history changed since the check")
	ErrStagedChanges    = errors.New("Staged changes exist. Commit or unstage them first.")
)

// RebaseInfo is what the confirmation shows and what RebaseRun needs.
type RebaseInfo struct {
	Kind       RebaseKind
	Selected   []string // full hashes, oldest first
	Oldest     string   // full hash of the oldest selected commit
	Parent     string   // full hash of its first parent; empty when Oldest is a root commit
	Root       bool
	Rewritten  int  // commits that get a new hash: from Oldest to HEAD
	OnUpstream bool // at least one rewritten commit is on the upstream of the current branch
	// NotOnUpstream counts the commits of Range that the upstream lacks. They are the newest ones.
	NotOnUpstream int
	Head          string   // full hash of HEAD at the check
	Branch        string   // full ref of HEAD at the check
	Range         []string // full hashes from Oldest to HEAD at the check, oldest first
}

var fullHash = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

var stateFiles = []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG"}

type rangeCommit struct {
	hash    string
	parents []string
}

// rangeFrom lists the commits from oldest to HEAD, oldest first.
func (r *Repo) rangeFrom(ctx context.Context, oldest string) ([]rangeCommit, error) {
	out, err := r.run(ctx, "rev-list", "--reverse", "--topo-order", "--parents", "HEAD", "--not", oldest+"^@")
	if err != nil {
		return nil, err
	}
	var list []rangeCommit
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		if len(f) > 0 {
			list = append(list, rangeCommit{hash: f[0], parents: f[1:]})
		}
	}
	return list, nil
}

func (r *Repo) operationRunning() bool {
	for _, name := range stateFiles {
		if _, err := os.Lstat(filepath.Join(r.gitDir, name)); err == nil {
			return true
		}
	}
	return false
}

func (r *Repo) rebaseHash(ctx context.Context, name string) (string, error) {
	if !fullHash.MatchString(name) {
		return "", fmt.Errorf("%w: %s", ErrUnknownCommit, name)
	}
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", name+"^{commit}")
	if err != nil {
		return "", err
	}
	hash := strings.TrimSpace(string(res.Stdout))
	if res.ExitCode != 0 || hash == "" {
		return "", fmt.Errorf("%w: %s", ErrUnknownCommit, name)
	}
	return hash, nil
}

func (r *Repo) isAncestor(ctx context.Context, ancestor, descendant string) (bool, error) {
	res, err := r.result(ctx, "merge-base", "--is-ancestor", ancestor, descendant)
	if err != nil {
		return false, err
	}
	switch res.ExitCode {
	case 0:
		return true, nil
	case 1:
		return false, nil
	}
	return false, newError([]string{"merge-base", "--is-ancestor", ancestor, descendant}, res)
}

// RebaseCheck validates the request and returns the info. It runs no write command.
func (r *Repo) RebaseCheck(ctx context.Context, kind RebaseKind, selected []string) (RebaseInfo, error) {
	info := RebaseInfo{Kind: kind}
	if kind != RebaseResetAuthors && kind != RebaseReword {
		return info, ErrUnknownRebase
	}
	if len(selected) == 0 {
		return info, ErrNoCommitSelected
	}
	if r.operationRunning() {
		return info, ErrOperationRunning
	}
	res, err := r.result(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return info, err
	}
	if res.ExitCode != 0 {
		return info, ErrDetachedHead
	}
	info.Branch = strings.TrimSpace(string(res.Stdout))
	set := map[string]bool{}
	var hashes []string
	for _, name := range selected {
		hash, err := r.rebaseHash(ctx, name)
		if err != nil {
			return info, err
		}
		if !set[hash] {
			set[hash] = true
			hashes = append(hashes, hash)
		}
	}
	for _, hash := range hashes {
		ok, err := r.isAncestor(ctx, hash, "HEAD")
		if err != nil {
			return info, err
		}
		if !ok {
			return info, fmt.Errorf("%w: %s", ErrNotAncestor, hash)
		}
	}
	oldest, err := r.oldestOf(ctx, hashes, set)
	if err != nil {
		return info, err
	}
	list, err := r.rangeFrom(ctx, oldest)
	if err != nil {
		return info, err
	}
	for _, c := range list {
		if len(c.parents) > 1 {
			return info, ErrMergeInRange
		}
		if set[c.hash] {
			info.Selected = append(info.Selected, c.hash)
		}
	}
	if len(info.Selected) != len(hashes) || len(list) == 0 || list[0].hash != oldest {
		return info, ErrMergeInRange
	}
	info.Oldest = oldest
	info.Rewritten = len(list)
	for _, c := range list {
		info.Range = append(info.Range, c.hash)
	}
	if info.Head, err = r.headHash(ctx); err != nil {
		return info, err
	}
	if parents := list[0].parents; len(parents) == 0 {
		info.Root = true
	} else {
		info.Parent = parents[0]
	}
	info.OnUpstream, err = r.rewritesUpstream(ctx, oldest)
	if err != nil {
		return info, err
	}
	if info.OnUpstream {
		if info.NotOnUpstream, err = r.countNotOnUpstream(ctx, oldest); err != nil {
			return info, err
		}
	}
	return info, r.checkNoStaged(ctx)
}

func (r *Repo) headHash(ctx context.Context) (string, error) {
	out, err := r.run(ctx, "rev-parse", "--verify", "HEAD^{commit}")
	return strings.TrimSpace(string(out)), err
}

// checkNoStaged refuses staged changes: git applies the autostash back without the index state.
func (r *Repo) checkNoStaged(ctx context.Context) error {
	staged, err := r.HasStaged(ctx)
	if err != nil {
		return err
	}
	if staged {
		return ErrStagedChanges
	}
	return nil
}

// oldestOf returns the selected commit that is an ancestor of all the others.
func (r *Repo) oldestOf(ctx context.Context, hashes []string, set map[string]bool) (string, error) {
	if len(hashes) == 1 {
		return hashes[0], nil
	}
	args := append([]string{"merge-base", "--octopus"}, hashes...)
	res, err := r.result(ctx, args...)
	if err != nil {
		return "", err
	}
	base := strings.TrimSpace(string(res.Stdout))
	if res.ExitCode != 0 || !set[base] {
		return "", ErrMergeInRange
	}
	return base, nil
}

func (r *Repo) rewritesUpstream(ctx context.Context, oldest string) (bool, error) {
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", "@{upstream}")
	if err != nil {
		return false, err
	}
	upstream := strings.TrimSpace(string(res.Stdout))
	if res.ExitCode != 0 || upstream == "" {
		return false, nil
	}
	return r.isAncestor(ctx, oldest, upstream)
}

func (r *Repo) countNotOnUpstream(ctx context.Context, oldest string) (int, error) {
	out, err := r.run(ctx, "rev-list", "--count", "HEAD", "--not", oldest+"^@", "@{upstream}")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// RebaseRun rewrites the commits. messages maps the hash of a selected commit to its new text for RebaseReword.
// A selected commit that has no entry keeps its text. RebaseResetAuthors ignores messages.
// editor returns the shell command that git runs as the sequence editor, without the todo file argument.
// On a failure it aborts the rebase that this run started: git restores HEAD, the index, the working tree and the autostash.
// It never aborts a rebase that it did not start.
// The returned error has the cause of the failure as its text; the returned string has the full output.
func (r *Repo) RebaseRun(ctx context.Context, info RebaseInfo, messages map[string]string, editor func(prepared string) string) (string, error) {
	if info.Kind != RebaseResetAuthors && info.Kind != RebaseReword {
		return "", ErrUnknownRebase
	}
	if r.operationRunning() {
		return "", ErrOperationRunning
	}
	head, list, selected, err := r.rebaseVerify(ctx, info)
	if err != nil {
		return "", err
	}
	base := filepath.Join(r.gitDir, "g9t")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(base, 0o700)
	dir, err := os.MkdirTemp(base, "rebase-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	if info.Kind == RebaseReword {
		for h := range messages {
			if !selected[h] {
				return "", fmt.Errorf("%w: %s", ErrUnknownCommit, h)
			}
		}
	}
	prepared, err := writeRebaseTodo(dir, info, messages, list, selected)
	if err != nil {
		return "", err
	}

	args := []string{"rebase", "-i", "--autostash"}
	if info.Root {
		args = append(args, "--root")
	} else {
		args = append(args, info.Parent)
	}
	env := []string{"GIT_SEQUENCE_EDITOR=" + editor(prepared), "GIT_EDITOR=true"}
	if r.operationRunning() {
		return "", ErrOperationRunning
	}
	out, err := r.runWrite(ctx, "", env, args...)
	if err == nil {
		return out, nil
	}
	return r.rebaseFailure(ctx, head, out, err)
}

func (r *Repo) rebaseVerify(ctx context.Context, info RebaseInfo) (string, []rangeCommit, map[string]bool, error) {
	sym, err := r.result(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return "", nil, nil, err
	}
	if sym.ExitCode != 0 || info.Branch == "" || strings.TrimSpace(string(sym.Stdout)) != info.Branch {
		return "", nil, nil, ErrHistoryChanged
	}
	head, err := r.headHash(ctx)
	if err != nil {
		return "", nil, nil, err
	}
	if info.Head == "" || head != info.Head {
		return "", nil, nil, ErrHistoryChanged
	}
	list, err := r.rangeFrom(ctx, info.Oldest)
	if err != nil {
		return "", nil, nil, err
	}
	if err := verifyRebaseRange(info, list); err != nil {
		return "", nil, nil, err
	}
	selected := map[string]bool{}
	for _, h := range info.Selected {
		if !slices.Contains(info.Range, h) {
			return "", nil, nil, ErrHistoryChanged
		}
		selected[h] = true
	}
	if err := r.checkNoStaged(ctx); err != nil {
		return "", nil, nil, err
	}
	return head, list, selected, nil
}

func verifyRebaseRange(info RebaseInfo, list []rangeCommit) error {
	if len(list) != info.Rewritten || len(list) == 0 || list[0].hash != info.Oldest || len(list) != len(info.Range) {
		return ErrHistoryChanged
	}
	for i, c := range list {
		if c.hash != info.Range[i] {
			return ErrHistoryChanged
		}
		if len(c.parents) > 1 {
			return ErrMergeInRange
		}
	}
	return nil
}

func writeRebaseTodo(dir string, info RebaseInfo, messages map[string]string, list []rangeCommit, selected map[string]bool) (string, error) {
	// --allow-empty: without it, the amend of an empty commit fails with "No changes".
	// --cleanup=verbatim and --cleanup=whitespace: a commit.cleanup=strip setting must not remove the lines that start with #.
	execLine := "exec git commit --amend --reset-author --no-edit --no-verify --allow-empty --allow-empty-message --cleanup=verbatim"
	var todo strings.Builder
	for _, c := range list {
		todo.WriteString("pick " + c.hash + "\n")
		if !selected[c.hash] {
			continue
		}
		if info.Kind != RebaseReword {
			todo.WriteString(execLine + "\n")
			continue
		}
		message, ok := messages[c.hash]
		if !ok {
			continue
		}
		messagePath := filepath.Join(dir, "message-"+c.hash)
		if err := os.WriteFile(messagePath, []byte(message), 0o600); err != nil {
			return "", err
		}
		todo.WriteString("exec git commit --amend --allow-empty --cleanup=whitespace -F " + shellQuote(messagePath) + "\n")
	}
	prepared := filepath.Join(dir, "todo")
	if err := os.WriteFile(prepared, []byte(todo.String()), 0o600); err != nil {
		return "", err
	}
	return prepared, nil
}

func (r *Repo) rebaseFailure(ctx context.Context, head, out string, err error) (string, error) {
	if abortOut := r.abortRebase(head); abortOut != "" {
		out += abortOut
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return out, fmt.Errorf("rebase cancelled: %w", ctxErr)
	}
	var gitErr *Error
	if errors.As(err, &gitErr) {
		cause := *gitErr
		cause.Stderr = rebaseCause(out)
		return out, &cause
	}
	return out, err
}

// causePrefix matches the prefix of an error line in English and in French: git translates it, with a no-break space before the colon in French.
var (
	causePrefix   = regexp.MustCompile(`^(error|fatal|erreur)[\s\x{a0}]*:`)
	warningPrefix = regexp.MustCompile(`^(warning|avertissement)[\s\x{a0}]*:`)
)

// rebaseCause returns the first line of the output that starts with error: or fatal:.
// Without such a line, it returns the first warning: line (a failed exec step gives only a warning), else the last non-empty line.
func rebaseCause(out string) string {
	last, warning := "", ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if causePrefix.MatchString(line) {
			return line
		}
		if warning == "" && warningPrefix.MatchString(line) {
			warning = line
		}
		last = line
	}
	if warning != "" {
		return warning
	}
	return last
}

// abortRebase aborts the rebase that this run started. It returns the output only when the abort fails.
// RebaseRun checked that no operation ran before the command, so a rebase state is this run's when its orig-head is the HEAD that this run saw.
func (r *Repo) abortRebase(head string) string {
	if !r.ownRebase(head) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out string
	for try := 0; try < 5; try++ {
		var err error
		out, err = r.runWrite(ctx, "", nil, "rebase", "--abort")
		if err == nil {
			return ""
		}
		if !r.rebaseInProgress() {
			return ""
		}
		time.Sleep(200 * time.Millisecond)
	}
	return out
}

func (r *Repo) ownRebase(head string) bool {
	data, err := os.ReadFile(filepath.Join(r.gitDir, "rebase-merge", "orig-head"))
	return err == nil && head != "" && strings.TrimSpace(string(data)) == head
}

// RebaseBranch returns the branch that a rebase in progress moves. It is empty when no rebase runs or when the rebase starts from a detached HEAD.
func (r *Repo) RebaseBranch() string {
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		data, err := os.ReadFile(filepath.Join(r.gitDir, name, "head-name"))
		if err != nil {
			continue
		}
		if branch, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "refs/heads/"); ok {
			return branch
		}
	}
	return ""
}

func (r *Repo) rebaseInProgress() bool {
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Lstat(filepath.Join(r.gitDir, name)); err == nil {
			return true
		}
	}
	return false
}
