package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
)

// twoFiles has a.txt with one hunk and b.txt with hunks at lines 10 and 40.
func twoFiles(t *testing.T) *testutil.Repo {
	r := testutil.NewRepo(t)
	var b, c strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "%d\n", i)
		if i == 10 || i == 40 {
			fmt.Fprintf(&c, "B%d\n", i)
		} else {
			fmt.Fprintf(&c, "%d\n", i)
		}
	}
	r.Write("a.txt", "a1\na2\na3\n")
	r.Write("b.txt", b.String())
	r.Commit("init")
	r.Write("a.txt", "a1\nA2\na3\n")
	r.Write("b.txt", c.String())
	return r
}

// twoTwo has a.txt and b.txt with hunks at lines 10 and 40.
func twoTwo(t *testing.T) *testutil.Repo {
	r := testutil.NewRepo(t)
	var b, c strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "%d\n", i)
		if i == 10 || i == 40 {
			fmt.Fprintf(&c, "X%d\n", i)
		} else {
			fmt.Fprintf(&c, "%d\n", i)
		}
	}
	r.Write("a.txt", b.String())
	r.Write("b.txt", b.String())
	r.Commit("init")
	r.Write("a.txt", c.String())
	r.Write("b.txt", strings.ReplaceAll(c.String(), "X", "Y"))
	return r
}

func wantNote(t *testing.T, h *harness, prefix string) {
	t.Helper()
	m := h.message()
	if !strings.HasPrefix(m, prefix) || !strings.HasSuffix(m, keysDroppedText) {
		t.Errorf("message %q, want %q then the note", m, prefix)
	}
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait", len(h.a.kq))
	}
}

func TestKeyQueueDropsKeysForAnotherFile(t *testing.T) {
	t.Parallel()
	r := twoFiles(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.keys("s", "J", "s")
	h.finishAllOps()
	if h.diff().path != "b.txt" {
		t.Fatalf("the view shows %q", h.diff().path)
	}
	wantNote(t, h, "Staged hunk (2 lines).")
	if got := cachedText(r); strings.Contains(got, "b.txt") {
		t.Errorf("b.txt is staged:\n%s", got)
	}
}

func TestKeyQueueStopsWhenMotionChangesFile(t *testing.T) {
	t.Parallel()
	r := twoTwo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.keys("s", "J", "J", "s")
	h.finishAllOps()
	wantNote(t, h, "Staged hunk (2 lines).")
	got := cachedText(r)
	if !strings.Contains(got, "+X10") || strings.Contains(got, "X40") || strings.Contains(got, "Y") {
		t.Errorf("wrong index:\n%s", got)
	}
}

func TestKeyQueueTreeKeysReplay(t *testing.T) {
	t.Parallel()
	r := twoTwo(t)
	h := changesView(t, r)
	h.treeAt("a.txt")
	h.keys("s", "j", "s")
	h.finishAllOps()
	got := cachedText(r)
	if !strings.Contains(got, "a.txt") || !strings.Contains(got, "b.txt") {
		t.Errorf("both files must be staged:\n%s", got)
	}
	wantState(t, r, "a.txt", trio{index: workOf(t, r, "a.txt")})
	wantState(t, r, "b.txt", trio{index: workOf(t, r, "b.txt")})
	// The staged file stays in the view and under the tree cursor, so a second s on it warns.
	r2 := twoTwo(t)
	h = changesView(t, r2)
	h.treeAt("a.txt")
	h.keys("s", "s")
	h.finishAllOps()
	h.wantExactMessage("Nothing to stage in this file")
	if got := cachedText(r2); strings.Contains(got, "b.txt") {
		t.Errorf("b.txt is staged:\n%s", got)
	}
}

func TestKeyQueueDropsKeysOnPaneChange(t *testing.T) {
	t.Parallel()
	r := twoTwo(t)
	h := changesView(t, r)
	h.openBody("a.txt")
	h.keys("s", "s")
	h.a.setFocusBody(false)
	h.finishAllOps()
	wantNote(t, h, "Staged hunk (2 lines).")
	if got := cachedText(r); strings.Contains(got, "b.txt") || strings.Contains(got, "X40") {
		t.Errorf("b.txt is staged:\n%s", got)
	}
}

func clickTree(h *harness, row int) {
	h.t.Helper()
	tr := h.a.rects.tree
	m := tea.Mouse{X: tr.X + 2, Y: tr.Y + row, Button: tea.MouseLeft}
	h.send(tea.MouseClickMsg(m))
	h.send(tea.MouseReleaseMsg(m))
}

func TestKeyQueueClickDropsKeys(t *testing.T) {
	t.Parallel()
	r := twoTwo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.keys("s", "s")
	if len(h.a.kq) != 1 {
		t.Fatalf("%d keys wait", len(h.a.kq))
	}
	clickTree(h, 1)
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait after the click", len(h.a.kq))
	}
	h.finishAllOps()
	if got := cachedText(r); strings.Contains(got, "b.txt") || strings.Contains(got, "X40") {
		t.Errorf("a waiting key ran:\n%s", got)
	}
	if m := h.message(); !strings.HasSuffix(m, keysDroppedText) {
		t.Errorf("message %q", m)
	}
}

func TestKeyQueueWheelDropsKeys(t *testing.T) {
	t.Parallel()
	r := twoTwo(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("a.txt")
	h.keys("s", "s")
	b := h.a.rects.body
	h.send(tea.MouseWheelMsg(tea.Mouse{X: b.X + 2, Y: b.Y + 2, Button: tea.MouseWheelDown}))
	if len(h.a.kq) != 0 {
		t.Errorf("%d keys wait after the wheel", len(h.a.kq))
	}
	h.finishAllOps()
	if m := h.message(); !strings.HasSuffix(m, keysDroppedText) {
		t.Errorf("message %q", m)
	}
}

func TestKeyQueueStopQuestionNamesDroppedKeys(t *testing.T) {
	t.Parallel()
	r := sixHunks(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("f.txt")
	h.keys("s", "J", "<C-c>")
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("no question:\n%s", h.screen())
	}
	if len(h.a.kq) != 0 || !strings.HasSuffix(h.message(), keysDroppedText) {
		t.Errorf("%d keys wait, message %q", len(h.a.kq), h.message())
	}
}

func TestKeyQueueMessagesNameTheFile(t *testing.T) {
	t.Parallel()
	r := twoFiles(t)
	h := newHarness(t, r, 120, 36)
	h.openBody("b.txt")
	h.doOp("s")
	h.wantExactMessage("Staged hunk (2 lines)")
	// The message of a hunk does not name the file. The message of a file does.
	h.treeAt("a.txt")
	h.doOp("s")
	h.wantExactMessage("Staged a.txt")
}
