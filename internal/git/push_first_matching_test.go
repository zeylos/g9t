package git

import (
	"strings"
	"testing"
)

// The first push with --set-upstream is an explicit action that the user confirms.
// With push.default=matching a plain git push sends nothing for the new branch, but PushInfo has a problem.
func TestFirstPushWithMatchingIsNotAPlainPush(t *testing.T) {
	f := newRemoteFixture(t)
	f.tr.Write("m.txt", "1\n")
	f.tr.Commit("m1")
	f.tr.Git("push", "-q", "-u", "origin", "main")
	f.tr.Git("checkout", "-q", "-b", "feature")
	f.tr.Write("f.txt", "1\n")
	f.tr.Commit("f1")
	f.tr.Git("config", "push.default", "matching")

	info, err := f.r.PushInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.HasUpstream || len(info.Remotes) != 1 {
		t.Fatalf("fixture: upstream %v, remotes %v", info.HasUpstream, info.Remotes)
	}
	if _, ok := info.Target(); ok || !strings.Contains(info.PushProblem, "has no branch feature") {
		t.Errorf("problem = %q", info.PushProblem)
	}
	before := remoteState(f, "feature")
	gitPlainPush(f)
	if got := remoteState(f, "feature"); got != before {
		t.Errorf("plain git push changed the remote:\n%s\n%s", before, got)
	}
}
