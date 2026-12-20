package diffview

import "github.com/zeylos/g9t/internal/diff"

// GoToHunkAtNewLine moves the cursor to the start of the last hunk that ends before the compare-side line n.
// With n at 0, it moves to the last hunk.
func (m *Model) GoToHunkAtNewLine(n int) bool {
	if n <= 0 {
		if len(m.file.Hunks) == 0 {
			return false
		}
		m.GoToLastHunk()
		return true
	}
	idx := m.indexOfNewLine(n)
	if idx < 0 {
		return false
	}
	start := -1
	for _, h := range m.file.Hunks {
		if h.End <= idx {
			start = h.Start
		}
	}
	if start < 0 {
		return false
	}
	m.showLine(start)
	m.goLine(start, true)
	return true
}

// GoToChangeBefore moves the cursor to the line that is back lines above the compare-side line n.
// With n at 0, the end of the last hunk replaces that line.
func (m *Model) GoToChangeBefore(n, back int) bool {
	var idx int
	switch {
	case n > 0:
		idx = m.indexOfNewLine(n)
	case len(m.file.Hunks) > 0:
		idx = m.file.Hunks[len(m.file.Hunks)-1].End
	default:
		idx = -1
	}
	if idx < 0 {
		return false
	}
	idx -= back
	if idx < 0 || idx >= len(m.file.Lines) {
		return false
	}
	m.showLine(idx)
	m.goLine(idx, true)
	return true
}

func (m *Model) indexOfNewLine(n int) int {
	for i, l := range m.file.Lines {
		if l.New == n && l.Kind != diff.Gap {
			return i
		}
	}
	return -1
}

// rowOfPlace returns the index of the line that is down lines below the compare-side line n. With n at 0, down is the index.
func (m *Model) rowOfPlace(n, down int) (int, bool) {
	idx := down
	if n > 0 {
		if idx = m.indexOfNewLine(n); idx < 0 {
			return 0, false
		}
		idx += down
	}
	if idx < 0 || len(m.file.Lines) == 0 {
		return 0, false
	}
	return min(idx, len(m.file.Lines)-1), true
}

func changedLine(l diff.Line) bool { return l.Kind == diff.Added || l.Kind == diff.Removed }

// rowPos is the compare-side position of the line idx: its number, plus 0.5 when it has none or follows a line with a number.
func (m *Model) rowPos(idx int) float64 {
	for i := idx; i >= 0; i-- {
		if l := m.file.Lines[i]; l.New > 0 && l.Kind != diff.Gap {
			if i == idx {
				return float64(l.New)
			}
			return float64(l.New) + 0.5
		}
	}
	return 0.5
}

// GoToChangeAt moves the cursor to the place (n, down) when an added or removed line is there and the line is not below the compare-side line limit, or just after it when limitAfter is true.
// Git can realign lines, so the place can drift below the acted lines. A limit at 0 means no limit.
// When the place is not in the file, it keeps the cursor and tells whether the cursor is on a changed line.
func (m *Model) GoToChangeAt(n, down, limit int, limitAfter bool) bool {
	idx, ok := m.rowOfPlace(n, down)
	if !ok {
		c, on := m.CursorLine()
		return on && changedLine(m.file.Lines[c])
	}
	if limit > 0 {
		top := float64(limit)
		if limitAfter {
			top += 0.5
		}
		if m.rowPos(idx) > top {
			return false
		}
	}
	if !changedLine(m.file.Lines[idx]) {
		return false
	}
	m.showLine(idx)
	m.goLine(idx, true)
	return true
}

// GoToHunkAbove moves the cursor to the hunk that K reaches from the place (n, down).
// It returns false, and keeps the cursor, when no hunk lies above the place.
// When the place is not in the file, it keeps a cursor on a changed line, else it uses the cursor line as the place.
func (m *Model) GoToHunkAbove(n, down int) bool {
	idx, ok := m.rowOfPlace(n, down)
	if !ok {
		c, on := m.CursorLine()
		if !on || changedLine(m.file.Lines[c]) {
			return true
		}
		idx = c
	}
	start, found := diff.PrevHunk(m.file, idx)
	if !found {
		return false
	}
	m.showLine(start)
	m.goLine(start, true)
	return true
}

// OnChange tells whether the cursor is on an added or removed line.
func (m *Model) OnChange() bool {
	c, on := m.CursorLine()
	return on && changedLine(m.file.Lines[c])
}

// GoToChangeNear moves the cursor to the changed line nearest to the place (n, down), by distance in rows.
// At equal distance, it takes the line above when above is set, else the line below. A line at the place counts as below.
// When the place is not in the file, the cursor line replaces it. It returns false, and keeps the cursor, when the file has no changed line.
func (m *Model) GoToChangeNear(n, down int, above bool) bool {
	idx, ok := m.rowOfPlace(n, down)
	if !ok {
		if idx, ok = m.CursorLine(); !ok {
			return false
		}
	}
	idx = min(idx, len(m.file.Lines))
	up, dn := -1, -1
	for i := idx - 1; i >= 0; i-- {
		if changedLine(m.file.Lines[i]) {
			up = i
			break
		}
	}
	for i := idx; i < len(m.file.Lines); i++ {
		if changedLine(m.file.Lines[i]) {
			dn = i
			break
		}
	}
	at := dn
	if up >= 0 && (dn < 0 || idx-up < dn-idx || idx-up == dn-idx && above) {
		at = up
	}
	if at < 0 {
		return false
	}
	m.showLine(at)
	m.goLine(at, true)
	return true
}
