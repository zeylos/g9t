package app

import (
	"context"
	"errors"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
)

func TestDetectForgeUsesOrigin(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Git("remote", "add", "upstream", "https://github.com/acme/tool.git")
	repo, err := git.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = detectForge(context.Background(), repo, forge.GitHub, nil)
	var nr *git.RemoteNotFoundError
	if !errors.As(err, &nr) || nr.Name != "origin" {
		t.Fatalf("no origin: %v", err)
	}
	r.Git("remote", "add", "origin", "/srv/git/tool.git")
	_, err = detectForge(context.Background(), repo, forge.GitHub, nil)
	var nf *forge.NoForgeError
	if !errors.As(err, &nf) || nf.Remote != "origin" {
		t.Fatalf("origin not used: %v", err)
	}
}
