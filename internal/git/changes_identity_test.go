package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// wholeIndexIdentities is the reference: it reads the whole index, as the first version of identities did.
func wholeIndexIdentities(t *testing.T, r *Repo, entries []ChangeEntry) map[string]string {
	t.Helper()
	out, err := r.run(context.Background(), "ls-files", "-s", "-z")
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[string]bool{}
	for _, e := range entries {
		for _, p := range e.Paths() {
			wanted[strings.TrimSuffix(p, "/")] = true
		}
	}
	records := map[string][]string{}
	for _, rec := range strings.Split(string(out), "\x00") {
		_, name, ok := strings.Cut(rec, "\t")
		for ; ok && name != "." && name != "/"; name = path.Dir(name) {
			if wanted[name] {
				records[name] = append(records[name], rec)
			}
		}
	}
	ids := map[string]string{}
	for _, e := range entries {
		h := sha256.New()
		for _, p := range e.Paths() {
			p = strings.TrimSuffix(p, "/")
			fmt.Fprintf(h, "\x00%s\x00%s%s", p, strings.Join(records[p], "\x00"), r.statLine(p))
		}
		ids[e.Path] = hex.EncodeToString(h.Sum(nil))
	}
	return ids
}

// identityRepo has a rename with an edit, a deleted file, a file that a directory replaced, a retargeted symlink, an untracked directory and a conflict.
func identityRepo(t *testing.T) (*testutil.Repo, *Repo) {
	t.Helper()
	isolate(t)
	tr := testutil.NewRepo(t)
	tr.Write("old.txt", "one one one\ntwo two two\nthree three\nfour four\nfive five\n")
	tr.Write("f.txt", "f\n")
	tr.Write("gone.txt", "g\n")
	tr.Write("dirfile", "x\n")
	tr.Write("c.txt", "base\n")
	if err := os.Symlink("f.txt", filepath.Join(tr.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	tr.Git("add", ".")
	tr.Commit("base")
	tr.Git("checkout", "-q", "-b", "side")
	tr.Write("c.txt", "side\n")
	tr.Git("commit", "-q", "-am", "side")
	tr.Git("checkout", "-q", "-")
	tr.Write("c.txt", "main\n")
	tr.Git("commit", "-q", "-am", "main")
	tr.GitErr("merge", "-q", "side")
	tr.Git("mv", "old.txt", "new.txt")
	tr.Write("new.txt", "one one one\ntwo two two\nthree three\nfour four\nfive five\nsix\n")
	tr.Write("f.txt", "f2\n")
	tr.Remove("gone.txt")
	tr.Remove("dirfile")
	tr.Write("dirfile/inner.txt", "i\n")
	tr.Remove("link")
	if err := os.Symlink("c.txt", filepath.Join(tr.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	tr.Write("ud/deep/a.txt", "a\n")
	nested := filepath.Join(tr.Dir, "nest")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	init := exec.Command("git", "init", "-q")
	init.Dir = nested
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return tr, open(t, tr.Dir)
}

func TestChangesIdentityMatchesTheWholeIndexRead(t *testing.T) {
	tr, r := identityRepo(t)
	check := func(step string) {
		t.Helper()
		c := readChanges(t, r)
		want := wholeIndexIdentities(t, r, c.Entries)
		for _, e := range c.Entries {
			if got := c.Identity(e.Path); got == "" || got != want[e.Path] {
				t.Errorf("%s: identity of %q is %q, want the digest of the whole index read", step, e.Path, got)
			}
		}
	}
	check("start")
	c := readChanges(t, r)
	for _, p := range []string{"new.txt", "gone.txt", "dirfile", "link", "nest/", "c.txt"} {
		if _, ok := c.Entry(p); !ok {
			t.Fatalf("no entry %q in %+v", p, c.Entries)
		}
	}
	tr.Git("add", "f.txt", "link")
	check("after add")
	tr.Git("rm", "-q", "--cached", "gone.txt")
	check("after rm")
}

func TestChangesIdentityOfAConflictHoldsItsThreeStages(t *testing.T) {
	tr, r := identityRepo(t)
	first := readChanges(t, r)
	blob := strings.TrimSpace(tr.Git("hash-object", "-w", "f.txt"))
	tr.Git("update-index", "--cacheinfo", "100644,"+blob+",c.txt")
	second := readChanges(t, r)
	if _, ok := second.Entry("c.txt"); !ok {
		t.Fatalf("entries %+v", second.Entries)
	}
	if first.Identity("c.txt") == second.Identity("c.txt") {
		t.Error("a change of the stages of the conflict keeps the identity")
	}
}

func TestChangesIdentityReadsOnlyThePathsOfTheEntries(t *testing.T) {
	_, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {
		tr.Write("a.txt", "a\n")
		tr.Write("sub/b.txt", "b\n")
		tr.Write("keep.txt", "k\n")
		tr.Commit("files")
		tr.Write("a.txt", "A\n")
		tr.Write("sub/b.txt", "B\n")
		tr.Write("ud/u.txt", "u\n")
	})
	var calls [][]string
	orig := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		if i := indexIn(args, "ls-files"); i >= 0 && indexIn(args, "-s") > i {
			calls = append(calls, args[indexIn(args, "--")+1:])
		}
		return orig(ctx, dir, args)
	}
	readChanges(t, r)
	want := []string{"a.txt", "sub/b.txt", "ud/u.txt"}
	if len(calls) != 1 || fmt.Sprint(calls[0]) != fmt.Sprint(want) {
		t.Errorf("identity reads %v, want one read of %v", calls, want)
	}
}

func indexIn(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

func TestIdentitiesReadNothingWithNoEntry(t *testing.T) {
	_, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {})
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		t.Errorf("git ran: %v", args)
		return execResult{}, nil
	}
	if ids, err := r.identities(context.Background(), nil); err != nil || len(ids) != 0 {
		t.Errorf("identities %v, error %v", ids, err)
	}
}

func TestIdentitiesReadThePathsInChunks(t *testing.T) {
	_, r := openChangeRepo(t, func(t *testing.T, tr *testutil.Repo) {})
	var sizes []int
	orig := r.exec
	r.exec = func(ctx context.Context, dir string, args []string) (execResult, error) {
		sizes = append(sizes, len(args)-indexIn(args, "--")-1)
		return orig(ctx, dir, args)
	}
	n := 2*identityChunk + 7
	entries := make([]ChangeEntry, n)
	for i := range entries {
		entries[i] = ChangeEntry{Path: fmt.Sprintf("d/f%05d.txt", i)}
	}
	ids, err := r.identities(context.Background(), entries)
	if err != nil || len(ids) != n {
		t.Fatalf("%d identities, error %v", len(ids), err)
	}
	if fmt.Sprint(sizes) != fmt.Sprint([]int{identityChunk, identityChunk, 7}) {
		t.Errorf("chunk sizes %v", sizes)
	}
}
