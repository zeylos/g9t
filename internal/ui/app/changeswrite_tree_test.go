package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// treeRepo has sub/a.txt (unstaged), sub/b.txt (staged), sub/c.txt (staged and unstaged), the untracked sub/n.txt, sub/deep/d.txt (unstaged) and staged/s.txt (staged).
func writeTreeRepo(t testing.TB) *testutil.Repo {
	t.Helper()
	body := stageLines(8, nil)
	edit := func(n int, s string) string { return stageLines(8, map[int]string{n: s}) }
	return trioRepo(t, map[string]trio{
		"sub/a.txt":      {head: body, index: body, work: edit(2, "A2")},
		"sub/b.txt":      {head: body, index: edit(3, "B3"), work: edit(3, "B3")},
		"sub/c.txt":      {head: body, index: edit(2, "C2"), work: stageLines(8, map[int]string{2: "C2", 6: "C6"})},
		"sub/n.txt":      {head: absent, index: absent, work: "new\n"},
		"sub/deep/d.txt": {head: body, index: body, work: edit(4, "D4")},
		"staged/s.txt":   {head: body, index: edit(5, "S5"), work: edit(5, "S5")},
		"top.txt":        {head: body, index: body, work: edit(1, "T1")},
	})
}

type indexSnapshot map[string]string

func indexSnapshotOf(t testing.TB, r *testutil.Repo, paths ...string) indexSnapshot {
	t.Helper()
	m := indexSnapshot{}
	for _, p := range paths {
		m[p] = indexOf(t, r, p)
	}
	return m
}

var treePaths = []string{"sub/a.txt", "sub/b.txt", "sub/c.txt", "sub/n.txt", "sub/deep/d.txt", "staged/s.txt", "top.txt"}

// wantIndexChanged checks that exactly the listed paths have a new index content.
func wantIndexChanged(t testing.TB, r *testutil.Repo, before indexSnapshot, changed ...string) {
	t.Helper()
	for p, old := range before {
		now := indexOf(t, r, p)
		want := false
		for _, c := range changed {
			want = want || c == p
		}
		if (now != old) != want {
			t.Errorf("index of %s changed=%v, want %v", p, now != old, want)
		}
	}
}

func TestChangesTreeStageAndUnstageOnFiles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		path    string
		key     string
		msg     string
		idle    bool
		changed []string
		check   func(t *testing.T, r *testutil.Repo)
	}{
		{name: "s on an unstaged file", path: "sub/a.txt", key: "s", msg: "Staged sub/a.txt", changed: []string{"sub/a.txt"},
			check: func(t *testing.T, r *testutil.Repo) {
				wantState(t, r, "sub/a.txt", trio{index: stageLines(8, map[int]string{2: "A2"})})
			}},
		{name: "s on a staged file", path: "sub/b.txt", key: "s", msg: "Nothing to stage in this file", idle: true},
		{name: "s on a partly staged file", path: "sub/c.txt", key: "s", msg: "Staged sub/c.txt", changed: []string{"sub/c.txt"},
			check: func(t *testing.T, r *testutil.Repo) {
				wantState(t, r, "sub/c.txt", trio{index: stageLines(8, map[int]string{2: "C2", 6: "C6"})})
			}},
		{name: "s on an untracked file", path: "sub/n.txt", key: "s", msg: "Staged sub/n.txt", changed: []string{"sub/n.txt"},
			check: func(t *testing.T, r *testutil.Repo) { wantState(t, r, "sub/n.txt", trio{index: "new\n"}) }},
		{name: "u on a staged file", path: "sub/b.txt", key: "u", msg: "Unstaged sub/b.txt", changed: []string{"sub/b.txt"},
			check: func(t *testing.T, r *testutil.Repo) { wantState(t, r, "sub/b.txt", trio{index: stageLines(8, nil)}) }},
		{name: "u on an unstaged file", path: "sub/a.txt", key: "u", msg: "Nothing to unstage in this file", idle: true},
		{name: "u on a partly staged file", path: "sub/c.txt", key: "u", msg: "Unstaged sub/c.txt", changed: []string{"sub/c.txt"},
			check: func(t *testing.T, r *testutil.Repo) {
				wantState(t, r, "sub/c.txt", trio{index: stageLines(8, nil), work: stageLines(8, map[int]string{2: "C2", 6: "C6"})})
			}},
		{name: "u on an untracked file", path: "sub/n.txt", key: "u", msg: "Nothing to unstage in this file", idle: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := writeTreeRepo(t)
			before := indexSnapshotOf(t, r, treePaths...)
			head := r.Git("rev-parse", "HEAD")
			h := changesView(t, r)
			h.treeAt(c.path)
			h.keys(c.key)
			if c.idle {
				h.noOp()
			}
			h.finishAllOps()
			h.wantExactMessage(c.msg)
			wantIndexChanged(t, r, before, c.changed...)
			if c.check != nil {
				c.check(t, r)
			}
			if r.Git("rev-parse", "HEAD") != head {
				t.Error("HEAD moved")
			}
		})
	}
}

func TestChangesTreeStageAndUnstageOnDirectories(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		at      string
		keys    []string
		msg     string
		idle    bool
		changed []string
	}{
		{name: "s on a directory", at: "sub", keys: []string{"s"}, msg: "Staged sub/",
			changed: []string{"sub/a.txt", "sub/c.txt", "sub/n.txt", "sub/deep/d.txt"}},
		{name: "u on a directory", at: "sub", keys: []string{"u"}, msg: "Unstaged sub/", changed: []string{"sub/b.txt", "sub/c.txt"}},
		{name: "s on a directory with staged files only", at: "staged", keys: []string{"s"}, msg: "Nothing to stage in this directory", idle: true},
		{name: "u on a directory with unstaged files only", at: "sub/deep", keys: []string{"u"}, msg: "Nothing to unstage in this directory", idle: true},
		{name: "s on a directory with one file to stage", at: "sub/deep", keys: []string{"s"}, msg: "Staged sub/deep/d.txt", changed: []string{"sub/deep/d.txt"}},
		{name: "s on a selection of two files", at: "sub/a.txt", keys: []string{"V", "j", "s"}, msg: "Staged sub/a.txt", changed: []string{"sub/a.txt"}},
		{name: "s on a selection of three files", at: "sub/a.txt", keys: []string{"V", "j", "j", "s"}, msg: "Staged 2 files", changed: []string{"sub/a.txt", "sub/c.txt"}},
		{name: "u on a selection with nothing to unstage", at: "sub/a.txt", keys: []string{"V", "j", "u"}, msg: "Unstaged sub/b.txt", changed: []string{"sub/b.txt"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := writeTreeRepo(t)
			before := indexSnapshotOf(t, r, treePaths...)
			h := changesView(t, r)
			h.treeAt(c.at)
			h.keys(c.keys...)
			if c.idle {
				h.noOp()
			}
			h.finishAllOps()
			h.wantExactMessage(c.msg)
			wantIndexChanged(t, r, before, c.changed...)
		})
	}
}

func TestChangesTreeSelectionWithNothingToDo(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ key, want string }{
		{"s", "Nothing to stage in the selection"},
		{"u", "Nothing to unstage in the selection"},
	} {
		t.Run(c.key, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{
				"a.txt": {head: "1\n", index: "2\n", work: "2\n"},
				"b.txt": {head: "1\n", index: "2\n", work: "2\n"},
				"c.txt": {head: "1\n", index: "1\n", work: "3\n"},
				"d.txt": {head: "1\n", index: "1\n", work: "4\n"},
			})
			target := "a.txt"
			if c.key == "u" {
				target = "c.txt"
			}
			h := changesView(t, r)
			h.treeAt(target)
			h.keys("V", "j")
			h.keys(c.key)
			h.noOp()
			h.wantExactMessage(c.want)
		})
	}
}

func TestChangesTreeBackKeysDoNothing(t *testing.T) {
	t.Parallel()
	r := writeTreeRepo(t)
	before := indexSnapshotOf(t, r, treePaths...)
	h := changesView(t, r)
	h.treeAt("sub/c.txt")
	h.keys("S")
	h.noOp()
	h.keys("U")
	h.noOp()
	wantIndexChanged(t, r, before)
}

func TestChangesTreeDiscard(t *testing.T) {
	t.Parallel()
	t.Run("a file asks, then discards the unstaged part only", func(t *testing.T) {
		t.Parallel()
		r := writeTreeRepo(t)
		h := changesView(t, r)
		h.treeAt("sub/c.txt")
		h.keys("<C-x>")
		h.wantDialog("Discard?", "sub/c.txt", "2 changed lines")
		h.wantButtons("Cancel", "Discard")
		h.noOp()
		h.keys("y")
		h.finishAllOps()
		h.wantExactMessage("Discarded sub/c.txt")
		wantState(t, r, "sub/c.txt", trio{index: stageLines(8, map[int]string{2: "C2"}), work: stageLines(8, map[int]string{2: "C2"})})
	})
	t.Run("cancel changes nothing", func(t *testing.T) {
		t.Parallel()
		r := writeTreeRepo(t)
		before := r.Git("status", "--porcelain")
		h := changesView(t, r)
		h.treeAt("sub/a.txt")
		h.keys("<C-x>")
		h.wantDialog("Discard?")
		h.keys("n")
		h.noOp()
		h.finishAllOps()
		if got := r.Git("status", "--porcelain"); got != before {
			t.Errorf("status changed:\n%s", got)
		}
	})
	t.Run("a directory lists the untracked files", func(t *testing.T) {
		t.Parallel()
		r := writeTreeRepo(t)
		h := changesView(t, r)
		h.treeAt("sub")
		h.keys("<C-x>")
		h.wantDialog("Discard?", "sub/", "1 untracked file will be deleted", "sub/n.txt")
		h.keys("y")
		h.finishAllOps()
		h.wantExactMessage("Discarded sub/")
		if exists(r, "sub/n.txt") {
			t.Error("the untracked file stays")
		}
		wantState(t, r, "sub/a.txt", trio{work: stageLines(8, nil)})
		wantState(t, r, "sub/b.txt", trio{index: stageLines(8, map[int]string{3: "B3"}), work: stageLines(8, map[int]string{3: "B3"})})
	})
	t.Run("a staged file has nothing to discard", func(t *testing.T) {
		t.Parallel()
		r := writeTreeRepo(t)
		h := changesView(t, r)
		h.treeAt("sub/b.txt")
		h.keys("<C-x>")
		h.noOp()
		h.wantExactMessage("Nothing to discard in this file")
	})
	t.Run("a directory with staged files only has nothing to discard", func(t *testing.T) {
		t.Parallel()
		r := writeTreeRepo(t)
		h := changesView(t, r)
		h.treeAt("staged")
		h.keys("<C-x>")
		h.noOp()
		h.wantExactMessage("Nothing to discard in this directory")
	})
}

func TestChangesTreeDiscardRefusals(t *testing.T) {
	t.Parallel()
	t.Run("a conflict", func(t *testing.T) {
		t.Parallel()
		r, _ := mergeConflictRepo(t)
		h := changesView(t, r)
		h.treeAt("c.txt")
		h.keys("<C-x>")
		h.noOp()
		h.wantExactMessage("No discard of a file with a merge conflict")
	})
	t.Run("a nested repository", func(t *testing.T) {
		t.Parallel()
		r := testutil.NewRepo(t)
		r.Write("a.txt", "a\n")
		r.Commit("first")
		r.Write("inner/x.txt", "x\n")
		r.Git("-C", "inner", "init", "-q")
		h := changesView(t, r)
		h.treeAt("inner")
		h.keys("<C-x>")
		h.noOp()
		h.wantExactMessage("No discard of a nested repository")
	})
}

func TestChangesConflictFile(t *testing.T) {
	t.Parallel()
	t.Run("s resolves the whole file", func(t *testing.T) {
		t.Parallel()
		r, _ := mergeConflictRepo(t)
		h := changesView(t, r)
		h.openBody("c.txt")
		h.keys("s")
		h.finishAllOps()
		h.wantExactMessage("Staged c.txt")
		if got := r.Git("ls-files", "-u"); got != "" {
			t.Errorf("the conflict stays:\n%s", got)
		}
		if got := indexOf(t, r, "c.txt"); got != workOf(t, r, "c.txt") {
			t.Errorf("index %q is not the working tree", got)
		}
	})
	t.Run("u refuses", func(t *testing.T) {
		t.Parallel()
		r, _ := mergeConflictRepo(t)
		before := r.Git("ls-files", "-s")
		h := changesView(t, r)
		h.openBody("c.txt")
		h.keys("u")
		h.noOp()
		h.wantExactMessage("Nothing to unstage in this file")
		if got := r.Git("ls-files", "-s"); got != before {
			t.Errorf("the index changed:\n%s", got)
		}
	})
	t.Run("u on the tree file refuses", func(t *testing.T) {
		t.Parallel()
		r, _ := mergeConflictRepo(t)
		h := changesView(t, r)
		h.treeAt("c.txt")
		h.keys("u")
		h.noOp()
		h.wantExactMessage("Nothing to unstage in this file")
	})
	t.Run("ctrl-x refuses", func(t *testing.T) {
		t.Parallel()
		r, _ := mergeConflictRepo(t)
		h := changesView(t, r)
		h.openBody("c.txt")
		h.keys("<C-x>")
		h.noOp()
		h.wantExactMessage("No discard of a file with a merge conflict")
	})
}
