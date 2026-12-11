//go:build unix

package app

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/zeylos/g9t/internal/git"
)

func TestReadErrorNotRegularFile(t *testing.T) {
	t.Parallel()
	r := cleanRepo(t)
	if err := syscall.Mkfifo(filepath.Join(r.Dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, r, 120, 30)
	h.command("diff")
	rp := h.diff().rp
	change := git.FileChange{Path: "pipe", Status: '?'}
	if res := h.a.readFile(context.Background(), rp, change, 3); res.msg != "Not a regular file" || res.err != nil {
		t.Errorf("readFile: msg %q, err %v", res.msg, res.err)
	}
}
