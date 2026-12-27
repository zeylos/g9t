package app

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/ui/tree"
)

const (
	changesName        = "changes"
	changesTitle       = "Changes"
	changeReadAttempts = 3
)

// unstagedPair is the pair that a conflict reads its diff from.
var unstagedPair = sidesPair(git.Index(), git.Worktree())

func changesPair() git.Pair {
	return git.Pair{Kind: git.PairChanges, Base: git.Ref("HEAD"), Compare: git.Worktree()}
}

func (s *diffScreen) inChanges() bool { return s.pair.Kind == git.PairChanges }

// changeReader reads the two raw diffs of an entry.
type changeReader func(ctx context.Context, c git.Changes, e git.ChangeEntry, context int) (git.ChangeDiff, error)

// changeReads are the reads that a check makes. A test can replace one of them.
type changeReads struct {
	changes  func(ctx context.Context) (git.Changes, error)
	diff     changeReader
	conflict func(ctx context.Context, path string, ctxArg int) ([]byte, error)
	identity func(ctx context.Context, paths ...string) (string, error)
}

func (a *Model) changeReads() changeReads {
	return changeReads{changes: a.repo.Changes, diff: a.repo.ChangeDiff, conflict: a.conflictDiff, identity: a.repo.PathIdentity}
}

// conflictDiff reads the diff that readConflict shows.
func (a *Model) conflictDiff(ctx context.Context, path string, ctxArg int) ([]byte, error) {
	rp, err := a.repo.Resolve(ctx, unstagedPair)
	if err != nil {
		return nil, err
	}
	return a.repo.FileDiff(ctx, rp, git.FileChange{Path: path, Status: 'U'}, ctxArg)
}

type stampKind uint8

const (
	stampDiffs    stampKind = iota // the two raw diffs of a merged file
	stampConflict                  // the unstaged diff of a conflict
	stampIdentity                  // no diff: the index entries and the stat data of the paths
)

// changeStamp is what a write action needs to check that the file did not change since the screen read it.
type changeStamp struct {
	kind stampKind
	// sum is the digest of what the kind reads.
	sum    string
	ctxArg int
	entry  git.ChangeEntry
	head   string
}

// changeSum hashes both raw diffs. The length prefix keeps "staged empty, unstaged X" apart from "staged X, unstaged empty".
func changeSum(d git.ChangeDiff) string {
	h := sha256.New()
	for _, part := range []string{d.Staged, d.Unstaged} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(part)))
		h.Write(n[:])
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// check reads the list again, so that it sees a new HEAD. It returns errFileChanged on the first difference of the HEAD commit, of the entry, or of what the kind reads.
// A move of HEAD refuses the check although the file did not change: a false refusal is safe.
func (st changeStamp) check(ctx context.Context, rd changeReads) error {
	c, err := rd.changes(ctx)
	if err != nil {
		return readFailed(ctx)
	}
	e, ok := c.Entry(st.entry.Path)
	if c.Head() != st.head || !ok || !st.entry.Equal(e) {
		return errFileChanged
	}
	var got string
	switch st.kind {
	case stampDiffs:
		var d git.ChangeDiff
		d, err = rd.diff(ctx, c, e, st.ctxArg)
		got = changeSum(d)
	case stampConflict:
		var raw []byte
		raw, err = rd.conflict(ctx, e.Path, st.ctxArg)
		got = diffMark(raw)
	default:
		got, err = rd.identity(ctx, e.Paths()...)
	}
	if err != nil {
		return readFailed(ctx)
	}
	if got != st.sum {
		return errFileChanged
	}
	return nil
}

// readFailed tells a cancelled check from a read that failed.
func readFailed(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errFileChanged
}

// changesCheck returns the check that the open file is as the screen shows it. It is never nil: a file with no stamp always fails it.
// A write must run this check and must not read a nil check as "no check".
func (s *diffScreen) changesCheck(a *Model) (check func(ctx context.Context) error) {
	if s.stamp == nil {
		return func(context.Context) error { return errFileChanged }
	}
	st, rd := *s.stamp, a.changeReads()
	return func(ctx context.Context) error { return st.check(ctx, rd) }
}

func changeFile(e git.ChangeEntry) git.FileChange {
	f := git.FileChange{Path: e.Path, Status: e.Status}
	if e.Staged != nil {
		f.OldPath = e.Staged.OldPath
	}
	return f
}

func changeFiles(c git.Changes) []git.FileChange {
	files := make([]git.FileChange, len(c.Entries))
	for i, e := range c.Entries {
		files[i] = changeFile(e)
	}
	return files
}

func changeEntry(c git.Changes, path string) (git.ChangeEntry, bool) {
	for _, e := range c.Entries {
		if treePath(git.FileChange{Path: e.Path}) == path {
			return e, true
		}
	}
	return git.ChangeEntry{}, false
}

func changeMark(e git.ChangeEntry) tree.Mark {
	switch e.Staging() {
	case git.AllStaged:
		return tree.MarkStaged
	case git.PartlyStaged:
		return tree.MarkPartly
	}
	return tree.MarkUnstaged
}

func (s *diffScreen) changeItems() []tree.Item {
	items := make([]tree.Item, len(s.chg.Entries))
	for i, e := range s.chg.Entries {
		items[i] = tree.Item{Path: treePath(git.FileChange{Path: e.Path}), Status: e.Status, Mark: changeMark(e)}
	}
	return items
}

func stagingSuffix(e git.ChangeEntry) string {
	switch e.Staging() {
	case git.AllStaged:
		return " (staged)"
	case git.PartlyStaged:
		return " (partly staged)"
	}
	return " (unstaged)"
}

func emptyFileOf(res fileResult) diff.File {
	return diff.File{Status: res.change.Status, Path: res.change.Path, OldPath: res.change.OldPath}
}

func (a *Model) readChange(ctx context.Context, rp git.Resolved, chg git.Changes, e git.ChangeEntry, contextLines int) fileResult {
	return a.readChangeWith(ctx, rp, chg, e, contextLines, a.repo.ChangeDiff)
}

func (a *Model) readChangeWith(ctx context.Context, rp git.Resolved, chg git.Changes, e git.ChangeEntry, contextLines int, read changeReader) fileResult {
	res := fileResult{change: changeFile(e)}
	switch {
	case e.Conflict:
		return a.readConflict(ctx, chg, e, contextLines)
	case e.TypeChange():
		return a.withIdentity(ctx, chg, e, typeChange(res, e))
	}
	size := changeSize(ctx, a.repo, rp, e)
	if size > a.maxFileBytes {
		return a.withIdentity(ctx, chg, e, largeFile(res, size))
	}
	partial := size > highlight.MaxBytes
	ctxArg := -1
	if partial {
		ctxArg = contextLines
	}
	d, m, err := readMerged(ctx, read, chg, e, ctxArg)
	if err == nil && m != nil && !partial && len(m.File.Lines) > highlight.MaxLines {
		partial, ctxArg = true, contextLines
		d, m, err = readMerged(ctx, read, chg, e, ctxArg)
	}
	switch {
	case errors.Is(err, diff.ErrTypeChange):
		return a.withIdentity(ctx, chg, e, typeChange(res, e))
	case errors.Is(err, diff.ErrMismatch):
		res.msg, res.file = fileChangedText, emptyFileOf(res)
		return res
	case err != nil:
		if res = readFailure(res, err, size); res.err != nil {
			return res
		}
		return a.withIdentity(ctx, chg, e, res)
	case m == nil:
		res.msg, res.file = noChanges, emptyFileOf(res)
		return res
	}
	m.File.Partial = m.File.Partial || partial
	if m.File.Path == "" {
		m.File.Path = e.Path
	}
	if m.File.OldPath == "" {
		m.File.OldPath = res.change.OldPath
	}
	res.msg = changeMessage(m.File, e)
	res.file, res.merged = m.File, m
	res.ctxArg = ctxArg
	res.stamp = &changeStamp{kind: stampDiffs, sum: changeSum(d), ctxArg: ctxArg, entry: e, head: chg.Head()}
	return res
}

// withIdentity gives a result that has no diff bytes the stamp of the identity of its paths. A failed read gives no stamp.
func (a *Model) withIdentity(ctx context.Context, chg git.Changes, e git.ChangeEntry, res fileResult) fileResult {
	if sum, err := a.repo.PathIdentity(ctx, e.Paths()...); err == nil {
		res.stamp = &changeStamp{kind: stampIdentity, sum: sum, entry: e, head: chg.Head()}
	}
	return res
}

func typeChange(res fileResult, e git.ChangeEntry) fileResult {
	res.msg, res.file = "Type change"+stagingSuffix(e), emptyFileOf(res)
	return res
}

// readConflict shows a conflict as the diff of the index against the working tree shows it. It does not merge.
func (a *Model) readConflict(ctx context.Context, chg git.Changes, e git.ChangeEntry, contextLines int) fileResult {
	rp, err := a.repo.Resolve(ctx, unstagedPair)
	if err != nil {
		return fileResult{change: changeFile(e), err: err}
	}
	res := a.readFile(ctx, rp, git.FileChange{Path: e.Path, Status: 'U'}, contextLines)
	switch {
	case res.err != nil:
	case res.mark != "":
		res.stamp = &changeStamp{kind: stampConflict, sum: res.mark, ctxArg: res.ctxArg, entry: e, head: chg.Head()}
	default:
		res = a.withIdentity(ctx, chg, e, res)
	}
	res.mark = ""
	return res
}

func changeMessage(f diff.File, e git.ChangeEntry) string {
	switch {
	case f.Binary:
		return "Binary file" + stagingSuffix(e)
	case len(f.Lines) > 0:
		return ""
	case f.Status == 'R' && f.OldPath != "":
		return "Renamed from " + f.OldPath + stagingSuffix(e)
	case f.OldMode != "" && f.NewMode != "":
		return "Mode change: " + f.OldMode + " to " + f.NewMode + stagingSuffix(e)
	}
	return noChanges
}

// changeSize is the size of the largest of the three sides of the file. A side that is not known counts as 0.
func changeSize(ctx context.Context, repo *git.Repo, rp git.Resolved, e git.ChangeEntry) int64 {
	headPath, indexPath := e.Path, e.Path
	if e.Staged != nil {
		indexPath = e.Staged.Path
		if headPath = e.Staged.OldPath; headPath == "" {
			headPath = e.Staged.Path
		}
	}
	size, _ := repo.BlobSize(ctx, git.Worktree(), "", e.Path)
	if n, _ := repo.BlobSize(ctx, git.Index(), "", indexPath); n > size {
		size = n
	}
	if n, _ := repo.BlobSize(ctx, git.Side{Kind: git.SideRef}, rp.BaseRev, headPath); n > size {
		size = n
	}
	return size
}

// readMerged reads and merges the two diffs. When the diffs come from two index states, it reads them again.
// It returns a nil Merged and no error when the entry has no diff.
func readMerged(ctx context.Context, read changeReader, chg git.Changes, e git.ChangeEntry, ctxArg int) (git.ChangeDiff, *diff.Merged, error) {
	var d git.ChangeDiff
	var err error
	for range changeReadAttempts {
		if d, err = read(ctx, chg, e, ctxArg); err != nil {
			return d, nil, err
		}
		var m *diff.Merged
		if m, err = mergeRaw(d, ctxArg >= 0, e.Unstaged != nil && e.Unstaged.Status == '?'); !errors.Is(err, diff.ErrMismatch) {
			return d, m, err
		}
	}
	return d, nil, err
}

// mergeRaw parses and merges the raw diffs. A diff that a limited context made is partial: Merge needs the flag to know which index lines it can see.
// An untracked file gives an unstaged diff with the status '?'; the parser reads it as an added file.
func mergeRaw(d git.ChangeDiff, partial, untracked bool) (*diff.Merged, error) {
	if d.Staged == "" && d.Unstaged == "" {
		return nil, nil
	}
	staged, err := parseRawSide(d.Staged, partial)
	if err != nil {
		return nil, err
	}
	unstaged, err := parseRawSide(d.Unstaged, partial)
	if err != nil {
		return nil, err
	}
	if untracked && unstaged != nil {
		unstaged.Status = '?'
	}
	return diff.Merge(staged, unstaged)
}

func parseRawSide(raw string, partial bool) (*diff.File, error) {
	if raw == "" {
		return nil, nil
	}
	f, err := diff.Parse([]byte(raw))
	if err != nil {
		return nil, err
	}
	f.Partial = partial
	return &f, nil
}

func (s *diffScreen) origins() []diff.Origin {
	if s.merged == nil {
		return nil
	}
	return s.merged.Origins
}

// plainFile returns the diff of HEAD against the working tree for the open file, with no line that only the index has.
func (s *diffScreen) plainFile() diff.File {
	if s.merged == nil {
		return s.dv.File()
	}
	f, _ := s.merged.Plain()
	return f
}

func (r fileResult) plainFile() diff.File {
	if r.merged == nil {
		return r.file
	}
	f, _ := r.merged.Plain()
	return f
}

// fileReader returns the function that reads one file for this screen.
func (s *diffScreen) fileReader(a *Model) func(ctx context.Context, c git.FileChange) fileResult {
	rp, ctxLines, chg, inChanges := s.rp, a.cfg.Diff.Context, s.chg, s.inChanges()
	return func(ctx context.Context, c git.FileChange) fileResult {
		if !inChanges {
			return a.readFile(ctx, rp, c, ctxLines)
		}
		e, ok := changeEntry(chg, treePath(c))
		if !ok {
			res := fileResult{change: c, msg: noChanges}
			res.file = emptyFileOf(res)
			return res
		}
		return a.readChange(ctx, rp, chg, e, ctxLines)
	}
}
