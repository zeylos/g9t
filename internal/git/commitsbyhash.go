package git

import (
	"bytes"
	"context"
	"strings"
)

// commitsBatch is the most hashes that one git process gets, so that the command line stays short.
const commitsBatch = 1000

// RemoteNames lists the configured remotes, in the order of git remote.
func (r *Repo) RemoteNames(ctx context.Context) ([]string, error) { return r.remoteNames(ctx) }

// FetchURL returns the first fetch URL of a configured remote, with url.<base>.insteadOf applied. This is the URL that RemoteTags reads.
// The text can hold a password: the caller must compare it and never show it.
func (r *Repo) FetchURL(ctx context.Context, remote string) (string, error) {
	if !ValidRemoteName(remote) {
		return "", &BadPushNameError{Name: remote}
	}
	out, err := r.run(ctx, "remote", "get-url", remote)
	return strings.TrimRight(string(out), "\r\n"), err
}

// CommitExists tells whether the repository has the commit. It runs one git process and never fetches a missing object.
func (r *Repo) CommitExists(ctx context.Context, hash string) (bool, error) {
	if !objectPattern.MatchString(hash) {
		return false, nil
	}
	var stdout, stderr bytes.Buffer
	code, err := r.execWriteTo(ctx, "", []string{"GIT_NO_LAZY_FETCH=1", "LC_ALL=C"}, []string{"cat-file", "-e", hash + "^{commit}"}, &stdout, &stderr)
	if err != nil {
		return false, err
	}
	return code == 0, nil
}

// CommitsByHash returns the commits of the repository for the hashes, keyed by full hash.
// A hash that is not an object hash, that is missing or that is not a commit has no entry.
// It runs one git process for each batch of hashes and never fetches a missing object.
func (r *Repo) CommitsByHash(ctx context.Context, hashes []string) (map[string]Commit, error) {
	out := map[string]Commit{}
	seen := map[string]bool{}
	var want []string
	for _, h := range hashes {
		if objectPattern.MatchString(h) && !seen[h] {
			seen[h] = true
			want = append(want, h)
		}
	}
	for len(want) > 0 {
		n := min(commitsBatch, len(want))
		args := append([]string{"log", "-z", "--no-color", "--no-show-signature", "--no-walk=unsorted", "--ignore-missing", "--format=" + commitFormat, "--end-of-options"}, want[:n]...)
		args = append(args, "--")
		want = want[n:]
		var stdout, stderr bytes.Buffer
		code, err := r.execWriteTo(ctx, "", []string{"GIT_NO_LAZY_FETCH=1", "LC_ALL=C"}, args, &stdout, &stderr)
		if err != nil {
			return nil, err
		}
		if code != 0 {
			return nil, newError(args, execResult{Stderr: []byte(strings.TrimRight(stderr.String(), "\r\n")), ExitCode: code})
		}
		commits, err := parseCommits(stdout.Bytes())
		if err != nil {
			return nil, err
		}
		for _, c := range commits {
			out[c.Hash] = c
		}
	}
	return out, nil
}
