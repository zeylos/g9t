package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

// gapRepo has a partial file: a hunk of two removed rows, a deletion-only hunk and a hunk that adds a row, each one after a Gap row.
func gapRepo(t *testing.T) *harness {
	t.Helper()
	r := trioRepo(t, map[string]trio{"big.txt": {
		head:  stageLines(20100, nil),
		index: stageLines(20100, nil),
		work:  stageLines(20100, map[int]string{10: "", 11: "", 9000: "", 20050: "W"}),
	}})
	h := changesView(t, r)
	h.openBody("big.txt")
	if f := h.diff().dv.File(); !f.Partial {
		t.Fatal("the file is not partial")
	}
	return h
}

func (h *harness) wantNoGapCursor() {
	h.t.Helper()
	d := h.diff()
	if idx, ok := d.dv.CursorLine(); !ok || d.dv.File().Lines[idx].Kind == diff.Gap {
		h.t.Errorf("the cursor is on a Gap row or on no row (%d, %v)", idx, ok)
	}
}

func TestNextHunkAfterCountsGapAndDeletionOnlyHunk(t *testing.T) {
	t.Parallel()
	h := gapRepo(t)
	h.goTo("-Ul10")
	h.doOp("s")
	h.wantExactMessage("Staged hunk (2 lines)")
	h.wantCursor("big.txt -Ul9000")
	h.wantNoGapCursor()
	h.doOp("s")
	h.wantCursor("big.txt -Ul20050")
}

func TestRemainingAfterNeverEndsOnGap(t *testing.T) {
	t.Parallel()
	h := gapRepo(t)
	h.selectRows("-Ul10", "-Ul10")
	h.doOp("s")
	h.wantExactMessage("Staged 1 line")
	h.wantCursor("big.txt -Ul11")
	h.wantNoGapCursor()
	h.selectRows("-Ul9000", "-Ul9000")
	h.doOp("S")
	h.wantCursor("big.txt -Sl10")
	h.wantNoGapCursor()
}

func TestNextHunkAfterWithoutGapKeepsHunkSearch(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"f.txt": {head: stageLines(4, nil), index: stageLines(4, nil), work: stageLines(4, map[int]string{1: "", 3: ""})}})
	h := changesView(t, r)
	h.openBody("f.txt")
	if got := h.rows(); len(got) != 4 {
		t.Fatalf("rows %q", got)
	}
	h.goTo("-Ul01")
	h.doOp("s")
	h.wantCursor("f.txt -Ul03")
}
