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

// PairPatch returns the diff text of a resolved pair, for all files, in a form that git apply accepts.
func (r *Repo) PairPatch(ctx context.Context, rp Resolved) (string, error) {
	args := append(append([]string{}, diffBase...), "--binary", "-M")
	args = append(args, rp.Args...)
	out, err := r.run(ctx, append(args, "--")...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
