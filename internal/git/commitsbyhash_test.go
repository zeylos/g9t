package git

import "testing"

func TestCommitsByHashReturnsOnlyCommitsThatExist(t *testing.T) {
	f := newRemoteFixture(t)
	commit := f.tr.Git("rev-parse", "HEAD")
	tree := f.tr.Git("rev-parse", "HEAD^{tree}")
	missing := "1111111111111111111111111111111111111111"
	got, err := f.r.CommitsByHash(bg, []string{commit, tree, missing, "not a hash", commit})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[commit].Hash != commit || got[commit].Subject == "" || got[commit].Time.IsZero() {
		t.Errorf("got %+v", got)
	}
}

func TestCommitsByHashWithNoHashRunsNothing(t *testing.T) {
	f := newRemoteFixture(t)
	got, err := f.r.CommitsByHash(bg, nil)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestRemoteNamesListsTheConfiguredRemotes(t *testing.T) {
	f := newRemoteFixture(t)
	f.newBare(t, "second")
	got, err := f.r.RemoteNames(bg)
	if err != nil || len(got) < 2 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestFetchURLIsTheFirstFetchURLWithInsteadOfApplied(t *testing.T) {
	f := newRemoteFixture(t)
	bare := f.newBare(t, "second")
	f.tr.Git("config", "url.file:///swap/.insteadOf", "file:///before/")
	f.tr.Git("remote", "set-url", "second", "file:///before/x.git")
	got, err := f.r.FetchURL(bg, "second")
	if err != nil || got != "file:///swap/x.git" {
		t.Errorf("got %q, %v (bare %s)", got, err, bare)
	}
	if _, err := f.r.FetchURL(bg, "-bad"); err == nil {
		t.Error("no error for a bad name")
	}
}

func TestCommitExistsSaysWhetherTheCommitIsThere(t *testing.T) {
	f := newRemoteFixture(t)
	commit := f.tr.Git("rev-parse", "HEAD")
	tree := f.tr.Git("rev-parse", "HEAD^{tree}")
	for hash, want := range map[string]bool{commit: true, tree: false, "1111111111111111111111111111111111111111": false, "bad": false} {
		if got, err := f.r.CommitExists(bg, hash); err != nil || got != want {
			t.Errorf("%s: %v, %v", hash, got, err)
		}
	}
}
