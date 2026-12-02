package app

import (
	"context"

	"github.com/zeylos/g9t/internal/git"
)

// readFiles lists the changed files of the pair. When a side is the working tree or the index, a path with a merge conflict has the status U.
func (a *Model) readFiles(ctx context.Context, rp git.Resolved) ([]git.FileChange, error) {
	files, err := a.repo.Files(ctx, rp)
	if err != nil || !pairHasStatusSide(rp.Pair) {
		return files, err
	}
	paths, err := a.repo.Unmerged(ctx)
	if err != nil {
		return nil, err
	}
	unmerged := map[string]bool{}
	for _, p := range paths {
		unmerged[p] = true
	}
	if len(unmerged) == 0 {
		return files, nil
	}
	for i, f := range files {
		if unmerged[f.Path] {
			files[i] = git.FileChange{Path: f.Path, Status: 'U'}
		}
	}
	return files, nil
}
