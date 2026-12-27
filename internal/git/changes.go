package git

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ChangeEntry is one file of the changes view.
type ChangeEntry struct {
	Path     string      // working tree name, or the index name when the working tree has no such file
	Status   byte        // the status between HEAD and the working tree; A, R and C of the index win over T
	Staged   *FileChange // the change between HEAD and the index; nil when none
	Unstaged *FileChange // the change between the index and the working tree; nil when none
	Conflict bool
}

// Paths lists the paths that a write of the whole entry reads: its own path, and the paths and the old names of its changes.
func (e ChangeEntry) Paths() []string {
	paths := []string{e.Path}
	for _, f := range []*FileChange{e.Staged, e.Unstaged} {
		if f == nil {
			continue
		}
		for _, p := range []string{f.Path, f.OldPath} {
			if p != "" && !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// Staging tells how much of a file is staged.
type Staging uint8

const (
	NothingStaged Staging = iota // no change is staged: the glyph is ○
	AllStaged                    // each change is staged: the glyph is ●
	PartlyStaged                 // both the index and the working tree have a change: the glyph is ◐
)

// Staging returns the staging state of the entry.
func (e ChangeEntry) Staging() Staging {
	switch {
	case e.Staged != nil && e.Unstaged != nil:
		return PartlyStaged
	case e.Staged != nil:
		return AllStaged
	}
	return NothingStaged
}

// Equal compares two entries by value.
func (e ChangeEntry) Equal(o ChangeEntry) bool {
	return e.Path == o.Path && e.Status == o.Status && e.Conflict == o.Conflict &&
		sameChange(e.Staged, o.Staged) && sameChange(e.Unstaged, o.Unstaged)
}

func sameChange(a, b *FileChange) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// TypeChange tells that the file changed its type (file, symlink, submodule) in the index or in the working tree.
func (e ChangeEntry) TypeChange() bool {
	return e.Staged != nil && e.Staged.Status == 'T' || e.Unstaged != nil && e.Unstaged.Status == 'T'
}

// ChangeDiff holds the two raw diffs of one file of the changes view. A side with no change is "".
type ChangeDiff struct{ Staged, Unstaged string }

var (
	stagedPair   = Pair{Kind: PairSides, Base: Ref("HEAD"), Compare: Index()}
	unstagedPair = Pair{Kind: PairSides, Base: Index(), Compare: Worktree()}
)

// Changes is the file list of the changes view, with the two resolved pairs that read its diffs.
// The resolved staged pair holds the HEAD commit that was current when Changes ran: the caller reads Changes again on each refresh.
type Changes struct {
	Entries          []ChangeEntry
	staged, unstaged Resolved
	identity         map[string]string
}

// Identity returns the digest of what a write of the whole entry reads, as Changes saw it: the index entries and the stat data of the paths of the entry.
// A path that Changes does not list gives "". Two reads of the same state give the same digest.
func (c Changes) Identity(path string) string { return c.identity[path] }

// Head returns the HEAD commit that Changes resolved, or the id of the empty tree when HEAD is unborn.
func (c Changes) Head() string { return c.staged.BaseRev }

// Entry returns the entry of a path.
func (c Changes) Entry(path string) (ChangeEntry, bool) {
	for _, e := range c.Entries {
		if e.Path == path {
			return e, true
		}
	}
	return ChangeEntry{}, false
}

// Changes lists the files that HEAD against the index, or the index against the working tree, lists, sorted by path.
func (r *Repo) Changes(ctx context.Context) (Changes, error) {
	var c Changes
	var err error
	if c.staged, err = r.Resolve(ctx, stagedPair); err != nil {
		return Changes{}, err
	}
	if c.unstaged, err = r.Resolve(ctx, unstagedPair); err != nil {
		return Changes{}, err
	}
	staged, err := r.Files(ctx, c.staged)
	if err != nil {
		return Changes{}, err
	}
	unstaged, err := r.Files(ctx, c.unstaged)
	if err != nil {
		return Changes{}, err
	}
	unmerged, err := r.Unmerged(ctx)
	if err != nil {
		return Changes{}, err
	}
	conflicts := map[string]bool{}
	for _, p := range unmerged {
		conflicts[p] = true
	}
	byPath := map[string]*ChangeEntry{}
	entry := func(path string) *ChangeEntry {
		e := byPath[path]
		if e == nil {
			e = &ChangeEntry{Path: path}
			byPath[path] = e
		}
		return e
	}
	for _, f := range staged {
		if !conflicts[f.Path] {
			entry(f.Path).Staged = &FileChange{Path: f.Path, OldPath: f.OldPath, Status: f.Status}
		}
	}
	for _, f := range unstaged {
		if !conflicts[f.Path] {
			entry(f.Path).Unstaged = &FileChange{Path: f.Path, OldPath: f.OldPath, Status: f.Status}
		}
	}
	for p := range conflicts {
		e := entry(p)
		e.Conflict = true
		e.Unstaged = &FileChange{Path: p, Status: 'U'}
	}
	c.Entries = make([]ChangeEntry, 0, len(byPath))
	for _, e := range byPath {
		e.Status = changeLetter(*e)
		c.Entries = append(c.Entries, *e)
	}
	sort.Slice(c.Entries, func(i, j int) bool { return c.Entries[i].Path < c.Entries[j].Path })
	if c.identity, err = r.identities(ctx, c.Entries); err != nil {
		return Changes{}, err
	}
	return c, nil
}

// identityChunk is the most paths that one ls-files call reads.
const identityChunk = 500

// identities digests each entry from its own paths, so that the cost does not grow with the size of the index.
func (r *Repo) identities(ctx context.Context, entries []ChangeEntry) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	groups := make([][]string, len(entries))
	for i, e := range entries {
		groups[i] = e.Paths()
	}
	sums, err := r.pathIdentities(ctx, groups)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]string, len(entries))
	for i, e := range entries {
		ids[e.Path] = sums[i]
	}
	return ids, nil
}

// pathIdentities digests each group of paths: the index records of its paths and the time, the size and the mode of each path in the working tree.
// It does not read the content of a file, so that a large file costs no more than a small one.
func (r *Repo) pathIdentities(ctx context.Context, groups [][]string) ([]string, error) {
	var names []string
	for _, g := range groups {
		for _, p := range g {
			if p = strings.TrimSuffix(p, "/"); p != "" && p != "." {
				names = append(names, p)
			}
		}
	}
	slices.Sort(names)
	records, err := r.indexRecords(ctx, slices.Compact(names))
	if err != nil {
		return nil, err
	}
	sums := make([]string, len(groups))
	for i, g := range groups {
		h := sha256.New()
		for _, p := range g {
			p = strings.TrimSuffix(p, "/")
			fmt.Fprintf(h, "\x00%s\x00%s%s", p, strings.Join(records[p], "\x00"), r.statLine(p))
		}
		sums[i] = hex.EncodeToString(h.Sum(nil))
	}
	return sums, nil
}

// indexRecords reads the index records of the names. A directory name gets the records below it.
// Each git command of this package reads a pathspec as a literal path, so the names need no magic.
func (r *Repo) indexRecords(ctx context.Context, names []string) (map[string][]string, error) {
	records := map[string][]string{}
	for chunk := range slices.Chunk(names, identityChunk) {
		out, err := r.run(ctx, withPaths([]string{"ls-files", "-s", "-z"}, chunk)...)
		if err != nil {
			return nil, err
		}
		wanted := map[string]bool{}
		for _, n := range chunk {
			wanted[n] = true
		}
		for _, rec := range strings.Split(string(out), "\x00") {
			_, name, ok := strings.Cut(rec, "\t")
			for ; ok && name != "." && name != "/"; name = path.Dir(name) {
				if wanted[name] {
					records[name] = append(records[name], rec)
				}
			}
		}
	}
	return records, nil
}

func (r *Repo) statLine(p string) string {
	info, err := os.Lstat(filepath.Join(r.root, p))
	if err != nil {
		return "\x00missing"
	}
	return fmt.Sprintf("\x00%d %d %o", info.ModTime().UnixNano(), info.Size(), info.Mode())
}

func changeLetter(e ChangeEntry) byte {
	s, u := e.Staged, e.Unstaged
	switch {
	case e.Conflict:
		return 'U'
	case s == nil && u == nil:
		return 0
	case u == nil:
		return s.Status
	case s == nil:
		return u.Status
	case u.Status == 'D':
		return 'D'
	case s.Status == 'A' || s.Status == 'R' || s.Status == 'C':
		return s.Status
	case s.Status == 'T' || u.Status == 'T':
		return 'T'
	}
	return 'M'
}

// ChangeDiff reads the staged and the unstaged diff of an entry with full blob ids, as diff.Merge needs them.
// It never calls Resolve. It reads both sides: when one side fails, it returns the text of the other side with the error.
func (r *Repo) ChangeDiff(ctx context.Context, c Changes, e ChangeEntry, context int) (ChangeDiff, error) {
	var d ChangeDiff
	fullIndex := []string{"--full-index"}
	read := func(rp Resolved, f *FileChange) (string, error) {
		if f == nil {
			return "", nil
		}
		out, err := r.fileDiff(ctx, rp, *f, context, fullIndex)
		return string(out), err
	}
	var errStaged, errUnstaged error
	d.Staged, errStaged = read(c.staged, e.Staged)
	d.Unstaged, errUnstaged = read(c.unstaged, e.Unstaged)
	return d, cmp.Or(errStaged, errUnstaged)
}

// PathIdentity digests what a write of whole files reads: the index entries of the paths, and the time, the size and the mode of each path in the working tree.
// It does not read the content of a file, so that a large file costs no more than a small one.
func (r *Repo) PathIdentity(ctx context.Context, paths ...string) (string, error) {
	sums, err := r.pathIdentities(ctx, [][]string{paths})
	if err != nil {
		return "", err
	}
	return sums[0], nil
}
