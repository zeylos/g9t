package git

import (
	"context"
	"testing"
)

func TestUpstream(t *testing.T) {
	tr, r := newRepo(t)
	tr.Write("a.txt", "a\n")
	tr.Commit("one")
	if up, rem, err := r.Upstream(context.Background(), "main"); err != nil || up != "" || rem != "" {
		t.Fatalf("no upstream: got %q %q %v", up, rem, err)
	}
	tr.Git("remote", "add", "origin", tr.Dir)
	tr.Git("fetch", "-q", "origin")
	tr.Git("branch", "-q", "-u", "origin/main", "main")
	up, rem, err := r.Upstream(context.Background(), "main")
	if err != nil || up != "origin/main" || rem != "origin" {
		t.Fatalf("got %q %q %v", up, rem, err)
	}
}
