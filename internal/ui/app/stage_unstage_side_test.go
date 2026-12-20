package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func sideLines(n int, drop func(int) bool) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if drop == nil || !drop(i) {
			fmt.Fprintf(&b, "L%05d\n", i)
		}
	}
	return b.String()
}

func sideRepo(t *testing.T, n int, drop func(int) bool) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("f.txt", sideLines(n, nil))
	r.Commit("first")
	r.Write("f.txt", sideLines(n, drop))
	return r
}

func sideView(t *testing.T, r *testutil.Repo, key string) *harness {
	t.Helper()
	var h *harness
	if key == "u" {
		h = stagedView(t, r)
	} else {
		h = newHarness(t, r, 120, 36)
	}
	h.openBody("f.txt")
	return h
}

func sideCursor(h *harness) string {
	h.t.Helper()
	d := h.diff()
	idx, ok := d.dv.CursorLine()
	if !ok {
		h.t.Fatalf("the cursor is not on a code line:\n%s", h.screen())
	}
	l := d.dv.File().Lines[idx]
	return fmt.Sprintf("%s %s", kindName(l.Kind), l.Text)
}

func selectRun(h *harness, first string, count int, key string) {
	h.t.Helper()
	h.goLine(diff.Removed, first)
	h.keys("V")
	for i := 1; i < count; i++ {
		h.keys("j")
	}
	h.doOp(key)
}

func TestSelectionLandsBeforeInPartialFileWithFarHunkBelow(t *testing.T) {
	t.Parallel()
	drop := func(i int) bool { return (i >= 100 && i <= 105) || i == 300 }
	for _, key := range []string{"s", "u"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			r := sideRepo(t, 21000, drop)
			h := sideView(t, r, key)
			selectRun(h, "L00101", 5, key)
			if got := sideCursor(h); got != "removed L00100" {
				t.Fatalf("the cursor is on %q, want removed L00100:\n%s", got, h.screen())
			}
			h.doOp(key)
			far, near := r.Git("diff", "-U0"), r.Git("diff", "--cached", "-U0")
			if key == "u" {
				far, near = near, far
			}
			if !strings.Contains(far, "-L00300") || strings.Contains(far, "-L00100") {
				t.Errorf("the second key did not act on the hunk at 100:\n%s", far)
			}
			if !strings.Contains(near, "-L00100") || strings.Contains(near, "-L00300") {
				t.Errorf("the other side holds the wrong lines:\n%s", near)
			}
		})
	}
}

func TestSelectionLandsOnFirstRemainingLineInPartialFileAsInFullFile(t *testing.T) {
	t.Parallel()
	drop := func(i int) bool { return i >= 98 && i <= 105 }
	for _, key := range []string{"s", "u"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			var got [2]string
			for i, n := range []int{400, 21000} {
				h := sideView(t, sideRepo(t, n, drop), key)
				selectRun(h, "L00101", 5, key)
				got[i] = sideCursor(h)
			}
			if got[0] != got[1] {
				t.Errorf("the cursor is on %q in the full file and on %q in the partial file", got[0], got[1])
			}
			if got[0] != "removed L00098" {
				t.Errorf("the cursor is on %q in the full file, want removed L00098", got[0])
			}
		})
	}
}

func TestSelectionOfLastHunkOfLastFileStaysAsPlainKeyDoes(t *testing.T) {
	t.Parallel()
	edit := map[int]string{2: "A2", 11: "A11", 12: "A12"}
	for _, key := range []string{"s", "u"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			var got, msg [2]string
			for i, sel := range []bool{false, true} {
				r := testutil.NewRepo(t)
				r.Write("f.txt", stageLines(12, nil))
				r.Commit("first")
				r.Write("f.txt", stageLines(12, edit))
				h := sideView(t, r, key)
				if sel {
					h.goLine(diff.Added, "A12")
					h.keys("V", "k", "k", "k")
				} else {
					h.goLine(diff.Removed, "l11")
				}
				h.doOp(key)
				got[i] = sideCursor(h)
				h.doOp(key)
				msg[i] = h.message()
			}
			if got[0] != got[1] {
				t.Errorf("the cursor is on %q after the plain key and on %q after the selection", got[0], got[1])
			}
			if msg[0] != msg[1] || msg[1] != "No hunk under the cursor" {
				t.Errorf("the second key shows %q after the plain key and %q after the selection", msg[0], msg[1])
			}
		})
	}
}
