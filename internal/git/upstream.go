package git

import (
	"context"
	"strings"
)

// Upstream returns the upstream and its remote for a local branch. Both are empty when the branch has no upstream.
func (r *Repo) Upstream(ctx context.Context, branch string) (upstream, remote string, err error) {
	if branch == "" {
		return "", "", nil
	}
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)%00%(upstream:short)%00%(upstream:remotename)", "refs/heads/"+branch)
	if err != nil {
		return "", "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\x00")
		if len(f) == 3 && f[0] == "refs/heads/"+branch {
			return f[1], f[2], nil
		}
	}
	return "", "", nil
}
