package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zeylos/g9t/internal/diff"
)

// worktreeFile is what a working tree path holds: nothing, a link target, or the bytes of a file.
type worktreeFile struct {
	exists, link bool
	data         string
}

func readWorktreeFile(path string) worktreeFile {
	info, err := os.Lstat(path)
	if err != nil {
		return worktreeFile{}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, _ := os.Readlink(path)
		return worktreeFile{exists: true, link: true, data: target}
	}
	data, _ := os.ReadFile(path)
	return worktreeFile{exists: true, data: string(data)}
}

// requireWholeLink refuses a path that is a link in the working tree, in HEAD or in the index, unless the range is the whole change of the file.
// A part of a link target is not a text: a patch of some rows can write a target with a line end inside.
func (r *Repo) requireWholeLink(ctx context.Context, rv diff.Revert) error {
	if rv.WholeFile {
		return nil
	}
	link, err := r.holdsLink(ctx, rv)
	if err != nil {
		return err
	}
	if link {
		return ErrSpecialMode
	}
	return nil
}

func (r *Repo) holdsLink(ctx context.Context, rv diff.Revert) (bool, error) {
	if info, err := os.Lstat(filepath.Join(r.root, rv.Path)); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return true, nil
	}
	index, err := r.run(ctx, "ls-files", "-s", "-z", "--", ":(literal)"+rv.Path)
	if err != nil {
		return false, err
	}
	// A HEAD that does not exist yet has no link: the exit code is not an error here.
	head, err := r.result(ctx, "ls-tree", "-z", "HEAD", "--", ":(literal)"+rv.HeadPath)
	if err != nil {
		return false, err
	}
	for _, entries := range []string{string(index), string(head.Stdout)} {
		for _, e := range strings.Split(entries, "\x00") {
			if strings.HasPrefix(e, "120000 ") {
				return true, nil
			}
		}
	}
	return false, nil
}

// checkWorktree checks the working tree file before the first write and returns the file that git must write.
// git apply cleans the whole file, applies the patch and smudges the whole file. It finds a hunk at another place when the lines at the given numbers differ.
// So each line that the patch needs must be in the clean content at its number. Then the file that git will write is predicted.
// The prediction has the same bytes as the present file outside the lines that the patch takes and adds, or the discard stops.
// A link is not a text: git alone checks it, and no file is predicted.
func (r *Repo) checkWorktree(ctx context.Context, rv diff.Revert) (*worktreeFile, error) {
	file := filepath.Join(r.root, rv.Path)
	info, err := os.Lstat(file)
	if err != nil {
		if err := checkBase(rv.Worktree, nil, false, false); err != nil {
			return nil, err
		}
		return r.predictWorktree(ctx, rv, nil, nil)
	}
	if !info.Mode().IsRegular() {
		return nil, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, ErrFileChanged
	}
	oid, clean, err := r.cleanContent(ctx, rv.Path, raw)
	if err != nil {
		return nil, err
	}
	// The round trip comes first: a converted file shows its rows in another form, and "try again" does not help then.
	if err := r.requireRoundTrip(ctx, rv.Path, oid, raw); err != nil {
		return nil, err
	}
	if err := checkBase(rv.Worktree, clean, true, !bytes.Equal(clean, raw)); err != nil {
		return nil, err
	}
	return r.predictWorktree(ctx, rv, raw, clean)
}

// checkBase checks the content against the patch. converted tells that the content is not the file: a retry does not help then.
func checkBase(patch string, content []byte, exists, converted bool) error {
	if diff.CheckBase(patch, content, exists) == nil {
		return nil
	}
	if converted {
		return ErrConversion
	}
	return ErrFileChanged
}

// cleanContent returns the blob that git makes of the working tree bytes, with the filters of the path. The blob stays in the object store.
func (r *Repo) cleanContent(ctx context.Context, path string, raw []byte) (oid string, clean []byte, err error) {
	hash := []string{"hash-object", "--stdin", "--path=" + path}
	out, err := r.run(withStdin(ctx, string(raw)), slices.Insert(hash, 1, "-w")...)
	if err != nil {
		return "", nil, r.refusalOrStoreError(ctx, err, hash, raw)
	}
	oid = strings.TrimSpace(string(out))
	clean, err = r.run(ctx, "cat-file", "blob", oid)
	return oid, clean, err
}

// refusalOrStoreError tells a failure of the object store from a failure of the content: the same hash with no write fails only for the content.
func (r *Repo) refusalOrStoreError(ctx context.Context, writeErr error, hash []string, raw []byte) error {
	if _, err := r.run(withStdin(ctx, string(raw)), hash...); err == nil {
		return writeErr
	}
	return conversionRefusal(writeErr)
}

// requireRoundTrip refuses a file that git does not give back byte for byte from its clean content: a write would change lines outside the range.
func (r *Repo) requireRoundTrip(ctx context.Context, path, oid string, raw []byte) error {
	back, err := r.run(ctx, "cat-file", "--filters", "--path="+path, oid)
	if err != nil {
		return conversionRefusal(err)
	}
	if !bytes.Equal(back, raw) {
		return ErrConversion
	}
	return nil
}

// predictWorktree returns the file that git apply will write: the patch applied to the clean content, then smudged.
// A deleted file is predicted as no file. raw is nil when the working tree has no file.
func (r *Repo) predictWorktree(ctx context.Context, rv diff.Revert, raw, clean []byte) (*worktreeFile, error) {
	if rv.WorktreeDeletes {
		return &worktreeFile{}, nil
	}
	// The patch numbers are in the clean content: a conversion that adds or drops lines moves them.
	if raw != nil && countLines(raw) != countLines(clean) {
		return nil, ErrConversion
	}
	after, err := diff.ApplyExact(rv.Worktree, clean)
	if err != nil {
		return nil, ErrFileChanged
	}
	oid, err := r.run(withStdin(ctx, string(after)), "hash-object", "-w", "--no-filters", "--stdin")
	if err != nil {
		return nil, err
	}
	smudged, err := r.run(ctx, "cat-file", "--filters", "--path="+rv.Path, strings.TrimSpace(string(oid)))
	if err != nil {
		return nil, conversionRefusal(err)
	}
	if countLines(smudged) != countLines(after) || !onlyPatchLinesDiffer(rv.Worktree, raw, smudged) {
		return nil, ErrConversion
	}
	return &worktreeFile{exists: true, data: string(smudged)}, nil
}

// onlyPatchLinesDiffer tells that the file before, less the lines that the patch takes, equals the file after, less the lines that the patch adds.
// Both files are cut at each "\n", and the cut keeps it. The context lines of a hunk are not taken: they must stay byte for byte.
func onlyPatchLinesDiffer(patch string, before, after []byte) bool {
	taken, added, err := diff.TouchedLines(patch)
	if err != nil {
		return false
	}
	kept, ok := withoutLines(diff.SplitLines(before), taken)
	if !ok {
		return false
	}
	result, ok := withoutLines(diff.SplitLines(after), added)
	return ok && slices.EqualFunc(kept, result, bytes.Equal)
}

// countLines counts the lines of a content. A last piece of NUL bytes is the tail of a UTF-16 or UTF-32 "\n": it is not a line.
func countLines(b []byte) int {
	lines := diff.SplitLines(b)
	if n := len(lines); n > 0 && len(bytes.Trim(lines[n-1], "\x00")) == 0 {
		return n - 1
	}
	return len(lines)
}

// withoutLines drops the lines with the given 1-based numbers. It reports false when a number is not a line.
func withoutLines(lines [][]byte, numbers []int) ([][]byte, bool) {
	drop := make(map[int]bool, len(numbers))
	for _, n := range numbers {
		if n < 1 || n > len(lines) {
			return nil, false
		}
		drop[n] = true
	}
	var kept [][]byte
	for i, l := range lines {
		if !drop[i+1] {
			kept = append(kept, l)
		}
	}
	return kept, true
}

// writeWorktree applies the patch to the working tree and checks that git wrote the predicted file. A nil want has no check.
// After a stop or an error, a changed file means that git wrote before it stopped: the index write must not follow.
func (r *Repo) writeWorktree(ctx context.Context, rv diff.Revert, want *worktreeFile) (string, error) {
	file := filepath.Join(r.root, rv.Path)
	before := readWorktreeFile(file)
	out, err := r.runIndexWrite(ctx, rv.Worktree, discardApplyArgs(false, false)...)
	if r.afterWorktreeApply != nil {
		out, err = r.afterWorktreeApply(out, err)
	}
	after := readWorktreeFile(file)
	switch {
	case err != nil && after != before:
		return out, indexWriteError(err)
	case err != nil:
		return out, err
	case want != nil && after != *want:
		return out, worktreeOnlyError("git wrote the file in another form")
	}
	return out, nil
}

// conversionRefusal turns a failure of git on the content of the file (a filter that fails, an end of line check) into a refusal.
func conversionRefusal(err error) error {
	var ge *Error
	if errors.As(err, &ge) {
		return ErrConversion
	}
	return err
}
