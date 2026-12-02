package git

import (
	"context"
	"fmt"
	"strings"
)

// InteractiveRebaseArgs returns the arguments of git for an interactive rebase whose oldest commit is hash.
func (r *Repo) InteractiveRebaseArgs(ctx context.Context, hash string) ([]string, error) {
	if r.operationRunning() {
		return nil, ErrOperationRunning
	}
	full, err := r.rebaseHash(ctx, hash)
	if err != nil {
		return nil, err
	}
	ok, err := r.isAncestor(ctx, full, "HEAD")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotAncestor, full)
	}
	out, err := r.run(ctx, "rev-list", "--parents", "-n", "1", full)
	if err != nil {
		return nil, err
	}
	f := strings.Fields(string(out))
	if len(f) < 2 {
		return []string{"rebase", "-i", "--root"}, nil
	}
	return []string{"rebase", "-i", f[1]}, nil
}

func (r *Repo) RebaseInProgress() bool { return r.rebaseInProgress() }

// TerminalEnv returns the environment for a git command that runs with the terminal. It drops the repository variables and keeps the pathspec variables of the user.
func TerminalEnv() []string { return baseEnv() }
