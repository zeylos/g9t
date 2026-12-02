package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/testutil"
)

func commitFile(tr *testutil.Repo, name string) string {
	tr.Write(name, name+"\n")
	return tr.Commit(name)
}

func refState(tr *testutil.Repo) string {
	return tr.Git("for-each-ref", "--format=%(refname) %(objectname)") + "\n" + tr.Git("stash", "list", "--format=%H %gd")
}

func stashEntries(t *testing.T, tr *testutil.Repo, n int) []string {
	t.Helper()
	for i := n - 1; i >= 0; i-- {
		tr.Write("s.txt", strings.Repeat("x", i+1)+"\n")
		tr.Git("stash", "push", "-q", "-m", "entry"+string(rune('0'+i)))
	}
	return lines(tr.Git("stash", "list", "--format=%H"))
}

func itemNames(items []DeleteItem) []string {
	var names []string
	for _, it := range items {
		names = append(names, it.Name)
	}
	return names
}

func TestStashDropOneEntry(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 3)
	items, err := r.StashDropCheck(ctx, hashes[1:2])
	if err != nil || len(items) != 1 {
		t.Fatalf("check = %+v, %v", items, err)
	}
	if it := items[0]; it.Name != "stash@{1}" || it.Ref != "stash@{1}" || it.Hash != hashes[1] || it.Short == "" || it.Subject != "On main: entry1" {
		t.Errorf("item = %+v", it)
	}
	done, out, err := r.StashDropRun(ctx, items)
	if err != nil || len(done) != 1 || !strings.Contains(out, "stash@{1}") {
		t.Fatalf("run = %+v, %q, %v", done, out, err)
	}
	if got := lines(tr.Git("stash", "list", "--format=%H")); !reflect.DeepEqual(got, []string{hashes[0], hashes[2]}) {
		t.Errorf("list = %v", got)
	}
	if got := tr.Git("cat-file", "-t", hashes[1]); got != "commit" {
		t.Errorf("object type = %q", got)
	}
}

func TestStashDropSelectionThatIsNotContiguous(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 4)
	items, err := r.StashDropCheck(ctx, []string{hashes[0], hashes[2]})
	if err != nil || !reflect.DeepEqual(itemNames(items), []string{"stash@{0}", "stash@{2}"}) {
		t.Fatalf("check = %+v, %v", items, err)
	}
	done, _, err := r.StashDropRun(ctx, items)
	if err != nil || !reflect.DeepEqual(itemNames(done), []string{"stash@{0}", "stash@{2}"}) {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := lines(tr.Git("stash", "list", "--format=%H")); !reflect.DeepEqual(got, []string{hashes[1], hashes[3]}) {
		t.Errorf("list = %v", got)
	}
	for _, h := range []string{hashes[0], hashes[2]} {
		if got := tr.Git("cat-file", "-t", h); got != "commit" {
			t.Errorf("object type = %q", got)
		}
	}
}

func TestStashDropEntryWithUntrackedFiles(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	tr.Write("s.txt", "changed\n")
	tr.Write("new.txt", "new\n")
	tr.Git("stash", "push", "-q", "-u")
	hash := tr.Git("rev-parse", "stash@{0}")
	items, err := r.StashDropCheck(ctx, []string{hash})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.StashDropRun(ctx, items); err != nil {
		t.Fatal(err)
	}
	if got := tr.Git("stash", "list"); got != "" {
		t.Errorf("list = %q", got)
	}
	if got := tr.Git("cat-file", "-t", hash+"^3"); got != "commit" {
		t.Errorf("untracked commit type = %q", got)
	}
}

func TestStashDropRunEntryDroppedByAnotherProcess(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 3)
	items, err := r.StashDropCheck(ctx, []string{hashes[0], hashes[2]})
	if err != nil {
		t.Fatal(err)
	}
	tr.Git("stash", "drop", "stash@{2}")
	before := refState(tr)
	done, _, err := r.StashDropRun(ctx, items)
	if !errors.Is(err, ErrStashChanged) || len(done) != 0 {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := refState(tr); got != before {
		t.Errorf("state changed:\n%s\n%s", before, got)
	}
}

func TestStashDropRunEntryPushedByAnotherProcess(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 3)
	items, err := r.StashDropCheck(ctx, []string{hashes[0], hashes[2]})
	if err != nil {
		t.Fatal(err)
	}
	tr.Write("s.txt", "pushed later\n")
	tr.Git("stash", "push", "-q")
	pushed := tr.Git("rev-parse", "stash@{0}")
	done, _, err := r.StashDropRun(ctx, items)
	if err != nil || len(done) != 2 || done[0].Name != "stash@{1}" || done[1].Name != "stash@{3}" {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := lines(tr.Git("stash", "list", "--format=%H")); !reflect.DeepEqual(got, []string{pushed, hashes[1]}) {
		t.Errorf("list = %v", got)
	}
}

func TestStashDropCheckRefusals(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 2)
	if _, err := r.StashDropCheck(ctx, []string{strings.Repeat("a", 40)}); !errors.Is(err, ErrStashChanged) {
		t.Errorf("unknown hash: %v", err)
	}
	if _, err := r.StashDropCheck(ctx, []string{hashes[0], hashes[0]}); !errors.Is(err, ErrDeleteDuplicate) {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := r.StashDropCheck(ctx, nil); !errors.Is(err, ErrNothingToDelete) {
		t.Errorf("empty: %v", err)
	}
	if _, _, err := r.StashDropRun(ctx, []DeleteItem{{Hash: strings.Repeat("a", 40)}}); !errors.Is(err, ErrStashChanged) {
		t.Errorf("run unknown hash: %v", err)
	}
	if got := len(lines(tr.Git("stash", "list"))); got != 2 {
		t.Errorf("entries = %d", got)
	}
}

func branchWant(t *testing.T, tr *testutil.Repo, names ...string) []RefAt {
	t.Helper()
	var want []RefAt
	for _, n := range names {
		want = append(want, RefAt{Ref: "refs/heads/" + n, Hash: tr.Git("rev-parse", "refs/heads/"+n)})
	}
	return want
}

func TestBranchDeleteOneAndThree(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("branch", "a")
	tr.Git("switch", "-q", "-c", "unmerged")
	commitFile(tr, "u.txt")
	tr.Git("switch", "-q", "main")
	tr.Git("branch", "feature/deep/x")
	tr.Git("config", "branch.a.remote", "origin")
	tr.Git("config", "branch.a.merge", "refs/heads/a")

	items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "a"))
	if err != nil || len(items) != 1 || items[0].Name != "a" || items[0].Short == "" || items[0].Subject != "seed" {
		t.Fatalf("check = %+v, %v", items, err)
	}
	done, out, err := r.BranchDeleteRun(ctx, items)
	if err != nil || len(done) != 1 || !strings.Contains(out, "a") {
		t.Fatalf("run = %+v, %q, %v", done, out, err)
	}
	if _, err := tr.GitErr("config", "--get", "branch.a.remote"); err == nil {
		t.Error("branch.a.remote still set")
	}

	tr.Git("branch", "c")
	items, err = r.BranchDeleteCheck(ctx, branchWant(t, tr, "unmerged", "feature/deep/x", "c"))
	if err != nil || !reflect.DeepEqual(itemNames(items), []string{"unmerged", "feature/deep/x", "c"}) {
		t.Fatalf("check = %+v, %v", items, err)
	}
	done, _, err = r.BranchDeleteRun(ctx, items)
	if err != nil || len(done) != 3 {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := tr.Git("for-each-ref", "--format=%(refname)", "refs/heads"); got != "refs/heads/main" {
		t.Errorf("branches = %q", got)
	}
}

func TestBranchDeleteRefusals(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("branch", "other")
	want := branchWant(t, tr, "main")
	_, err := r.BranchDeleteCheck(ctx, want)
	var cur *CurrentBranchError
	if !errors.As(err, &cur) || err.Error() != "main is the current branch. g9t does not delete it." {
		t.Errorf("current: %v", err)
	}
	if _, err := r.BranchDeleteCheck(ctx, nil); !errors.Is(err, ErrNothingToDelete) {
		t.Errorf("empty: %v", err)
	}
	for _, ref := range []string{"refs/remotes/origin/x", "refs/tags/x", "other", "refs/heads/", "refs/heads/a b"} {
		if _, err := r.BranchDeleteCheck(ctx, []RefAt{{Ref: ref, Hash: want[0].Hash}}); !errors.As(err, new(*BadRefError)) {
			t.Errorf("%q: %v", ref, err)
		}
	}
	if _, err := r.BranchDeleteCheck(ctx, append(branchWant(t, tr, "other"), branchWant(t, tr, "other")...)); !errors.Is(err, ErrDeleteDuplicate) {
		t.Errorf("duplicate: %v", err)
	}
}

func TestBranchDeleteUnbornCurrentBranch(t *testing.T) {
	ctx := context.Background()
	isolate(t)
	tr := testutil.NewRepo(t)
	r := open(t, tr.Dir)
	tr.Git("symbolic-ref", "HEAD", "refs/heads/fresh")
	_, err := r.BranchDeleteCheck(ctx, []RefAt{{Ref: "refs/heads/fresh", Hash: strings.Repeat("a", 40)}})
	if err == nil || err.Error() != "fresh is the current branch. g9t does not delete it." {
		t.Errorf("err = %v", err)
	}
}

func TestBranchDeleteWorktreeBranch(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("branch", "other")
	dir := filepath.Join(t.TempDir(), "wt")
	tr.Git("worktree", "add", "-q", dir, "other")
	_, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "other"))
	var wt *WorktreeBranchError
	if !errors.As(err, &wt) || err.Error() != "A worktree uses the branch other. g9t does not delete it." {
		t.Errorf("err = %v", err)
	}
	if _, _, err := r.BranchDeleteRun(ctx, []DeleteItem{{Ref: "refs/heads/other", Hash: tr.Git("rev-parse", "other")}}); !errors.As(err, &wt) {
		t.Errorf("run: %v", err)
	}
	if got := tr.Git("rev-parse", "--verify", "other"); got == "" {
		t.Error("branch is gone")
	}
}

func TestBranchDeleteMovedBeforeCheck(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("branch", "x")
	want := branchWant(t, tr, "x")
	tr.Git("switch", "-q", "-c", "tmp")
	commitFile(tr, "n.txt")
	tr.Git("branch", "-f", "x", "tmp")
	tr.Git("switch", "-q", "main")
	if _, err := r.BranchDeleteCheck(ctx, want); !errors.Is(err, ErrBranchesChanged) {
		t.Errorf("moved: %v", err)
	}
	if _, err := r.BranchDeleteCheck(ctx, []RefAt{{Ref: "refs/heads/nope", Hash: want[0].Hash}}); !errors.Is(err, ErrBranchesChanged) {
		t.Errorf("missing: %v", err)
	}
}

func TestBranchDeleteRunChangedAfterCheck(t *testing.T) {
	ctx := context.Background()
	for _, how := range []string{"moved", "deleted"} {
		t.Run(how, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Git("branch", "x")
			tr.Git("branch", "y")
			items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "x", "y"))
			if err != nil {
				t.Fatal(err)
			}
			if how == "moved" {
				tr.Git("switch", "-q", "-c", "tmp")
				commitFile(tr, "n.txt")
				tr.Git("branch", "-f", "y", "tmp")
				tr.Git("switch", "-q", "main")
			} else {
				tr.Git("branch", "-D", "y")
			}
			before := refState(tr)
			done, _, err := r.BranchDeleteRun(ctx, items)
			if !errors.Is(err, ErrBranchesChanged) || len(done) != 0 {
				t.Fatalf("run = %+v, %v", done, err)
			}
			if got := refState(tr); got != before {
				t.Errorf("state changed:\n%s\n%s", before, got)
			}
		})
	}
}

func TestRefDeleteNameThatStartsWithDash(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	head := tr.Git("rev-parse", "HEAD")
	tr.Git("update-ref", "refs/heads/-dash", head)
	tr.Git("update-ref", "refs/tags/-dash", head)
	if _, err := r.BranchDeleteCheck(ctx, []RefAt{{Ref: "refs/heads/-dash", Hash: head}}); !errors.As(err, new(*BadRefError)) {
		t.Errorf("branch: %v", err)
	}
	if _, err := r.TagDeleteCheck(ctx, []RefAt{{Ref: "refs/tags/-dash", Hash: head}}); !errors.As(err, new(*BadRefError)) {
		t.Errorf("tag: %v", err)
	}
	if _, _, err := r.BranchDeleteRun(ctx, []DeleteItem{{Ref: "refs/heads/-dash", Hash: head}}); !errors.As(err, new(*BadRefError)) {
		t.Errorf("run: %v", err)
	}
	if got := tr.Git("rev-parse", "refs/heads/-dash", "refs/tags/-dash"); got != head+"\n"+head {
		t.Errorf("refs = %q", got)
	}
}

func TestBranchDeleteGitRefusal(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("branch", "x")
	items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "x"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.GitDir(), "refs", "heads", "x.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	done, _, err := r.BranchDeleteRun(ctx, items)
	var ge *Error
	if !errors.As(err, &ge) || len(done) != 0 {
		t.Fatalf("run = %+v, %v", done, err)
	}
}

func tagWant(t *testing.T, tr *testutil.Repo, names ...string) []RefAt {
	t.Helper()
	var want []RefAt
	for _, n := range names {
		want = append(want, RefAt{Ref: "refs/tags/" + n, Hash: tr.Git("rev-parse", "refs/tags/"+n+"^{commit}")})
	}
	return want
}

func TestTagDeleteLightweightAndAnnotated(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("tag", "light")
	tr.Git("tag", "-a", "-m", "release notes", "ann")
	tr.Git("tag", "rel/1.0")
	items, err := r.TagDeleteCheck(ctx, tagWant(t, tr, "light", "ann", "rel/1.0"))
	if err != nil || len(items) != 3 {
		t.Fatalf("check = %+v, %v", items, err)
	}
	commit := tr.Git("rev-parse", "HEAD")
	if it := items[0]; it.Annotated || it.Hash != commit || it.Short == "" || it.Subject != "seed" {
		t.Errorf("light = %+v", it)
	}
	if it := items[1]; !it.Annotated || it.Hash != tr.Git("rev-parse", "refs/tags/ann") || it.Hash == commit || it.Subject != "release notes" {
		t.Errorf("annotated = %+v", it)
	}
	done, out, err := r.TagDeleteRun(ctx, items)
	if err != nil || len(done) != 3 {
		t.Fatalf("run = %+v, %q, %v", done, out, err)
	}
	if got := tr.Git("tag", "--list"); got != "" {
		t.Errorf("tags = %q", got)
	}
}

func TestTagDeleteChanged(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("tag", "a")
	tr.Git("tag", "b")
	want := tagWant(t, tr, "a", "b")
	items, err := r.TagDeleteCheck(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	commitFile(tr, "n.txt")
	tr.Git("tag", "-f", "b")
	before := refState(tr)
	if done, _, err := r.TagDeleteRun(ctx, items); !errors.Is(err, ErrTagsChanged) || len(done) != 0 {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := refState(tr); got != before {
		t.Errorf("state changed:\n%s\n%s", before, got)
	}
	if _, err := r.TagDeleteCheck(ctx, want); !errors.Is(err, ErrTagsChanged) {
		t.Errorf("check after move: %v", err)
	}
	if _, err := r.TagDeleteCheck(ctx, []RefAt{{Ref: "refs/tags/nope", Hash: want[0].Hash}}); !errors.Is(err, ErrTagsChanged) {
		t.Errorf("missing: %v", err)
	}
	if _, err := r.TagDeleteCheck(ctx, []RefAt{{Ref: "refs/heads/main", Hash: want[0].Hash}}); !errors.As(err, new(*BadRefError)) {
		t.Errorf("prefix: %v", err)
	}
}

func TestTagDeleteRunAnnotatedRetagged(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("tag", "-a", "-m", "one", "v")
	items, err := r.TagDeleteCheck(ctx, tagWant(t, tr, "v"))
	if err != nil {
		t.Fatal(err)
	}
	tr.Git("tag", "-f", "-a", "-m", "two", "v")
	if _, _, err := r.TagDeleteRun(ctx, items); !errors.Is(err, ErrTagsChanged) {
		t.Fatalf("err = %v", err)
	}
	if got := tr.Git("tag", "--list"); got != "v" {
		t.Errorf("tags = %q", got)
	}
}

func TestOnlyReachableOwnCommits(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "own")
	commitFile(tr, "1")
	commitFile(tr, "2")
	commitFile(tr, "3")
	tr.Git("switch", "-q", "main")
	tr.Git("branch", "merged")
	got, err := r.OnlyReachable(ctx, []string{"refs/heads/own", "refs/heads/merged"})
	if err != nil || !reflect.DeepEqual(got, map[string]int{"refs/heads/own": 3, "refs/heads/merged": 0}) {
		t.Errorf("got = %v, %v", got, err)
	}
}

func TestOnlyReachableSharedBetweenRequestedRefs(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "base")
	commitFile(tr, "1")
	commitFile(tr, "2")
	tr.Git("switch", "-q", "-c", "a")
	commitFile(tr, "a1")
	tr.Git("switch", "-q", "base")
	tr.Git("switch", "-q", "-c", "b")
	commitFile(tr, "b1")
	commitFile(tr, "b2")
	tr.Git("switch", "-q", "main")
	tr.Git("branch", "-D", "base")
	both := []string{"refs/heads/a", "refs/heads/b"}
	got, err := r.OnlyReachable(ctx, both)
	if err != nil || !reflect.DeepEqual(got, map[string]int{"refs/heads/a": 3, "refs/heads/b": 4}) {
		t.Errorf("got = %v, %v", got, err)
	}
	got, err = r.OnlyReachable(ctx, []string{"refs/heads/a"})
	if err != nil || got["refs/heads/a"] != 1 {
		t.Errorf("a alone = %v, %v", got, err)
	}
}

func TestOnlyReachableRemoteAndLocal(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "topic")
	commitFile(tr, "1")
	commitFile(tr, "2")
	tr.Git("update-ref", "refs/remotes/origin/topic", "topic")
	tr.Git("switch", "-q", "main")
	local, remote := "refs/heads/topic", "refs/remotes/origin/topic"
	got, err := r.OnlyReachable(ctx, []string{local, remote})
	if err != nil || !reflect.DeepEqual(got, map[string]int{local: 2, remote: 2}) {
		t.Errorf("both = %v, %v", got, err)
	}
	got, err = r.OnlyReachable(ctx, []string{local})
	if err != nil || got[local] != 0 {
		t.Errorf("local only = %v, %v", got, err)
	}
}

func TestOnlyReachableAnnotatedTag(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "topic")
	commitFile(tr, "1")
	tr.Git("tag", "-a", "-m", "m", "v1")
	tr.Git("switch", "-q", "main")
	tr.Git("branch", "-D", "topic")
	got, err := r.OnlyReachable(ctx, []string{"refs/tags/v1"})
	if err != nil || got["refs/tags/v1"] != 1 {
		t.Errorf("got = %v, %v", got, err)
	}
}

func TestOnlyReachableDetachedHeadKeepsCommits(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "topic")
	commitFile(tr, "1")
	commitFile(tr, "2")
	tr.Git("checkout", "-q", "--detach", "topic~1")
	got, err := r.OnlyReachable(ctx, []string{"refs/heads/topic"})
	if err != nil || got["refs/heads/topic"] != 1 {
		t.Errorf("got = %v, %v", got, err)
	}
}

func TestOnlyReachableSymbolicRemoteHead(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "topic")
	commitFile(tr, "1")
	tr.Git("switch", "-q", "main")
	tr.Git("update-ref", "refs/remotes/origin/topic", "topic")
	tr.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/topic")
	tr.Git("update-ref", "refs/heads/keep", "topic")
	tr.Git("branch", "-D", "topic")
	got, err := r.OnlyReachable(ctx, []string{"refs/remotes/origin/topic", "refs/heads/keep"})
	if err != nil || got["refs/remotes/origin/topic"] != 1 {
		t.Errorf("symref to the request: %v, %v", got, err)
	}
	got, err = r.OnlyReachable(ctx, []string{"refs/heads/keep"})
	if err != nil || got["refs/heads/keep"] != 0 {
		t.Errorf("symref outside the request: %v, %v", got, err)
	}
}

func TestOnlyReachableOtherNamespacesCount(t *testing.T) {
	ctx := context.Background()
	for _, ref := range []string{"refs/g9t/pr/origin/1", "refs/stash", "refs/notes/x"} {
		t.Run(ref, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Git("switch", "-q", "-c", "topic")
			commitFile(tr, "1")
			commitFile(tr, "2")
			tr.Git("update-ref", ref, "topic~1")
			tr.Git("switch", "-q", "main")
			got, err := r.OnlyReachable(ctx, []string{"refs/heads/topic"})
			if err != nil || got["refs/heads/topic"] != 1 {
				t.Errorf("got = %v, %v", got, err)
			}
		})
	}
}

func TestOnlyReachableRefusals(t *testing.T) {
	ctx := context.Background()
	_, r := newWriteRepo(t)
	if _, err := r.OnlyReachable(ctx, nil); !errors.Is(err, ErrNothingToDelete) {
		t.Errorf("empty: %v", err)
	}
	if _, err := r.OnlyReachable(ctx, []string{"refs/heads/nope"}); !errors.As(err, new(*RefNotFoundError)) {
		t.Errorf("missing: %v", err)
	}
}

// hookMovesOnDelete installs a reference-transaction hook. When the ref watched is deleted, the hook runs script one time.
func hookMovesOnDelete(t *testing.T, tr *testutil.Repo, watched, script string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "ran")
	writeGitHook(t, filepath.Join(tr.Dir, ".git"), "reference-transaction", `[ "$1" = committed ] || exit 0
[ -e "`+marker+`" ] && exit 0
case "$(cat)" in *" `+watched+`") ;; *) exit 0 ;; esac
touch "`+marker+`"
`+script)
}

func TestOnlyReachableGraft(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "topic")
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"} {
		commitFile(tr, "t"+n)
	}
	tr.Git("switch", "-q", "main")
	tr.Git("replace", "--graft", "topic~5", "main")
	got, err := r.OnlyReachable(ctx, []string{"refs/heads/topic"})
	if err != nil || got["refs/heads/topic"] != 10 {
		t.Errorf("got = %v, %v, want 10", got, err)
	}
}

func TestOnlyReachableNestedSymref(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "topic")
	commitFile(tr, "a")
	commitFile(tr, "b")
	tr.Git("switch", "-q", "main")
	tr.Git("symbolic-ref", "refs/y", "refs/heads/topic")
	tr.Git("symbolic-ref", "refs/x", "refs/y")
	got, err := r.OnlyReachable(ctx, []string{"refs/heads/topic"})
	if err != nil || got["refs/heads/topic"] != 2 {
		t.Errorf("got = %v, %v, want 2", got, err)
	}
}

func TestOnlyReachableBrokenRef(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("switch", "-q", "-c", "own")
	commitFile(tr, "1")
	commitFile(tr, "2")
	tr.Git("switch", "-q", "main")
	broken := filepath.Join(tr.Dir, ".git", "refs", "remotes", "origin", "broken")
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte(strings.Repeat("1234567890", 4)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := r.OnlyReachable(ctx, []string{"refs/heads/own"})
	if err != nil || got["refs/heads/own"] != 2 {
		t.Errorf("got = %v, %v, want 2", got, err)
	}
}

func TestBranchDeleteRunSecondBranchMovedBetweenDeletes(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("branch", "a")
	tr.Git("branch", "b")
	items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	tr.Git("switch", "-q", "-c", "tmp")
	moved := commitFile(tr, "n.txt")
	tr.Git("switch", "-q", "main")
	hookMovesOnDelete(t, tr, "refs/heads/a", "git update-ref refs/heads/b "+moved)
	done, _, err := r.BranchDeleteRun(ctx, items)
	if !errors.Is(err, ErrBranchesChanged) || len(done) != 1 || done[0].Name != "a" {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := tr.Git("branch", "--list", "a", "b"); strings.TrimSpace(got) != "b" {
		t.Errorf("branches = %q", got)
	}
	if got := tr.Git("rev-parse", "b"); got != moved {
		t.Errorf("b = %s, want %s", got, moved)
	}
}

func TestBranchDeleteRunSecondBranchDeletedBetweenDeletes(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("branch", "a")
	tr.Git("branch", "b")
	tr.Git("branch", "c")
	items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	hookMovesOnDelete(t, tr, "refs/heads/a", "git update-ref -d refs/heads/b")
	done, _, err := r.BranchDeleteRun(ctx, items)
	if !errors.Is(err, ErrBranchesChanged) || len(done) != 1 || done[0].Name != "a" {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := strings.Fields(tr.Git("branch", "--list", "a", "b", "c")); !reflect.DeepEqual(got, []string{"c"}) {
		t.Errorf("branches = %v", got)
	}
}

func TestTagDeleteRunSecondTagMovedBetweenDeletes(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("tag", "a")
	tr.Git("tag", "b")
	items, err := r.TagDeleteCheck(ctx, tagWant(t, tr, "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	tr.Git("switch", "-q", "-c", "tmp")
	moved := commitFile(tr, "n.txt")
	tr.Git("switch", "-q", "main")
	hookMovesOnDelete(t, tr, "refs/tags/a", "git update-ref refs/tags/b "+moved)
	done, _, err := r.TagDeleteRun(ctx, items)
	if !errors.Is(err, ErrTagsChanged) || len(done) != 1 || done[0].Name != "a" {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := tr.Git("tag", "--list"); got != "b" {
		t.Errorf("tags = %q", got)
	}
	if got := tr.Git("rev-parse", "b"); got != moved {
		t.Errorf("b = %s, want %s", got, moved)
	}
}

func TestTagDeleteRunTagMovedAfterLastCheck(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Git("tag", "v")
	items, err := r.TagDeleteCheck(ctx, tagWant(t, tr, "v"))
	if err != nil {
		t.Fatal(err)
	}
	tr.Git("switch", "-q", "-c", "tmp")
	moved := commitFile(tr, "n.txt")
	tr.Git("switch", "-q", "main")
	inner := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		res, err := inner(ctx, dir, args)
		if slices.Contains(args, "refs/tags/v") && slices.Contains(args, "rev-parse") {
			tr.Git("update-ref", "refs/tags/v", moved)
		}
		return res, err
	}
	done, _, err := r.TagDeleteRun(ctx, items)
	if !errors.Is(err, ErrTagsChanged) || len(done) != 0 {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if got := tr.Git("rev-parse", "v"); got != moved {
		t.Errorf("v = %s, want %s", got, moved)
	}
}

func TestStashDropRunSecondEntryChangedBetweenDrops(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 3)
	items, err := r.StashDropCheck(ctx, []string{hashes[0], hashes[2]})
	if err != nil {
		t.Fatal(err)
	}
	inner := r.exec
	reads := 0
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		if slices.Contains(args, "rev-parse") && slices.Contains(args, "stash@{0}") {
			reads++
			tr.Git("stash", "drop", "-q", "stash@{0}")
		}
		return inner(ctx, dir, args)
	}
	done, _, err := r.StashDropRun(ctx, items)
	if !errors.Is(err, ErrStashChanged) || len(done) != 1 || done[0].Hash != hashes[2] {
		t.Fatalf("run = %+v, %v", done, err)
	}
	if reads != 1 {
		t.Errorf("reads = %d", reads)
	}
	if got := lines(tr.Git("stash", "list", "--format=%H")); !reflect.DeepEqual(got, []string{hashes[1]}) {
		t.Errorf("list = %v", got)
	}
}

func TestStashDropRefusesSameCommitTwoTimes(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 2)
	tr.Git("stash", "store", "-m", "again", hashes[1])
	if got := lines(tr.Git("stash", "list", "--format=%H")); !reflect.DeepEqual(got, []string{hashes[1], hashes[0], hashes[1]}) {
		t.Fatalf("list = %v", got)
	}
	before := refState(tr)
	if _, err := r.StashDropCheck(ctx, []string{hashes[1]}); !errors.Is(err, ErrStashChanged) {
		t.Errorf("check = %v", err)
	}
	items := []DeleteItem{{Ref: "stash@{0}", Name: "stash@{0}", Hash: hashes[1]}}
	if done, _, err := r.StashDropRun(ctx, items); !errors.Is(err, ErrStashChanged) || len(done) != 0 {
		t.Errorf("run = %+v, %v", done, err)
	}
	if got := refState(tr); got != before {
		t.Errorf("state changed:\n%s\n%s", before, got)
	}
}

func TestBranchDeleteNamedAtAndHEAD(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"@", "HEAD"} {
		t.Run(name, func(t *testing.T) {
			tr, r := newWriteRepo(t)
			tr.Git("branch", "keep")
			tr.Git("update-ref", "refs/heads/"+name, "main")
			before := tr.Git("for-each-ref", "--format=%(refname)", "refs/heads")
			items, err := r.BranchDeleteCheck(ctx, []RefAt{{Ref: "refs/heads/" + name, Hash: tr.Git("rev-parse", "main")}})
			if err != nil {
				t.Fatal(err)
			}
			done, out, err := r.BranchDeleteRun(ctx, items)
			if err != nil || len(done) != 1 {
				t.Fatalf("run = %+v, %v: %s", done, err, out)
			}
			var want []string
			for _, ref := range lines(before) {
				if ref != "refs/heads/"+name {
					want = append(want, ref)
				}
			}
			if got := lines(tr.Git("for-each-ref", "--format=%(refname)", "refs/heads")); !reflect.DeepEqual(got, want) {
				t.Errorf("refs = %v, want %v", got, want)
			}
		})
	}
}

func TestTagDeleteCheckGivesTheShortHashOfTheTagObject(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	commitFile(tr, "a.txt")
	tr.Git("tag", "light")
	tr.Git("tag", "-a", "heavy", "-m", "heavy")
	items, err := r.TagDeleteCheck(ctx, []RefAt{
		{Ref: "refs/tags/light", Hash: tr.Git("rev-parse", "light")},
		{Ref: "refs/tags/heavy", Hash: tr.Git("rev-parse", "heavy^{commit}")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := tr.Git("rev-parse", "--short", "light"); items[0].ObjectShort != want || items[0].Short != want {
		t.Errorf("light = %+v, want short %q", items[0], want)
	}
	object, commit := tr.Git("rev-parse", "--short", "heavy"), tr.Git("rev-parse", "--short", "heavy^{commit}")
	if items[1].ObjectShort != object || items[1].Short != commit || object == commit {
		t.Errorf("heavy = %+v, want object %q and commit %q", items[1], object, commit)
	}
}

// blockingHook installs a hook that signals through the first path that it started and then blocks on the second path.
func blockingHook(t *testing.T, gitDir, name, guard string) (sig string) {
	t.Helper()
	dir := t.TempDir()
	sig, hold := filepath.Join(dir, "sig"), filepath.Join(dir, "hold")
	for _, p := range []string{sig, hold} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeGitHook(t, gitDir, name, guard+`
cat >/dev/null
echo go > "`+sig+`"
read x < "`+hold+`"`)
	return sig
}

// stopAfterCommit makes git block after the change of a ref is complete.
func stopAfterCommit(t *testing.T, gitDir string) string {
	t.Helper()
	return blockingHook(t, gitDir, "reference-transaction", `[ "$1" = committed ] || exit 0`)
}

type runResult struct {
	done []DeleteItem
	err  error
}

// runStopped runs fn, waits for the hook signal, cancels the context and returns the result of fn.
func runStopped(t *testing.T, sig string, cancel context.CancelFunc, fn func() runResult) runResult {
	t.Helper()
	ch := make(chan runResult, 1)
	go func() { ch <- fn() }()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	cancel()
	return <-ch
}

func TestBranchDeleteRunStopAfterGitDeletedTheBranch(t *testing.T) {
	tr, r := newWriteRepo(t)
	commitFile(tr, "a")
	tr.Git("branch", "b")
	ctx, cancel := context.WithCancel(context.Background())
	items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "b"))
	if err != nil {
		t.Fatal(err)
	}
	sig := stopAfterCommit(t, filepath.Join(tr.Dir, ".git"))
	got := runStopped(t, sig, cancel, func() runResult {
		d, _, e := r.BranchDeleteRun(ctx, items)
		return runResult{d, e}
	})
	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("err = %v", got.err)
	}
	if !reflect.DeepEqual(itemNames(got.done), []string{"b"}) {
		t.Errorf("done = %v", itemNames(got.done))
	}
	if refs := tr.Git("for-each-ref", "--format=%(refname)", "refs/heads/b"); refs != "" {
		t.Errorf("the branch b exists: %q", refs)
	}
}

func TestBranchDeleteRunStopWithABrokenRefAtTheRereadDoesNotListTheBranch(t *testing.T) {
	tr, r := newWriteRepo(t)
	commitFile(tr, "a")
	tr.Git("branch", "b")
	ctx, cancel := context.WithCancel(context.Background())
	items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "b"))
	if err != nil {
		t.Fatal(err)
	}
	sig := stopAfterCommit(t, filepath.Join(tr.Dir, ".git"))
	var stopped atomic.Bool
	inner := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		if stopped.Load() && slices.Contains(args, "rev-parse") {
			broken := filepath.Join(tr.Dir, ".git", "refs", "heads", "b")
			if err := os.WriteFile(broken, []byte("garbage\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
		return inner(ctx, dir, args)
	}
	ch := make(chan runResult, 1)
	go func() {
		d, _, e := r.BranchDeleteRun(ctx, items)
		ch <- runResult{d, e}
	}()
	if _, err := os.ReadFile(sig); err != nil {
		t.Fatal(err)
	}
	stopped.Store(true)
	cancel()
	got := <-ch
	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("err = %v", got.err)
	}
	if len(got.done) != 0 {
		t.Errorf("done = %v, but the read of the ref gave no proof", itemNames(got.done))
	}
}

func TestBranchDeleteRunStopBeforeGitDeletedTheBranch(t *testing.T) {
	tr, r := newWriteRepo(t)
	commitFile(tr, "a")
	tr.Git("branch", "b")
	ctx, cancel := context.WithCancel(context.Background())
	items, err := r.BranchDeleteCheck(ctx, branchWant(t, tr, "b"))
	if err != nil {
		t.Fatal(err)
	}
	sig := blockingHook(t, filepath.Join(tr.Dir, ".git"), "reference-transaction", `[ "$1" = prepared ] || exit 0`)
	got := runStopped(t, sig, cancel, func() runResult {
		d, _, e := r.BranchDeleteRun(ctx, items)
		return runResult{d, e}
	})
	if len(got.done) != 0 || !errors.Is(got.err, context.Canceled) {
		t.Errorf("run = %v, %v", itemNames(got.done), got.err)
	}
	if tr.Git("for-each-ref", "refs/heads/b") == "" {
		t.Error("the branch b is gone")
	}
}

func TestTagDeleteRunStopAfterGitDeletedTheTag(t *testing.T) {
	tr, r := newWriteRepo(t)
	commitFile(tr, "a")
	tr.Git("tag", "v")
	ctx, cancel := context.WithCancel(context.Background())
	items, err := r.TagDeleteCheck(ctx, tagWant(t, tr, "v"))
	if err != nil {
		t.Fatal(err)
	}
	sig := stopAfterCommit(t, filepath.Join(tr.Dir, ".git"))
	got := runStopped(t, sig, cancel, func() runResult {
		d, _, e := r.TagDeleteRun(ctx, items)
		return runResult{d, e}
	})
	if !errors.Is(got.err, context.Canceled) || !reflect.DeepEqual(itemNames(got.done), []string{"v"}) {
		t.Errorf("run = %v, %v", itemNames(got.done), got.err)
	}
	if refs := tr.Git("for-each-ref", "refs/tags"); refs != "" {
		t.Errorf("tags: %q", refs)
	}
}

func TestStashDropRunStopAfterGitDroppedTheLastEntry(t *testing.T) {
	tr, r := newWriteRepo(t)
	tr.Write("s.txt", "base\n")
	tr.Commit("base")
	hashes := stashEntries(t, tr, 2)
	ctx, cancel := context.WithCancel(context.Background())
	items, err := r.StashDropCheck(ctx, hashes)
	if err != nil {
		t.Fatal(err)
	}
	sig := stopAfterCommit(t, filepath.Join(tr.Dir, ".git"))
	got := runStopped(t, sig, cancel, func() runResult {
		d, _, e := r.StashDropRun(ctx, items)
		return runResult{d, e}
	})
	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("err = %v", got.err)
	}
	if len(got.done) != 2 || got.done[0].Hash != hashes[0] || got.done[0].Name != "stash@{0}" || got.done[1].Hash != hashes[1] || got.done[1].Name != "stash@{1}" {
		t.Errorf("done = %+v", got.done)
	}
	if list := lines(tr.Git("stash", "list", "--format=%H")); len(list) != 0 {
		t.Errorf("list = %v", list)
	}
}

func TestReachesAskedTakesLinearTime(t *testing.T) {
	const n = 200000
	symrefs := make(map[string]string, n)
	for i := range n {
		symrefs["refs/pull/"+strconv.Itoa(i)+"/head"] = ""
	}
	asked := map[string]bool{"refs/heads/main": true}
	start := time.Now()
	for ref := range symrefs {
		if reachesAsked(asked, symrefs, symrefs[ref]) {
			t.Fatal("a ref that is not a symbolic ref reaches an asked ref")
		}
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the check took %v", d)
	}
}

func TestReachesAskedStopsAtACycle(t *testing.T) {
	symrefs := map[string]string{"refs/a": "refs/b", "refs/b": "refs/a", "refs/c": "refs/heads/x"}
	asked := map[string]bool{"refs/heads/x": true}
	if reachesAsked(asked, symrefs, "refs/a") {
		t.Error("a cycle reaches an asked ref")
	}
	if !reachesAsked(asked, symrefs, "refs/c") {
		t.Error("a chain to an asked ref does not reach it")
	}
}

func TestOnlyReachableWithManyRefs(t *testing.T) {
	ctx := context.Background()
	tr, r := newWriteRepo(t)
	head := commitFile(tr, "a")
	tr.Git("branch", "own")
	tr.Git("switch", "-q", "own")
	commitFile(tr, "b")
	tr.Git("switch", "-q", "main")
	var b strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&b, "create refs/pull/%d/head %s\n", i, head)
	}
	cmd := exec.Command("git", "update-ref", "--stdin")
	cmd.Dir = tr.Dir
	cmd.Stdin = strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	got, err := r.OnlyReachable(ctx, []string{"refs/heads/own"})
	if err != nil || got["refs/heads/own"] != 1 {
		t.Errorf("got = %v, %v, want 1", got, err)
	}
}

func TestRefGoneAcceptsOnlyAMissingRef(t *testing.T) {
	tr, r := newWriteRepo(t)
	commitFile(tr, "a")
	tr.Git("branch", "here")
	if err := os.WriteFile(filepath.Join(tr.Dir, ".git", "refs", "heads", "broken"), []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ref  string
		want bool
	}{
		{"refs/heads/missing", true},
		{"refs/heads/x/y/z", true},
		{"refs/heads/here", false},
		{"refs/heads/broken", false},
	} {
		gone, err := r.refGone(bg, c.ref)
		if err != nil || gone != c.want {
			t.Errorf("refGone(%q) = %v, %v; want %v", c.ref, gone, err, c.want)
		}
	}
}

func TestRefGoneIsNotKnownWhenGitFails(t *testing.T) {
	_, r := newWriteRepo(t)
	r.root = t.TempDir()
	if gone, _ := r.refGone(bg, "refs/heads/x"); gone {
		t.Error("refGone is true outside a repository")
	}
}
