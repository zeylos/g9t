package diffview

import (
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

func TestRemapSide(t *testing.T) {
	old := diff.File{Lines: []diff.Line{
		{Kind: diff.Removed, Old: 5},
		{Kind: diff.Removed, Old: 6},
		{Kind: diff.Context, Old: 7, New: 5},
	}}
	cur := diff.File{Lines: []diff.Line{
		{Kind: diff.Context, Old: 5, New: 5},
		{Kind: diff.Context, Old: 6, New: 6},
		{Kind: diff.Added, New: 9},
	}}
	for _, c := range []struct {
		name string
		at   int
		side Side
		want int
	}{
		{"removed row moves to the next row with a compare number", 0, SideCompare, 0},
		{"row with a compare number stays", 2, SideCompare, 0},
		{"base side matches the old number", 1, SideBase, 1},
	} {
		if got := remapSide(old, c.at, cur, c.side); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	gone := diff.File{Lines: []diff.Line{{Kind: diff.Context, Old: 20, New: 20}, {Kind: diff.Context, Old: 21, New: 21}}}
	if got := remapSide(old, 2, gone, SideCompare); got != 0 {
		t.Errorf("nearest following row: got %d, want 0", got)
	}
}
