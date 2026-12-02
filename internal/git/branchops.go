package git

import (
	"context"
	"errors"
	"slices"
	"strings"
)

var (
	ErrAlreadyOnBranch = errors.New("The branch is already the current branch.")
	ErrRebaseOntoSelf  = errors.New("g9t does not rebase a branch onto itself.")
	ErrInteractivePull = errors.New("pull.rebase is interactive. g9t does not run an interactive pull.")
)

// InvalidBranchError means that a switch or rebase request has a ref that is not a valid branch.
type InvalidBranchError struct{ Ref string }

func (e *InvalidBranchError) Error() string { return e.Ref + " is not a valid branch." }

// attachedBranch refuses a running operation and a detached HEAD.
func (r *Repo) attachedBranch(ctx context.Context) (string, error) {
	if r.operationRunning() {
		return "", ErrOperationRunning
	}
	cur, err := r.currentBranch(ctx)
	if err != nil {
		return "", err
	}
	return cur, nil
}

// PullCheck returns the current branch name. It runs no write command.
func (r *Repo) PullCheck(ctx context.Context) (branch string, err error) {
	branch, err = r.attachedBranch(ctx)
	if err != nil {
		return "", err
	}
	upstream, _, err := r.Upstream(ctx, branch)
	if err != nil {
		return "", err
	}
	if upstream == "" {
		return "", ErrNoUpstream
	}
	for _, key := range []string{"branch." + branch + ".rebase", "pull.rebase"} {
		res, err := r.result(ctx, "config", "--get", key)
		if err != nil {
			return "", err
		}
		if res.ExitCode != 0 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(string(res.Stdout))) {
		case "interactive", "i":
			return "", ErrInteractivePull
		}
		break
	}
	return branch, nil
}

// Pull runs a plain `git pull` on branch so that pull.rebase and pull.ff apply.
// It returns ErrHistoryChanged when the current branch is not branch.
func (r *Repo) Pull(ctx context.Context, branch string) (string, error) {
	cur, err := r.PullCheck(ctx)
	if err != nil {
		return "", err
	}
	if cur != branch {
		return "", ErrHistoryChanged
	}
	return r.runWrite(ctx, "", []string{"GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true"}, "pull", "--no-edit")
}

type switchPlan struct {
	local string
	track string // full remote-tracking ref, set when git must create the local branch
}

func (r *Repo) switchPlan(ctx context.Context, b Branch) (switchPlan, error) {
	if r.operationRunning() {
		return switchPlan{}, ErrOperationRunning
	}
	if !b.Remote {
		if !ValidBranchName(b.Name) {
			return switchPlan{}, &InvalidBranchError{Ref: b.Name}
		}
		cur, err := r.currentBranch(ctx)
		if err != nil && !errors.Is(err, ErrDetachedHead) {
			return switchPlan{}, err
		}
		if cur == b.Name {
			return switchPlan{}, ErrAlreadyOnBranch
		}
		return switchPlan{local: b.Name}, nil
	}
	out, err := r.run(ctx, "remote")
	if err != nil {
		return switchPlan{}, err
	}
	var local string
	best := ""
	for _, remote := range strings.Fields(string(out)) {
		rest, ok := strings.CutPrefix(b.Name, remote+"/")
		if ok && rest != "" && len(remote) > len(best) {
			best, local = remote, rest
		}
	}
	if best == "" || !ValidBranchName(best) || !ValidBranchName(local) {
		return switchPlan{}, &InvalidBranchError{Ref: b.Ref}
	}
	cur, err := r.currentBranch(ctx)
	if err != nil && !errors.Is(err, ErrDetachedHead) {
		return switchPlan{}, err
	}
	if cur == local {
		return switchPlan{}, ErrAlreadyOnBranch
	}
	hash, err := r.readRef(ctx, "refs/heads/"+local)
	if err != nil {
		return switchPlan{}, err
	}
	if hash != "" {
		return switchPlan{local: local}, nil
	}
	return switchPlan{local: local, track: b.Ref}, nil
}

// SwitchCheck returns the local branch that Switch checks out. It runs no write command.
func (r *Repo) SwitchCheck(ctx context.Context, b Branch) (target string, err error) {
	plan, err := r.switchPlan(ctx, b)
	return plan.local, err
}

// Switch checks out a local branch, or creates a tracking branch for a remote row. It never stashes.
func (r *Repo) Switch(ctx context.Context, b Branch) (string, error) {
	plan, err := r.switchPlan(ctx, b)
	if err != nil {
		return "", err
	}
	if plan.track != "" {
		return r.runWrite(ctx, "", nil, "switch", "--create="+plan.local, "--track", "--end-of-options", plan.track)
	}
	return r.runWrite(ctx, "", nil, "switch", "--no-guess", "--end-of-options", plan.local)
}

func (r *Repo) rebaseOntoPlan(ctx context.Context, b Branch) (string, error) {
	cur, err := r.attachedBranch(ctx)
	if err != nil {
		return "", err
	}
	if !b.Remote && b.Name == cur {
		return "", ErrRebaseOntoSelf
	}
	if !slices.ContainsFunc([]string{"refs/heads/", "refs/remotes/"}, func(p string) bool {
		name, ok := strings.CutPrefix(b.Ref, p)
		return ok && !badName(name)
	}) {
		return "", &InvalidBranchError{Ref: b.Ref}
	}
	return cur, nil
}

// RebaseOntoCheck returns the current branch name. It runs no write command.
func (r *Repo) RebaseOntoCheck(ctx context.Context, b Branch) (current string, err error) {
	return r.rebaseOntoPlan(ctx, b)
}

// RebaseOnto rebases current onto b. A conflict leaves the rebase in progress.
// It returns ErrHistoryChanged when the current branch is not current.
func (r *Repo) RebaseOnto(ctx context.Context, b Branch, current string) (string, error) {
	cur, err := r.rebaseOntoPlan(ctx, b)
	if err != nil {
		return "", err
	}
	if cur != current {
		return "", ErrHistoryChanged
	}
	return r.runWrite(ctx, "", []string{"GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true"}, "rebase", "--end-of-options", b.Ref)
}
