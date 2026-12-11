package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var (
	ErrStagedDiffers = errors.New("Some staged changes differ from the working tree. Commit or unstage them first.")
	ErrSparse        = errors.New("Reset does not work in a sparse checkout")
)

// ResetInfo is what the confirmation shows and what ResetRun needs.
type ResetInfo struct {
	Hash       string // full hash of the oldest commit to remove
	Parent     string // full hash of its first parent; empty when Hash is a root commit
	Root       bool
	Removed    []string // full hashes of the commits that leave the branch, newest first
	Labels     []string // short hash and subject of each removed commit, in the order of Removed
	OnUpstream bool     // the upstream of the current branch has at least one removed commit
	Dirty      bool     // the index or the working tree has a change of a tracked file
	Head       string   // full hash of HEAD at the check
	HeadShort  string   // short hash of HEAD at the check
	Branch     string   // full ref of HEAD at the check
}

// ResetCheck validates the request and returns the info. It runs no write command.
func (r *Repo) ResetCheck(ctx context.Context, name string) (ResetInfo, error) {
	var info ResetInfo
	if r.operationRunning() {
		return info, ErrOperationRunning
	}
	branch, err := r.currentBranchRef(ctx)
	if err != nil {
		return info, err
	}
	info.Branch = branch
	if info.Hash, err = r.rebaseHash(ctx, name); err != nil {
		return info, err
	}
	ok, err := r.isAncestor(ctx, info.Hash, "HEAD")
	if err != nil {
		return info, err
	}
	if !ok {
		return info, fmt.Errorf("%w: %s", ErrNotAncestor, info.Hash)
	}
	if info.Head, err = r.headHash(ctx); err != nil {
		return info, err
	}
	out, err := r.run(ctx, "rev-list", "--parents", "-n", "1", info.Hash)
	if err != nil {
		return info, err
	}
	if f := strings.Fields(string(out)); len(f) > 1 {
		info.Parent = f[1]
	} else {
		info.Root = true
	}
	removed, labels, short, err := r.resetRange(ctx, info.Parent)
	if err != nil {
		return info, err
	}
	if !slices.Contains(removed, info.Hash) {
		return info, ErrHistoryChanged
	}
	info.Removed, info.Labels, info.HeadShort = removed, labels, short
	if info.OnUpstream, err = r.rewritesUpstream(ctx, info.Hash); err != nil {
		return info, err
	}
	info.Dirty, err = r.resetGuard(ctx)
	return info, err
}

// resetRange lists the commits that a reset to parent removes, newest first. An empty parent means all commits.
func (r *Repo) resetRange(ctx context.Context, parent string) (hashes, labels []string, headShort string, err error) {
	args := []string{"log", "--topo-order", "--format=%H%x00%h%x00%s", "HEAD"}
	if parent != "" {
		args = append(args, "--not", parent)
	}
	out, err := r.run(ctx, args...)
	if err != nil {
		return nil, nil, "", err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.SplitN(line, "\x00", 3)
		if len(f) != 3 {
			continue
		}
		if headShort == "" {
			headShort = f[1]
		}
		hashes = append(hashes, f[0])
		labels = append(labels, strings.TrimSpace(f[1]+" "+f[2]))
	}
	return hashes, labels, headShort, nil
}

// resetGuard refuses the states where the reset loses data. It reports whether a tracked file has a change.
func (r *Repo) resetGuard(ctx context.Context) (bool, error) {
	res, err := r.result(ctx, "config", "--bool", "core.sparseCheckout")
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(string(res.Stdout)) == "true" {
		return false, ErrSparse
	}
	out, err := r.run(ctx, "status", "--porcelain=v2", "-z", "--untracked-files=no")
	if err != nil {
		return false, err
	}
	entries, err := parseStatus(out)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Unmerged || (e.X != '.' && e.Y != '.') {
			return false, ErrStagedDiffers
		}
	}
	return len(entries) > 0, nil
}

func (r *Repo) currentBranchRef(ctx context.Context) (string, error) {
	res, err := r.result(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", ErrDetachedHead
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// ResetRun removes the commits of the info from the branch. The changes stay in the working tree.
// It returns the short hash of the new HEAD, or "" when the branch has no commit.
func (r *Repo) ResetRun(ctx context.Context, info ResetInfo) (string, error) {
	if r.operationRunning() {
		return "", ErrOperationRunning
	}
	branch, err := r.currentBranchRef(ctx)
	if err != nil {
		return "", err
	}
	if info.Branch == "" || branch != info.Branch {
		return "", ErrHistoryChanged
	}
	head, err := r.headHash(ctx)
	if err != nil {
		return "", err
	}
	if info.Head == "" || head != info.Head {
		return "", ErrHistoryChanged
	}
	removed, _, _, err := r.resetRange(ctx, info.Parent)
	if err != nil {
		return "", err
	}
	if !slices.Equal(removed, info.Removed) {
		return "", ErrHistoryChanged
	}
	if _, err := r.resetGuard(ctx); err != nil {
		return "", err
	}
	if info.Root {
		if _, err := r.runWrite(ctx, "", nil, "update-ref", "-d", "HEAD", head); err != nil {
			return "", err
		}
		_, err := r.runWrite(ctx, "", nil, "read-tree", "--empty")
		return "", err
	}
	if _, err := r.runWrite(ctx, "", nil, "reset", "--mixed", "--quiet", "--end-of-options", info.Parent); err != nil {
		return "", err
	}
	out, err := r.run(ctx, "rev-parse", "--short", "HEAD")
	return strings.TrimSpace(string(out)), err
}
