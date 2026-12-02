package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// RemoteNotFoundError says that the repository has no remote with the name.
type RemoteNotFoundError struct{ Name string }

func (e *RemoteNotFoundError) Error() string { return "No remote named " + e.Name }

func badName(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return true
	}
	return strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f })
}

// ValidRemoteName reports whether name is safe as the remote argument of a git command.
func ValidRemoteName(name string) bool { return !badName(name) && !strings.Contains(name, ":") }

// ValidBranchName reports whether name is safe in a refspec.
func ValidBranchName(name string) bool {
	return !badName(name) && !strings.ContainsAny(name, ":?*[\\^~") && !strings.Contains(name, "..") && !strings.HasSuffix(name, "/")
}

// RemoteURL returns the URL of the remote as written in the configuration. It ignores url.<base>.insteadOf,
// so that the forge code sees the host that the user wrote.
func (r *Repo) RemoteURL(ctx context.Context, name string) (string, error) {
	if !ValidRemoteName(name) {
		return "", fmt.Errorf("invalid remote name %q", name)
	}
	args := []string{"config", "--get", "remote." + name + ".url"}
	res, err := r.result(ctx, args...)
	if err != nil {
		return "", err
	}
	switch res.ExitCode {
	case 0:
		return strings.TrimSpace(string(res.Stdout)), nil
	case 1:
		return "", &RemoteNotFoundError{Name: name}
	}
	return "", newError(args, res)
}

const oldGitText = "g9t needs git 2.29 or newer: this git has no fetch option --no-write-fetch-head."

// FetchRefs runs git fetch with the refspecs and no tags. It returns the combined output.
// It does not write FETCH_HEAD, so the fetch of the user stays as it was. The option needs git 2.29.
func (r *Repo) FetchRefs(ctx context.Context, remote string, refspecs ...string) (string, error) {
	if !ValidRemoteName(remote) {
		return "", fmt.Errorf("invalid remote name %q", remote)
	}
	if len(refspecs) == 0 {
		return "", fmt.Errorf("no refspec given")
	}
	for _, spec := range refspecs {
		if badName(strings.TrimPrefix(spec, "+")) {
			return "", fmt.Errorf("invalid refspec %q", spec)
		}
	}
	args := append([]string{"fetch", "--no-tags", "--no-write-fetch-head", "--end-of-options", remote}, refspecs...)
	out, err := r.runWrite(ctx, "", nil, args...)
	var ge *Error
	if err != nil && errors.As(err, &ge) && strings.Contains(out, "no-write-fetch-head") {
		ge.Stderr = oldGitText + "\n" + ge.Stderr
		out = oldGitText + "\n" + out
	}
	return out, err
}
