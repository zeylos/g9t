package diffview

import "github.com/zeylos/g9t/internal/diff"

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
		if m.file.Lines[i].Changed() {
			up = i
			break
		}
	}
	for i := idx; i < len(m.file.Lines); i++ {
		if m.file.Lines[i].Changed() {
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

// GoToRow moves the cursor to the line idx of the file when the view shows it. It never switches to the full file.
func (m *Model) GoToRow(idx int) bool {
	if idx < 0 || idx >= len(m.file.Lines) || m.file.Lines[idx].Kind == diff.Gap || m.lineRow[idx] < 0 {
		return false
	}
	m.goLine(idx, true)
	return true
}
