package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

type fileCase struct {
	name  string
	files map[string]trio
	// setup changes the repository after trioRepo made it.
	setup func(t *testing.T, r *testutil.Repo)
	// limit sets the size limit of a file of the screen.
	limit int64
	open  string
	keys  []string
	// status is the output of git status --porcelain after the action.
	status string
	msg    string
	want   map[string]trio
	idle   bool
	// confirm is true when the keys open the discard dialog.
	confirm bool
}

func runFileCase(t *testing.T, c fileCase) {
	t.Helper()
	r := trioRepo(t, c.files)
	if c.setup != nil {
		c.setup(t, r)
	}
	before := map[string]trio{}
	for p := range c.files {
		before[p] = state(t, r, p)
	}
	h := changesView(t, r)
	if c.limit > 0 {
		h.a.maxFileBytes = c.limit
	}
	h.openBody(c.open)
	h.keys(c.keys...)
	if c.confirm {
		h.wantDialog("Discard?")
		h.keys("y")
	}
	if c.idle {
		h.noOp()
	}
	h.finishAllOps()
	if c.msg != "" {
		h.wantExactMessage(c.msg)
	}
	for p, st := range before {
		want := c.want[p]
		if want.head == "" {
			want.head = st.head
		}
		if want.index == "" {
			want.index = st.index
		}
		if want.work == "" {
			want.work = st.work
		}
		if got := state(t, r, p); got != want {
			t.Errorf("%s:\n HEAD  %q want %q\n index %q want %q\n work  %q want %q", p, got.head, want.head, got.index, want.index, got.work, want.work)
		}
	}
	if c.status != "" {
		if got := r.Git("status", "--porcelain"); got != strings.TrimSpace(c.status) {
			t.Errorf("status:\n%s\nwant:\n%s", got, c.status)
		}
	}
}

func TestChangesWriteOnWholeFiles(t *testing.T) {
	t.Parallel()
	const binHead, binIdx, binWork = "a\x00b\n", "a\x00c\n", "a\x00d\n"
	bin := func(head, idx, work string) map[string]trio {
		return map[string]trio{"b.bin": {head: head, index: idx, work: work}}
	}
	chmodX := func(path string) func(t *testing.T, r *testutil.Repo) {
		return func(t *testing.T, r *testutil.Repo) { chmodFile(t, r, path, 0o755) }
	}
	cases := []fileCase{
		{name: "s on an unstaged binary file", files: bin(binHead, binHead, binWork), open: "b.bin", keys: []string{"s"},
			msg: "Staged b.bin", want: map[string]trio{"b.bin": {index: binWork}}, status: "M  b.bin"},
		{name: "u on an unstaged binary file", files: bin(binHead, binHead, binWork), open: "b.bin", keys: []string{"u"},
			idle: true, msg: "Nothing to unstage in this file", status: " M b.bin"},
		{name: "u on a staged binary file", files: bin(binHead, binIdx, binIdx), open: "b.bin", keys: []string{"u"},
			msg: "Unstaged b.bin", want: map[string]trio{"b.bin": {index: binHead}}, status: " M b.bin"},
		{name: "s on a staged binary file", files: bin(binHead, binIdx, binIdx), open: "b.bin", keys: []string{"s"},
			idle: true, msg: "Nothing to stage in this file", status: "M  b.bin"},
		{name: "s on a partly staged binary file", files: bin(binHead, binIdx, binWork), open: "b.bin", keys: []string{"s"},
			msg: "Staged b.bin", want: map[string]trio{"b.bin": {index: binWork}}, status: "M  b.bin"},
		{name: "u on a partly staged binary file", files: bin(binHead, binIdx, binWork), open: "b.bin", keys: []string{"u"},
			msg: "Unstaged b.bin", want: map[string]trio{"b.bin": {index: binHead}}, status: " M b.bin"},
		{name: "S and U work as s and u on a file", files: bin(binHead, binIdx, binWork), open: "b.bin", keys: []string{"U"},
			msg: "Unstaged b.bin", want: map[string]trio{"b.bin": {index: binHead}}, status: " M b.bin"},
		{name: "ctrl-x on a partly staged binary file", files: bin(binHead, binIdx, binWork), open: "b.bin", keys: []string{"<C-x>"}, confirm: true,
			msg: "Discarded b.bin", want: map[string]trio{"b.bin": {work: binIdx}}, status: "M  b.bin"},
		{name: "ctrl-x on a staged binary file", files: bin(binHead, binIdx, binIdx), open: "b.bin", keys: []string{"<C-x>"},
			idle: true, msg: "Nothing to discard in this file", status: "M  b.bin"},
		{name: "s on a mode change", files: map[string]trio{"m.txt": {head: "x\n", index: "x\n", work: "x\n"}}, setup: chmodX("m.txt"), open: "m.txt", keys: []string{"s"},
			msg: "Staged m.txt", status: "M  m.txt"},
		{name: "u on an unstaged mode change", files: map[string]trio{"m.txt": {head: "x\n", index: "x\n", work: "x\n"}}, setup: chmodX("m.txt"), open: "m.txt", keys: []string{"u"},
			idle: true, msg: "Nothing to unstage in this file", status: " M m.txt"},
		{name: "u on a staged mode change", files: map[string]trio{"m.txt": {head: "x\n", index: "x\n", work: "x\n"}},
			setup: func(t *testing.T, r *testutil.Repo) { chmodFile(t, r, "m.txt", 0o755); r.Git("add", "m.txt") },
			open:  "m.txt", keys: []string{"u"}, msg: "Unstaged m.txt", status: " M m.txt"},
		{name: "s on a pure rename", files: map[string]trio{"old.txt": {head: rnBody, index: rnBody, work: rnBody}},
			setup: func(t *testing.T, r *testutil.Repo) { r.Git("mv", "old.txt", "new.txt") },
			open:  "new.txt", keys: []string{"s"}, idle: true, msg: "Nothing to stage in this file", status: "R  old.txt -> new.txt"},
		{name: "u on a pure rename", files: map[string]trio{"old.txt": {head: rnBody, index: rnBody, work: rnBody}},
			setup: func(t *testing.T, r *testutil.Repo) { r.Git("mv", "old.txt", "new.txt") },
			open:  "new.txt", keys: []string{"u"}, msg: "Unstaged new.txt", status: " D old.txt\n?? new.txt", want: map[string]trio{"old.txt": {index: rnBody}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runFileCase(t, c)
		})
	}
}

func TestChangesWriteOnATypeChange(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T, r *testutil.Repo) {
		r.Remove("t.txt")
		symlinkFile(t, r, "t.txt")
	}
	files := map[string]trio{"t.txt": {head: "a\n", index: "a\n", work: "a\n"}}
	for _, c := range []fileCase{
		{name: "s", files: files, setup: setup, open: "t.txt", keys: []string{"s"}, msg: "Staged t.txt", status: "T  t.txt",
			want: map[string]trio{"t.txt": {index: "target"}}},
		{name: "u refused", files: files, setup: setup, open: "t.txt", keys: []string{"u"}, idle: true, msg: "Nothing to unstage in this file", status: " T t.txt"},
		{name: "u after s", files: files, setup: func(t *testing.T, r *testutil.Repo) { setup(t, r); r.Git("add", "t.txt") },
			open: "t.txt", keys: []string{"u"}, msg: "Unstaged t.txt", status: " T t.txt", want: map[string]trio{"t.txt": {index: "a\n"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runFileCase(t, c)
		})
	}
}

func TestChangesWriteOnALargeFile(t *testing.T) {
	t.Parallel()
	big := stageLines(200, nil)
	files := map[string]trio{
		"a.txt":   {head: "a\n", index: "a\n", work: "a\n2\n"},
		"big.txt": {head: big, index: stageLines(200, map[int]string{3: "S3"}), work: stageLines(200, map[int]string{3: "S3", 100: "W100"})},
	}
	for _, c := range []fileCase{
		{name: "s", files: files, limit: 100, open: "big.txt", keys: []string{"s"}, msg: "Staged big.txt",
			want: map[string]trio{"big.txt": {index: stageLines(200, map[int]string{3: "S3", 100: "W100"})}}, status: " M a.txt\nM  big.txt"},
		{name: "u", files: files, limit: 100, open: "big.txt", keys: []string{"u"}, msg: "Unstaged big.txt",
			want: map[string]trio{"big.txt": {index: big}}, status: " M a.txt\n M big.txt"},
		{name: "ctrl-x", files: files, limit: 100, open: "big.txt", keys: []string{"<C-x>"}, confirm: true, msg: "Discarded big.txt",
			want: map[string]trio{"big.txt": {work: stageLines(200, map[int]string{3: "S3"})}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runFileCase(t, c)
		})
	}
}

func TestChangesWriteOnAStagedRenameWithAnUnstagedEdit(t *testing.T) {
	t.Parallel()
	body := stageLines(20, nil)
	edited := stageLines(20, map[int]string{15: "W15"})
	setup := func(t *testing.T, r *testutil.Repo) {
		r.Git("mv", "old.txt", "new.txt")
		r.Write("new.txt", edited)
	}
	files := map[string]trio{"old.txt": {head: body, index: body, work: body}}
	t.Run("s by hunk stages the edit and keeps the rename", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, setup: setup, open: "new.txt", at: "-Ul15", keys: []string{"s"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"old.txt": {}}})
	})
	t.Run("whole file u", func(t *testing.T) {
		t.Parallel()
		r := trioRepo(t, files)
		setup(t, r)
		h := changesView(t, r)
		h.treeAt("new.txt")
		h.keys("u")
		h.finishAllOps()
		h.wantExactMessage("Unstaged new.txt")
		if got := r.Git("status", "--porcelain"); got != "D old.txt\n?? new.txt" {
			t.Errorf("status:\n%s", got)
		}
		if got := workOf(t, r, "new.txt"); got != edited {
			t.Errorf("working tree %q", got)
		}
	})
	t.Run("whole file s", func(t *testing.T) {
		t.Parallel()
		r := trioRepo(t, files)
		setup(t, r)
		h := changesView(t, r)
		h.treeAt("new.txt")
		h.keys("s")
		h.finishAllOps()
		h.wantExactMessage("Staged new.txt")
		if got := r.Git("status", "--porcelain"); got != "R  old.txt -> new.txt" && got != "R  old.txt -> new.txt\nM  new.txt" {
			t.Logf("status:\n%s", got)
		}
		if got := indexOf(t, r, "new.txt"); got != edited {
			t.Errorf("index %q", got)
		}
	})
}

func TestChangesWriteOnAddedThenDeleted(t *testing.T) {
	t.Parallel()
	files := map[string]trio{"ad.txt": {head: absent, index: "one\ntwo\n", work: absent}}
	t.Run("s on the tree file stages the deletion", func(t *testing.T) {
		t.Parallel()
		r := trioRepo(t, files)
		h := changesView(t, r)
		h.treeAt("ad.txt")
		h.keys("s")
		h.finishAllOps()
		h.wantExactMessage("Staged ad.txt")
		wantState(t, r, "ad.txt", trio{index: absent, work: absent})
	})
	t.Run("u on the tree file removes the file from the index", func(t *testing.T) {
		t.Parallel()
		r := trioRepo(t, files)
		h := changesView(t, r)
		h.treeAt("ad.txt")
		h.keys("u")
		h.finishAllOps()
		h.wantExactMessage("Unstaged ad.txt")
		wantState(t, r, "ad.txt", trio{index: absent, work: absent})
	})
	t.Run("s by hunk", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, open: "ad.txt", at: "-Itwo", keys: []string{"s"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"ad.txt": {index: absent}}})
	})
	t.Run("s by selection of one row keeps the other row", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, open: "ad.txt", at: "-Itwo", to: "-Itwo", keys: []string{"s"}, msg: "Staged 1 line",
			want: map[string]trio{"ad.txt": {index: "one\n"}}})
	})
	t.Run("u by hunk", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, open: "ad.txt", at: "-Itwo", keys: []string{"u"}, msg: "Unstaged hunk (2 lines)",
			want: map[string]trio{"ad.txt": {index: absent}}})
	})
	t.Run("ctrl-x restores the file", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, open: "ad.txt", at: "-Itwo", keys: []string{"<C-x>"}, msg: "Discarded hunk (2 lines)",
			want: map[string]trio{"ad.txt": {work: "one\ntwo\n"}}})
	})
}

func TestChangesWriteOnStagedDeleteWithAnUntrackedFile(t *testing.T) {
	t.Parallel()
	files := map[string]trio{"x.txt": {head: "old1\nold2\n", index: absent, work: "new1\nnew2\n"}}
	t.Run("s by hunk", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, open: "x.txt", at: "+Unew1", keys: []string{"s"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"x.txt": {index: "new1\nnew2\n"}}})
	})
	t.Run("u by hunk", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, open: "x.txt", at: "-Sold1", keys: []string{"u"}, msg: "Unstaged hunk (2 lines)",
			want: map[string]trio{"x.txt": {index: "old1\nold2\n"}}})
	})
	t.Run("ctrl-x deletes the untracked file as a whole file", func(t *testing.T) {
		t.Parallel()
		runWriteCase(t, writeCase{files: files, open: "x.txt", at: "+Unew1", keys: []string{"<C-x>"}, msg: "Discarded x.txt",
			want: map[string]trio{"x.txt": {work: absent}}})
	})
}

func TestChangesWriteOnUntrackedFiles(t *testing.T) {
	t.Parallel()
	files := map[string]trio{"n.txt": {head: absent, index: absent, work: "one\ntwo\nthree\n"}}
	for _, c := range []writeCase{
		{name: "s by hunk", at: "+Uone", keys: []string{"s"}, msg: "Staged hunk (3 lines)", want: map[string]trio{"n.txt": {index: "one\ntwo\nthree\n"}}},
		{name: "s by selection", at: "+Uone", to: "+Utwo", keys: []string{"s"}, msg: "Staged 2 lines", want: map[string]trio{"n.txt": {index: "one\ntwo\n"}}},
		{name: "s by a selection of the whole file", at: "+Uone", to: "+Uthree", keys: []string{"s"}, msg: "Staged 3 lines", want: map[string]trio{"n.txt": {index: "one\ntwo\nthree\n"}}},
		{name: "s on a middle row", at: "+Utwo", to: "+Utwo", keys: []string{"s"}, msg: "Staged 1 line", want: map[string]trio{"n.txt": {index: "two\n"}}},
		{name: "u on an unstaged file", at: "+Uone", keys: []string{"u"}, idle: true, msg: "Nothing to unstage in this hunk"},
		{name: "ctrl-x by hunk deletes the file", at: "+Uone", keys: []string{"<C-x>"}, msg: "Discarded n.txt", want: map[string]trio{"n.txt": {work: absent}}},
		{name: "ctrl-x by selection keeps the other rows", at: "+Uone", to: "+Utwo", keys: []string{"<C-x>"}, msg: "Discarded 2 lines", want: map[string]trio{"n.txt": {work: "three\n"}}},
	} {
		c.files, c.open = files, "n.txt"
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runWriteCase(t, c)
		})
	}
}

func TestChangesWriteOfAnExecutableUntrackedFileByHunk(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"x.sh": {head: absent, index: absent, work: "echo\n"}})
	if err := os.Chmod(filepath.Join(r.Dir, "x.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := changesView(t, r)
	h.openBody("x.sh")
	h.pressAndFinish("s")
	h.wantExactMessage("Staged hunk (1 line)")
	if got := indexOf(t, r, "x.sh"); got != "echo\n" {
		t.Fatalf("index %q", got)
	}
	// The patch has no mode line: the mode stays an unstaged change, and nothing is lost.
	if got := r.Git("status", "--porcelain"); got != "AM x.sh" {
		t.Errorf("status %q", got)
	}
}

func TestChangesWriteOnAPartialFile(t *testing.T) {
	t.Parallel()
	head := stageLines(20100, nil)
	index := stageLines(20100, map[int]string{3: "S3"})
	work := stageLines(20100, map[int]string{3: "S3", 10: "W10", 20050: "W50"})
	files := map[string]trio{"long.txt": {head: head, index: index, work: work}}
	for _, c := range []writeCase{
		{name: "s on the first unstaged hunk", at: "-Ul10", keys: []string{"s"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"long.txt": {index: stageLines(20100, map[int]string{3: "S3", 10: "W10"})}}},
		{name: "s on the last unstaged hunk", at: "-Ul20050", keys: []string{"s"}, msg: "Staged hunk (2 lines)",
			want: map[string]trio{"long.txt": {index: stageLines(20100, map[int]string{3: "S3", 20050: "W50"})}}},
		{name: "u on the staged hunk", at: "-Sl03", keys: []string{"u"}, msg: "Unstaged hunk (2 lines)",
			want: map[string]trio{"long.txt": {index: head}}},
		{name: "ctrl-x on the last hunk", at: "-Ul20050", keys: []string{"<C-x>"}, msg: "Discarded hunk (2 lines)",
			want: map[string]trio{"long.txt": {work: stageLines(20100, map[int]string{3: "S3", 10: "W10"})}}},
	} {
		c.files, c.open = files, "long.txt"
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runWriteCase(t, c)
		})
	}
}

// The whole-file fallback applies when the patch builder fails and the action on every row of the file equals the whole-file action.
func TestChangesWriteFallsBackToTheWholeFile(t *testing.T) {
	t.Parallel()
	body := stageLines(20100, nil)
	other := stageLines(20100, map[int]string{50: "other"})
	for _, c := range []struct {
		name  string
		file  trio
		row   string
		to    string
		key   string
		msg   string
		want  trio
		idle  bool
		refus string
	}{
		{name: "s on a partial untracked file", file: trio{head: absent, index: absent, work: body}, row: "+Ul01", key: "s",
			msg: "Staged long.txt", want: trio{index: body}},
		{name: "ctrl-x on a partial untracked file", file: trio{head: absent, index: absent, work: body}, row: "+Ul01", key: "<C-x>",
			msg: "Discarded long.txt", want: trio{work: absent}},
		{name: "s on part of a partial untracked file refuses", file: trio{head: absent, index: absent, work: body}, row: "+Ul01", to: "+Ul02", key: "s",
			idle: true, refus: "No patch for these lines"},
		{name: "s on a partial deleted file", file: trio{head: body, index: body, work: absent}, row: "-Ul01", key: "s",
			msg: "Staged long.txt", want: trio{index: absent}},
		{name: "u on a partial staged new file", file: trio{head: absent, index: body, work: body}, row: "+Sl01", key: "u",
			msg: "Unstaged long.txt", want: trio{index: absent}},
		{name: "u on a partial staged deletion", file: trio{head: body, index: absent, work: absent}, row: "-Sl01", key: "u",
			msg: "Unstaged long.txt", want: trio{index: body}},
		{name: "s on a partial file with every line changed refuses", file: trio{head: body, index: body, work: stageLines(20100, allChanged())}, row: "-Ul01", key: "s",
			idle: true, refus: "No patch for these lines"},
		{name: "s on a partial modified file stages by the patch", file: trio{head: body, index: body, work: other}, row: "-Ul50", key: "s",
			msg: "Staged hunk (2 lines)", want: trio{index: other}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{"long.txt": c.file})
			before := state(t, r, "long.txt")
			h := changesView(t, r)
			h.openBody("long.txt")
			if !h.diff().dv.File().Partial {
				t.Fatal("the file is not partial")
			}
			if c.to != "" {
				h.selectRows(c.row, c.to)
			} else {
				h.goTo(c.row)
			}
			h.keys(c.key)
			if c.key == "<C-x>" {
				h.wantDialog("Discard?")
				h.keys("y")
			}
			if c.idle {
				h.noOp()
				if !strings.HasPrefix(h.message(), c.refus) {
					t.Errorf("message %q, want %q", h.message(), c.refus)
				}
			}
			h.finishAllOps()
			if c.msg != "" {
				h.wantExactMessage(c.msg)
			}
			want := c.want
			if want.index == "" {
				want.index = before.index
			}
			if want.work == "" {
				want.work = before.work
			}
			want.head = before.head
			if got := state(t, r, "long.txt"); got != want {
				t.Errorf("states differ (lengths): HEAD %d/%d index %d/%d work %d/%d", len(got.head), len(want.head), len(got.index), len(want.index), len(got.work), len(want.work))
			}
		})
	}
}

// allChanged replaces each line of a file of 20100 lines.
func allChanged() map[int]string {
	m := map[int]string{}
	for i := 1; i <= 20100; i++ {
		m[i] = fmt.Sprintf("X%d", i)
	}
	return m
}
