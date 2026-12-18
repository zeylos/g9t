package git

import (
	"context"
	"strings"
)

// CommitBody returns the message of a commit as its author wrote it, with no header and no stat.
func (r *Repo) CommitBody(ctx context.Context, hash string) (string, error) {
	out, err := r.run(ctx, "show", "--no-patch", "--no-color", "--no-show-signature", "--format=%B", "--end-of-options", hash)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}

// PairPatch returns the diff text of a resolved pair, for all files, in a form that git apply accepts. The patch is minimal only when each file fits.
func (r *Repo) PairPatch(ctx context.Context, rp Resolved) (string, error) {
	files, err := r.Files(ctx, rp)
	if err != nil {
		return "", err
	}
	var srcs []sideSource
	for _, f := range files {
		if f.Status != '?' {
			srcs = append(srcs, changeSources(rp, f)...)
		}
	}
	args := append(r.diffHunkArgs(ctx, srcs), "--binary", "-M")
	args = append(args, rp.Args...)
	out, err := r.run(ctx, append(args, "--")...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
