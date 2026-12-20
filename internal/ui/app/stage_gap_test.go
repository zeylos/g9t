package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

func gapFile() diff.File {
	return diff.File{
		Partial: true,
		Lines: []diff.Line{
			{Kind: diff.Gap},
			{Kind: diff.Removed, Old: 3},
			{Kind: diff.Removed, Old: 4},
			{Kind: diff.Gap},
			{Kind: diff.Removed, Old: 9},
			{Kind: diff.Gap},
			{Kind: diff.Added, New: 20},
		},
		Hunks: []diff.Hunk{{Start: 1, End: 3}, {Start: 4, End: 5}, {Start: 6, End: 7}},
	}
}

func TestNextHunkAfterCountsGapAndDeletionOnlyHunk(t *testing.T) {
	t.Parallel()
	f := gapFile()
	n := nextHunkAfter(f, "a", effect{f: f, r: diff.Range{Start: 1, End: 3}})
	if n.line != 20 || n.back != 2 || !n.remaining {
		t.Fatalf("anchor %+v, want line 20 and back 2", *n)
	}
	// After the stage the first hunk is gone: Gap, Removed, Gap, Added.
	if got := 3 - n.back; got != 1 {
		t.Errorf("the anchor resolves to row %d, want the removed row 1", got)
	}
}

func TestRemainingAfterNeverEndsOnGap(t *testing.T) {
	t.Parallel()
	f := gapFile()
	n := remainingAfter(f, "a", effect{f: f, r: diff.Range{Start: 1, End: 2}})
	if n == nil || n.line != 20 || !n.remaining {
		t.Fatalf("anchor %+v", n)
	}
	// Staged: index 1. Left: Gap(0) Removed(old 4) Gap Removed Gap Added; the added line is at row 5.
	if row := 5 - n.back; row != 1 {
		t.Errorf("the anchor resolves to row %d, want the removed row 1 (back %d)", row, n.back)
	}
}

func TestNextHunkAfterWithoutGapKeepsHunkSearch(t *testing.T) {
	t.Parallel()
	f := diff.File{
		Lines: []diff.Line{
			{Kind: diff.Removed, Old: 1},
			{Kind: diff.Context, Old: 2, New: 1},
			{Kind: diff.Removed, Old: 3},
			{Kind: diff.Context, Old: 4, New: 2},
		},
		Hunks: []diff.Hunk{{Start: 0, End: 1}, {Start: 2, End: 3}},
	}
	n := nextHunkAfter(f, "a", effect{f: f, r: diff.Range{Start: 0, End: 1}})
	if n.line != 2 || n.remaining || n.back != 0 {
		t.Errorf("anchor %+v", *n)
	}
}
