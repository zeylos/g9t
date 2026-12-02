package diffview

import "github.com/zeylos/g9t/internal/diff"

// Side is the side of the diff whose line numbers hold the cursor after a reload.
type Side int

const (
	SideCompare Side = iota + 1
	SideBase
)

// KeepSide makes the next SetFile with keep hold the cursor on the same line number of the side. An action that changed the other side shifted the numbers of that side.
func (m *Model) KeepSide(s Side) { m.keepSide = s }

func sideNumber(l diff.Line, s Side) int {
	if l.Kind == diff.Gap {
		return 0
	}
	if s == SideBase {
		return l.Old
	}
	return l.New
}

// remapSide returns the index in f of the line that the cursor row of old shows. A row with no number on the side moves to the nearest following row that has one.
func remapSide(old diff.File, cur int, f diff.File, s Side) int {
	if len(f.Lines) == 0 {
		return -1
	}
	if cur < 0 || cur >= len(old.Lines) {
		return 0
	}
	n := 0
	for j := cur; j < len(old.Lines) && n == 0; j++ {
		n = sideNumber(old.Lines[j], s)
	}
	for j := cur - 1; j >= 0 && n == 0; j-- {
		n = sideNumber(old.Lines[j], s)
	}
	if n == 0 {
		return min(cur, len(f.Lines)-1)
	}
	next, last := -1, -1
	for i, l := range f.Lines {
		v := sideNumber(l, s)
		if v == 0 {
			continue
		}
		if v == n {
			return i
		}
		last = i
		if v > n && next < 0 {
			next = i
		}
	}
	if next >= 0 {
		return next
	}
	if last >= 0 {
		return last
	}
	return min(cur, len(f.Lines)-1)
}
