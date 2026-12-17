package git

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// TagRef is a local tag that a push sends. Object is the hash that refs/tags/Name holds:
// the tag object for an annotated tag, the commit for a lightweight tag.
type TagRef struct{ Name, Object string }

// TagPushResult is the result of a tag push that git accepted.
type TagPushResult struct {
	Output string
	// Pushed holds the tags that the remote did not have, in the order of the request.
	Pushed []string
	// Moved holds the tags that the remote had with another object and that a force push changed.
	Moved []string
	// UpToDate holds the tags that the remote already had with the same object.
	UpToDate []string
}

// RemoteTagExistsError says that the remote already has a tag with another object. g9t never moves a tag on a remote.
type RemoteTagExistsError struct {
	Remote string
	// Names holds the tags that the remote has with another object, in the order of the request.
	Names []string
	// Pushed holds the tags that git sent anyway. It is empty for a push of more than one tag, which is atomic.
	Pushed []string
	// Requested is the count of tags in the push. A push of more than one tag is atomic.
	Requested int
	Output    string
}

func (e *RemoteTagExistsError) Error() string {
	subject := "the tag " + strings.Join(e.Names, ", ")
	if len(e.Names) > 1 {
		subject = "the tags " + strings.Join(e.Names, ", ")
	}
	return "The remote " + e.Remote + " already has " + subject + " with a different value. g9t does not move a tag on a remote." + pushedSentence(e.Requested, len(e.Pushed))
}

// TagLeaseError says that the remote value of a tag differs from the value that the caller read. g9t moves nothing for that tag.
type TagLeaseError struct {
	Remote string
	Names  []string
	// Moved holds the tags that git moved anyway. It is empty for a push of more than one tag, which is atomic.
	Moved  []string
	Pushed []string
	// Requested is the count of tags in the push. A push of more than one tag is atomic.
	Requested int
	Output    string
}

func (e *TagLeaseError) Error() string {
	subject := "The tag " + strings.Join(e.Names, ", ")
	if len(e.Names) > 1 {
		subject = "The tags " + strings.Join(e.Names, ", ")
	}
	return subject + " on " + e.Remote + " changed after the read. Read the remote tags again." + pushedSentence(e.Requested, len(e.Moved)+len(e.Pushed))
}

// pushedSentence tells what a refused push of more than one tag sent. It is empty for one tag.
func pushedSentence(requested, sent int) string {
	switch {
	case requested < 2:
		return ""
	case sent == 0:
		return " No tag was pushed."
	case sent == 1:
		return " 1 tag was pushed."
	}
	return " " + strconv.Itoa(sent) + " tags were pushed."
}

// BadTagExpectError says that the expected remote value of a tag is not empty and not a full hash.
type BadTagExpectError struct{ Name string }

func (e *BadTagExpectError) Error() string {
	return "The remote value of the tag " + e.Name + " is not a full hash. g9t does not push it."
}

// TagChangedError says that a local tag is gone or holds another object than the request names.
type TagChangedError struct{ Name string }

func (e *TagChangedError) Error() string { return "The tag " + e.Name + " changed. Try again." }

// TagPushURLsError says that a remote has more than one push URL. git pushes to each URL as its own transaction, so a push can end half done.
type TagPushURLsError struct{ Remote string }

func (e *TagPushURLsError) Error() string {
	return "The remote " + e.Remote + " has more than one push URL. A tag push can reach only some of them. g9t does not push tags to it. Push with !push."
}

// PushSignError says that git could not sign the push certificate, for example because the key needs a passphrase that no agent holds. Nothing reaches the remote.
type PushSignError struct{ Output string }

func (e *PushSignError) Error() string {
	return "The push signature failed. Unlock the key in gpg-agent or ssh-agent, then try again."
}

// TagSignUnsupportedError says that push.gpgSign is true and the remote does not take signed pushes. Nothing reaches the remote.
type TagSignUnsupportedError struct {
	Remote string
	Output string
}

func (e *TagSignUnsupportedError) Error() string {
	return "The remote " + e.Remote + " does not accept a signed push. Set push.gpgSign to false or to if-asked, then try again."
}

// ErrNoTagSelected means that a tag push has no tag.
var ErrNoTagSelected = errors.New("No tag is selected. g9t pushes nothing.")

var objectPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func validTagName(name string) bool { return validRefFormat("refs/tags/" + name) }

// TagPushCheck returns an error when a push of the tags to the remote is not safe. It runs no push.
func (r *Repo) TagPushCheck(ctx context.Context, remote string, tags []TagRef) error {
	tags, _, err := r.tagPushCheck(ctx, remote, tags)
	if err != nil {
		return err
	}
	return r.checkLocalTags(ctx, tags)
}

func (r *Repo) tagPushCheck(ctx context.Context, remote string, tags []TagRef) ([]TagRef, remoteConfig, error) {
	if len(tags) == 0 {
		return nil, remoteConfig{}, ErrNoTagSelected
	}
	var unique []TagRef
	seen := map[string]bool{}
	for _, t := range tags {
		if !validTagName(t.Name) {
			return nil, remoteConfig{}, &BadPushNameError{Name: t.Name}
		}
		if !seen[t.Name] {
			seen[t.Name] = true
			unique = append(unique, t)
		}
	}
	if !ValidRemoteName(remote) {
		return nil, remoteConfig{}, &BadPushNameError{Name: remote}
	}
	cfg, err := r.remoteRulesCheck(ctx, remote)
	if err != nil {
		return nil, cfg, err
	}
	urls, err := r.urlList(ctx, "remote", "get-url", "--push", "--all", "--end-of-options", remote)
	if err != nil {
		return nil, cfg, err
	}
	if len(urls) > 1 {
		return nil, cfg, &TagPushURLsError{Remote: remote}
	}
	return unique, cfg, nil
}

// checkLocalTags refuses when a tag is gone or holds another object than the request names.
func (r *Repo) checkLocalTags(ctx context.Context, tags []TagRef) error {
	args := []string{"for-each-ref", "--format=%(objectname) %(refname)"}
	for _, t := range tags {
		if !objectPattern.MatchString(t.Object) {
			return &TagChangedError{Name: t.Name}
		}
		args = append(args, "refs/tags/"+t.Name)
	}
	out, err := r.run(ctx, args...)
	if err != nil {
		return err
	}
	have := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if object, ref, ok := strings.Cut(line, " "); ok {
			have[ref] = object
		}
	}
	for _, t := range tags {
		if have["refs/tags/"+t.Name] != t.Object {
			return &TagChangedError{Name: t.Name}
		}
	}
	return nil
}

// TagPushAt runs TagPushCheck, compares the state of the remote with the State of PushRemotes, and pushes the tags.
// It pushes nothing and returns ErrPushRemoteChanged when the state differs or is empty.
// The push never forces and does not follow tags. It signs as push.gpgSign says. A key that needs a question fails with a *PushSignError: see withoutTTYHint. More than one tag go in one atomic push.
// A tag that the remote has with the same object is not an error. A tag that the remote has with another object gives a *RemoteTagExistsError.
func (r *Repo) TagPushAt(ctx context.Context, remote string, tags []TagRef, state string) (TagPushResult, error) {
	return r.tagPushRun(ctx, remote, tags, nil, state)
}

// TagMove is a local tag that a force push sends. Expect is the object that the remote had at the read, or "" when the remote had no such tag.
type TagMove struct{ Name, Object, Expect string }

// TagForcePushAt is TagPushAt with a lease for each tag: git moves a tag only when the remote still holds Expect, and creates it only when Expect is "".
// A tag name that RemoteTags cannot report gives an *UnverifiableTagNameError, because its lease cannot come from a read.
// A tag whose remote value changed after the read gives a *TagLeaseError. Expect must be "" or a full hash of the length of the repository hash.
// With more than one tag the push is atomic, so a stale lease moves nothing.
func (r *Repo) TagForcePushAt(ctx context.Context, remote string, moves []TagMove, state string) (TagPushResult, error) {
	var tags []TagRef
	expect := map[string]string{}
	for _, m := range moves {
		if validTagName(m.Name) && !TrustedTagName(m.Name) {
			return TagPushResult{}, &UnverifiableTagNameError{Name: m.Name}
		}
		if m.Expect != "" && (!objectPattern.MatchString(m.Expect) || len(m.Expect) != len(m.Object)) {
			return TagPushResult{}, &BadTagExpectError{Name: m.Name}
		}
		if prev, seen := expect[m.Name]; seen {
			if prev != m.Expect {
				return TagPushResult{}, &BadTagExpectError{Name: m.Name}
			}
			continue
		}
		expect[m.Name] = m.Expect
		tags = append(tags, TagRef{Name: m.Name, Object: m.Object})
	}
	return r.tagPushRun(ctx, remote, tags, expect, state)
}

// tagPushRun pushes the tags. A non-nil lease map makes a force push: each tag has its entry, empty for a tag that must not exist.
func (r *Repo) tagPushRun(ctx context.Context, remote string, tags []TagRef, lease map[string]string, state string) (TagPushResult, error) {
	tags, cfg, err := r.tagPushCheck(ctx, remote, tags)
	if err != nil {
		return TagPushResult{}, err
	}
	if err := r.checkPushState(ctx, cfg, remote, state); err != nil {
		return TagPushResult{}, err
	}
	if err := r.checkLocalTags(ctx, tags); err != nil {
		return TagPushResult{}, err
	}
	// --porcelain gives one line for each tag, with flags that no locale changes.
	args := []string{"push", "--porcelain", "--no-follow-tags"}
	if len(tags) > 1 {
		args = append(args, "--atomic")
	}
	if lease != nil {
		for _, t := range tags {
			args = append(args, "--force-with-lease=refs/tags/"+t.Name+":"+lease[t.Name])
		}
	}
	args = append(args, "--end-of-options", remote)
	for _, t := range tags {
		ref := "refs/tags/" + t.Name
		args = append(args, ref+":"+ref)
	}
	// The porcelain lines come from stdout only: a hook can print a line of the same shape on stderr.
	// LC_ALL=C gives the English texts that signFailure reads.
	var mu sync.Mutex
	all := &limitedBuffer{headMax: outputHead, tailMax: outputTail}
	stdout := &limitedBuffer{headMax: outputHead, tailMax: outputTail}
	stderr := &limitedBuffer{headMax: outputHead, tailMax: outputTail}
	code, err := r.execWriteTo(withoutTTYHint(ctx), "", []string{"LC_ALL=C"}, args, &pairWriter{mu: &mu, own: stdout, all: all}, &pairWriter{mu: &mu, own: stderr, all: all})
	out, err := writeResult(args, all.String(), code, err)
	res := TagPushResult{Output: out}
	flags := pushedTags(stdout.String())
	for _, t := range tags {
		switch flags[t.Name].flag {
		case '*':
			res.Pushed = append(res.Pushed, t.Name)
		case '+':
			res.Moved = append(res.Moved, t.Name)
		case '=':
			res.UpToDate = append(res.UpToDate, t.Name)
		}
	}
	if err == nil {
		return res, nil
	}
	if signFailure(stderr.String(), "fatal: failed to sign the push certificate") {
		return res, &PushSignError{Output: out}
	}
	if signFailure(stderr.String(), "fatal: the receiving end does not support --signed push") {
		return res, &TagSignUnsupportedError{Remote: remote, Output: out}
	}
	var exists, stale []string
	for _, t := range tags {
		switch flags[t.Name].reason {
		case "already exists":
			exists = append(exists, t.Name)
		case "stale info":
			stale = append(stale, t.Name)
		}
	}
	if len(exists)+len(stale) > 0 && onlyLeaseOrExists(tags, flags) {
		if len(stale) > 0 {
			return res, &TagLeaseError{Remote: remote, Names: stale, Moved: res.Moved, Pushed: res.Pushed, Requested: len(tags), Output: out}
		}
		return res, &RemoteTagExistsError{Remote: remote, Names: exists, Pushed: res.Pushed, Requested: len(tags), Output: out}
	}
	return res, err
}

// pairWriter writes to its own buffer and to the buffer of both streams. The order between the two streams can differ from the order of git.
type pairWriter struct {
	mu       *sync.Mutex
	own, all *limitedBuffer
}

func (w *pairWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.own.Write(p)
	return w.all.Write(p)
}

type tagStatus struct {
	flag   byte
	reason string
}

// pushedTags reads the lines of git push --porcelain: flag, TAB, ref:ref, TAB, summary with an optional reason in parentheses.
func pushedTags(out string) map[string]tagStatus {
	status := map[string]tagStatus{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || len(fields[0]) != 1 {
			continue
		}
		src, dst, ok := strings.Cut(fields[1], ":")
		name, isTag := strings.CutPrefix(dst, "refs/tags/")
		if !ok || !isTag || src != dst {
			continue
		}
		st := tagStatus{flag: fields[0][0]}
		if _, rest, ok := strings.Cut(fields[2], "] ("); ok {
			st.reason = strings.TrimSuffix(rest, ")")
		}
		status[name] = st
	}
	return status
}

// onlyLeaseOrExists is true when each failed tag has the reason "already exists" or "stale info", or is a victim of the atomic push.
func onlyLeaseOrExists(tags []TagRef, flags map[string]tagStatus) bool {
	for _, t := range tags {
		st := flags[t.Name]
		switch {
		case st.flag != '!', st.reason == "already exists", st.reason == "stale info", st.reason == "atomic push failed", st.reason == "atomic push failure":
		default:
			return false
		}
	}
	return true
}

func signFailure(out, line string) bool {
	return slices.Contains(strings.Split(out, "\n"), line)
}
