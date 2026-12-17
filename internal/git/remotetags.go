package git

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// RemoteTag is one tag of a remote. Object is the hash of the ref line.
// Commit is the hash of the peeled line when the remote gives one, else Object.
type RemoteTag struct{ Name, Object, Commit string }

// RemoteTagsLimit is the most output bytes that RemoteTags reads. It is a variable for the tests.
var RemoteTagsLimit int64 = 8 << 20

// ErrRemoteTagsTooLarge means that the remote lists more tags than g9t reads.
var ErrRemoteTagsTooLarge = errors.New("The remote lists too many tags. g9t does not read them.")

// UnverifiableTagNameError says that a local tag has a name that RemoteTags cannot report, so g9t cannot compare it with the remote.
type UnverifiableTagNameError struct{ Name string }

func (e *UnverifiableTagNameError) Error() string {
	return "The tag " + e.Name + " has a character that g9t cannot verify on a remote."
}

// RemoteNoURLError says that a remote has no URL in the configuration. git then reads the remote name as a path.
type RemoteNoURLError struct{ Remote string }

func (e *RemoteNoURLError) Error() string {
	return "The remote " + e.Remote + " has no URL. g9t does not read its tags."
}

// RemoteHelperError says that a remote has the setting vcs, so git uses a remote helper.
type RemoteHelperError struct{ Remote string }

func (e *RemoteHelperError) Error() string {
	return "The remote " + e.Remote + " has the setting vcs, so git uses a remote helper. g9t does not read its tags."
}

// RemoteTags lists the tags of a configured remote with git ls-remote. git reads the first fetch URL of the remote, not the push URL.
// skipped counts the lines that g9t does not trust: a name that is not a valid tag name, a name with a control character or bad UTF-8, and a line of another shape.
// The text of a name can still hold a character that a terminal reads as a command: the caller must clean it for display.
func (r *Repo) RemoteTags(ctx context.Context, remote string) (tags []RemoteTag, skipped int, err error) {
	if !ValidRemoteName(remote) {
		return nil, 0, &BadPushNameError{Name: remote}
	}
	cfg, err := r.readRemoteConfig(ctx)
	if err != nil {
		return nil, 0, err
	}
	names, err := r.remoteNames(ctx)
	if err != nil {
		return nil, 0, err
	}
	switch {
	case !slices.Contains(names, remote):
		return nil, 0, &RemoteNotFoundError{Name: remote}
	case cfg.urlCount[remote] == 0:
		return nil, 0, &RemoteNoURLError{Remote: remote}
	case cfg.vcs[remote]:
		return nil, 0, &RemoteHelperError{Remote: remote}
	}
	args := []string{"ls-remote", "--tags", "--end-of-options", remote}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	stdout := &capWriter{max: RemoteTagsLimit, stop: stop}
	stderr := &limitedBuffer{headMax: outputHead, tailMax: outputTail}
	code, err := r.execWriteTo(runCtx, "", nil, args, stdout, stderr)
	if stdout.over {
		return nil, 0, ErrRemoteTagsTooLarge
	}
	if err != nil {
		return nil, 0, err
	}
	if code != 0 {
		return nil, 0, newError(args, execResult{Stderr: []byte(strings.TrimRight(stderr.String(), "\r\n")), ExitCode: code})
	}
	tags, skipped = parseRemoteTags(stdout.buf.Bytes())
	return tags, skipped, nil
}

// parseRemoteTags reads the lines of git ls-remote --tags: a hash, a TAB, and refs/tags/<name> with an optional ^{} that marks the peeled line.
func parseRemoteTags(out []byte) (tags []RemoteTag, skipped int) {
	index := map[string]int{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		hash, ref, ok := strings.Cut(string(line), "\t")
		ref, isTag := strings.CutPrefix(ref, "refs/tags/")
		name, peeled := strings.CutSuffix(ref, "^{}")
		if !ok || !isTag || !objectPattern.MatchString(hash) || !TrustedTagName(name) {
			skipped++
			continue
		}
		i, seen := index[name]
		switch {
		case peeled && seen && tags[i].Commit == tags[i].Object:
			tags[i].Commit = hash
		case !peeled && !seen:
			index[name] = len(tags)
			tags = append(tags, RemoteTag{Name: name, Object: hash, Commit: hash})
		default:
			skipped++
		}
	}
	return tags, skipped
}

// TrustedTagName is true when RemoteTags can report a tag with this name. A force push of any other name cannot be checked against the remote.
func TrustedTagName(name string) bool {
	return validTagName(name) && utf8.ValidString(name) && !strings.ContainsFunc(name, unicode.IsControl)
}
