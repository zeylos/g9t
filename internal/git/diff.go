package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const fullContext = 2147483647

var diffBase = []string{"diff", "--no-color", "--no-ext-diff", "--default-prefix", "--no-textconv", "--submodule=short"}

// minimalMaxSideBytes is the size of each side of a file above which the diff stays plain: --minimal can take a minute on a large file.
const minimalMaxSideBytes = 64 << 10

// sideSource names where the content of one side of a file lives. An empty spec with no worktree path is a side that does not exist.
type sideSource struct {
	worktree string
	spec     string
}

func sideOf(kind SideKind, rev, path string) sideSource {
	switch kind {
	case SideWorktree:
		return sideSource{worktree: path}
	case SideIndex:
		return sideSource{spec: ":0:" + path}
	}
	return sideSource{spec: rev + ":" + path}
}

// changeSources returns the two sides that the diff of the file compares.
func changeSources(rp Resolved, f FileChange) []sideSource {
	oldPath := f.Path
	if f.OldPath != "" {
		oldPath = f.OldPath
	}
	baseKind, compareKind := rp.Pair.Base.Kind, rp.Pair.Compare.Kind
	if rp.Pair.Kind != PairSides {
		baseKind, compareKind = SideRef, SideRef
	}
	return []sideSource{sideOf(baseKind, rp.BaseRev, oldPath), sideOf(compareKind, rp.CompareRev, f.Path)}
}

// sidesFit reports whether each source is at most minimalMaxSideBytes. The same sizes give the same answer; a different answer makes the stage check refuse. A read that is not sure gives false.
func (r *Repo) sidesFit(ctx context.Context, srcs []sideSource) bool {
	var specs []string
	for _, src := range srcs {
		switch {
		case src.worktree != "":
			if info, err := os.Lstat(filepath.Join(r.root, src.worktree)); err == nil && info.Size() > minimalMaxSideBytes {
				return false
			}
		case src.spec != "":
			specs = append(specs, src.spec)
		}
	}
	if len(specs) == 0 {
		return true
	}
	for _, spec := range specs {
		if strings.ContainsAny(spec, "\r\n") {
			return false
		}
	}
	ctx = withStdin(ctx, strings.Join(specs, "\n")+"\n")
	res, err := r.result(ctx, "cat-file", "--batch-check=%(objectsize)")
	if err != nil || res.ExitCode != 0 {
		return false
	}
	lines := strings.Split(strings.TrimSuffix(string(res.Stdout), "\n"), "\n")
	if len(lines) != len(specs) {
		return false
	}
	for i, line := range lines {
		if line == specs[i]+" missing" {
			continue
		}
		if size, err := strconv.ParseInt(line, 10, 64); err != nil || size > minimalMaxSideBytes {
			return false
		}
	}
	return true
}

// configuredAlgorithm returns the lower case diff.algorithm of the configuration. Files reads it again, so a refresh sees a new value.
func (r *Repo) configuredAlgorithm(ctx context.Context, reread bool) string {
	r.algoMu.Lock()
	defer r.algoMu.Unlock()
	if r.algoRead && !reread {
		return r.algo
	}
	res, err := r.result(ctx, "config", "--get", "diff.algorithm")
	if err != nil {
		return r.algo
	}
	r.algo, r.algoRead = "", true
	if res.ExitCode == 0 {
		r.algo = strings.ToLower(strings.TrimSpace(string(res.Stdout)))
	}
	return r.algo
}

// diffHunkArgs asks for a minimal Myers diff, which keeps the speed heuristic from deleting and adding a blank line again; -c, not --minimal, keeps a driver algorithm.
func (r *Repo) diffHunkArgs(ctx context.Context, srcs []sideSource) []string {
	switch r.configuredAlgorithm(ctx, false) {
	case "", "myers", "default", "minimal":
		if r.sidesFit(ctx, srcs) {
			return append([]string{"-c", "diff.algorithm=minimal"}, diffBase...)
		}
	}
	return append([]string{}, diffBase...)
}

// EmptyTree returns the hash of the empty tree.
func (r *Repo) EmptyTree(ctx context.Context) (string, error) {
	out, err := r.run(ctx, "hash-object", "-t", "tree", "/dev/null")
	return strings.TrimSpace(string(out)), err
}

// mergeBase returns the merge base of two commits. HEAD with no commit has no merge base.
func (r *Repo) mergeBase(ctx context.Context, a, b string) (string, error) {
	if a == b {
		return a, nil
	}
	args := []string{"merge-base", a, b}
	res, err := r.result(ctx, args...)
	if err != nil {
		return "", err
	}
	switch res.ExitCode {
	case 0:
		return strings.TrimSpace(string(res.Stdout)), nil
	case 1:
		return "", ErrNoMergeBase
	}
	return "", newError(args, res)
}

// baseAgainstHead returns the merge base of ref and HEAD. The index and the working tree of a repository with no commit use the empty tree.
func (r *Repo) baseAgainstHead(ctx context.Context, ref string) (string, error) {
	h, err := r.Head(ctx)
	if err != nil {
		return "", err
	}
	if h.Unborn {
		if ref == "HEAD" {
			return r.EmptyTree(ctx)
		}
		if _, err := r.ResolveRef(ctx, ref); err != nil {
			return "", err
		}
		return "", ErrNoMergeBase
	}
	rev, err := r.ResolveRef(ctx, ref)
	if err != nil {
		return "", err
	}
	return r.mergeBase(ctx, rev, h.Hash)
}

// Resolve turns a pair into the hashes and the git arguments of its diff.
func (r *Repo) Resolve(ctx context.Context, p Pair) (Resolved, error) {
	rp := Resolved{Pair: p}
	switch p.Kind {
	case PairChanges:
		rp, err := r.Resolve(ctx, Pair{Kind: PairSides, Base: p.Base, Compare: p.Compare})
		rp.Pair = p
		return rp, err
	case PairCommit:
		return r.resolveCommit(ctx, rp)
	case PairStash:
		rev, err := r.ResolveRef(ctx, p.Compare.Ref)
		if err != nil {
			return rp, err
		}
		base, err := r.ResolveRef(ctx, rev+"^1")
		if err != nil {
			return rp, err
		}
		rp.BaseRev, rp.CompareRev, rp.Args = base, rev, []string{base, rev}
		return rp, nil
	}
	b, c := p.Base, p.Compare
	if b.Kind == c.Kind && (b.Kind != SideRef || b.Ref == c.Ref) {
		return rp, ErrSameSides
	}
	switch {
	case b.Kind == SideIndex && c.Kind == SideWorktree:
		rp.Untracked = true
	case b.Kind == SideWorktree && c.Kind == SideIndex:
		rp.Args = []string{"-R"}
	case b.Kind == SideRef && c.Kind == SideWorktree, b.Kind == SideRef && c.Kind == SideIndex:
		mb, err := r.baseAgainstHead(ctx, b.Ref)
		if err != nil {
			return rp, err
		}
		rp.BaseRev = mb
		if c.Kind == SideIndex {
			rp.Args = []string{"--cached", mb}
		} else {
			rp.Args = []string{mb}
			rp.Untracked = true
		}
	case b.Kind == SideWorktree && c.Kind == SideRef, b.Kind == SideIndex && c.Kind == SideRef:
		rev, err := r.ResolveRef(ctx, c.Ref)
		if err != nil {
			return rp, err
		}
		rp.CompareRev = rev
		rp.Args = []string{"-R"}
		if b.Kind == SideIndex {
			rp.Args = append(rp.Args, "--cached")
		}
		rp.Args = append(rp.Args, rev)
	default:
		if b.Ref == "HEAD" {
			if h, err := r.Head(ctx); err == nil && h.Unborn {
				if _, err := r.ResolveRef(ctx, c.Ref); err != nil {
					return rp, err
				}
				return rp, ErrNoMergeBase
			}
		}
		baseRev, err := r.ResolveRef(ctx, b.Ref)
		if err != nil {
			return rp, err
		}
		compareRev, err := r.ResolveRef(ctx, c.Ref)
		if err != nil {
			return rp, err
		}
		if baseRev == compareRev {
			return rp, ErrSameCommit
		}
		mb, err := r.mergeBase(ctx, baseRev, compareRev)
		if err != nil {
			return rp, err
		}
		rp.BaseRev, rp.CompareRev, rp.Args = mb, compareRev, []string{mb, compareRev}
	}
	return rp, nil
}

func (r *Repo) resolveCommit(ctx context.Context, rp Resolved) (Resolved, error) {
	rev, err := r.ResolveRef(ctx, rp.Pair.Compare.Ref)
	if err != nil {
		return rp, err
	}
	first := rev
	if rp.Pair.Base.Ref != "" {
		if first, err = r.ResolveRef(ctx, rp.Pair.Base.Ref); err != nil {
			return rp, err
		}
	}
	base, err := r.ResolveRef(ctx, first+"^1")
	var notFound *RefNotFoundError
	if errors.As(err, &notFound) {
		base, err = r.EmptyTree(ctx)
	}
	if err != nil {
		return rp, err
	}
	rp.BaseRev, rp.CompareRev, rp.Args = base, rev, []string{base, rev}
	return rp, nil
}

// stashUntrackedRev returns the third parent of a stash entry, or "" when it has none.
func (r *Repo) stashUntrackedRev(ctx context.Context, rp Resolved) (string, error) {
	if rp.Pair.Kind != PairStash {
		return "", nil
	}
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", rp.CompareRev+"^3")
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", nil
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// Files lists the changed files of a resolved pair.
func (r *Repo) Files(ctx context.Context, rp Resolved) ([]FileChange, error) {
	r.configuredAlgorithm(ctx, true)
	args := append(append([]string{}, diffBase...), "--name-status", "-z", "-M")
	out, err := r.run(ctx, append(args, rp.Args...)...)
	if err != nil {
		return nil, err
	}
	files, err := parseNameStatus(out)
	if err != nil {
		return nil, err
	}
	files = dropConflictDuplicates(files)
	var untracked []byte
	if rp.Untracked {
		untracked, err = r.run(ctx, "ls-files", "--others", "--exclude-standard", "-z")
		if err != nil {
			return nil, err
		}
	} else if rev, err := r.stashUntrackedRev(ctx, rp); err != nil {
		return nil, err
	} else if rev != "" {
		untracked, err = r.run(ctx, "ls-tree", "-r", "--name-only", "-z", rev)
		if err != nil {
			return nil, err
		}
	}
	for _, path := range strings.Split(string(untracked), "\x00") {
		if path != "" {
			files = append(files, FileChange{Path: path, Status: '?'})
		}
	}
	return files, nil
}

func dropConflictDuplicates(files []FileChange) []FileChange {
	unmerged := map[string]bool{}
	for _, f := range files {
		if f.Status == 'U' {
			unmerged[f.Path] = true
		}
	}
	if len(unmerged) == 0 {
		return files
	}
	var out []FileChange
	seen := map[string]bool{}
	for _, f := range files {
		if f.Status != 'U' && unmerged[f.Path] || f.Status == 'U' && seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		out = append(out, f)
	}
	return out
}

// FileDiff returns the raw unified diff of one file. A negative context gives the full file. A diff above the output cap gives ErrTooLarge.
func (r *Repo) FileDiff(ctx context.Context, rp Resolved, f FileChange, context int) ([]byte, error) {
	return r.fileDiff(ctx, rp, f, context, nil)
}

// fileDiff is FileDiff with extra arguments for the git diff command.
func (r *Repo) fileDiff(ctx context.Context, rp Resolved, f FileChange, context int, extra []string) ([]byte, error) {
	ctx = withOutputCap(ctx, r.diffCap)
	if context < 0 || context > fullContext {
		context = fullContext
	}
	unified := "-U" + strconv.Itoa(context)
	if f.Status == '?' {
		if strings.HasSuffix(f.Path, "/") {
			return nil, ErrNestedRepository
		}
		return r.untrackedDiff(ctx, rp, f, unified, extra)
	}
	if f.Status == 'U' {
		if rp.Pair.Kind != PairSides || rp.Pair.Base.Kind != SideIndex || rp.Pair.Compare.Kind != SideWorktree {
			return nil, ErrUnmerged
		}
		args := append(r.diffHunkArgs(ctx, []sideSource{{spec: ":2:" + f.Path}, {worktree: f.Path}}), extra...)
		args = append(args, "-2", unified, "--", f.Path)
		out, err := r.run(ctx, args...)
		if err != nil {
			return nil, err
		}
		if _, rest, ok := strings.Cut(string(out), "\n"); ok && strings.HasPrefix(string(out), "* Unmerged path") {
			out = []byte(rest)
		}
		if len(strings.TrimSpace(string(out))) > 0 {
			return out, nil
		}
		return r.emptyConflictDiff(ctx, rp, f, unified, extra)
	}
	args := append(r.diffHunkArgs(ctx, changeSources(rp, f)), extra...)
	args = append(args, "-M", unified)
	args = append(args, rp.Args...)
	args = append(args, "--")
	if f.OldPath != "" {
		args = append(args, f.OldPath)
	}
	return r.run(ctx, append(args, f.Path)...)
}

// emptyConflictDiff handles a conflict whose "ours" side equals the working tree. When "ours" deleted the file, the working tree file shows as all added.
func (r *Repo) emptyConflictDiff(ctx context.Context, rp Resolved, f FileChange, unified string, extra []string) ([]byte, error) {
	staged, err := r.run(ctx, "ls-files", "-u", "-z", "--", f.Path)
	if err != nil {
		return nil, err
	}
	for _, entry := range strings.Split(string(staged), "\x00") {
		if meta, _, ok := strings.Cut(entry, "\t"); ok && strings.HasSuffix(meta, " 2") {
			return nil, ErrUnmerged
		}
	}
	if _, err := os.Lstat(filepath.Join(r.root, f.Path)); err != nil {
		return nil, ErrUnmerged
	}
	return r.untrackedDiff(ctx, rp, FileChange{Path: f.Path, Status: '?'}, unified, extra)
}

func (r *Repo) untrackedDiff(ctx context.Context, rp Resolved, f FileChange, unified string, extra []string) ([]byte, error) {
	if rp.Pair.Kind == PairStash {
		rev, err := r.stashUntrackedRev(ctx, rp)
		if err != nil {
			return nil, err
		}
		if rev == "" {
			return nil, fmt.Errorf("stash %s has no untracked files", rp.Pair.Compare.Ref)
		}
		empty, err := r.EmptyTree(ctx)
		if err != nil {
			return nil, err
		}
		args := append(r.diffHunkArgs(ctx, []sideSource{{spec: rev + ":" + f.Path}}), extra...)
		args = append(args, unified, empty, rev, "--", f.Path)
		return r.run(ctx, args...)
	}
	info, err := os.Lstat(filepath.Join(r.root, f.Path))
	if err != nil {
		return nil, err
	}
	if info.Mode()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice|fs.ModeIrregular) != 0 {
		return nil, ErrNotRegular
	}
	args := append(r.diffHunkArgs(ctx, []sideSource{{worktree: f.Path}}), extra...)
	args = append(args, "--no-index", unified, "--", "/dev/null", f.Path)
	res, err := r.result(ctx, args...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode > 1 {
		return nil, newError(args, res)
	}
	return res.Stdout, nil
}

// Blob returns the content of a file at a side. A missing file gives an error that matches fs.ErrNotExist. A file above the blob cap gives ErrTooLarge.
func (r *Repo) Blob(ctx context.Context, s Side, rev string, path string) ([]byte, error) {
	if s.Kind == SideWorktree {
		full := filepath.Join(r.root, path)
		info, err := os.Lstat(full)
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(full)
			return []byte(target), err
		}
		if !info.Mode().IsRegular() {
			return nil, ErrNotRegular
		}
		if r.blobCap > 0 && info.Size() > r.blobCap {
			return nil, ErrTooLarge
		}
		return r.readRegular(full)
	}
	res, err := r.result(withOutputCap(ctx, r.blobCap), "show", "--end-of-options", blobSpec(s, rev, path))
	return blobResult(res, err, []string{"show", blobSpec(s, rev, path)})
}

// ErrNotRegular reports a FIFO, device or socket.
var ErrNotRegular = errors.New("not a regular file")

// readRegular reads at most the blob cap from a regular file. It never blocks on a FIFO and never follows a symlink.
func (r *Repo) readRegular(full string) ([]byte, error) {
	f, err := os.OpenFile(full, os.O_RDONLY|safeOpenFlags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	var src io.Reader = f
	if r.blobCap > 0 {
		src = io.LimitReader(f, r.blobCap+1)
	}
	data, err := io.ReadAll(src)
	if err != nil {
		return nil, err
	}
	if r.blobCap > 0 && int64(len(data)) > r.blobCap {
		return nil, ErrTooLarge
	}
	return data, nil
}

// BlobSize returns the size of a file at a side. A missing file gives an error that matches fs.ErrNotExist.
func (r *Repo) BlobSize(ctx context.Context, s Side, rev string, path string) (int64, error) {
	if s.Kind == SideWorktree {
		info, err := os.Lstat(filepath.Join(r.root, path))
		if err != nil {
			return 0, err
		}
		return info.Size(), nil
	}
	spec := blobSpec(s, rev, path)
	res, err := r.result(ctx, "cat-file", "-s", spec)
	out, err := blobResult(res, err, []string{"cat-file", "-s", spec})
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
}

func blobSpec(s Side, rev, path string) string {
	if s.Kind == SideIndex {
		return ":0:" + path
	}
	return rev + ":" + path
}

func blobResult(res execResult, err error, args []string) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	if res.ExitCode == 0 {
		return res.Stdout, nil
	}
	gitErr := newError(args, res)
	if strings.Contains(gitErr.Stderr, "does not exist") || strings.Contains(gitErr.Stderr, "exists on disk, but not in") {
		return nil, fmt.Errorf("%w: %w", fs.ErrNotExist, gitErr)
	}
	return nil, gitErr
}

// CommitMessage returns the full header and message of a commit, an empty line, and its stat.
func (r *Repo) CommitMessage(ctx context.Context, hash string) (string, error) {
	head, err := r.run(ctx, "show", "--no-patch", "--no-color", "--no-show-signature", "--format=fuller", "--end-of-options", hash)
	if err != nil {
		return "", err
	}
	stat, err := r.run(ctx, "show", "--stat", "--no-color", "--no-show-signature", "--format=", "--end-of-options", hash)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(head), "\n") + "\n\n" + strings.TrimRight(string(stat), "\n"), nil
}

const tagMessageFormat = "%(objecttype)%00%(taggername) %(taggeremail)%00%(taggerdate)%00%(contents:subject)%00%(contents:body)%00"

// TagMessage returns the tag name, the tagger, the date, the subject and the body of an annotated tag.
func (r *Repo) TagMessage(ctx context.Context, t Tag) (string, error) {
	ref := t.Ref
	if ref == "" {
		ref = "refs/tags/" + t.Name
	}
	out, err := r.run(ctx, "for-each-ref", "--format="+tagMessageFormat, ref)
	if err != nil {
		return "", err
	}
	recs, err := records(out, 5)
	if err != nil || len(recs) != 1 || recs[0][0] != "tag" {
		return "", ErrNoTagMessage
	}
	f := recs[0]
	var b strings.Builder
	fmt.Fprintf(&b, "Tag: %s\nTagger: %s\nDate: %s\n\n%s\n", t.Name, f[1], f[2], f[3])
	if body := strings.TrimRight(f[4], "\n"); body != "" {
		b.WriteString("\n" + body + "\n")
	}
	return b.String(), nil
}
