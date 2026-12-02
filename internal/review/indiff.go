package review

import "github.com/zeylos/g9t/internal/diff"

// LineSide tells which file a line number belongs to.
type LineSide int

const (
	// SideNew is an added or unchanged line: the number is the line of the new file.
	SideNew LineSide = iota
	// SideOld is a removed or unchanged line: the number is the line of the old file.
	SideOld
)

// forgeContext is the number of context lines around a change that a forge accepts a comment on.
const forgeContext = 3

// Placement is the result of InDiff.
type Placement struct {
	InDiff bool
	// OldLine and NewLine are the numbers of the last line of the range; 0 when the line does not exist on that side.
	OldLine, NewLine int
}

// InDiff tells whether a forge accepts an inline comment on the lines start..end of a side.
// All lines must be in one hunk of the diff with 3 lines of context. A diff with more context gives the same answer as a diff with 3.
func InDiff(f diff.File, side LineSide, start, end int) Placement {
	if f.Binary || start < 1 || end < start {
		return Placement{}
	}
	for _, seg := range segments(f) {
		if p, ok := inSegment(seg, side, start, end); ok {
			return p
		}
	}
	return Placement{}
}

func number(l diff.Line, side LineSide) int {
	if side == SideOld {
		return l.Old
	}
	return l.New
}

func segments(f diff.File) [][]diff.Line {
	var out [][]diff.Line
	for _, r := range diff.Fold(f, forgeContext) {
		from := r.Start
		for i := r.Start; i <= r.End; i++ {
			if i < r.End && f.Lines[i].Kind != diff.Gap {
				continue
			}
			if i > from {
				out = append(out, f.Lines[from:i])
			}
			from = i + 1
		}
	}
	return out
}

func inSegment(seg []diff.Line, side LineSide, start, end int) (Placement, bool) {
	lo, hi := 0, 0
	for _, l := range seg {
		n := number(l, side)
		if n == 0 {
			continue
		}
		if lo == 0 {
			lo = n
		}
		hi = n
	}
	if lo == 0 || start < lo || end > hi {
		return Placement{}, false
	}
	for _, l := range seg {
		if number(l, side) == end {
			return Placement{InDiff: true, OldLine: l.Old, NewLine: l.New}, true
		}
	}
	return Placement{}, false
}
