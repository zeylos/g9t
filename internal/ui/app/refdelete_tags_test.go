package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// tagRepo has the lightweight tag v1, the annotated tag v2, and the tags lone and lone2 on commits that no branch has.
func tagRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "one\n")
	r.Commit("first")
	r.Git("tag", "v1")
	r.Write("b.txt", "two\n")
	r.Commit("second")
	r.Git("tag", "-a", "v2", "-m", "release two")
	r.Git("checkout", "-q", "-b", "tmp")
	commitsOn(r, "orphan", 2)
	r.Git("tag", "lone")
	commitsOn(r, "more", 1)
	r.Git("tag", "lone2")
	r.Git("checkout", "-q", "main")
	r.Git("branch", "-D", "tmp")
	return r
}

func tagNames(r *testutil.Repo) string {
	return strings.ReplaceAll(r.Git("tag", "--list"), "\n", " ")
}

func tagTable(t *testing.T, r *testutil.Repo, name string) *harness {
	t.Helper()
	return tableAt(t, r, "tags", 120, "refs/tags/"+name)
}

func TestTagDeleteLightweight(t *testing.T) {
	t.Parallel()
	r := tagRepo(t)
	short := shortOf(r, "v1")
	h := tagTable(t, r, "v1")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the tag?", []string{"v1 " + short, localOnly}, "Cancel", "Delete")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted the tag v1 (was " + short + ")")
	if got := tagNames(r); got != "lone lone2 v2" {
		t.Errorf("tags: %s", got)
	}
}

func TestTagDeleteAnnotatedShowsTheTagObject(t *testing.T) {
	t.Parallel()
	r := tagRepo(t)
	commit := shortOf(r, "v2^{commit}")
	object := shortOf(r, "v2")
	if commit == object {
		t.Fatal("the tag object and the commit have the same short hash")
	}
	h := tagTable(t, r, "v2")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the tag?", []string{"v2 " + commit, localOnly}, "Cancel", "Delete")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted the tag v2 (was " + object + ")")
	if got := tagNames(r); got != "lone lone2 v1" {
		t.Errorf("tags: %s", got)
	}
}

func TestTagDeleteWithCountShowsBothTailLines(t *testing.T) {
	t.Parallel()
	r := tagRepo(t)
	h := tagTable(t, r, "lone2")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the tag?", []string{"lone2 " + shortOf(r, "lone2") + " 1 commit only here", onlyHere, localOnly}, "Cancel", "Delete")
}

func TestTagDeleteOfAnAncestorTagHasNoCount(t *testing.T) {
	t.Parallel()
	r := tagRepo(t)
	h := tagTable(t, r, "lone")
	h.keys("<C-x>")
	h.wantDialogLines("Delete the tag?", []string{"lone " + shortOf(r, "lone"), localOnly}, "Cancel", "Delete")
}

func TestTagDeleteSelectionOfThree(t *testing.T) {
	t.Parallel()
	r := tagRepo(t)
	h := tagTable(t, r, "lone2")
	h.keys("V", "j", "j")
	h.keys("<C-x>")
	h.wantDialogLines("Delete 3 tags?", []string{
		"lone2 " + shortOf(r, "lone2") + " 3 commits only here",
		"lone " + shortOf(r, "lone") + " 2 commits only here",
		"v2 " + shortOf(r, "v2^{commit}"),
		onlyHere, localOnly,
	}, "Cancel", "Delete")
	loneHash := rev(r, "lone")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Deleted 3 tags")
	if got := tagNames(r); got != "v1" {
		t.Errorf("tags: %s", got)
	}
	if h.top().name() != "output" {
		t.Fatalf("the top view is %s, want the output view", h.top().name())
	}
	h.has("lone "+loneHash, "To get a tag back: git tag <name> <hash>")
}

func TestTagDeleteCancel(t *testing.T) {
	t.Parallel()
	for _, k := range [][]string{{"n"}, {"<Esc>"}, {"<CR>"}} {
		t.Run(strings.Join(k, " "), func(t *testing.T) {
			t.Parallel()
			r := tagRepo(t)
			h := tagTable(t, r, "v1")
			h.keys("<C-x>")
			h.keys(k...)
			h.wantIdle()
			if got := tagNames(r); got != "lone lone2 v1 v2" {
				t.Errorf("tags: %s", got)
			}
		})
	}
}

func TestTagDeleteActionButtonWithEnter(t *testing.T) {
	t.Parallel()
	r := tagRepo(t)
	h := tagTable(t, r, "v1")
	h.keys("<C-x>", "<Tab>", "<CR>")
	h.finishOps()
	if got := tagNames(r); got != "lone lone2 v2" {
		t.Errorf("tags: %s", got)
	}
}

func TestTagChangedBetweenDialogAndYes(t *testing.T) {
	t.Parallel()
	r := tagRepo(t)
	h := tagTable(t, r, "v1")
	h.keys("<C-x>")
	h.wantDialog("Delete the tag?")
	r.Git("tag", "-f", "v1", "main")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("The tags changed. Try again.")
	if got := tagNames(r); got != "lone lone2 v1 v2" {
		t.Errorf("tags: %s", got)
	}
}
