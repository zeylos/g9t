package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (r *Repo) statusOutput(ctx context.Context) ([]byte, error) {
	return r.run(ctx, "status", "--porcelain=v2", "-z", "--untracked-files=all")
}

// Status lists the entries of git status.
func (r *Repo) Status(ctx context.Context) ([]StatusEntry, error) {
	out, err := r.statusOutput(ctx)
	if err != nil {
		return nil, err
	}
	return parseStatus(out)
}

// Unmerged lists the paths that have a merge conflict. It reads only the index, so it is much faster than Status in a large repository.
func (r *Repo) Unmerged(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, "ls-files", "-u", "-z")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range strings.Split(string(out), "\x00") {
		if _, path, ok := strings.Cut(entry, "\t"); ok && (len(paths) == 0 || paths[len(paths)-1] != path) {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// StatusSignature returns a digest of the status output and of the time and size of each listed path and of the index.
func (r *Repo) StatusSignature(ctx context.Context) (string, error) {
	out, err := r.statusOutput(ctx)
	if err != nil {
		return "", err
	}
	entries, err := parseStatus(out)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write(out)
	stamp := func(path string) {
		info, err := os.Lstat(path)
		if err != nil {
			fmt.Fprintf(h, "\x00%s missing", path)
			return
		}
		fmt.Fprintf(h, "\x00%s %d %d", path, info.ModTime().UnixNano(), info.Size())
	}
	for _, e := range entries {
		stamp(filepath.Join(r.root, e.Path))
	}
	stamp(filepath.Join(r.gitDir, "index"))
	return hex.EncodeToString(h.Sum(nil)), nil
}
