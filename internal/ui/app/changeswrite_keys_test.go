package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// keysResult is what a run of keys leaves: the index of each file, the cursor and the message.
type keysResult struct {
	index  string
	cursor string
	msg    string
	// work and sel are set by typed: the working tree bytes and the selection of the open file.
	work string
	sel  string
}

// pressKeys opens the file, puts the cursor on the row and presses the keys, all at once or one by one with the end of each action.
func pressKeys(t testing.TB, r *testutil.Repo, path, row string, fast bool, ks ...string) (*harness, keysResult) {
	t.Helper()
	tt := t.(*testing.T)
	h := changesView(tt, r)
	h.openBody(path)
	if row != "" {
		h.goTo(row)
	}
	if fast {
		h.keysAtOnce(ks...)
		h.finishAllOps()
	} else {
		for _, k := range ks {
			h.keys(k)
			h.finishAllOps()
		}
	}
	return h, keysResult{index: r.Git("ls-files", "-s"), cursor: h.cursor(), msg: h.message()}
}

func TestChangesKeptKeysStageInOrder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		path string
		row  string
		keys []string
		// staged lists the files whose index must equal the working tree.
		staged []string
		// left lists the files that keep an unstaged change.
		left []string
	}{
		{"s s s", "a.txt", "-Ul03", []string{"s", "s", "s"}, []string{"a.txt"}, []string{"c.txt"}},
		{"S S S", "a.txt", "-Ul25", []string{"S", "S", "S"}, []string{"a.txt"}, []string{"c.txt"}},
		{"u u", "e.txt", "-Sl04", []string{"u", "u"}, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := cursorRepo(t)
			h := changesView(t, r)
			h.openBody(c.path)
			h.goTo(c.row)
			h.keysAtOnce(c.keys...)
			if len(h.a.kq) != len(c.keys)-1 {
				t.Fatalf("%d keys wait, want %d", len(h.a.kq), len(c.keys)-1)
			}
			h.finishAllOps()
			for _, p := range c.staged {
				wantState(t, r, p, trio{index: workOf(t, r, p)})
			}
			for _, p := range c.left {
				if got := indexOf(t, r, p); got != headOf(t, r, p) {
					t.Errorf("the index of %s changed", p)
				}
			}
			if c.name == "u u" {
				wantState(t, r, "e.txt", trio{index: headOf(t, r, "e.txt")})
			}
		})
	}
}

func TestChangesFastKeysGiveTheSameResultAsSlowKeys(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		path string
		row  string
		keys []string
	}{
		{"s s s", "a.txt", "-Ul03", []string{"s", "s", "s"}},
		{"S S S", "a.txt", "-Ul25", []string{"S", "S", "S"}},
		{"s J s", "a.txt", "-Ul03", []string{"s", "J", "s"}},
		{"s K s", "a.txt", "-Ul12", []string{"s", "K", "s"}},
		{"s then u on the same hunk", "a.txt", "-Ul03", []string{"s", "u"}},
		{"u s", "e.txt", "-Sl04", []string{"u", "s"}},
		{"s j j s", "a.txt", "-Ul03", []string{"s", "j", "j", "s"}},
		{"selection then s", "a.txt", "-Ul03", []string{"V", "j", "s", "s"}},
		{"selection then S", "a.txt", "-Ul25", []string{"V", "k", "S", "S"}},
		{"s u s u", "a.txt", "-Ul03", []string{"s", "u", "s", "u"}},
		{"page keys", "a.txt", "-Ul03", []string{"s", "<PageDown>", "s", "<PageUp>", "s"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, slow := pressKeys(t, cursorRepo(t), c.path, c.row, false, c.keys...)
			_, fast := pressKeys(t, cursorRepo(t), c.path, c.row, true, c.keys...)
			if fast != slow {
				t.Errorf("fast:\n%+v\nslow:\n%+v", fast, slow)
			}
		})
	}
}

// A kept key never acts on another file than the one it was typed for. The keys after a move to another file are dropped, as in the unstaged view.
func TestChangesBurstAcrossTheEndOfAFileDropsTheRest(t *testing.T) {
	t.Parallel()
	r := cursorRepo(t)
	h := changesView(t, r)
	h.openBody("a.txt")
	h.goTo("-Ul25")
	h.keysAtOnce("s", "s", "s")
	h.finishAllOps()
	if got := h.diff().path; got != "c.txt" {
		t.Fatalf("the screen shows %q", got)
	}
	wantState(t, r, "a.txt", trio{index: edits(30, map[int]string{25: "A25"})})
	wantState(t, r, "c.txt", trio{index: stageLines(30, nil)})
	if got := h.message(); !strings.HasSuffix(got, keysDroppedText) {
		t.Errorf("message %q, want the note about the dropped keys", got)
	}
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait", len(h.a.kq))
	}
	// Slow typing goes on in the next file.
	r2 := cursorRepo(t)
	pressKeys(t, r2, "a.txt", "-Ul25", false, "s", "s", "s")
	wantState(t, r2, "c.txt", trio{index: edits(30, map[int]string{4: "C4", 20: "C20"})})
}

func TestChangesDiscardIsNotKept(t *testing.T) {
	t.Parallel()
	r := cursorRepo(t)
	h := changesView(t, r)
	h.openBody("a.txt")
	h.goTo("-Ul03")
	h.keysAtOnce("s", "<C-x>")
	if _, ok := h.a.input.(*confirmState); ok {
		t.Fatal("the discard dialog opens while an action runs")
	}
	h.wantExactMessage("A git command runs")
	h.finishAllOps()
	wantState(t, r, "a.txt", trio{index: edits(30, map[int]string{3: "A3"})})
	wantState(t, r, "a.txt", trio{work: edits(30, map[int]string{3: "A3", 12: "A12", 25: "A25"})})
}

func TestChangesDiscardDialogIgnoresKeysInTheGrace(t *testing.T) {
	t.Parallel()
	r := cursorRepo(t)
	h := changesView(t, r)
	h.openBody("a.txt")
	h.goTo("-Ul03")
	h.keysAtOnce("<C-x>", "<Left>", "<CR>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("the dialog closed:\n%s", h.screen())
	}
	h.noOp()
	h.finishAllOps()
	wantState(t, r, "a.txt", trio{work: edits(30, map[int]string{3: "A3", 12: "A12", 25: "A25"})})
	h.keys("<CR>")
	h.finishAllOps()
	if _, ok := h.a.input.(*confirmState); ok {
		t.Error("the dialog stays open after <CR> on Cancel")
	}
	wantState(t, r, "a.txt", trio{work: edits(30, map[int]string{3: "A3", 12: "A12", 25: "A25"})})
	h.keys("<C-x>")
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "a.txt", trio{work: edits(30, map[int]string{12: "A12", 25: "A25"})})
}
