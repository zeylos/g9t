package git

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrRemotesChanged   = errors.New("The remotes changed. Try again.")
	ErrNothingToRemove  = errors.New("Nothing is selected. g9t removes nothing.")
	ErrRemoveDuplicate  = errors.New("The same remote is selected two times. g9t removes nothing.")
	ErrRemoteStillThere = errors.New("The remote is still in the configuration after git remote remove.")
)

// RemoteRemoveError means that the remove of the remote Name failed or did not take effect.
// Git can already have removed the remote branches or the upstream settings of the remote.
type RemoteRemoveError struct {
	Name string
	Err  error
}

func (e *RemoteRemoveError) Error() string { return e.Err.Error() }
func (e *RemoteRemoveError) Unwrap() error { return e.Err }

// RemoteListError means that the last read of git remote failed after the removes ran, so that the Run cannot tell which remotes are gone.
// Tried holds the names of the remotes that the Run tried to remove. Run is the error that ended the removes, or nil. Err is the error of the read.
type RemoteListError struct {
	Tried []string
	Run   error
	Err   error
}

func (e *RemoteListError) Error() string {
	return "g9t cannot read the list of the remotes: " + e.Err.Error()
}
func (e *RemoteListError) Unwrap() error { return e.Err }

// RemoteOutsideConfigError means that a value of the remote is not in the configuration file of the repository.
// git remote remove removes only the values in that file and reports no error.
type RemoteOutsideConfigError struct{ Name string }

func (e *RemoteOutsideConfigError) Error() string {
	return "A part of the remote " + e.Name + " is not in the configuration file of the repository. g9t does not remove it."
}

// BadRemoteNameError means that a remove request has a name that g9t does not pass to git.
type BadRemoteNameError struct{ Name string }

func (e *BadRemoteNameError) Error() string {
	return "The remote name " + strconv.Quote(e.Name) + " is not valid. g9t does not remove it."
}

// RemoteInfo is one row of the table of remotes.
type RemoteInfo struct {
	Name string
	// URLs are the URLs that git uses for a fetch, with insteadOf applied and credentials removed. Empty when the remote has no URL.
	URLs []string
	// PushURLs are the URLs that git uses for a push, in the same form. Empty when they are equal to URLs.
	PushURLs []string
	// Branches is the size of the set that RemoteBranches returns.
	Branches int
	// State is a keyed hash of the raw remote.<name>.url, pushurl and fetch values. It is valid in one process. A caller compares it and does not read it.
	State string
}

// RemoteWant is a remote that a caller saw in the table: the name and the State that the table loaded.
type RemoteWant struct{ Name, State string }

// RemoteItem is one remote that a remove takes out of the configuration.
type RemoteItem struct {
	RemoteInfo
	// LocalBranches are the short names of the local branches with branch.<name>.remote set to this remote.
	LocalBranches []string
	// Owned are the full names of the remote-tracking refs that the remote owns, in the order of git for-each-ref.
	Owned []string
}

type remoteConfig struct {
	state        map[string]*sumBuilder
	branchRemote map[string]string
	urlCount     map[string]int
	pushCount    map[string]int
	pushSpecs    map[string]int
	mirror       map[string]string
	vcs          map[string]bool
	// pushRaw holds the raw url and pushurl values, empty values included, for the state of a push.
	pushRaw map[string]*sumBuilder
	fetch   map[string][]string
	// origins holds, for each remote, the scope and the origin of each of its values.
	origins map[string]map[valueOrigin]bool
}

type valueOrigin struct{ scope, origin string }

type sumBuilder struct{ b strings.Builder }

func (s *sumBuilder) add(kind, value string) {
	s.b.WriteString(kind + "\x00" + value + "\x00")
}

// stateKey makes a state valid in one process only, so that a logged state does not help to guess a credential.
var stateKey = sync.OnceValue(func() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(err)
	}
	return key
})

func (s *sumBuilder) sum() string {
	mac := hmac.New(sha256.New, stateKey())
	mac.Write([]byte(s.b.String()))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c remoteConfig) stateOf(name string) string {
	if s, ok := c.state[name]; ok {
		return s.sum()
	}
	return (&sumBuilder{}).sum()
}

// readRemoteConfig reads, in one process, the raw values that decide the state of each remote, the origin of each remote value and the upstream remote of each local branch.
func (r *Repo) readRemoteConfig(ctx context.Context) (remoteConfig, error) {
	cfg := remoteConfig{
		state: map[string]*sumBuilder{}, branchRemote: map[string]string{},
		urlCount: map[string]int{}, pushCount: map[string]int{}, pushSpecs: map[string]int{}, mirror: map[string]string{}, vcs: map[string]bool{}, pushRaw: map[string]*sumBuilder{}, fetch: map[string][]string{},
		origins: map[string]map[valueOrigin]bool{},
	}
	args := []string{"config", "-z", "--show-scope", "--show-origin", "--get-regexp", `^(remote\..+\.[^.]+|branch\..+\.remote)$`}
	res, err := r.result(ctx, args...)
	if err != nil {
		return cfg, err
	}
	switch res.ExitCode {
	case 0:
	case 1:
		return cfg, nil
	default:
		return cfg, newError(args, res)
	}
	tokens := strings.Split(string(res.Stdout), "\x00")
	for i := 0; i+2 < len(tokens); i += 3 {
		scope, origin := tokens[i], tokens[i+1]
		key, value, hasValue := strings.Cut(tokens[i+2], "\n")
		section, rest, ok := strings.Cut(key, ".")
		if !ok {
			continue
		}
		dot := strings.LastIndex(rest, ".")
		if dot < 0 {
			continue
		}
		name, variable := rest[:dot], rest[dot+1:]
		switch {
		case section == "branch" && variable == "remote":
			cfg.branchRemote[name] = value
		case section == "remote":
			if cfg.origins[name] == nil {
				cfg.origins[name] = map[valueOrigin]bool{}
			}
			cfg.origins[name][valueOrigin{scope, origin}] = true
			switch variable {
			case "url", "pushurl", "fetch":
				if cfg.state[name] == nil {
					cfg.state[name] = &sumBuilder{}
				}
				cfg.state[name].add(variable, value)
			}
			if variable == "url" || variable == "pushurl" {
				if cfg.pushRaw[name] == nil {
					cfg.pushRaw[name] = &sumBuilder{}
				}
				cfg.pushRaw[name].add(variable, value)
			}
			switch variable {
			case "url":
				cfg.urlCount[name] = countAfterClear(cfg.urlCount[name], value)
			case "pushurl":
				cfg.pushCount[name] = countAfterClear(cfg.pushCount[name], value)
			case "push":
				cfg.pushSpecs[name]++
			case "vcs":
				cfg.vcs[name] = true
			case "mirror":
				if !hasValue {
					value = "true"
				}
				cfg.mirror[name] = value
			case "fetch":
				cfg.fetch[name] = append(cfg.fetch[name], value)
			}
		}
	}
	return cfg, nil
}

// countAfterClear counts the values of url or pushurl as git does since 2.46: an empty value clears the values before it.
func countAfterClear(count int, value string) int {
	if value == "" {
		return 0
	}
	return count + 1
}

// outsideConfig tells if a value of the remote is not in the configuration file of the repository.
// An included file has the scope local too, so the check compares the origin with the file. A value of the scope worktree is outside.
func (r *Repo) outsideConfig(cfg remoteConfig, name string) bool {
	own := canonicalPath(filepath.Join(r.commonDir, "config"))
	for o := range cfg.origins[name] {
		path, ok := strings.CutPrefix(o.origin, "file:")
		if o.scope != "local" || !ok {
			return true
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(r.root, path)
		}
		if canonicalPath(path) != own {
			return true
		}
	}
	return false
}

func canonicalPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

type remoteRef struct{ name, symref string }

func (r *Repo) remoteAndLocalRefs(ctx context.Context) (remotes []remoteRef, locals []string, err error) {
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)%00%(symref)%00", "refs/remotes", "refs/heads")
	if err != nil {
		return nil, nil, err
	}
	recs, err := records(out, 2)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range recs {
		if short, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			locals = append(locals, short)
		} else if strings.HasPrefix(f[0], remotesPrefix) {
			remotes = append(remotes, remoteRef{name: f[0], symref: f[1]})
		}
	}
	return remotes, locals, nil
}

type fetchRule struct{ from, to string }

// refRules is the parsed form of the fetch refspecs of one remote.
type refRules struct {
	rules    []fetchRule
	negative []string
}

func parseRules(specs []string) refRules {
	var rr refRules
	for _, spec := range specs {
		if neg, ok := strings.CutPrefix(spec, "^"); ok {
			rr.negative = append(rr.negative, neg)
			continue
		}
		from, to, hasTo := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !hasTo || strings.Count(from, "*") != strings.Count(to, "*") || strings.Count(to, "*") > 1 {
			continue
		}
		rr.rules = append(rr.rules, fetchRule{from, to})
	}
	return rr
}

// gives tells if a fetch refspec gives the remote-tracking ref as destination.
// The source can be any ref. A negative refspec removes a source. One refspec that gives the ref is enough, as in git remote remove.
func (rr refRules) gives(ref string) bool {
	for _, rule := range rr.rules {
		mid, match := globMatch(rule.to, ref)
		if !match {
			continue
		}
		from := rule.from
		if strings.Contains(from, "*") {
			from = strings.Replace(from, "*", mid, 1)
		}
		if !slices.ContainsFunc(rr.negative, func(neg string) bool { _, m := globMatch(neg, from); return m }) {
			return true
		}
	}
	return false
}

// refOwners maps each remote-tracking ref to its owner. A remote owns a ref when one of its fetch refspecs gives the ref, the ref is not symbolic,
// and no other configured remote has a fetch refspec that gives it. A ref that two remotes give has no owner, and git remote remove keeps it.
// A ref like feat/HEAD, and a <remote>/HEAD that is not symbolic, can have an owner. It parses the refspecs of each remote one time.
func refOwners(cfg remoteConfig, refs []remoteRef) map[string]string {
	rules := make(map[string]refRules, len(cfg.fetch))
	for name, specs := range cfg.fetch {
		rules[name] = parseRules(specs)
	}
	owners := map[string]string{}
	for _, ref := range refs {
		if ref.symref != "" {
			continue
		}
		var owner string
		count := 0
		for name, rr := range rules {
			if rr.gives(ref.name) {
				owner = name
				if count++; count > 1 {
					break
				}
			}
		}
		if count == 1 {
			owners[ref.name] = owner
		}
	}
	return owners
}

// RemoteBranches returns the full names of the remote-tracking refs that one remote owns, in the order of git for-each-ref.
// These are the refs that git remote remove removes with the remote, apart from the symbolic ref <remote>/HEAD. A remote with no fetch refspec, or an unknown remote, owns no ref.
// It runs two processes.
func (r *Repo) RemoteBranches(ctx context.Context, remote string) ([]string, error) {
	cfg, err := r.readRemoteConfig(ctx)
	if err != nil {
		return nil, err
	}
	refs, _, err := r.remoteAndLocalRefs(ctx)
	if err != nil {
		return nil, err
	}
	return ownedRefs(refOwners(cfg, refs), refs, remote), nil
}

func ownedRefs(owners map[string]string, refs []remoteRef, name string) []string {
	var owned []string
	for _, ref := range refs {
		if owner, ok := owners[ref.name]; ok && owner == name {
			owned = append(owned, ref.name)
		}
	}
	return owned
}

func displayAll(urls []string) []string {
	out := make([]string, len(urls))
	for i, u := range urls {
		out[i] = displayURL(u)
	}
	return out
}

// parseRemoteVerbose reads git remote -v. It cannot give a value to the right name when a name has a tab, so the caller checks the names first.
func parseRemoteVerbose(out []byte) (names []string, fetch, push map[string][]string) {
	fetch, push = map[string][]string{}, map[string][]string{}
	known := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		name, rest, _ := strings.Cut(line, "\t")
		if name == "" {
			continue
		}
		if !known[name] {
			known[name] = true
			names = append(names, name)
		}
		if url, ok := strings.CutSuffix(rest, " (fetch)"); ok {
			fetch[name] = append(fetch[name], url)
		} else if url, ok := strings.CutSuffix(rest, " (push)"); ok {
			push[name] = append(push[name], url)
		}
	}
	return names, fetch, push
}

// remoteURLsByName reads the URLs of each name with one process for each URL kind. It is the way for a configuration that has a name with a tab.
func (r *Repo) remoteURLsByName(ctx context.Context, cfg remoteConfig) (names []string, fetch, push map[string][]string, err error) {
	if names, err = r.remoteNames(ctx); err != nil {
		return nil, nil, nil, err
	}
	fetch, push = map[string][]string{}, map[string][]string{}
	for _, name := range names {
		if cfg.urlCount[name] > 0 {
			if fetch[name], err = r.urlList(ctx, "remote", "get-url", "--all", "--end-of-options", name); err != nil {
				return nil, nil, nil, err
			}
		}
		if cfg.urlCount[name] > 0 || cfg.pushCount[name] > 0 {
			if push[name], err = r.urlList(ctx, "remote", "get-url", "--push", "--all", "--end-of-options", name); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	return names, fetch, push, nil
}

// urlTable reads the names and the URLs of the remotes. byName tells that a name has a tab, so that the URLs come from one process for each name.
func (r *Repo) urlTable(ctx context.Context, cfg remoteConfig) (byName bool, names []string, fetch, push map[string][]string, err error) {
	for name := range cfg.origins {
		byName = byName || strings.Contains(name, "\t")
	}
	if byName {
		names, fetch, push, err = r.remoteURLsByName(ctx, cfg)
		return byName, names, fetch, push, err
	}
	out, err := r.run(ctx, "remote", "-v")
	if err != nil {
		return byName, nil, nil, nil, err
	}
	names, fetch, push = parseRemoteVerbose(out)
	return byName, names, fetch, push, nil
}

// remoteSnapshot reads the table. The names and the URLs come from git remote -v, the raw values from git config, the refs from git for-each-ref.
// A remote with more than one url line costs one more process, because git remote -v shows only the first fetch URL.
// When a name in the configuration has a tab, git remote lists the names and git remote get-url gives the URLs, with more processes.
func (r *Repo) remoteSnapshot(ctx context.Context) ([]RemoteItem, remoteConfig, error) {
	cfg, err := r.readRemoteConfig(ctx)
	if err != nil {
		return nil, cfg, err
	}
	byName, names, fetch, push, err := r.urlTable(ctx, cfg)
	if err != nil {
		return nil, cfg, err
	}
	if len(names) == 0 {
		return nil, cfg, nil
	}
	refs, locals, err := r.remoteAndLocalRefs(ctx)
	if err != nil {
		return nil, cfg, err
	}
	owners := refOwners(cfg, refs)
	items := make([]RemoteItem, len(names))
	for i, name := range names {
		if !byName && cfg.urlCount[name] > 1 {
			if fetch[name], err = r.urlList(ctx, "remote", "get-url", "--all", "--end-of-options", name); err != nil {
				return nil, cfg, err
			}
		}
		owned := ownedRefs(owners, refs, name)
		item := RemoteItem{RemoteInfo: RemoteInfo{
			Name: name, URLs: displayAll(fetch[name]),
			Branches: len(owned), State: cfg.stateOf(name),
		}, Owned: owned}
		if push := displayAll(push[name]); !slices.Equal(item.URLs, push) {
			item.PushURLs = push
		}
		for _, local := range locals {
			if remote, ok := cfg.branchRemote[local]; ok && remote == name {
				item.LocalBranches = append(item.LocalBranches, local)
			}
		}
		items[i] = item
	}
	return items, cfg, nil
}

// Remotes returns one row for each name that git remote prints, in that order.
// It runs three processes (with the tab exception of remoteSnapshot), and one more for each remote with more than one url line. With no remote it runs one.
func (r *Repo) Remotes(ctx context.Context) ([]RemoteInfo, error) {
	items, _, err := r.remoteSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]RemoteInfo, len(items))
	for i, it := range items {
		rows[i] = it.RemoteInfo
	}
	return rows, nil
}

func checkRemoteWant(want []RemoteWant) error {
	if len(want) == 0 {
		return ErrNothingToRemove
	}
	seen := make(map[string]bool, len(want))
	for _, w := range want {
		if !ValidRemoteName(w.Name) {
			return &BadRemoteNameError{Name: w.Name}
		}
		if seen[w.Name] {
			return ErrRemoveDuplicate
		}
		seen[w.Name] = true
	}
	return nil
}

// RemoteRemoveCheck describes the remotes that a remove takes out of the configuration. It runs no write command and no network command.
func (r *Repo) RemoteRemoveCheck(ctx context.Context, want []RemoteWant) ([]RemoteItem, error) {
	if err := checkRemoteWant(want); err != nil {
		return nil, err
	}
	all, cfg, err := r.remoteSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]RemoteItem, len(all))
	for _, it := range all {
		byName[it.Name] = it
	}
	items := make([]RemoteItem, len(want))
	for i, w := range want {
		it, ok := byName[w.Name]
		if !ok || it.State != w.State {
			return nil, ErrRemotesChanged
		}
		if r.outsideConfig(cfg, w.Name) {
			return nil, &RemoteOutsideConfigError{Name: w.Name}
		}
		items[i] = it
	}
	return items, nil
}

func sameRemoteItem(a, b RemoteItem) bool {
	return a.Name == b.Name && a.State == b.State && a.Branches == b.Branches &&
		slices.Equal(a.URLs, b.URLs) && slices.Equal(a.PushURLs, b.PushURLs) && slices.Equal(a.LocalBranches, b.LocalBranches) &&
		slices.Equal(a.Owned, b.Owned)
}

func (r *Repo) remoteNames(ctx context.Context) ([]string, error) {
	return r.urlList(ctx, "remote")
}

// RemoteRemoveRun removes the remotes with git remote remove after a new check of the whole request.
// It removes nothing and returns ErrRemotesChanged when an item differs from the new check. Before each remove it reads the remote again.
// That read can show a change after some removes: the Run then stops, returns ErrRemotesChanged, and done holds the items that it removed.
// A failed command gives a *RemoteRemoveError that names the remote. Git can then have removed the remote branches or the upstream settings of that remote already.
// The Run never runs a remove again. After the last command, also when each command gave exit 0, it reads git remote one time:
// done holds only the items whose remote is gone, and a remote that stays after exit 0 gives a *RemoteRemoveError with ErrRemoteStillThere.
func (r *Repo) RemoteRemoveRun(ctx context.Context, items []RemoteItem) (done []RemoteItem, out string, err error) {
	want := make([]RemoteWant, len(items))
	for i, it := range items {
		want[i] = RemoteWant{Name: it.Name, State: it.State}
	}
	checked, err := r.RemoteRemoveCheck(ctx, want)
	if err != nil {
		return nil, "", err
	}
	for i, it := range checked {
		if !sameRemoteItem(it, items[i]) {
			return nil, "", ErrRemotesChanged
		}
	}
	var outs []string
	var tried []RemoteItem
	var runErr error
	for _, it := range checked {
		names, rerr := r.remoteNames(ctx)
		var cfg remoteConfig
		if rerr == nil {
			cfg, rerr = r.readRemoteConfig(ctx)
		}
		if rerr == nil && (!slices.Contains(names, it.Name) || cfg.stateOf(it.Name) != it.State) {
			rerr = ErrRemotesChanged
		}
		if rerr != nil {
			runErr = rerr
			break
		}
		if cerr := ctx.Err(); cerr != nil {
			runErr = cerr
			break
		}
		text, werr := r.runWrite(ctx, "", nil, "remote", "remove", "--end-of-options", it.Name)
		if text != "" {
			outs = append(outs, text)
		}
		tried = append(tried, it)
		if werr != nil {
			runErr = &RemoteRemoveError{Name: it.Name, Err: werr}
			break
		}
	}
	out = strings.Join(outs, "\n")
	if len(tried) == 0 {
		return nil, out, runErr
	}
	rctx, cancel := rereadContext(ctx)
	defer cancel()
	names, rerr := r.remoteNames(rctx)
	if rerr != nil {
		listErr := &RemoteListError{Run: runErr, Err: rerr}
		for _, it := range tried {
			listErr.Tried = append(listErr.Tried, it.Name)
		}
		return nil, out, listErr
	}
	for _, it := range tried {
		if slices.Contains(names, it.Name) {
			if runErr == nil {
				runErr = &RemoteRemoveError{Name: it.Name, Err: ErrRemoteStillThere}
			}
			continue
		}
		done = append(done, it)
	}
	return done, out, runErr
}
