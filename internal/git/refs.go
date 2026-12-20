package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const defaultCommitLimit = 100

// Head describes HEAD. An unborn branch has Unborn set and no hash.
func (r *Repo) Head(ctx context.Context) (Head, error) {
	var h Head
	if branch, detached, ok := r.headName(); ok {
		h.Branch, h.Detached = branch, detached
	} else {
		symArgs := []string{"symbolic-ref", "--quiet", "HEAD"}
		res, err := r.result(ctx, symArgs...)
		if err != nil {
			return h, err
		}
		switch res.ExitCode {
		case 0:
			h.Branch = strings.TrimPrefix(strings.TrimSpace(string(res.Stdout)), "refs/heads/")
		case 1:
			h.Detached = true
		default:
			return h, newError(symArgs, res)
		}
	}
	out, err := r.run(ctx, "rev-parse", "HEAD", "--short", "HEAD")
	if hash, short, ok := strings.Cut(strings.TrimSpace(string(out)), "\n"); err == nil && ok {
		h.Hash, h.Short = hash, strings.TrimSpace(short)
		return h, nil
	}
	return r.headSlow(ctx, h)
}

// headName reads the HEAD file of the git directory, which saves one git process. It reports false for a format that it does not know, such as a reftable repository.
func (r *Repo) headName() (branch string, detached, ok bool) {
	data, err := os.ReadFile(filepath.Join(r.gitDir, "HEAD"))
	if err != nil {
		return "", false, false
	}
	content := strings.TrimSpace(string(data))
	if name, found := strings.CutPrefix(content, "ref: refs/heads/"); found && name != "" && name != ".invalid" {
		return name, false, true
	}
	if n := len(content); (n == 40 || n == 64) && strings.Trim(content, "0123456789abcdef") == "" {
		return "", true, true
	}
	return "", false, false
}

// headSlow reads the hash of HEAD with one call for each fact. It also tells an unborn branch from a failure.
func (r *Repo) headSlow(ctx context.Context, h Head) (Head, error) {
	revArgs := []string{"rev-parse", "--verify", "--quiet", "HEAD"}
	res, err := r.result(ctx, revArgs...)
	if err != nil {
		return h, err
	}
	if res.ExitCode == 1 && !h.Detached {
		h.Unborn = true
		return h, nil
	}
	if res.ExitCode != 0 {
		return h, newError(revArgs, res)
	}
	h.Hash = strings.TrimSpace(string(res.Stdout))
	out, err := r.run(ctx, "rev-parse", "--short", h.Hash)
	if err != nil {
		return h, err
	}
	h.Short = strings.TrimSpace(string(out))
	return h, nil
}

// RefSnapshot returns text that changes when a branch, the upstream of a branch, a tag, the stash, HEAD or the rebase state changes.
func (r *Repo) RefSnapshot(ctx context.Context) (string, error) {
	refs, err := r.run(ctx, "for-each-ref", "--format=%(objectname) %(refname) %(upstream)", "refs/heads", "refs/remotes", "refs/tags", "refs/stash")
	if err != nil {
		return "", err
	}
	stash, err := r.run(ctx, "stash", "list", "--format=%H")
	if err != nil {
		return "", err
	}
	h, err := r.Head(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Write(refs)
	b.WriteString("stash\n")
	b.Write(stash)
	fmt.Fprintf(&b, "HEAD %s branch=%s detached=%t unborn=%t rebase=%s\n", h.Hash, h.Branch, h.Detached, h.Unborn, r.RebaseBranch())
	return b.String(), nil
}

// Branches lists the current branch, the local branches and the remote branches.
func (r *Repo) Branches(ctx context.Context) ([]Branch, error) {
	out, err := r.run(ctx, "for-each-ref", "--sort=-committerdate", "--format="+branchFormat, "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	return parseBranches(out)
}

// Tags lists the tags that point to a commit, newest first.
func (r *Repo) Tags(ctx context.Context) ([]Tag, error) {
	out, err := r.run(ctx, "for-each-ref", "--sort=-creatordate", "--format="+tagFormat, "refs/tags")
	if err != nil {
		return nil, err
	}
	return parseTags(out)
}

// Commits lists commits of ref ("" is HEAD). A limit of 0 or less means 100.
func (r *Repo) Commits(ctx context.Context, ref string, skip, limit int) ([]Commit, error) {
	return r.CommitsRange(ctx, "", ref, skip, limit)
}

// CommitsRange is Commits without the commits that are reachable from exclude ("" excludes nothing).
func (r *Repo) CommitsRange(ctx context.Context, exclude, ref string, skip, limit int) ([]Commit, error) {
	var rev string
	if ref == "" {
		h, err := r.Head(ctx)
		if err != nil {
			return nil, err
		}
		if h.Unborn {
			return nil, nil
		}
		rev = h.Hash
	} else {
		var err error
		if rev, err = r.ResolveRef(ctx, ref); err != nil {
			return nil, err
		}
	}
	if limit <= 0 {
		limit = defaultCommitLimit
	}
	args := []string{"log", "-z", "--no-color", "--no-show-signature", "--format=" + commitFormat, "-n", strconv.Itoa(limit)}
	if skip > 0 {
		args = append(args, "--skip="+strconv.Itoa(skip))
	}
	args = append(args, rev)
	if exclude != "" {
		ex, err := r.ResolveRef(ctx, exclude)
		if err != nil {
			return nil, err
		}
		args = append(args, "^"+ex)
	}
	out, err := r.run(ctx, append(args, "--")...)
	if err != nil {
		return nil, err
	}
	return parseCommits(out)
}

func (r *Repo) Stashes(ctx context.Context) ([]Stash, error) {
	out, err := r.run(ctx, "stash", "list", "-z", "--format="+stashFormat)
	if err != nil {
		return nil, err
	}
	return parseStashes(out)
}

// RefNames lists the short names of branches, remote branches and tags.
func (r *Repo) RefNames(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)%1f%(symref)", "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		ref, symref, _ := strings.Cut(line, fieldSep)
		if ref == "" || symref != "" {
			continue
		}
		for _, prefix := range []string{"refs/heads/", "refs/remotes/", "refs/tags/"} {
			if name, ok := strings.CutPrefix(ref, prefix); ok {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

// ResolveRef returns the commit hash of name.
func (r *Repo) ResolveRef(ctx context.Context, name string) (string, error) {
	if name == "" {
		return "", &RefNotFoundError{Name: name}
	}
	args := []string{"rev-parse", "--verify", "--quiet", "--end-of-options", name + "^{commit}"}
	res, err := r.result(ctx, args...)
	if err != nil {
		return "", err
	}
	switch res.ExitCode {
	case 0:
		return strings.TrimSpace(string(res.Stdout)), nil
	case 1:
		return "", &RefNotFoundError{Name: name}
	}
	return "", newError(args, res)
}

// FullRefName returns "refs/heads/x" for a branch. It returns "" when name is not a symbolic ref name, for example a hash.
func (r *Repo) FullRefName(ctx context.Context, name string) (string, error) {
	args := []string{"rev-parse", "--verify", "--quiet", "--symbolic-full-name", "--end-of-options", name}
	res, err := r.result(ctx, args...)
	if err != nil {
		return "", err
	}
	switch res.ExitCode {
	case 0:
		return strings.TrimSpace(string(res.Stdout)), nil
	case 1:
		return "", &RefNotFoundError{Name: name}
	}
	return "", newError(args, res)
}
