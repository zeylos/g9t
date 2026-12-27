package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

// repoSnapshot holds what a write can change: HEAD, the index, and the bytes of the working tree files.
func repoSnapshot(t testing.TB, r *testutil.Repo) string {
	t.Helper()
	out := r.Git("rev-parse", "HEAD") + "\n" + r.Git("ls-files", "-s") + "\n"
	files := r.Git("ls-files", "-z", "--cached", "--others", "--exclude-standard")
	for _, p := range splitZ(files) {
		b, err := os.ReadFile(filepath.Join(r.Dir, p))
		if err != nil {
			out += p + ": missing\n"
			continue
		}
		out += p + ": " + string(b) + "\n"
	}
	return out
}

func splitZ(s string) []string {
	var out []string
	cur := ""
	for _, c := range s {
		if c == 0 {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(c)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func writeStaleRepo(t testing.TB) *testutil.Repo {
	t.Helper()
	return trioRepo(t, map[string]trio{
		"f.txt": {head: stageLines(30, nil), index: stageLines(30, map[int]string{3: "S3"}), work: stageLines(30, map[int]string{3: "S3", 25: "W25"})},
		"g.txt": {head: stageLines(10, nil), index: stageLines(10, nil), work: stageLines(10, map[int]string{5: "G5"})},
		"b.bin": {head: "a\x00b\n", index: "a\x00b\n", work: "a\x00c\n"},
	})
}

type outsideChange struct {
	name string
	do   func(r *testutil.Repo)
}

var outsideChanges = []outsideChange{
	{"the index changes", func(r *testutil.Repo) { r.Git("add", "f.txt") }},
	{"the working tree file changes", func(r *testutil.Repo) {
		r.Write("f.txt", stageLines(30, map[int]string{3: "S3", 25: "W25", 28: "more"}))
	}},
	{"HEAD moves with another file", func(r *testutil.Repo) { r.Git("commit", "-q", "-m", "other", "--", "g.txt") }},
	{"the staged part is committed", func(r *testutil.Repo) { r.Git("commit", "-q", "-m", "x") }},
	{"the file is reset", func(r *testutil.Repo) { r.Git("checkout", "-q", "--", "f.txt") }},
}

// TestChangesWriteRefusesAStaleFile presses the key, changes the repository from outside, and lets the action run.
func TestChangesWriteRefusesAStaleFile(t *testing.T) {
	t.Parallel()
	for _, k := range []struct {
		key string
		row string
	}{{"s", "+UW25"}, {"u", "+SS3"}, {"S", "+UW25"}, {"U", "+SS3"}} {
		for _, c := range outsideChanges {
			t.Run(k.key+" when "+c.name, func(t *testing.T) {
				t.Parallel()
				r := writeStaleRepo(t)
				h := changesView(t, r)
				h.openBody("f.txt")
				h.goTo(k.row)
				h.keys(k.key)
				if len(h.ops) != 1 {
					t.Fatalf("%d actions pending", len(h.ops))
				}
				c.do(r)
				after := repoSnapshot(t, r)
				h.finishOps()
				h.wantExactMessage("The file changed. Try again.")
				if got := repoSnapshot(t, r); got != after {
					t.Errorf("the action wrote:\n%s\nwas:\n%s", got, after)
				}
			})
		}
	}
}

func TestChangesDiscardRefusesAStaleFile(t *testing.T) {
	t.Parallel()
	for _, c := range outsideChanges {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := writeStaleRepo(t)
			h := changesView(t, r)
			h.openBody("f.txt")
			h.goTo("+UW25")
			h.keys("<C-x>")
			h.wantDialog("Discard?")
			c.do(r)
			after := repoSnapshot(t, r)
			h.keys("y")
			h.finishAllOps()
			h.wantExactMessage("The file changed. Try again.")
			if got := repoSnapshot(t, r); got != after {
				t.Errorf("the discard wrote:\n%s\nwas:\n%s", got, after)
			}
		})
	}
}

func TestChangesWholeFileWriteRefusesAStaleFile(t *testing.T) {
	t.Parallel()
	changes := []outsideChange{
		{"the binary file changes", func(r *testutil.Repo) { r.Write("b.bin", "a\x00d\n") }},
		{"the binary file is staged", func(r *testutil.Repo) { r.Git("add", "b.bin") }},
		{"HEAD moves", func(r *testutil.Repo) { r.Git("commit", "-q", "-m", "other", "--", "g.txt") }},
		{"the binary file is deleted", func(r *testutil.Repo) { r.Remove("b.bin") }},
	}
	for _, key := range []string{"s", "<C-x>"} {
		for _, c := range changes {
			t.Run(key+" when "+c.name, func(t *testing.T) {
				t.Parallel()
				r := writeStaleRepo(t)
				h := changesView(t, r)
				h.openBody("b.bin")
				h.keys(key)
				if key == "<C-x>" {
					h.wantDialog("Discard?")
					c.do(r)
					h.keys("y")
				} else {
					c.do(r)
				}
				after := repoSnapshot(t, r)
				h.finishAllOps()
				h.wantExactMessage("The file changed. Try again.")
				if got := repoSnapshot(t, r); got != after {
					t.Errorf("the action wrote:\n%s\nwas:\n%s", got, after)
				}
			})
		}
	}
}

func TestChangesTreeWriteRefusesAStaleEntry(t *testing.T) {
	t.Parallel()
	changes := []outsideChange{
		{"the entry gets staged", func(r *testutil.Repo) { r.Git("add", "g.txt") }},
		{"the entry is staged and edited again", func(r *testutil.Repo) {
			r.Git("add", "g.txt")
			r.Write("g.txt", stageLines(10, map[int]string{5: "G5", 7: "more"}))
		}},
		{"HEAD moves", func(r *testutil.Repo) { r.Git("commit", "-q", "-m", "other", "--", "f.txt") }},
		{"the entry leaves the list", func(r *testutil.Repo) { r.Git("checkout", "-q", "--", "g.txt") }},
	}
	for _, key := range []string{"s", "<C-x>"} {
		for _, c := range changes {
			t.Run(key+" when "+c.name, func(t *testing.T) {
				t.Parallel()
				r := writeStaleRepo(t)
				h := changesView(t, r)
				h.treeAt("g.txt")
				h.keys(key)
				if key == "<C-x>" {
					h.wantDialog("Discard?")
					c.do(r)
					h.keys("y")
				} else {
					c.do(r)
				}
				after := repoSnapshot(t, r)
				h.finishAllOps()
				h.wantExactMessage("The file changed. Try again.")
				if got := repoSnapshot(t, r); got != after {
					t.Errorf("the action wrote:\n%s\nwas:\n%s", got, after)
				}
			})
		}
	}
}

func TestChangesTreeUnstageRefusesAStaleEntry(t *testing.T) {
	t.Parallel()
	for _, c := range []outsideChange{
		{"the entry is unstaged", func(r *testutil.Repo) { r.Git("restore", "--staged", "f.txt") }},
		{"HEAD moves", func(r *testutil.Repo) { r.Git("commit", "-q", "-m", "other", "--", "g.txt") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := writeStaleRepo(t)
			h := changesView(t, r)
			h.treeAt("f.txt")
			h.keys("u")
			c.do(r)
			after := repoSnapshot(t, r)
			h.finishAllOps()
			h.wantExactMessage("The file changed. Try again.")
			if got := repoSnapshot(t, r); got != after {
				t.Errorf("the action wrote:\n%s\nwas:\n%s", got, after)
			}
		})
	}
}

func TestChangesWriteGates(t *testing.T) {
	t.Parallel()
	t.Run("a comment card", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.openBody("g.txt")
		h.comment(diff.Added, "G5", "check")
		h.keys("]")
		if !h.diff().onCard() {
			t.Fatal("the cursor is not on the card")
		}
		before := repoSnapshot(t, r)
		for _, k := range []string{"s", "u", "S", "U"} {
			h.keys(k)
			h.wantExactMessage("Not available on a comment card")
			h.noOp()
		}
		if got := repoSnapshot(t, r); got != before {
			t.Error("the repository changed")
		}
	})
	t.Run("an action runs", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.openBody("g.txt")
		h.startOp(okOp("Commit"))
		for _, k := range []string{"s", "u", "<C-x>"} {
			h.keys(k)
			h.wantExactMessage("A git command runs")
		}
		if len(h.ops) != 1 {
			t.Errorf("%d pending actions, want 1", len(h.ops))
		}
	})
	t.Run("the tree with an action running", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.treeAt("g.txt")
		h.startOp(okOp("Commit"))
		for _, k := range []string{"s", "u", "<C-x>"} {
			h.keys(k)
			h.wantExactMessage("A git command runs")
		}
	})
	t.Run("the file loads", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.openBody("f.txt")
		h.keys("G")
		cmd := h.hold(keyMsg("J"))
		if !h.diff().fileBusy {
			t.Fatal("the next file does not load")
		}
		before := repoSnapshot(t, r)
		h.keys("s")
		h.wantExactMessage("The view is loading.")
		h.noOp()
		h.run(cmd)
		if got := repoSnapshot(t, r); got != before {
			t.Error("the repository changed")
		}
	})
	t.Run("the list refreshes", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.openBody("f.txt")
		cmd := h.hold(keyMsg("<C-l>"))
		if !h.diff().refreshing {
			t.Fatal("the screen does not refresh")
		}
		h.keys("s")
		h.wantExactMessage("The view is loading.")
		h.noOp()
		h.run(cmd)
	})
	t.Run("the tree while the list refreshes", func(t *testing.T) {
		t.Parallel()
		r := writeStaleRepo(t)
		h := changesView(t, r)
		h.treeAt("g.txt")
		cmd := h.hold(keyMsg("<C-l>"))
		h.keys("s")
		h.wantExactMessage("The view is loading.")
		h.noOp()
		h.run(cmd)
	})
}
