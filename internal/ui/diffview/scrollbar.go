package diffview

import "strings"

const (
	barMinWidth = 2
	barTrack    = "│"
	barThumb    = "┃"
)

// barWidth returns the columns that the scrollbar takes from a component of that width.
func barWidth(width int) int {
	if width < barMinWidth {
		return 0
	}
	return 1
}

// thumbSpan returns the first row and the number of rows of the scrollbar thumb. A size of 0 means no thumb: all rows fit in the viewport.
// The thumb touches the top only at offset 0 and the bottom only at the last offset, when the height allows it.
func thumbSpan(total, height, offset int) (start, size int) {
	if height <= 0 || total <= height {
		return 0, 0
	}
	last := total - height
	offset = max(0, min(offset, last))
	size = max(1, height*height/total)
	if height >= 3 {
		size = min(size, height-2)
	}
	free := height - size
	switch {
	case offset == 0:
		return 0, size
	case offset == last:
		return free, size
	}
	start = (offset*free + last/2) / last
	if free >= 2 {
		start = max(1, min(start, free-1))
	}
	return start, size
}

// viewportEnds reports whether the viewport is at the first and at the last position.
func (m *Model) viewportEnds() (atTop, atBottom bool) {
	atTop = m.top == 0 && m.topRow == 0
	if m.wrap {
		t, o := m.maxPos()
		return atTop, m.top > t || m.top == t && m.topRow >= o
	}
	return atTop, m.top >= m.maxTop()
}

// scrollbar returns the cell of the scrollbar column for each row of the component.
func (m *Model) scrollbar() []string {
	bg := m.paint(styleKey{role: roleBG}).wrap(" ")
	cells := make([]string, m.height)
	for i := range cells {
		cells[i] = bg
	}
	if m.message != "" || len(m.rows) == 0 || m.width <= 0 {
		return cells
	}
	atTop, atBottom := m.viewportEnds()
	if atTop && atBottom {
		return cells
	}
	total, above := m.rowTotals()
	total = max(total, m.height+1)
	last := total - m.height
	switch {
	case atTop:
		above = 0
	case atBottom:
		above = last
	default:
		above = max(1, min(above, last-1))
	}
	start, size := thumbSpan(total, m.height, above)
	if size == 0 {
		return cells
	}
	if m.wrap || len(m.cards) > 0 {
		start = m.steadyThumb(start, size, atTop || atBottom)
	} else {
		m.thumb.ok = false
	}
	track := m.th.Pane(m.th.Separator).Render(barTrack)
	thumb := m.th.Pane(m.th.TableDim).Render(barThumb)
	for i := range cells {
		if i >= start && i < start+size {
			cells[i] = thumb
		} else {
			cells[i] = track
		}
	}
	return cells
}

func (m *Model) addScrollbar(lines []string) string {
	if barWidth(m.outer) == 0 {
		return strings.Join(lines, "\n")
	}
	cells := m.scrollbar()
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l)
		b.WriteString(cells[i])
	}
	return b.String()
}

// BarColumn returns the column of the scrollbar in the component, and false when the width is too small for one.
func (m *Model) BarColumn() (col int, ok bool) {
	if barWidth(m.outer) == 0 {
		return 0, false
	}
	return m.width, true
}
