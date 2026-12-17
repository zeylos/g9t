package git

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// BadPushNameError says that a remote name or a branch name is not safe for a push command.
type BadPushNameError struct{ Name string }

func (e *BadPushNameError) Error() string {
	return "The name " + strconv.Quote(e.Name) + " is not valid. g9t does not push it."
}

// PushNoURLError says that a remote has no URL in the configuration. git then reads the remote name as a path.
type PushNoURLError struct{ Remote string }

func (e *PushNoURLError) Error() string {
	return "The remote " + e.Remote + " has no URL. g9t does not push to it."
}

// PushRefspecError says that a remote has its own push refspec.
type PushRefspecError struct{ Remote string }

func (e *PushRefspecError) Error() string {
	return "The remote " + e.Remote + " has a push refspec. g9t does not use it. Push with !push."
}

// PushMirrorError says that a remote is a mirror.
type PushMirrorError struct{ Remote string }

func (e *PushMirrorError) Error() string {
	return "The remote " + e.Remote + " is a mirror. g9t does not push to it. Push with !push."
}

// PushMirrorValueError says that a remote has a mirror value that git does not read. git then stops on each remote command of the repository.
type PushMirrorValueError struct{ Remote string }

func (e *PushMirrorValueError) Error() string {
	return "The remote " + e.Remote + " has a mirror value that git does not read. g9t does not push."
}

// PushHelperError says that a remote has the setting vcs. git then pushes with a remote helper, not to the URL.
type PushHelperError struct{ Remote string }

func (e *PushHelperError) Error() string {
	return "The remote " + e.Remote + " has the setting vcs, so git uses a remote helper. g9t does not push to it. Push with !push."
}

// HasUpstreamError says that the branch has an upstream, so that a first push does not apply.
type HasUpstreamError struct{ Branch string }

func (e *HasUpstreamError) Error() string {
	return "The branch " + e.Branch + " already has an upstream. g9t does not set it again."
}

// ErrPushRemoteChanged means that the URLs of the remote changed after PushRemotes read them. g9t pushes nothing.
var ErrPushRemoteChanged = errors.New("The URLs of the remote changed. Try again.")

// PushRemote is one remote for the choice of a first push.
type PushRemote struct {
	Name string
	// URL is the first push URL that git uses, with credentials removed. Empty when the remote has no URL.
	URL string
	// MoreURLs is the count of the other push URLs. git pushes to each one.
	MoreURLs int
	// Problem is the text that FirstPushCheck gives for this remote. Empty when the remote is fit.
	Problem string
	// FirstPushOnly is true when a rule of a first push, and not a rule that each push shares, sets Problem. A branch with an upstream still pushes to this remote with PushAt.
	FirstPushOnly bool
	// State is an opaque sum of the url and pushurl values and of the push URLs that git uses. The At functions compare it. Empty when a rule that each push shares refuses the remote.
	State string
	// FetchURLDiffers is true when the first fetch URL is not the push URL. RemoteTags reads the fetch URL, so its values do not describe the remote that a push reaches.
	FetchURLDiffers bool
	// HasTracking is true when the repository has the remote-tracking ref of the branch that PushRemotesFor got, as the fetch refspecs of the remote map it.
	HasTracking bool
}

// FirstPushCheck returns an error when a first push of the branch to the remote is not safe.
// It does not refuse a remote with more than one push URL: git pushes to each URL.
func (r *Repo) FirstPushCheck(ctx context.Context, remote, branch string) error {
	_, err := r.firstPushCheck(ctx, remote, branch)
	return err
}

func (r *Repo) firstPushCheck(ctx context.Context, remote, branch string) (remoteConfig, error) {
	cfg, err := r.pushToCheck(ctx, remote, branch)
	if err != nil {
		return cfg, err
	}
	upstream, _, err := r.Upstream(ctx, branch)
	if err != nil {
		return cfg, err
	}
	if upstream != "" {
		return cfg, &HasUpstreamError{Branch: branch}
	}
	return cfg, nil
}

// pushToCheck holds the rules that a first push and a push of a branch to a chosen remote share. It does not read the upstream.
func (r *Repo) pushToCheck(ctx context.Context, remote, branch string) (remoteConfig, error) {
	if !ValidRemoteName(remote) {
		return remoteConfig{}, &BadPushNameError{Name: remote}
	}
	if !ValidBranchName(branch) {
		return remoteConfig{}, &BadPushNameError{Name: branch}
	}
	if err := r.checkBranch(ctx, branch); err != nil {
		return remoteConfig{}, err
	}
	return r.remoteRulesCheck(ctx, remote)
}

// remoteRulesCheck holds the rules that each push to a chosen remote shares, with the rules of a first push.
func (r *Repo) remoteRulesCheck(ctx context.Context, remote string) (remoteConfig, error) {
	cfg, err := r.readRemoteConfig(ctx)
	if err != nil {
		return cfg, err
	}
	if bad := cfg.invalidMirror(remote); bad != "" {
		return cfg, &PushMirrorValueError{Remote: bad}
	}
	names, err := r.remoteNames(ctx)
	if err != nil {
		return cfg, err
	}
	if !slices.Contains(names, remote) {
		return cfg, &RemoteNotFoundError{Name: remote}
	}
	if refusal := cfg.firstPushRefusal(remote); refusal != nil {
		return cfg, refusal
	}
	return cfg, nil
}

// refusal decides, from the configuration that readRemoteConfig read, if each push to the remote is refused.
// git has a place to push to when it has a url or a pushurl. Without both, it reads the name as a path.
// A mirror value that git does not read stops each git remote command, so it refuses each remote.
func (cfg remoteConfig) refusal(name string) error {
	if bad := cfg.invalidMirror(name); bad != "" {
		return &PushMirrorValueError{Remote: bad}
	}
	mirror, _ := mirrorSetting(cfg.mirror[name])
	switch {
	case cfg.urlCount[name] == 0 && cfg.pushCount[name] == 0:
		return &PushNoURLError{Remote: name}
	case cfg.pushSpecs[name] > 0:
		return &PushRefspecError{Remote: name}
	case mirror:
		return &PushMirrorError{Remote: name}
	}
	return nil
}

// firstPushRefusal adds the rules of a first push to refusal. A branch with an upstream pushes through a remote that these rules refuse.
func (cfg remoteConfig) firstPushRefusal(name string) error {
	if err := cfg.refusal(name); err != nil {
		return err
	}
	switch {
	case !ValidRemoteName(name):
		return &BadPushNameError{Name: name}
	case cfg.vcs[name]:
		return &PushHelperError{Remote: name}
	}
	return nil
}

// invalidMirror returns the remote with a mirror value that git does not read: name first, then the first by name.
func (cfg remoteConfig) invalidMirror(name string) string {
	if _, known := mirrorSetting(cfg.mirror[name]); !known {
		return name
	}
	bad := ""
	for n, v := range cfg.mirror {
		if _, known := mirrorSetting(v); !known && (bad == "" || n < bad) {
			bad = n
		}
	}
	return bad
}

// pushState sums the raw url and pushurl values and the push URLs that git uses, with insteadOf applied.
func (r *Repo) pushState(ctx context.Context, cfg remoteConfig, name string) (string, error) {
	sum := &sumBuilder{}
	if raw := cfg.pushRaw[name]; raw != nil {
		sum.b.WriteString(raw.b.String())
	}
	urls, err := r.urlList(ctx, "remote", "get-url", "--push", "--all", "--end-of-options", name)
	if err != nil {
		return "", err
	}
	for _, u := range urls {
		sum.add("push", u)
	}
	return sum.sum(), nil
}

// PushSetUpstreamAt runs FirstPushCheck, reads the state of the remote again, and pushes like PushSetUpstream.
// It pushes nothing and returns ErrPushRemoteChanged when the state differs from the State of PushRemotes.
func (r *Repo) PushSetUpstreamAt(ctx context.Context, remote, branch, state string) (string, error) {
	cfg, err := r.firstPushCheck(ctx, remote, branch)
	if err != nil {
		return "", err
	}
	if err := r.checkPushState(ctx, cfg, remote, state); err != nil {
		return "", err
	}
	return r.pushSetUpstream(ctx, remote, branch)
}

// PushRemotes returns each configured remote in the order of git remote.
// When a mirror value is not valid, git cannot list the remotes: each row then has a problem.
func (r *Repo) PushRemotes(ctx context.Context) ([]PushRemote, error) {
	return r.PushRemotesFor(ctx, "")
}

// PushRemotesFor is PushRemotes with HasTracking set for the branch. It runs one extra git process for all remotes. An empty branch leaves HasTracking false.
func (r *Repo) PushRemotesFor(ctx context.Context, branch string) ([]PushRemote, error) {
	cfg, err := r.readRemoteConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.invalidMirror("") != "" {
		return cfg.problemRows(), nil
	}
	_, names, fetch, push, err := r.urlTable(ctx, cfg)
	if err != nil {
		return nil, err
	}
	var tracking map[string]trackingRef
	if branch != "" {
		if tracking, err = r.trackingRefs(ctx); err != nil {
			return nil, err
		}
	}
	list := make([]PushRemote, len(names))
	for i, name := range names {
		item := PushRemote{Name: name}
		if branch != "" {
			ref := "refs/heads/" + branch
			if to, ok := mapRefspec(cfg.fetch[name], ref); ok && !otherSource(cfg.fetch[name], to, ref) {
				_, item.HasTracking = tracking[to]
			}
		}
		refusal := cfg.firstPushRefusal(name)
		shared := cfg.refusal(name)
		if cfg.urlCount[name] > 0 || cfg.pushCount[name] > 0 {
			if len(push[name]) > 0 {
				item.URL = displayURL(push[name][0])
				item.MoreURLs = len(push[name]) - 1
				item.FetchURLDiffers = len(fetch[name]) == 0 || fetch[name][0] != push[name][0]
			}
		}
		if refusal != nil {
			item.Problem = refusal.Error()
			item.FirstPushOnly = shared == nil
		}
		if shared == nil {
			if item.State, err = r.pushState(ctx, cfg, name); err != nil {
				return nil, err
			}
		}
		list[i] = item
	}
	return list, nil
}

// problemRows sorts the rows by name; it exists because the configuration can change between the read of PushInfo and this read.
func (cfg remoteConfig) problemRows() []PushRemote {
	names := slices.Sorted(maps.Keys(cfg.origins))
	list := make([]PushRemote, len(names))
	for i, name := range names {
		list[i] = PushRemote{Name: name, Problem: cfg.firstPushRefusal(name).Error()}
	}
	return list
}

// mirrorSetting reads a git boolean. known is false when git does not accept the text.
func mirrorSetting(value string) (set, known bool) {
	switch strings.ToLower(value) {
	case "", "false", "no", "off":
		return false, true
	case "true", "yes", "on":
		return true, true
	}
	n, err := strconv.Atoi(value)
	return n != 0, err == nil
}
