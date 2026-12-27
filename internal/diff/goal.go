package diff

import "slices"

// RowRef names a row of a file by a line number, so that a new read of the file can find the row again.
// A RowRef with Num 0 names a row of a file that has no numbered row: Off counts the rows from the start of the file.
type RowRef struct {
	Base bool // Num is a base line number; else it is a compare line number
	Num  int
	Off  int // rows from the row with the number to the named row: negative for a row before it
}

func rowNumber(l Line) (num int, base, ok bool) {
	switch {
	case l.Kind == Gap:
		return 0, false, false
	case l.New > 0:
		return l.New, false, true
	case l.Old > 0:
		return l.Old, true, true
	}
	return 0, false, false
}

// RefOf names the row idx. A row with no number is named from the next row that has one, or from the previous one when no such row follows.
// A file with no numbered row names its rows by their count from the start of the file.
// skip tells the rows that leave the file: they do not count in the offset. The row idx must not be one of them.
func RefOf(f File, idx int, skip func(i int) bool) (RowRef, bool) {
	if idx < 0 || idx >= len(f.Lines) {
		return RowRef{}, false
	}
	kept := func(i int) int {
		if skip != nil && skip(i) {
			return 0
		}
		return 1
	}
	off := 0
	for i := idx; i < len(f.Lines) && f.Lines[i].Kind != Gap; i++ {
		if num, base, ok := rowNumber(f.Lines[i]); ok {
			return RowRef{Base: base, Num: num, Off: -off}, true
		}
		off += kept(i)
	}
	off = 0
	for i := idx; i >= 0 && f.Lines[i].Kind != Gap; i-- {
		if num, base, ok := rowNumber(f.Lines[i]); ok {
			return RowRef{Base: base, Num: num, Off: off}, true
		}
		off += kept(i)
	}
	if slices.ContainsFunc(f.Lines, func(l Line) bool { _, _, ok := rowNumber(l); return ok }) {
		return RowRef{}, false
	}
	off = 0
	for i := 0; i < idx; i++ {
		off += kept(i)
	}
	return RowRef{Off: off}, true
}

// FindRow returns the index of the row that ref names.
func FindRow(f File, ref RowRef) (int, bool) {
	if ref.Num == 0 {
		return ref.Off, ref.Off >= 0 && ref.Off < len(f.Lines)
	}
	for i, l := range f.Lines {
		if l.Kind == Gap {
			continue
		}
		if (ref.Base && l.Old == ref.Num) || (!ref.Base && l.New == ref.Num) {
			at := i + ref.Off
			return at, at >= 0 && at < len(f.Lines)
		}
	}
	return 0, false
}

// usefulRow tells that row i is a changed row that an action takes, and that the action does not take it now: the row is outside r.
func usefulRow(f File, i int, r Range, takes func(Stage) bool) bool {
	return f.Lines[i].Changed() && takes(f.Lines[i].Stage) && (i < r.Start || i >= r.End)
}

func usefulIn(f File, h Hunk, r Range, takes func(Stage) bool) bool {
	for i := h.Start; i < h.End; i++ {
		if usefulRow(f, i, r, takes) {
			return true
		}
	}
	return false
}

// goalHunk returns the hunk of the changed row of r that the action leaves last (the first one, when back is true).
func goalHunk(f File, r Range, back bool) (Range, int, bool) {
	r = clamp(f, r)
	edge := -1
	for i := r.Start; i < r.End; i++ {
		if f.Lines[i].Changed() {
			if edge < 0 || !back {
				edge = i
			}
		}
	}
	if edge < 0 {
		return r, 0, false
	}
	at, ok := HunkAt(f, edge)
	return r, at, ok
}

func rowAfter(f File, h Hunk, r Range, takes func(Stage) bool) (int, bool) {
	for i := max(r.End, h.Start); i < h.End; i++ {
		if usefulRow(f, i, r, takes) {
			return i, true
		}
	}
	return 0, false
}

func rowBefore(f File, h Hunk, r Range, takes func(Stage) bool) (int, bool) {
	for i := min(r.Start, h.End) - 1; i >= h.Start; i-- {
		if usefulRow(f, i, r, takes) {
			return i, true
		}
	}
	return 0, false
}

// GoalRow returns the row where the cursor goes after an action on the range r of a merged file. takes tells the stages that the action takes: its rows stop being useful.
// Going forward it returns the first useful row after r in the hunk of the last changed row of r, else the start of the next hunk that has a useful row.
// Going back it returns the last useful row before r in the hunk of the first changed row of r, else the start of the previous hunk that has a useful row.
func GoalRow(f File, r Range, takes func(Stage) bool, back bool) (int, bool) {
	r, at, ok := goalHunk(f, r, back)
	if !ok {
		return 0, false
	}
	if back {
		if i, ok := rowBefore(f, f.Hunks[at], r, takes); ok {
			return i, true
		}
		for j := at - 1; j >= 0; j-- {
			if usefulIn(f, f.Hunks[j], r, takes) {
				return f.Hunks[j].Start, true
			}
		}
		return 0, false
	}
	if i, ok := rowAfter(f, f.Hunks[at], r, takes); ok {
		return i, true
	}
	for j := at + 1; j < len(f.Hunks); j++ {
		if usefulIn(f, f.Hunks[j], r, takes) {
			return f.Hunks[j].Start, true
		}
	}
	return 0, false
}

// OtherSideRow returns the nearest useful row of the hunk that GoalRow searches, on the side that GoalRow does not search:
// going forward, the last useful row before r; going back, the first useful row after r.
func OtherSideRow(f File, r Range, takes func(Stage) bool, back bool) (int, bool) {
	r, at, ok := goalHunk(f, r, back)
	if !ok {
		return 0, false
	}
	if back {
		return rowAfter(f, f.Hunks[at], r, takes)
	}
	return rowBefore(f, f.Hunks[at], r, takes)
}

// RepairRow returns the row for a goal row idx that an action does not take: the useful row nearest to idx in the direction of the action.
// Going forward it returns the first useful row after idx in its hunk, else the start of the next hunk that has a useful row.
// Going back it returns the last useful row before idx in its hunk, else the start of the previous hunk that has a useful row.
func RepairRow(f File, idx int, takes func(Stage) bool, back bool) (int, bool) {
	none := Range{}
	for n := range f.Hunks {
		j := n
		if back {
			j = len(f.Hunks) - 1 - n
		}
		h := f.Hunks[j]
		holds := h.Start <= idx && idx < h.End
		switch {
		case back && holds:
			if i, ok := rowBefore(f, h, Range{Start: idx, End: idx}, takes); ok {
				return i, true
			}
		case !back && holds:
			if i, ok := rowAfter(f, h, Range{Start: idx + 1, End: idx + 1}, takes); ok {
				return i, true
			}
		case back == (h.Start < idx) && usefulIn(f, h, none, takes):
			return h.Start, true
		}
	}
	return 0, false
}

// UsefulHunk returns the start of the first hunk (or the last one, when last is true) that has a row that an action takes.
func UsefulHunk(f File, takes func(Stage) bool, last bool) (int, bool) {
	none := Range{}
	for j := range f.Hunks {
		at := j
		if last {
			at = len(f.Hunks) - 1 - j
		}
		if usefulIn(f, f.Hunks[at], none, takes) {
			return f.Hunks[at].Start, true
		}
	}
	return 0, false
}
