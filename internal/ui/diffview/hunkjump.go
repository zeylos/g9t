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
