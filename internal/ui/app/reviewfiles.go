package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/highlight"
)

// extraFiles lists the files that have a comment in the pair of the screen and no change in git.
func (a *Model) extraFiles(s *diffScreen) []string {
	if !s.resolved || len(a.rv.rev.Comments) == 0 {
		return nil
	}
	changed := make(map[string]bool, len(s.files))
	for _, f := range s.files {
		changed[treePath(f)] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range a.rv.rev.Comments {
		if changed[c.Path] || seen[c.Path] || !a.commentShown(s.rp, c) {
			continue
		}
		seen[c.Path] = true
		out = append(out, c.Path)
	}
	slices.Sort(out)
	return out
}

// readUnchanged builds the full file as context lines. The compare side comes first.
func (a *Model) readUnchanged(ctx context.Context, rp git.Resolved, change git.FileChange) fileResult {
	res := fileResult{change: change}
	var data []byte
	var err error
	if !filepath.IsLocal(change.Path) {
		err = fs.ErrNotExist
	} else {
		for _, side := range unchangedSides(rp) {
			if data, err = a.repo.Blob(ctx, side.side, side.rev, change.Path); err == nil {
				break
			}
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		res.msg = "File not found"
		return res
	case errors.Is(err, git.ErrTooLarge):
		return largeFile(res, sideSize(ctx, a.repo, rp, change))
	case errors.Is(err, git.ErrNotRegular):
		res.msg = "Not a regular file"
		return res
	case err != nil:
		res.err = err
		return res
	}
	f := diff.File{Path: change.Path}
	switch {
	case bytes.IndexByte(data, 0) >= 0:
		f.Binary = true
		res.msg = "Binary file"
	case int64(len(data)) > highlight.MaxBytes:
		res.msg = "File too large"
	case len(data) == 0:
		res.msg = "No changes"
	default:
		f.Lines = contextLines(data)
		if len(f.Lines) > highlight.MaxLines {
			f.Lines = nil
			res.msg = "File too large"
		}
	}
	res.file = f
	return res
}

type blobSide struct {
	side git.Side
	rev  string
}

func unchangedSide(s git.Side, rev string) blobSide {
	if rev != "" {
		s = git.Side{Kind: git.SideRef}
	}
	return blobSide{s, rev}
}

// unchangedSides lists the sides to read, the first that has the file wins. The changes view reads the working tree, the index, then HEAD.
func unchangedSides(rp git.Resolved) []blobSide {
	compare, base := unchangedSide(rp.Pair.Compare, rp.CompareRev), unchangedSide(rp.Pair.Base, rp.BaseRev)
	if rp.Pair.Kind == git.PairChanges {
		return []blobSide{compare, unchangedSide(git.Index(), ""), base}
	}
	return []blobSide{compare, base}
}

func contextLines(data []byte) []diff.Line {
	endsLF := bytes.HasSuffix(data, []byte("\n"))
	parts := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	lines := make([]diff.Line, len(parts))
	for i, p := range parts {
		cr := strings.HasSuffix(p, "\r")
		lines[i] = diff.Line{Kind: diff.Context, Old: i + 1, New: i + 1, Text: strings.TrimSuffix(p, "\r"), CR: cr}
	}
	if !endsLF {
		lines[len(lines)-1].NoEOL = true
	}
	return lines
}
