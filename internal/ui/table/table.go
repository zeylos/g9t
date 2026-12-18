// Package table is a passive table component with a cursor, a selection, a filter and a mark.
package table

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	gap         = 2
	gutter      = 2
	markSign    = "> "
	loadingText = "Loading..."
	loadingTail = " (loading)"
	noMatchText = "No matches"
	// flexFullMax limits the natural width of the Flex column in the full layout that a horizontal offset shows.
	flexFullMax = 200
)

// Column describes one column of the table.
type Column struct {
	Title string
	Max   int // the maximum width of the cells; 0 means no limit
	// Soft makes Max apply to the present layout only. The full layout that a horizontal offset shows keeps the natural width.
	Soft  bool
	Style lipgloss.Style
	// Flex marks the one column that takes the width that the other columns leave. It has no maximum.
	Flex bool
	// MinFlex is the least width that the Flex column gets. When the width is smaller, the table hides the columns with a Drop value, the lowest first.
	MinFlex int
	// Drop is 0 for a column that always shows. A column with a Drop value hides when the Flex column has too little room.
	Drop int
}

// Row is one data row of the table.
type Row struct {
	ID    string
	Cells []string
	Dim   bool // the row has no ref; it uses the dim style
	// CellStyles replaces the style of a column for single cells, by column index. The mark and the dim style win.
	CellStyles map[int]lipgloss.Style
}

// Model holds the state of the table.
type Model struct {
	th *theme.Theme

	width, height int
	cols          []Column
	rows          []Row
	visible       []int // indexes in rows after the filter
	filter        string
	emptyText     string
	loading       bool
	focused       bool
	markedID      string

	cursor int // index in visible
	top    int // index in visible of the first row shown
	anchor int // index in visible of the start of the selection; -1 when none

	widths      []int
	hidden      []bool
	widthsValid bool

	x         int
	fullWidth []int // natural widths of all columns, for an offset greater than 0
	fullTotal int   // the width of the full layout, with the gutter
	fullDiffs bool  // the present layout hides a column or cuts the Flex column
}

// New returns an empty table that uses the styles of th.
func New(th *theme.Theme) *Model {
	return &Model{th: th, anchor: -1, focused: true}
}

func (m *Model) SetTheme(th *theme.Theme) { m.th = th }

func (m *Model) SetSize(width, height int) {
	m.width, m.height = max(width, 0), max(height, 0)
	m.widthsValid = false
	m.normalize()
	m.clampX()
}

func (m *Model) SetColumns(cols []Column) {
	m.cols = append([]Column(nil), cols...)
	m.widthsValid = false
	m.clampX()
}

// SetRows keeps the cursor on its ID, or on its index when the ID is gone. The selection stays when both of its ends still exist.
func (m *Model) SetRows(rows []Row) {
	oldID, hadID := m.cursorID()
	oldIdx := m.cursor
	anchorID, hadAnchor := m.anchorRowID()
	m.rows = append([]Row(nil), rows...)
	m.widthsValid = false
	m.refilter()
	m.clampX()

	m.cursor = clamp(oldIdx, 0, len(m.visible)-1)
	m.anchor = -1
	if hadID {
		if i := m.indexOf(oldID); i >= 0 {
			m.cursor = i
			if hadAnchor {
				m.anchor = m.indexOf(anchorID)
			}
		}
	}
	m.normalize()
}

func (m *Model) SetEmptyText(s string) { m.emptyText = s }

func (m *Model) SetLoading(on bool) { m.loading = on }

func (m *Model) SetFocused(on bool) { m.focused = on }

// SetFilter keeps the cursor on its ID when the row is visible, else it goes to the first row.
func (m *Model) SetFilter(s string) {
	oldID, hadID := m.cursorID()
	anchorID, hadAnchor := m.anchorRowID()
	m.filter = text.Clean(s)
	if len(strings.Fields(m.filter)) == 0 {
		m.filter = ""
	}
	m.refilter()

	m.cursor, m.anchor = 0, -1
	if hadID {
		if i := m.indexOf(oldID); i >= 0 {
			m.cursor = i
			if hadAnchor {
				m.anchor = m.indexOf(anchorID)
			}
		}
	}
	m.top = 0
	m.normalize()
}

// maxX returns the greatest offset. Offset 1 is the full layout F with no shift, and each offset above 1 moves it 1 cell more.
// It is F - T + 1 when F is wider than the pane T, 1 when F fits but the present layout hides a column or cuts a cell, and 0 else.
func (m *Model) maxX() int {
	m.ensureWidths()
	if m.fullTotal > m.width {
		return m.fullTotal - m.width + 1
	}
	if m.fullDiffs {
		return 1
	}
	return 0
}

func (m *Model) clampX() {
	if m.x > 0 {
		m.x = clamp(m.x, 0, m.maxX())
	}
}

// shift returns the cells that the full layout moves to the left.
func (m *Model) shift() int { return max(m.x-1, 0) }

// ScrollX moves the offset by delta cells. The first step from 0 only shows the full layout. It reports a change.
func (m *Model) ScrollX(delta int) bool {
	x := m.x + delta
	switch {
	case m.x == 0 && delta > 0:
		x = 1
	case m.x > 1 && delta < 0:
		x = max(x, 1)
	}
	return m.SetX(x)
}

// SetX sets the offset in cells. It reports a change.
func (m *Model) SetX(x int) bool {
	old := m.x
	m.x = 0
	if x > 0 {
		m.x = min(x, m.maxX())
	}
	return m.x != old
}

// X returns the offset in cells.
func (m *Model) X() int { return m.x }

func (m *Model) Filter() string { return m.filter }

func (m *Model) SetMarked(id string) { m.markedID = id }

// Handle runs a motion or selection action. It returns true when the table knows the action.
func (m *Model) Handle(a keys.Action) bool {
	page := max(m.height-1, 1)
	switch a {
	case keys.Down:
		m.move(1)
	case keys.Up:
		m.move(-1)
	case keys.Top:
		m.cursor = 0
	case keys.Bottom:
		m.cursor = len(m.visible) - 1
	case keys.HalfPageDown:
		m.pageMove(max(page/2, 1))
	case keys.HalfPageUp:
		m.pageMove(-max(page/2, 1))
	case keys.PageDown:
		m.pageMove(page)
	case keys.PageUp:
		m.pageMove(-page)
	case keys.Select:
		switch {
		case len(m.visible) == 0:
			return false
		case m.anchor >= 0:
			m.anchor = -1
		default:
			m.anchor = m.cursor
		}
	default:
		return false
	}
	m.normalize()
	return true
}

func (m *Model) HasSelection() bool { return m.anchor >= 0 }

// ClearSelection returns true when a selection existed.
func (m *Model) ClearSelection() bool {
	had := m.anchor >= 0
	m.anchor = -1
	return had
}

// Cursor returns the row under the cursor.
func (m *Model) Cursor() (Row, bool) {
	if len(m.visible) == 0 {
		return Row{}, false
	}
	return m.rows[m.visible[m.cursor]], true
}

// Selected returns the rows of the selection, or the cursor row when there is no selection.
func (m *Model) Selected() []Row {
	if len(m.visible) == 0 {
		return nil
	}
	lo, hi := m.cursor, m.cursor
	if m.anchor >= 0 {
		lo, hi = min(m.anchor, m.cursor), max(m.anchor, m.cursor)
	}
	out := make([]Row, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		out = append(out, m.rows[m.visible[i]])
	}
	return out
}

// SelectID moves the cursor to the row with the ID. It returns false when the row is not visible.
func (m *Model) SelectID(id string) bool {
	i := m.indexOf(id)
	if i < 0 {
		return false
	}
	m.cursor = i
	m.normalize()
	return true
}

// VisibleIDs returns the IDs of the rows that the filter shows, in order.
func (m *Model) VisibleIDs() []string {
	out := make([]string, len(m.visible))
	for i, v := range m.visible {
		out[i] = m.rows[v].ID
	}
	return out
}

func (m *Model) Len() int { return len(m.visible) }

func (m *Model) Total() int { return len(m.rows) }

func (m *Model) AtLastRow() bool { return len(m.visible) > 0 && m.cursor == len(m.visible)-1 }

// Click moves the cursor to the row at y. Row 0 is the header. It returns false when y has no row.
func (m *Model) Click(y int) bool {
	i := m.top + y - 1
	if y < 1 || y > m.height-1 || i >= len(m.visible) {
		return false
	}
	m.cursor = i
	m.normalize()
	return true
}

// Scroll moves the viewport and keeps the cursor inside it.
func (m *Model) Scroll(delta int) {
	dh := m.dataHeight()
	m.top = clamp(m.top+delta, 0, max(len(m.visible)-dh, 0))
	if dh > 0 {
		m.cursor = clamp(m.cursor, m.top, m.top+dh-1)
	}
	m.cursor = clamp(m.cursor, 0, len(m.visible)-1)
}

// View returns height lines of width cells.
func (m *Model) View() string {
	if m.height == 0 {
		return ""
	}
	m.ensureWidths()
	lines := make([]string, 0, m.height)
	lines = append(lines, m.headerLine())

	dh := m.dataHeight()
	if len(m.visible) == 0 {
		if dh > 0 {
			lines = append(lines, m.emptyLine())
		}
	} else {
		end := min(m.top+dh, len(m.visible))
		for i := m.top; i < end; i++ {
			lines = append(lines, m.rowLine(i))
		}
	}
	blank := m.th.Pane(lipgloss.NewStyle()).Render(strings.Repeat(" ", m.width))
	for len(lines) < m.height {
		lines = append(lines, blank)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) dataHeight() int { return max(m.height-1, 0) }

func (m *Model) cursorID() (string, bool) {
	if len(m.visible) == 0 {
		return "", false
	}
	return m.rows[m.visible[m.cursor]].ID, true
}

func (m *Model) anchorRowID() (string, bool) {
	if m.anchor < 0 || m.anchor >= len(m.visible) {
		return "", false
	}
	return m.rows[m.visible[m.anchor]].ID, true
}

func (m *Model) indexOf(id string) int {
	for i, r := range m.visible {
		if m.rows[r].ID == id {
			return i
		}
	}
	return -1
}

func (m *Model) move(delta int) {
	m.cursor = clamp(m.cursor+delta, 0, len(m.visible)-1)
}

func (m *Model) pageMove(delta int) {
	old := m.cursor
	m.move(delta)
	m.top = clamp(m.top+m.cursor-old, 0, max(len(m.visible)-m.dataHeight(), 0))
}

func (m *Model) normalize() {
	n := len(m.visible)
	m.cursor = clamp(m.cursor, 0, n-1)
	if m.anchor >= n {
		m.anchor = -1
	}
	dh := m.dataHeight()
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if dh > 0 && m.cursor >= m.top+dh {
		m.top = m.cursor - dh + 1
	}
	if dh == 0 {
		m.top = m.cursor
	}
	m.top = clamp(m.top, 0, max(n-dh, 0))
	if dh == 0 {
		m.top = m.cursor
	}
}

func (m *Model) refilter() {
	m.visible = m.visible[:0]
	words := strings.Fields(m.filter)
	for i, r := range m.rows {
		if matches(r, words) {
			m.visible = append(m.visible, i)
		}
	}
}

func matches(r Row, words []string) bool {
	for _, w := range words {
		found := false
		for _, c := range r.Cells {
			if text.Contains(text.Clean(c), w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (m *Model) ensureWidths() {
	if m.widthsValid {
		return
	}
	m.widths = make([]int, len(m.cols))
	natural := make([]int, len(m.cols))
	m.hidden = make([]bool, len(m.cols))
	m.fullWidth = nil
	flex := -1
	for i, c := range m.cols {
		w := text.Width(text.Clean(c.Title))
		for _, r := range m.rows {
			if i < len(r.Cells) {
				w = max(w, text.Width(text.Clean(r.Cells[i])))
			}
		}
		natural[i] = w
		if c.Max > 0 && !c.Flex {
			w = min(w, c.Max)
			if !c.Soft {
				natural[i] = w
			}
		}
		if c.Flex {
			flex = i
		}
		m.widths[i] = w
	}
	m.fullWidth = natural
	if flex >= 0 {
		m.fitFlex(flex)
		m.fullWidth[flex] = min(m.fullWidth[flex], max(flexFullMax, m.widths[flex]))
	}
	m.fullTotal = gutter + gap*max(len(m.cols)-1, 0)
	for _, w := range m.fullWidth {
		m.fullTotal += w
	}
	m.fullDiffs = slices.Contains(m.hidden, true) || !slices.Equal(m.widths, m.fullWidth)
	m.widthsValid = true
}

// fitFlex gives the Flex column the rest of the width. It hides the columns with a Drop value, the lowest first, until the Flex column has its least width.
func (m *Model) fitFlex(flex int) {
	room := func() int {
		used, n := gutter, 0
		for i, w := range m.widths {
			if i == flex || m.hidden[i] {
				continue
			}
			used += w
			n++
		}
		return m.width - used - gap*n
	}
	for room() < m.cols[flex].MinFlex {
		pick := -1
		for i, c := range m.cols {
			if c.Drop > 0 && !m.hidden[i] && (pick < 0 || c.Drop < m.cols[pick].Drop) {
				pick = i
			}
		}
		if pick < 0 {
			break
		}
		m.hidden[pick] = true
	}
	m.widths[flex] = max(min(m.widths[flex], room()), 0)
}

type lineBuilder struct {
	b   strings.Builder
	rem int
}

func (l *lineBuilder) add(s string, w int, st lipgloss.Style) {
	w = min(w, l.rem)
	if w <= 0 {
		return
	}
	l.rem -= w
	s = text.Truncate(text.Clean(s), w)
	pad := w - text.Width(s)
	l.b.WriteString(st.Render(s + strings.Repeat(" ", max(pad, 0))))
}

func (l *lineBuilder) finish(st lipgloss.Style) string {
	if l.rem > 0 {
		l.b.WriteString(st.Render(strings.Repeat(" ", l.rem)))
	}
	return l.b.String()
}

func (m *Model) headerLine() string {
	st := m.th.Pane(m.th.TableHeader)
	tail := ""
	if m.loading && len(m.rows) > 0 && m.width >= text.Width(loadingTail) {
		tail = loadingTail
	}
	l := lineBuilder{rem: m.width - text.Width(tail)}
	l.add("", gutter, st)
	if m.x > 0 {
		m.addShifted(&l, st, func(i int) (string, lipgloss.Style) { return m.cols[i].Title, st })
		return m.finishHeader(&l, st, tail)
	}
	first := true
	for i, c := range m.cols {
		if m.hidden[i] {
			continue
		}
		if !first {
			l.add("", gap, st)
		}
		first = false
		l.add(c.Title, m.widths[i], st)
	}
	return m.finishHeader(&l, st, tail)
}

func (m *Model) finishHeader(l *lineBuilder, st lipgloss.Style, tail string) string {
	line := l.finish(st)
	if tail != "" {
		line += st.Render(tail)
	}
	return line
}

func (m *Model) emptyLine() string {
	var s string
	switch {
	case len(m.rows) > 0:
		s = noMatchText
	case m.loading:
		s = loadingText
	default:
		s = m.emptyText
	}
	l := lineBuilder{rem: m.width}
	st := m.th.Pane(m.th.TableEmpty)
	l.add("", gutter, st)
	l.add(s, l.rem, st)
	return l.finish(st)
}

func (m *Model) rowLine(i int) string {
	r := m.rows[m.visible[i]]
	isCursor := i == m.cursor
	selected := m.anchor >= 0 && i >= min(m.anchor, m.cursor) && i <= max(m.anchor, m.cursor)
	marked := m.markedID != "" && r.ID == m.markedID

	rowStyle := func(base lipgloss.Style) lipgloss.Style {
		if isCursor && !m.focused {
			return m.th.RowStyleIdle(base)
		}
		return m.th.RowStyle(base, isCursor, selected)
	}
	l := lineBuilder{rem: m.width}
	plain := rowStyle(lipgloss.NewStyle())
	if marked {
		sign := markSign
		if l.rem < gutter {
			sign = strings.TrimSpace(sign)
		}
		l.add(sign, gutter, rowStyle(m.th.Marked))
	} else {
		l.add("", gutter, plain)
	}
	cellStyle := func(c int) (string, lipgloss.Style) {
		base := m.cols[c].Style
		if st, ok := r.CellStyles[c]; ok {
			base = st
		}
		switch {
		case marked:
			base = m.th.Marked
		case r.Dim:
			base = m.th.TableDim
		}
		cell := ""
		if c < len(r.Cells) {
			cell = r.Cells[c]
		}
		return cell, rowStyle(base)
	}
	if m.x > 0 {
		m.addShifted(&l, plain, cellStyle)
		return l.finish(plain)
	}
	first := true
	for c := range m.cols {
		if m.hidden[c] {
			continue
		}
		if !first {
			l.add("", gap, plain)
		}
		first = false
		cell, st := cellStyle(c)
		l.add(cell, m.widths[c], st)
	}
	return l.finish(plain)
}

// addShifted adds the full layout from the shift to the rest of the line.
func (m *Model) addShifted(l *lineBuilder, gapStyle lipgloss.Style, cell func(int) (string, lipgloss.Style)) {
	room := l.rem
	if room <= 0 {
		return
	}
	styles := []lipgloss.Style{gapStyle}
	var cells []text.Cell
	for c := range m.cols {
		if c > 0 {
			for range gap {
				cells = append(cells, text.Cell{S: " "})
			}
		}
		s, st := cell(c)
		styles = append(styles, st)
		si, start := len(styles)-1, len(cells)
		cells = text.AppendCells(cells, text.Truncate(text.Clean(s), m.fullWidth[c]), func(int) int { return si })
		for len(cells)-start < m.fullWidth[c] {
			cells = append(cells, text.Cell{S: " ", Tag: si})
		}
	}
	win := text.Window(cells, m.shift(), room, func(c text.Cell) int { return c.Tag })
	for i := 0; i < len(win); {
		j, run := i, strings.Builder{}
		for ; j < len(win) && win[j].Tag == win[i].Tag; j++ {
			run.WriteString(win[j].S)
		}
		l.b.WriteString(styles[win[i].Tag].Render(run.String()))
		i = j
	}
	l.rem = 0
}

func clamp(v, lo, hi int) int {
	return max(min(v, hi), lo)
}
