package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// RemoteBranch is a branch on a remote, as its remote-tracking ref shows it.
type RemoteBranch struct {
	Tracking string // refs/remotes/origin/x
	Name     string // origin/x
	Remote   string // origin
	Ref      string // the ref on the remote: refs/heads/x
	Hash     string // full hash of the commit that the remote-tracking ref names. The push uses it as the lease value.
	Short    string
	Subject  string
	URL      string // the fetch URL of the remote, for display: credentials removed
	PushURL  string // the URL that the push uses, for display: credentials removed. Empty when it is the same as the fetch URL.

	// urlSum is a hash of the raw URLs. The run compares it, and it keeps the raw URLs out of every print of the struct.
	urlSum string
}

// NoRemoteURLError says that a remote has no url in the configuration. git then reads the remote name as a path.
type NoRemoteURLError struct{ Remote string }

func (e *NoRemoteURLError) Error() string {
	return "The remote " + e.Remote + " has no URL. g9t does not delete a branch on it."
}

// PushURLCountError says that git pushes to more than one URL for a remote.
type PushURLCountError struct{ Remote string }

func (e *PushURLCountError) Error() string {
	return "The remote " + e.Remote + " has more than one push URL. g9t does not delete a branch on it."
}

// UnknownRemoteError says that g9t cannot find one remote and one branch for a remote-tracking ref.
type UnknownRemoteError struct{ Name string }

func (e *UnknownRemoteError) Error() string { return "g9t cannot find the remote of " + e.Name + "." }

// NotBranchError says that a remote-tracking ref is not a plain branch, for example origin/HEAD.
type NotBranchError struct{ Name string }

func (e *NotBranchError) Error() string { return e.Name + " is not a branch. g9t does not delete it." }

// DefaultBranchError says that a remote-tracking ref is the default branch of its remote.
type DefaultBranchError struct{ Name string }

func (e *DefaultBranchError) Error() string {
	return e.Name + " is the default branch of the remote. g9t does not delete it."
}

// PushInterruptedError says that a stop came while git ran the push to a remote and that git did not report a result.
type PushInterruptedError struct {
	Remote string
	Err    error
}

func (e *PushInterruptedError) Error() string {
	return "The push to " + e.Remote + " stopped: " + e.Err.Error()
}

func (e *PushInterruptedError) Unwrap() error { return e.Err }

// DisplayURL is the form of a URL that the remotes table shows.
func DisplayURL(raw string) string { return displayURL(raw) }

type remoteURLs struct{ url, push, sum string }

// displayURL removes the credentials of a URL with a scheme, and the query and the fragment of a URL whose scheme is not file, ssh, git, git+ssh or ssh+git. The scp form and a plain path stay as they are.
// A file URL has no user-info: an @ in it is a part of the path, so the URL stays as it is.
// The user-info ends at the last @ before the first / that follows the scheme, as in git. A ? or a # does not end it.
// For an ssh scheme only the password goes: the user name is not a secret.
// For another scheme, an @ that is still in the result removes everything before it: a wrong host is better than a password.
func displayURL(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok || scheme == "" || strings.Contains(scheme, "/") {
		return raw
	}
	if bare(scheme) == "file" {
		return raw
	}
	ssh := strings.Contains(strings.ToLower(scheme), "ssh")
	strip := queryIsNotPath(scheme)
	cutQuery := func(s string) string {
		if i := strings.IndexAny(s, "?#"); i >= 0 && strip {
			return s[:i]
		}
		return s
	}
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[:i] + cutQuery(rest[i:])
	}
	authority, _, _ := strings.Cut(rest, "/")
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		if !ssh {
			if i := strings.LastIndex(rest, "@"); i >= 0 {
				return scheme + "://" + cutQuery(rest[i+1:])
			}
		}
		return scheme + "://" + cutQuery(rest)
	}
	keep := ""
	if ssh {
		if user, _, _ := strings.Cut(rest[:at], ":"); user != "" {
			keep = user + "@"
		}
	}
	tail := rest[at+1:]
	if !ssh {
		if i := strings.LastIndex(tail, "@"); i >= 0 {
			tail = tail[i+1:]
		}
	}
	return scheme + "://" + keep + cutQuery(tail)
}

// queryIsNotPath tells if git reads ? and # in a URL of this scheme as a query and a fragment.
// For file, ssh, git, git+ssh and ssh+git, they are a part of the path. A transport helper prefix, as in foo::ssh, does not change the rule.
func queryIsNotPath(scheme string) bool {
	switch bare(scheme) {
	case "file", "ssh", "git", "git+ssh", "ssh+git":
		return false
	}
	return true
}

// bare gives the scheme in lower case, without a transport helper prefix.
func bare(scheme string) string {
	if i := strings.LastIndex(scheme, "::"); i >= 0 {
		scheme = scheme[i+2:]
	}
	return strings.ToLower(scheme)
}

func (r *Repo) urlList(ctx context.Context, args ...string) ([]string, error) {
	out, err := r.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var list []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			list = append(list, line)
		}
	}
	return list, nil
}

// effectiveValues returns the values of a multi-value key that git uses: the values after the last empty value.
func (r *Repo) effectiveValues(ctx context.Context, key string) ([]string, error) {
	args := []string{"config", "-z", "--get-all", key}
	res, err := r.result(ctx, args...)
	if err != nil {
		return nil, err
	}
	switch res.ExitCode {
	case 0:
	case 1:
		return nil, nil
	default:
		return nil, newError(args, res)
	}
	values := strings.Split(strings.TrimSuffix(string(res.Stdout), "\x00"), "\x00")
	for i := len(values) - 1; i >= 0; i-- {
		if values[i] == "" {
			return values[i+1:], nil
		}
	}
	return values, nil
}

// requireConfigURL returns a NoRemoteURLError when git has no remote.<name>.url value.
func (r *Repo) requireConfigURL(ctx context.Context, remote string) error {
	urls, err := r.effectiveValues(ctx, "remote."+remote+".url")
	if err == nil && len(urls) == 0 {
		return &NoRemoteURLError{Remote: remote}
	}
	return err
}

// remoteURLs reads the URLs that git uses for the remote, with insteadOf and pushInsteadOf applied.
// git remote get-url gives back the remote name when no URL is set, so the configuration test comes first.
func (r *Repo) remoteURLs(ctx context.Context, remote string) (remoteURLs, error) {
	if err := r.requireConfigURL(ctx, remote); err != nil {
		return remoteURLs{}, err
	}
	fetch, err := r.urlList(ctx, "remote", "get-url", "--all", "--end-of-options", remote)
	if err != nil {
		return remoteURLs{}, err
	}
	push, err := r.urlList(ctx, "remote", "get-url", "--push", "--all", "--end-of-options", remote)
	if err != nil {
		return remoteURLs{}, err
	}
	if len(fetch) == 0 || len(push) == 0 {
		return remoteURLs{}, &NoRemoteURLError{Remote: remote}
	}
	if len(push) != 1 {
		return remoteURLs{}, &PushURLCountError{Remote: remote}
	}
	sum := sha256.Sum256([]byte(strings.Join(fetch, "\x00") + "\x01" + strings.Join(push, "\x00")))
	urls := remoteURLs{sum: hex.EncodeToString(sum[:])}
	if !slices.Equal(fetch, push) {
		urls.push = displayURL(push[0])
	}
	for i, u := range fetch {
		fetch[i] = displayURL(u)
	}
	urls.url = strings.Join(fetch, " ")
	return urls, nil
}

const remotesPrefix = "refs/remotes/"

type trackingRef struct{ hash, short, symref, subject string }

func (r *Repo) trackingRefs(ctx context.Context) (map[string]trackingRef, error) {
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(objectname:short)%00%(symref)%00%(contents:subject)", "refs/remotes")
	if err != nil {
		return nil, err
	}
	refs := map[string]trackingRef{}
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\x00")
		if len(f) != 5 {
			return nil, fmt.Errorf("unexpected for-each-ref line %q", line)
		}
		refs[f[0]] = trackingRef{hash: f[1], short: f[2], symref: f[3], subject: f[4]}
	}
	return refs, nil
}

// fetchSpecs returns the fetch refspecs of each configured remote.
func (r *Repo) fetchSpecs(ctx context.Context) (map[string][]string, []string, error) {
	args := []string{"config", "-z", "--get-regexp", `^remote\..*\.fetch$`}
	res, err := r.result(ctx, args...)
	if err != nil {
		return nil, nil, err
	}
	switch res.ExitCode {
	case 0:
	case 1:
		return nil, nil, nil
	default:
		return nil, nil, newError(args, res)
	}
	specs := map[string][]string{}
	var order []string
	for _, entry := range strings.Split(string(res.Stdout), "\x00") {
		key, value, ok := strings.Cut(entry, "\n")
		if !ok {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".fetch")
		if _, seen := specs[name]; !seen {
			order = append(order, name)
		}
		specs[name] = append(specs[name], value)
	}
	return specs, order, nil
}

// globMatch matches name against a pattern with at most one star.
func globMatch(pattern, name string) (string, bool) {
	pre, suf, glob := strings.Cut(pattern, "*")
	if !glob {
		return "", pattern == name
	}
	if len(name) < len(pre)+len(suf) || !strings.HasPrefix(name, pre) || !strings.HasSuffix(name, suf) {
		return "", false
	}
	return name[len(pre) : len(name)-len(suf)], true
}

// sourceOf maps a remote-tracking ref back to the ref on the remote through the fetch refspecs of one remote.
// It returns found false when no refspec maps the ref, and ok false when the refspecs disagree or a negative refspec excludes the ref.
func sourceOf(specs []string, tracking string) (ref string, found, ok bool) {
	var negative []string
	for _, spec := range specs {
		if neg, isNeg := strings.CutPrefix(spec, "^"); isNeg {
			negative = append(negative, neg)
			continue
		}
		from, to, hasTo := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !hasTo || strings.Count(from, "*") != strings.Count(to, "*") || strings.Count(to, "*") > 1 {
			continue
		}
		mid, match := globMatch(to, tracking)
		if !match {
			continue
		}
		got := from
		if strings.Contains(from, "*") {
			got = strings.Replace(from, "*", mid, 1)
		}
		if found && got != ref {
			return "", true, false
		}
		ref, found = got, true
	}
	for _, neg := range negative {
		if _, match := globMatch(neg, ref); found && match {
			return "", true, false
		}
	}
	return ref, found, true
}

// RemoteBranchDeleteCheck validates the delete of remote branches. It runs no write command and no network command.
// It finds the remote and the ref on the remote through the fetch refspecs, and it refuses when the answer is not unique.
// It refuses the default branch that refs/remotes/<remote>/HEAD shows. When that symbolic ref does not exist, the default branch is unknown and the delete is permitted.
func (r *Repo) RemoteBranchDeleteCheck(ctx context.Context, want []RefAt) ([]RemoteBranch, error) {
	if len(want) == 0 {
		return nil, errors.New("no branch to delete")
	}
	seen := map[string]bool{}
	for _, w := range want {
		if !strings.HasPrefix(w.Ref, remotesPrefix) || len(w.Ref) == len(remotesPrefix) {
			return nil, fmt.Errorf("%q is not a remote-tracking ref", w.Ref)
		}
		if seen[w.Ref] {
			return nil, fmt.Errorf("%q is two times in the request", w.Ref)
		}
		seen[w.Ref] = true
	}
	refs, err := r.trackingRefs(ctx)
	if err != nil {
		return nil, err
	}
	specs, order, err := r.fetchSpecs(ctx)
	if err != nil {
		return nil, err
	}
	branches := make([]RemoteBranch, 0, len(want))
	targets := map[string]bool{}
	urlsOf := map[string]remoteURLs{}
	for _, w := range want {
		cur, exists := refs[w.Ref]
		if !exists || w.Hash == "" || cur.hash != w.Hash {
			return nil, ErrBranchesChanged
		}
		name := strings.TrimPrefix(w.Ref, remotesPrefix)
		if cur.symref != "" || strings.HasSuffix(w.Ref, "/HEAD") {
			return nil, &NotBranchError{Name: name}
		}
		var remote, ref string
		count := 0
		for _, candidate := range order {
			got, found, ok := sourceOf(specs[candidate], w.Ref)
			if found {
				remote, ref = candidate, got
				count++
				if !ok {
					count = 2
				}
			}
		}
		short, isHeads := strings.CutPrefix(ref, "refs/heads/")
		if count != 1 || !isHeads || short == "" {
			return nil, &UnknownRemoteError{Name: name}
		}
		if !ValidRemoteName(remote) || !ValidBranchName(ref) {
			return nil, &UnknownRemoteError{Name: name}
		}
		urls, known := urlsOf[remote]
		if !known {
			if urls, err = r.remoteURLs(ctx, remote); err != nil {
				return nil, err
			}
			urlsOf[remote] = urls
		}
		if head, ok := refs[remotesPrefix+remote+"/HEAD"]; ok && head.symref == w.Ref {
			return nil, &DefaultBranchError{Name: name}
		}
		key := remote + "\x00" + ref
		if targets[key] {
			return nil, fmt.Errorf("two requested branches are %s on %s", ref, remote)
		}
		targets[key] = true
		branches = append(branches, RemoteBranch{
			Tracking: w.Ref, Name: name, Remote: remote, Ref: ref,
			Hash: cur.hash, Short: cur.short, Subject: cur.subject,
			URL: urls.url, PushURL: urls.push, urlSum: urls.sum,
		})
	}
	return branches, nil
}

// RemoteBranchDeleteRun deletes the branches on their remotes.
// It does the check again first and deletes nothing when a branch is not as the caller saw it.
// It runs one push for each remote, in the order of the first branch of each remote. Each branch has a lease on its hash.
// A remote with more than one branch gets --atomic. The run stops at the first push that fails; done holds the branches of the pushes that passed.
func (r *Repo) RemoteBranchDeleteRun(ctx context.Context, branches []RemoteBranch) (done []RemoteBranch, out string, err error) {
	want := make([]RefAt, len(branches))
	for i, b := range branches {
		want[i] = RefAt{Ref: b.Tracking, Hash: b.Hash}
	}
	checked, err := r.RemoteBranchDeleteCheck(ctx, want)
	if err != nil {
		return nil, "", err
	}
	for i, b := range checked {
		given := branches[i]
		if given.Name != b.Name || given.Remote != b.Remote || given.Ref != b.Ref || given.urlSum != b.urlSum {
			return nil, "", ErrBranchesChanged
		}
	}
	var remotes []string
	groups := map[string][]RemoteBranch{}
	for _, b := range checked {
		if _, ok := groups[b.Remote]; !ok {
			remotes = append(remotes, b.Remote)
		}
		groups[b.Remote] = append(groups[b.Remote], b)
	}
	var outputs []string
	for _, remote := range remotes {
		group := groups[remote]
		args := []string{"push"}
		for _, b := range group {
			args = append(args, "--force-with-lease="+b.Ref+":"+b.Hash)
		}
		// push.followTags would push annotated tags together with a delete.
		args = append(args, "--no-follow-tags")
		if len(group) > 1 {
			args = append(args, "--atomic")
		}
		args = append(args, "--end-of-options", remote)
		for _, b := range group {
			args = append(args, ":"+b.Ref)
		}
		if err := ctx.Err(); err != nil {
			return done, strings.Join(outputs, "\n"), err
		}
		text, err := r.runWrite(ctx, "", nil, args...)
		if text != "" {
			outputs = append(outputs, text)
		}
		if err != nil {
			if ctx.Err() != nil {
				// git removes a remote-tracking ref only after the remote accepted the delete, also when the stop came later.
				rctx, cancel := rereadContext(ctx)
				refs, rerr := r.trackingRefs(rctx)
				cancel()
				if rerr == nil {
					for _, b := range group {
						if _, ok := refs[b.Tracking]; !ok {
							done = append(done, b)
						}
					}
				}
				err = &PushInterruptedError{Remote: remote, Err: err}
			}
			return done, strings.Join(outputs, "\n"), err
		}
		done = append(done, group...)
	}
	return done, strings.Join(outputs, "\n"), nil
}
