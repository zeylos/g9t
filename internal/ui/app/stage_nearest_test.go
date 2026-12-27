package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/testutil"
)

func TestSelectionLandsOnNearestChangeWhenGitMovesRepeatedLines(t *testing.T) {
	short := "a\nb\nc\nd\ne\nf\ng\nh\nx\ni\n"
	long := "a\nb\nc\nd\ne\nf\ng\nh\nx\nx\nx\nx\ni\n"
	short3 := "a\nb\nc\nd\ne\nf\ng\nh\nx\nx\nx\ni\n"
	cases := []struct {
		key, base, work string
		kind            diff.Kind
		stage           stageKind
	}{
		{"s", short, "A" + long[1:], diff.Added, doStage},
		{"u", "A" + long[1:], short, diff.Removed, doUnstage},
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			r := testutil.NewRepo(t)
			r.Write("f.txt", c.base)
			r.Commit("first")
			r.Write("f.txt", c.work)
			var h *harness
			if c.key == "u" {
				h = stagedView(t, r)
			} else {
				h = newHarness(t, r, 120, 36)
			}
			h.openBody("f.txt")
			h.keys("gg")
			seen := 0
			for i := 0; i < 40 && seen < 2; i++ {
				idx, _ := h.diff().dv.CursorLine()
				if l := h.diff().dv.File().Lines[idx]; l.Kind == c.kind && l.Text == "x" {
					if seen++; seen == 2 {
						break
					}
				}
				h.keys("j")
			}
			h.keys("V", "j")
			before := h.takeSelection()
			h.doOp(c.key)
			d := h.diff()
			idx, ok := d.dv.CursorLine()
			if !ok {
				t.Fatalf("the cursor is not on a code line:\n%s", h.screen())
			}
			// The goal is the changed row above the selection. Git moved the stage onto it, so the cursor goes to the first row that remains after it.
			if want := before.rng.End - 1; idx != want {
				t.Errorf("cursor on row %d (%s), want row %d", idx, cursorLine(h), want)
			}
			if l := d.dv.File().Lines[idx]; l.Kind != c.kind || l.Text != "x" {
				t.Errorf("cursor on %s, want the remaining %s x", cursorLine(h), kindName(c.kind))
			}
			h.wantUsefulCursor(c.stage)
			wantState(t, r, "f.txt", trio{index: short3})
			h.wantRealigned(before)
		})
	}
}
