package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/testutil"
)

const stagedTitle = "Discard staged lines?"

func TestChangesDiscardStagedLines(t *testing.T) {
	t.Parallel()
	head := stageLines(20, nil)
	adds := stageLines(20, map[int]string{5: "l05\nA1\nA2\nA3"})
	cases := []writeCase{
		{name: "hunk of staged adds", files: map[string]trio{"m.txt": {head: head, index: adds, work: adds}}, at: "+SA1",
			msg: "Discarded hunk (3 lines)", want: map[string]trio{"m.txt": {index: head, work: head}}},
		{name: "hunk of staged removals", at: "-Sl05",
			files: map[string]trio{"m.txt": {head: head, index: stageLines(20, map[int]string{5: "", 6: ""}), work: stageLines(20, map[int]string{5: "", 6: ""})}},
			msg:   "Discarded hunk (2 lines)", want: map[string]trio{"m.txt": {index: head, work: head}}},
		{name: "hunk of a staged add and a staged removal", at: "+SX5",
			files: map[string]trio{"m.txt": {head: head, index: stageLines(20, map[int]string{5: "X5"}), work: stageLines(20, map[int]string{5: "X5"})}},
			msg:   "Discarded hunk (2 lines)", want: map[string]trio{"m.txt": {index: head, work: head}}},
		{name: "selection of some staged rows", files: map[string]trio{"m.txt": {head: head, index: adds, work: adds}}, at: "+SA1", to: "+SA2",
			msg:  "Discarded 2 lines",
			want: map[string]trio{"m.txt": {index: stageLines(20, map[int]string{5: "l05\nA3"}), work: stageLines(20, map[int]string{5: "l05\nA3"})}}},
		{name: "selection of the middle row", files: map[string]trio{"m.txt": {head: head, index: adds, work: adds}}, at: "+SA2", to: "+SA2",
			msg:  "Discarded 1 line",
			want: map[string]trio{"m.txt": {index: stageLines(20, map[int]string{5: "l05\nA1\nA3"}), work: stageLines(20, map[int]string{5: "l05\nA1\nA3"})}}},
		{name: "unstaged rows elsewhere stay byte for byte", files: map[string]trio{"m.txt": mixedFile()}, at: "+SS3",
			msg:  "Discarded hunk (2 lines)",
			want: map[string]trio{"m.txt": {index: mixedIndex(map[int]string{10: "S10"}), work: stageLines(20, map[int]string{10: "W10", 15: "W15", 18: ""})}}},
		{name: "a range with a staged and an unstaged row runs level 1", files: map[string]trio{"m.txt": mixedFile()}, at: "+SS3", to: "+UW10",
			title: "Discard?", msg: "Discarded 2 lines",
			want: map[string]trio{"m.txt": {index: mixedIndex(map[int]string{3: "S3", 10: "S10"}), work: stageLines(20, map[int]string{3: "S3", 10: "S10", 15: "W15", 18: ""})}}},
		{name: "a range with a staged and an index only row runs level 1", files: map[string]trio{"m.txt": mixedFile()}, at: "-Sl10", to: "-IS10",
			title: "Discard?", msg: "Discarded 1 line",
			want: map[string]trio{"m.txt": {work: stageLines(20, map[int]string{3: "S3", 10: "S10\nW10", 15: "W15", 18: ""})}}},
		{name: "staged added file, every row", files: map[string]trio{"a.txt": {head: absent, index: "one\ntwo\n", work: "one\ntwo\n"}}, open: "a.txt", at: "+Sone",
			msg: "Discarded hunk (2 lines)", want: map[string]trio{"a.txt": {index: absent, work: absent}}},
		{name: "staged added file, one row", files: map[string]trio{"a.txt": {head: absent, index: "one\ntwo\n", work: "one\ntwo\n"}}, open: "a.txt", at: "+Stwo", to: "+Stwo",
			msg: "Discarded 1 line", want: map[string]trio{"a.txt": {index: "one\n", work: "one\n"}}},
		{name: "staged deleted file", files: map[string]trio{"a.txt": {head: "one\ntwo\n", index: absent, work: absent}}, open: "a.txt", at: "-Sone",
			msg: "Discarded hunk (2 lines)", want: map[string]trio{"a.txt": {index: "one\ntwo\n", work: "one\ntwo\n"}}},
		{name: "no final newline in the index", files: map[string]trio{"a.txt": {head: "a\nb\n", index: "a\nb\nc", work: "a\nb\nc"}}, open: "a.txt", at: "+Sc",
			msg: "Discarded hunk (1 line)", want: map[string]trio{"a.txt": {index: "a\nb\n", work: "a\nb\n"}}},
		{name: "no final newline in HEAD", files: map[string]trio{"a.txt": {head: "a\nb", index: "a\nb\nc\n", work: "a\nb\nc\n"}}, open: "a.txt", at: "+Sc",
			msg: "Discarded hunk (3 lines)", want: map[string]trio{"a.txt": {index: "a\nb", work: "a\nb"}}},
		{name: "lines with CRLF", files: map[string]trio{"a.txt": {head: "a\r\nb\r\nc\r\n", index: "a\r\nX\r\nb\r\nc\r\n", work: "a\r\nX\r\nb\r\nc\r\n"}}, open: "a.txt", at: "+SX",
			msg: "Discarded hunk (1 line)", want: map[string]trio{"a.txt": {index: "a\r\nb\r\nc\r\n", work: "a\r\nb\r\nc\r\n"}}},
	}
	for _, c := range cases {
		if c.files == nil {
			c.files = map[string]trio{"m.txt": mixedFile()}
		}
		if c.open == "" {
			c.open = "m.txt"
		}
		if c.title == "" {
			c.title = stagedTitle
		}
		c.keys = []string{"<C-x>"}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runWriteCase(t, c)
		})
	}
}

// An unstaged change next to the staged rows does not stop the discard, and the unstaged line stays byte for byte.
func TestChangesDiscardStagedKeepsAnUnstagedNeighbour(t *testing.T) {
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
	h.wantExactMessage("Discarded 2 lines")
}

func TestChangesDiscardStagedDialog(t *testing.T) {
	t.Parallel()
	head := stageLines(20, nil)
	adds := stageLines(20, map[int]string{5: "l05\nA1\nA2\nA3", 9: "B9"})
	r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: adds, work: adds}})
	h := changesView(t, r)
	h.openBody("m.txt")
	h.goTo("+SA1")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle, "m.txt", "the hunk at line 6", "3 added lines", "These lines leave the index and the working tree.")
	h.wantButtons("Cancel", "Discard")
	h.noOp()
	h.keys("n")
	h.noOp()
	wantState(t, r, "m.txt", trio{head: head, index: adds, work: adds})

	h.selectRows("+SA1", "+SA2")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle, "m.txt", "lines 6-7", "2 added lines", "These lines leave the index and the working tree.")
	h.keys("<Esc>")
	h.noOp()
	wantState(t, r, "m.txt", trio{head: head, index: adds, work: adds})

	h.keys("<Esc>")
	h.goTo("-Sl09")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle, "the hunk at line 12", "1 added line, 1 removed line")
}

func TestChangesDiscardStagedWaitsForTheGrace(t *testing.T) {
	t.Parallel()
	head := stageLines(20, nil)
	adds := stageLines(20, map[int]string{5: "l05\nA1"})
	for _, seq := range graceSequences {
		t.Run(strings.Join(seq, " "), func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: adds, work: adds}})
			h, clock := graceHarness(t, r)
			h.openChanges()
			h.openBody("m.txt")
			h.goTo("+SA1")
			h.run(h.hold(keyMsg("<C-x>")))
			cs, ok := h.a.input.(*confirmState)
			if !ok {
				t.Fatalf("input = %T", h.a.input)
			}
			h.keysAtOnce(seq...)
			if h.a.input != inputState(cs) {
				t.Fatalf("the keys changed the input state: %T", h.a.input)
			}
			h.noOp()
			wantState(t, r, "m.txt", trio{head: head, index: adds, work: adds})
			*clock = clock.Add(time.Second)
			h.keysAtOnce("<CR>")
			if h.a.input != nil {
				t.Errorf("the focus did not stay on Cancel: %T", h.a.input)
			}
			h.noOp()
			wantState(t, r, "m.txt", trio{head: head, index: adds, work: adds})
		})
	}
}

func TestChangesDiscardStagedKeepsTheCursor(t *testing.T) {
	t.Parallel()
	head := stageLines(20, nil)
	adds := stageLines(20, map[int]string{5: "l05\nA1\nA2\nA3", 15: "W15"})
	removes := stageLines(20, map[int]string{5: "", 15: "W15"})
	cases := []struct {
		name  string
		index string
		work  string
		at    string
		want  string
	}{
		{"on the middle of staged adds", adds, adds, "+SA2", "m.txt  l06"},
		{"on the last staged add", adds, adds, "+SA3", "m.txt  l06"},
		{"on a staged removal that comes back", removes, removes, "-Sl05", "m.txt  l05"},
		{"on a context row after the hunk", adds, adds, " l07", "m.txt  l07"},
		{"on a context row before the hunk", adds, adds, " l04", "m.txt  l04"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: c.index, work: c.work}})
			h := changesView(t, r)
			h.openBody("m.txt")
			h.goTo(c.at)
			h.keys("<C-x>")
			h.wantDialog(stagedTitle)
			h.keys("y")
			h.finishAllOps()
			h.wantCursor(c.want)
		})
	}
}

// A discard that leaves staged rows in the same hunk keeps the cursor on the row that stays, with the new working tree number.
func TestChangesDiscardStagedCursorAfterOtherRows(t *testing.T) {
	t.Parallel()
	head := stageLines(20, nil)
	adds := stageLines(20, map[int]string{5: "l05\nA1\nA2\nA3", 15: "W15"})
	r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: adds, work: adds}})
	h := changesView(t, r)
	h.openBody("m.txt")
	h.selectRows("+SA1", "+SA2")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	h.wantCursor("m.txt +SA3")
	h.goTo("+SW15")
	h.wantCursor("m.txt +SW15")
}

func TestChangesDiscardStagedOnSpecialFiles(t *testing.T) {
	t.Parallel()
	t.Run("a staged deleted executable comes back with its mode", func(t *testing.T) {
		t.Parallel()
		r := executableDeleted(t)
		h := confirmedDiscard(t, r, "x.sh", "-Sone", "")
		h.wantExactMessage("Discarded hunk (3 lines)")
		if got := r.Git("ls-files", "-s", "x.sh"); !strings.HasPrefix(got, "100755 ") {
			t.Errorf("index entry %q", got)
		}
	})
	t.Run("a staged mode change keeps its mode", func(t *testing.T) {
		t.Parallel()
		r := testutil.NewRepo(t)
		r.Write("x.sh", "a\nb\nc\nd\n")
		r.Commit("first")
		r.Write("x.sh", "a\nb\nX\nc\nd\n")
		if err := os.Chmod(filepath.Join(r.Dir, "x.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		r.Git("add", "x.sh")
		h := changesView(t, r)
		h.openBody("x.sh")
		h.goTo("+SX")
		h.keys("<C-x>")
		h.wantDialog(stagedTitle)
		h.keys("y")
		h.finishAllOps()
		wantState(t, r, "x.sh", trio{head: "a\nb\nc\nd\n", index: "a\nb\nc\nd\n", work: "a\nb\nc\nd\n"})
		if got := r.Git("ls-files", "-s", "x.sh"); !strings.HasPrefix(got, "100755 ") {
			t.Errorf("index entry %q", got)
		}
	})
	t.Run("a staged rename with an edit", func(t *testing.T) {
		t.Parallel()
		r := testutil.NewRepo(t)
		r.Write("old.txt", stageLines(12, nil))
		r.Commit("first")
		r.Git("mv", "old.txt", "new.txt")
		r.Write("new.txt", stageLines(12, map[int]string{6: "X6"}))
		r.Git("add", "new.txt")
		h := changesView(t, r)
		h.openBody("new.txt")
		h.goTo("+SX6")
		h.keys("<C-x>")
		h.wantDialog(stagedTitle)
		h.keys("y")
		h.finishAllOps()
		wantState(t, r, "new.txt", trio{head: absent, index: stageLines(12, nil), work: stageLines(12, nil)})
		if got := r.Git("status", "--porcelain"); got != "R  old.txt -> new.txt" {
			t.Errorf("status %q", got)
		}
	})
}
