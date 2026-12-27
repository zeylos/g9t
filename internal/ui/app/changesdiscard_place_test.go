package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

func letters(s string) string { return strings.Join(strings.Fields(s), "\n") + "\n" }

// confirmedDiscard runs <C-x> on the rows and confirms the staged dialog.
func confirmedDiscard(t *testing.T, r *testutil.Repo, open, at, to string) *harness {
	t.Helper()
	h := changesView(t, r)
	h.openBody(open)
	if to != "" {
		h.selectRows(at, to)
	} else {
		h.goTo(at)
	}
	h.keys("<C-x>")
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	return h
}

// The working tree has an unstaged copy of the staged line in the first block: the discard must take the second one.
func TestChangesDiscardStagedAtTheRightPlaceOfAnEqualBlock(t *testing.T) {
	t.Parallel()
	head := letters("a b c d e f g h a b c d e f")
	r := trioRepo(t, map[string]trio{"f.txt": {
		head:  head,
		index: letters("a b c d e f g h a b c X d e f"),
		work:  letters("a b c X d e f g h a b c X d e F"),
	}})
	h := confirmedDiscard(t, r, "f.txt", "+SX", "")
	wantState(t, r, "f.txt", trio{head: head, index: head, work: letters("a b c X d e f g h a b c d e F")})
	h.wantExactMessage("Discarded hunk (1 line)")
}

// An unstaged insertion above shifts the working tree numbers: the removed line must come back in the second block.
func TestChangesDiscardStagedRemovalAfterAnInsertionAbove(t *testing.T) {
	t.Parallel()
	var fill []string
	for i := 1; i <= 13; i++ {
		fill = append(fill, "Z"+string(rune('a'+i)))
	}
	z := strings.Join(fill, " ")
	r := trioRepo(t, map[string]trio{"f.txt": {
		head:  letters("a b c d e f g h i j k l a b c R d e f"),
		index: letters("a b c d e f g h i j k l a b c d e f"),
		work:  letters("a b c d e f g " + z + " h i j k l a b c d e f"),
	}})
	confirmedDiscard(t, r, "f.txt", "-SR", "")
	wantState(t, r, "f.txt", trio{
		index: letters("a b c d e f g h i j k l a b c R d e f"),
		work:  letters("a b c d e f g " + z + " h i j k l a b c R d e f"),
	})
}

// Blank lines repeat: an unstaged removal of a blank line above and an unstaged edit next to the staged row must stay.
func TestChangesDiscardStagedAmongBlankLines(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"f.txt": {
		head:  "b\n\n\n\na\n\na\nf0\nf1\nf2\nf3\nb\n\n\n\na\n\na\n",
		index: "b\n\n\n\na\n\na\nf0\nf1\nf2\nf3\nb\n\n\na\n\na\n",
		work:  "b\n\n\na\n\na\nf0\nf1\nf2\nf3\nb\n\n\na\nC\na\n",
	}})
	confirmedDiscard(t, r, "f.txt", "-S", "")
	wantState(t, r, "f.txt", trio{
		index: "b\n\n\n\na\n\na\nf0\nf1\nf2\nf3\nb\n\n\n\na\n\na\n",
		work:  "b\n\n\na\n\na\nf0\nf1\nf2\nf3\nb\n\n\n\na\nC\na\n",
	})
}

// An unstaged change next to the staged rows does not stop the discard, and it stays byte for byte.
func TestChangesDiscardStagedBesideAnUnstagedChange(t *testing.T) {
	t.Parallel()
	head := stageLines(20, nil)
	r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: stageLines(20, map[int]string{5: "X5"}), work: stageLines(20, map[int]string{5: "X5", 6: "W6"})}})
	h := changesView(t, r)
	h.openBody("m.txt")
	h.selectRows("-Sl05", "+SX5")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "m.txt", trio{index: head, work: stageLines(20, map[int]string{6: "W6"})})
}

// The staged removal comes back before the row that follows it, and the cursor goes to the row that stays after the selection.
func TestChangesDiscardStagedCursorShiftOfAStagedRemoval(t *testing.T) {
	t.Parallel()
	head := letters("a b c d e f g h i")
	idx := letters("a b c X Y e f g h i")
	r := trioRepo(t, map[string]trio{"f.txt": {head: head, index: idx, work: idx}})
	h := changesView(t, r)
	h.openBody("f.txt")
	h.selectRows("-Sd", "+SX")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "f.txt", trio{index: letters("a b c d Y e f g h i"), work: letters("a b c d Y e f g h i")})
	h.wantCursor("f.txt +SY")
}

func executableDeleted(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("x.sh", "one\ntwo\nthree\n")
	if err := os.Chmod(filepath.Join(r.Dir, "x.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Git("add", "x.sh")
	r.Commit("first")
	r.Git("rm", "-q", "x.sh")
	return r
}

// A file with the mode 100755 comes back with that mode, for all its rows and for some of them.
func TestChangesDiscardStagedRestoresAnExecutable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, from, to, want, msg string }{
		{"all rows", "-Sone", "-Sthree", "one\ntwo\nthree\n", "Discarded 3 lines"},
		{"one row", "-Stwo", "-Stwo", "two\n", "Discarded 1 line"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := executableDeleted(t)
			h := confirmedDiscard(t, r, "x.sh", tc.from, tc.to)
			h.wantExactMessage(tc.msg)
			if got := r.Git("ls-files", "-s", "x.sh"); !strings.HasPrefix(got, "100755 ") {
				t.Errorf("index entry %q", got)
			}
			fi, err := os.Lstat(filepath.Join(r.Dir, "x.sh"))
			if err != nil || fi.Mode().Perm()&0o100 == 0 {
				t.Errorf("working tree file %v, %v", fi, err)
			}
			if got := workOf(t, r, "x.sh"); got != tc.want {
				t.Errorf("working tree %q, want %q", got, tc.want)
			}
			if got := indexOf(t, r, "x.sh"); got != tc.want {
				t.Errorf("index %q, want %q", got, tc.want)
			}
		})
	}
}

// A file with the mode 100644 keeps that mode when it comes back, for some of its rows.
func TestChangesDiscardStagedRestoresSomeRowsOfARegularFile(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"d.txt": {head: "one\ntwo\nthree\n", index: absent, work: absent}})
	confirmedDiscard(t, r, "d.txt", "-Stwo", "-Stwo")
	wantState(t, r, "d.txt", trio{index: "two\n", work: "two\n"})
	if got := r.Git("ls-files", "-s", "d.txt"); !strings.HasPrefix(got, "100644 ") {
		t.Errorf("index entry %q", got)
	}
}
