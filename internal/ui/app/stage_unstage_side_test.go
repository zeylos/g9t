package app

import (
	"fmt"
	"strings"
	"testing"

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
		h = allStagedChanges(t, r)
	} else {
		h = changesView(t, r)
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

// sideMark is the stage mark of the rows that the key acts on.
func sideMark(key string) string { return map[string]string{"s": "U", "u": "S"}[key] }

func selectRun(h *harness, first string, count int, key string) {
	h.t.Helper()
	h.goTo("-" + sideMark(key) + first)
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
			// D11: a hunk with a row for the key lies below, so the cursor goes there and not back to L00100.
			if got := sideCursor(h); got != "removed L00300" {
				t.Fatalf("the cursor is on %q, want removed L00300:\n%s", got, h.screen())
			}
			h.doOp(key)
			// The second key acts on the far hunk. The line L00100 stays on the first side.
			far, near := r.Git("diff", "-U0"), r.Git("diff", "--cached", "-U0")
			if key == "u" {
				far, near = near, far
			}
			if !strings.Contains(far, "-L00100") || strings.Contains(far, "-L00101") || strings.Contains(far, "-L00300") {
				t.Errorf("the second key did not act on the hunk at 300:\n%s", far)
			}
			for _, l := range []string{"-L00101", "-L00105", "-L00300"} {
				if !strings.Contains(near, l) || strings.Contains(near, "-L00100") {
					t.Errorf("the other side holds the wrong lines:\n%s", near)
					break
				}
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
			// Nothing remains after the selection and no hunk follows, so the cursor goes to the last useful row before it.
			if got[0] != "removed L00100" {
				t.Errorf("the cursor is on %q in the full file, want removed L00100", got[0])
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
				mark := sideMark(key)
				if sel {
					h.goTo("+" + mark + "A12")
					h.keys("V", "k", "k", "k")
				} else {
					h.goTo("-" + mark + "l11")
				}
				h.doOp(key)
				got[i] = sideCursor(h)
				h.doOp(key)
				msg[i] = h.message()
			}
			if got[0] != got[1] {
				t.Errorf("the cursor is on %q after the plain key and on %q after the selection", got[0], got[1])
			}
			want := "Nothing to " + map[string]string{"s": "stage", "u": "unstage"}[key] + " in this hunk"
			if msg[0] != msg[1] || msg[1] != want {
				t.Errorf("the second key shows %q after the plain key and %q after the selection", msg[0], msg[1])
			}
		})
	}
}
