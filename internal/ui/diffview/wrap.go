package diffview

import (
	"sort"
	"strings"
)

// maxLayoutBreaks limits the break points that the model keeps for the lines that are not ASCII.
var maxLayoutBreaks = 1 << 18

var noEOLWidth = len(noNewlineMarker)

// wlay is the layout of one line with wrap on. An ASCII line keeps no break points: its rows come from arithmetic.
type wlay struct {
	gen    uint32
	tw     int
	ind    int
	first  int
	cont   int
	n      int
	rows   int
	lastW  int
	extra  bool
	ascii  bool
	breaks []int
}

// lineMatches returns the matches of the search in line i, found by one scan of the line from its start. The list stays with the line until the search or the text changes.
func (m *Model) lineMatches(i int) [][2]int {
	d := &m.disp[i]
	if d.msGen == m.msGen {
		return d.ms
	}
	ms := findAll(m.display(i), m.needle, m.fold)
	if m.msBudget+len(ms) > maxLayoutBreaks {
		m.freeMatches()
	}
	d.ms, d.msGen = ms, m.msGen
	if len(ms) > 0 {
		m.msBudget += len(ms)
		m.msKept = append(m.msKept, i)
	}
	return ms
}

func (m *Model) freeMatches() {
	for _, i := range m.msKept {
		if i < len(m.disp) {
			m.disp[i].ms, m.disp[i].msGen = nil, 0
		}
	}
	m.msKept, m.msBudget = m.msKept[:0], 0
}

// dropMatches forgets the matches of all lines without a scan of the lines.
func (m *Model) dropMatches() {
	m.msGen++
	m.freeMatches()
}

// height returns the screen rows of the line, with the row of the marker for no newline.
func (l *wlay) height() int {
	if l.extra {
		return l.rows + 1
	}
	return l.rows
}

// rowRange returns the byte range of the display text on row k of the line.
func (l *wlay) rowRange(k int) (a, b int) {
	switch {
	case k >= l.rows:
		return l.n, l.n
	case l.ascii:
		if k == 0 {
			return 0, min(l.n, l.first)
		}
		a = l.first + (k-1)*l.cont
		return a, min(l.n, a+l.cont)
	}
	if k > 0 {
		a = l.breaks[k-1]
	}
	b = l.n
	if k < len(l.breaks) {
		b = l.breaks[k]
	}
	return a, b
}

// rowOfByte returns the row of the line that holds the byte offset off.
func (l *wlay) rowOfByte(off int) int {
	switch {
	case l.rows <= 1 || off < l.first && l.ascii:
		return 0
	case l.ascii:
		return min(l.rows-1, 1+(off-l.first)/l.cont)
	}
	return sort.Search(len(l.breaks), func(j int) bool { return l.breaks[j] > off })
}

func (m *Model) dropLayouts() {
	m.layGen++
	for _, i := range m.layKept {
		if i < len(m.disp) {
			m.disp[i].lay.breaks = nil
		}
	}
	m.layKept, m.layBudget = m.layKept[:0], 0
}

func (m *Model) layout(i int) *wlay {
	l := &m.disp[i].lay
	if tw := m.textArea(); l.gen != m.layGen || l.tw != tw {
		m.buildLayout(i, l, tw)
	}
	return l
}

func (m *Model) buildLayout(i int, l *wlay, tw int) {
	d := m.display(i)
	*l = wlay{gen: m.layGen, tw: tw, n: len(d), rows: 1, ascii: true, first: tw, cont: tw}
	if tw <= 0 {
		return
	}
	l.ind = min(len(d)-len(strings.TrimLeft(d, " ")), tw/2)
	l.cont = tw - l.ind
	if isASCII(d) {
		if l.n > tw {
			l.rows += (l.n - tw + l.cont - 1) / l.cont
		}
		l.lastW = l.n
		if l.rows > 1 {
			l.lastW = l.n - (tw + (l.rows-2)*l.cont)
		}
	} else {
		l.ascii = false
		m.breakCells(d, l)
	}
	capLast := l.first
	if l.rows > 1 {
		capLast = l.cont
	}
	l.extra = m.file.Lines[i].NoEOL && l.lastW > 0 && l.lastW+noEOLWidth > capLast
	m.noteLine(i, l.height())
	if len(l.breaks) > 0 {
		if m.layBudget+len(l.breaks) > maxLayoutBreaks {
			m.freeLayouts()
		}
		m.layBudget += len(l.breaks)
		m.layKept = append(m.layKept, i)
	}
}

// freeLayouts drops the break points of all lines, without a scan of the lines that have none.
func (m *Model) freeLayouts() {
	for _, i := range m.layKept {
		if i < len(m.disp) {
			m.disp[i].lay = wlay{}
		}
	}
	m.layKept, m.layBudget = m.layKept[:0], 0
}

// breakCells finds the rows of a line that is not ASCII. A cluster that does not fit at the end of a row moves to the next row.
func (m *Model) breakCells(d string, l *wlay) {
	capRow, w := l.first, 0
	for pos := 0; pos < len(d); {
		size, cw := simpleCluster(d, pos), 1
		if size == 0 {
			var c string
			c, cw = nextCluster(d[pos:])
			size = len(c)
		}
		if w+cw > capRow && w > 0 {
			l.breaks = append(l.breaks, pos)
			capRow, w = l.cont, 0
		}
		pos += size
		w += cw
	}
	l.rows = len(l.breaks) + 1
	l.lastW = w
}

// simpleCluster returns the size of the cluster at pos when it is one cell wide and cannot join the next rune: an ASCII byte or a rune below U+0300, followed by the same. It returns 0 for any other cluster.
func simpleCluster(d string, pos int) int {
	size := 1
	switch b := d[pos]; {
	case b < 0x80:
	case b >= 0xc2 && b <= 0xcb && pos+1 < len(d):
		size = 2
	default:
		return 0
	}
	if next := pos + size; next < len(d) && d[next] >= 0x80 && (d[next] < 0xc2 || d[next] > 0xcb) {
		return 0
	}
	return size
}

// SetWrap turns wrap on or off. It keeps the cursor line and its place on the screen.
func (m *Model) SetWrap(on bool) {
	if on == m.wrap {
		return
	}
	y, ok := m.cursorY()
	m.wrap = on
	m.topRow, m.x = 0, 0
	clear(m.cache)
	r := m.curRow()
	if r >= 0 && ok {
		m.placeAt(r, y)
	}
	m.clampTop()
	if r >= 0 {
		m.revealKeep(r)
	}
}

func (m *Model) Wrap() bool { return m.wrap }

// maxPos returns the last position of the viewport: the end of the last row is at the bottom of the screen.
func (m *Model) maxPos() (item, off int) {
	n := len(m.rows)
	if n == 0 || m.height <= 0 {
		return max(n-1, 0), 0
	}
	h := 0
	for t := n; t > 0; t-- {
		hh := m.rowHeight(t - 1)
		if h+hh >= m.height {
			return t - 1, h + hh - m.height
		}
		h += hh
	}
	return 0, 0
}

func (m *Model) clampPos() {
	n := len(m.rows)
	if n == 0 {
		m.top, m.topRow = 0, 0
		return
	}
	m.top = max(0, min(m.top, n-1))
	m.topRow = max(0, min(m.topRow, m.rowHeight(m.top)-1))
	if t, o := m.maxPos(); m.top > t || m.top == t && m.topRow > o {
		m.top, m.topRow = t, o
	}
}

// shift moves the viewport by delta screen rows. The caller clamps the result.
func (m *Model) shift(delta int) {
	off := m.topRow + delta
	t := m.top
	switch {
	case delta > 0:
		for t < len(m.rows)-1 {
			h := m.rowHeight(t)
			if off < h {
				break
			}
			off -= h
			t++
		}
	case delta < 0:
		for off < 0 && t > 0 {
			t--
			off += m.rowHeight(t)
		}
		off = max(off, 0)
	}
	m.top, m.topRow = t, off
}

// itemAtRel returns the item that holds the screen row p, counted from the first row that the screen shows. It may be above the screen when p is negative.
func (m *Model) itemAtRel(p int) int {
	y, t := -m.topRow, m.top
	if p < y {
		for p < y && t > 0 {
			t--
			y -= m.rowHeight(t)
		}
		return t
	}
	for ; t < len(m.rows)-1; t++ {
		h := m.rowHeight(t)
		if p < y+h {
			return t
		}
		y += h
	}
	return t
}

// cursorY returns the screen row of the first row of the cursor item. It is negative when that row is above the screen.
func (m *Model) cursorY() (int, bool) { return m.itemY(m.curRow()) }

// itemY returns the screen row of the first row of item r. Far from the screen it returns a value that is out of the screen.
func (m *Model) itemY(r int) (int, bool) {
	if r < 0 || r >= len(m.rows) {
		return 0, false
	}
	y := -m.topRow
	if r < m.top {
		for i := r; i < m.top && y > -m.height; i++ {
			y -= m.rowHeight(i)
		}
		return y, true
	}
	for i := m.top; i < r && y < m.height; i++ {
		y += m.rowHeight(i)
	}
	return y, true
}

// placeAt puts the first row of item r at the screen row y.
func (m *Model) placeAt(r, y int) {
	if y <= 0 {
		m.top, m.topRow = r, min(-y, m.rowHeight(r)-1)
		return
	}
	t, acc := r, 0
	for t > 0 && acc < y {
		t--
		acc += m.rowHeight(t)
	}
	if acc < y {
		m.top, m.topRow = 0, 0
		return
	}
	m.top, m.topRow = t, acc-y
}

// showWrapped moves the viewport so that item r shows: all of it when it fits, else its first rows. With strict false, a taller item that already shows stays where it is.
func (m *Model) showWrapped(r int, strict bool) {
	if r < 0 || r >= len(m.rows) {
		return
	}
	if r < m.top {
		m.top, m.topRow = r, 0
		return
	}
	y := -m.topRow
	for i := m.top; i < r && y <= m.height; i++ {
		y += m.rowHeight(i)
	}
	h := m.rowHeight(r)
	if h > m.height {
		if strict && y != 0 || !strict && (y >= m.height || y+h <= 0) {
			m.top, m.topRow = r, 0
		}
		return
	}
	if y < 0 {
		m.top, m.topRow = r, 0
		m.clampPos()
		return
	}
	if y+h > m.height {
		m.placeAt(r, m.height-h)
	}
	m.clampPos()
}

// visibleItems returns the items that the screen shows at least in part, and the nearest items that it shows in full.
func (m *Model) visibleItems() (lo, hi, loFull, hiFull int) {
	y := -m.topRow
	lo, hi, hiFull = m.top, m.top, -1
	for r := m.top; r < len(m.rows) && y < m.height; r++ {
		h := m.rowHeight(r)
		hi = r
		if y >= 0 && y+h <= m.height {
			hiFull = r
		}
		y += h
	}
	loFull = lo
	if m.topRow > 0 && lo < hi {
		loFull = lo + 1
	}
	if hiFull < loFull {
		hiFull = hi
	}
	return lo, hi, loFull, hiFull
}

// keepCursorVisible moves the cursor onto a line that the screen shows at least in part.
func (m *Model) keepCursorVisible() {
	cur := m.curRow()
	if cur < 0 {
		return
	}
	lo, hi, loFull, hiFull := m.visibleItems()
	switch {
	case cur < lo:
		m.cursorIn(lo, hi, loFull, 1)
	case cur > hi:
		m.cursorIn(lo, hi, hiFull, -1)
	}
}

// cursorIn puts the cursor on the selectable item nearest to from in the direction dir, inside lo..hi.
func (m *Model) cursorIn(lo, hi, from, dir int) {
	for _, d := range []int{dir, -dir} {
		for r := from; r >= lo && r <= hi; r += d {
			if m.rows[r].pos >= 0 {
				m.setCursorRow(r)
				return
			}
		}
	}
}

// pageWrapped moves the viewport and the cursor by delta screen rows. The cursor keeps its place on the screen when the viewport can move that far.
func (m *Model) pageWrapped(delta int) {
	y, _ := m.cursorY()
	target := m.itemAtRel(min(y, m.height-1) + delta)
	m.shift(delta)
	m.clampTop()
	dir := 1
	if delta < 0 {
		dir = -1
	}
	if m.rows[target].pos < 0 {
		lo, hi := target, target
		if dir > 0 {
			hi = len(m.rows) - 1
		} else {
			lo = 0
		}
		m.cursorIn(lo, hi, target, dir)
	} else {
		m.setCursorRow(target)
	}
	m.keepCursorVisible()
	if _, _, ok := m.rowAt(m.curRow()); !ok {
		m.revealKeep(m.curRow())
	}
}

// showMatchRow scrolls only when no match of line i is on a row that the screen shows.
func (m *Model) showMatchRow(i int) {
	if m.textArea() <= 0 || m.height <= 0 {
		return
	}
	ms := m.lineMatches(i)
	if len(ms) == 0 {
		return
	}
	l := m.layout(i)
	r := m.lineRow[i]
	first, _ := m.itemY(r)
	for _, mt := range ms {
		if k := first + l.rowOfByte(mt[0]); k >= 0 && k < m.height {
			return
		}
	}
	k := l.rowOfByte(ms[0][0])
	m.placeRow(r, k, min(k, m.height/3))
}

// placeRow puts row k of item r at the screen row y.
func (m *Model) placeRow(r, k, y int) {
	m.placeAt(r, y-k)
	m.clampTop()
}

// nudge scrolls by one row through the cursor item when a move of the cursor has no next item and the item goes beyond the screen in that direction.
func (m *Model) nudge(dir int) {
	y, ok := m.cursorY()
	if !ok {
		return
	}
	switch {
	case dir > 0 && y+m.rowHeight(m.curRow()) > m.height:
		m.shift(1)
	case dir < 0 && y < 0:
		m.shift(-1)
	default:
		return
	}
	m.clampPos()
}

// keepCursorRow scrolls back, at the least, so that one row of the cursor item shows.
func (m *Model) keepCursorRow() {
	c := m.curRow()
	if c < 0 {
		return
	}
	if _, _, ok := m.rowAt(c); ok {
		return
	}
	if c <= m.top {
		m.placeAt(c, 1-m.rowHeight(c))
	} else {
		m.placeAt(c, m.height-1)
	}
	m.clampPos()
}

// ShowLineEnd scrolls so that the last row of the line shows and, when the body is high enough, room rows stay below it.
// It does not move the cursor, and it keeps one row of the cursor item on the screen, also when that leaves less room. It reports whether the view changed. It does nothing with wrap off.
func (m *Model) ShowLineEnd(index, room int) bool {
	if !m.wrap || m.message != "" || index < 0 || index >= len(m.lineRow) || m.lineRow[index] < 0 || room < 0 || room >= m.height {
		return false
	}
	r := m.lineRow[index]
	y, _ := m.itemY(r)
	h := m.rowHeight(r)
	if end := y + h; end > 0 && end <= m.height-room {
		return false
	}
	top, topRow := m.top, m.topRow
	m.placeAt(r, m.height-room-h)
	m.clampPos()
	m.keepCursorRow()
	return m.top != top || m.topRow != topRow
}
