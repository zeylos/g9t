// Package diffview draws the diff body of one file: lines, cursor, selection, search and comment cards.
package diffview

import (
	"slices"
	"sort"
	"strings"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

// Card is a comment that shows below the line End.
type Card struct {
	ID         string
	Start, End int
	Label      string
	Age        string
	State      review.State
	Flags      []string
	Body       string
	// ReadOnly marks a card of the forge: it has its own border colour.
	ReadOnly bool
}

type rowKind uint8

const (
	rowLine rowKind = iota
	rowCard
	rowSep
)

type row struct {
	kind   rowKind
	idx    int // line index, or card index
	hidden int // rowSep: number of hidden lines, or -1 for a Gap line (idx is its line index)
	pos    int // position in selRows, or -1
}

type cardInfo struct {
	Card
	s, e  int
	lines []string
	lw    int
	lt    int
	laid  bool
}

type dline struct {
	text   string
	segs   []seg
	ok     bool
	segsOK bool
	chg    [][2]int
	chgOK  bool
	lay    wlay
	ms     [][2]int
	msGen  uint32

	estCells, estIndent int32
}

type seg struct {
	end   int
	class highlight.Class
}

type rowKey struct {
	line  int
	flags uint8
	row   int
	stage diff.Stage
}

const (
	fMarker uint8 = 1 << iota
	fCursorBg
	fCursorIdle
	fSelected
	fRange
	fMatchCurrent
)

const maxCache = 8192

// Model is the state of the diff body.
type Model struct {
	th            *theme.Theme
	width, height int
	outer         int
	focused       bool
	tab           int
	file          diff.File
	full          bool
	context       int
	hlOld, hlNew  [][]highlight.Span
	cards         []cardInfo
	order         []int
	message       string

	rows    []row
	lineRow []int
	cardRow []int
	selRows []int
	inRange []bool
	nw      int
	gutter  int

	curLine int
	onCard  bool
	cardIdx int
	cardID  string
	top     int
	topRow  int // rows of the item at top that the screen hides; 0 when wrap is off
	anchor  int

	keepSide Side

	search   string
	needle   string
	fold     bool
	matches  []int
	matchSet []bool

	x      int
	maxW   int
	maxWOK bool

	wrap      bool
	layGen    uint32
	layKept   []int
	layBudget int
	hts       fenwick
	hBuf      []int
	hKey      heightKey
	hDirty    bool
	hEpoch    uint32
	lineH     []int32
	thumb     thumbMemo
	msGen     uint32
	msKept    []int
	msBudget  int

	disp   []dline
	cache  map[rowKey]string
	styles map[styleKey]sgr
}

// New returns an empty model.
func New(th *theme.Theme) *Model {
	m := &Model{th: th, tab: 4, full: true, context: 3, curLine: -1, anchor: -1, layGen: 1, msGen: 1, cache: map[rowKey]string{}, styles: map[styleKey]sgr{}}
	m.computeNumbers()
	return m
}

// SetSize sets the size of the component in cells. The scrollbar takes the last column.
func (m *Model) SetSize(width, height int) {
	outer, height := max(width, 0), max(height, 0)
	if outer == m.outer && height == m.height {
		return
	}
	width = outer - barWidth(outer)
	widthChanged := width != m.width
	m.outer, m.width, m.height = outer, width, height
	if widthChanged {
		clear(m.cache)
		m.dropLayouts()
	}
	m.settle()
	m.clampX()
}

func (m *Model) SetFocused(on bool) { m.focused = on }

// SetTheme replaces the theme and drops the cached styled text.
func (m *Model) SetTheme(th *theme.Theme) {
	m.th = th
	clear(m.cache)
	clear(m.styles)
}

// SetTabWidth sets the width of a tab. A value of 0 or less selects 4.
func (m *Model) SetTabWidth(n int) {
	if n <= 0 {
		n = 4
	}
	if n == m.tab {
		return
	}
	m.tab = n
	m.resetText()
	m.preserveView(func() { m.rebuild() })
	m.clampX()
}

// forgetChangedHeights drops the exact height of each line whose text differs. A change of the line count already resets all heights in syncKey.
func (m *Model) forgetChangedHeights(old, f diff.File) {
	if len(m.lineH) != len(old.Lines) || len(old.Lines) != len(f.Lines) {
		return
	}
	for i := range f.Lines {
		if old.Lines[i].Text != f.Lines[i].Text {
			m.lineH[i] = 0
		}
	}
}

// SetFile replaces the file. With keep, it is a refresh of the same file; without keep it also removes the cards and the syntax spans, so call SetCards and SetHighlight after it.
func (m *Model) SetFile(f diff.File, keep bool) {
	old, oldCur := m.file, m.curLine
	off := -1
	if r := m.curRow(); r >= 0 {
		off = r - m.top
	}
	var wrapY int
	var wrapOK bool
	if m.wrap {
		wrapY, wrapOK = m.cursorY()
	}
	m.file = f
	m.anchor = -1
	m.resetText()
	m.computeNumbers()
	if !keep {
		m.keepSide = 0
		m.lineH = nil
		m.search, m.needle, m.fold = "", "", false
		m.cards, m.order = nil, nil
		m.hlOld, m.hlNew = nil, nil
		m.onCard, m.cardID, m.cardIdx = false, "", 0
		m.curLine = -1
		m.top, m.topRow = 0, 0
		m.x = 0
		m.rebuild()
		if len(f.Hunks) > 0 {
			m.goLine(f.Hunks[0].Start, true)
		} else if len(m.selRows) > 0 {
			m.setCursorRow(m.selRows[0])
		}
		return
	}
	m.forgetChangedHeights(old, f)
	if m.keepSide != 0 {
		m.curLine = remapSide(old, oldCur, f, m.keepSide)
		m.keepSide = 0
	} else {
		m.curLine = remapLine(old, oldCur, f)
	}
	m.rebuild()
	if r := m.curRow(); r >= 0 {
		if m.wrap {
			if wrapOK {
				m.placeAt(r, wrapY)
			}
		} else if off >= 0 {
			m.top = r - off
		}
		m.clampTop()
		m.revealKeep(r)
	} else {
		m.clampTop()
	}
	m.clampX()
}

func (m *Model) File() diff.File { return m.file }

// SetHighlight sets the syntax spans of the base side and the compare side.
func (m *Model) SetHighlight(old, new [][]highlight.Span) {
	m.hlOld, m.hlNew = old, new
	for i := range m.disp {
		m.disp[i].segs, m.disp[i].segsOK = nil, false
	}
	clear(m.cache)
}

// SetCards replaces the cards.
func (m *Model) SetCards(cards []Card) {
	m.preserveView(func() {
		id, was := m.cardID, m.onCard
		m.cards = m.cards[:0]
		for _, c := range cards {
			m.cards = append(m.cards, cardInfo{Card: c})
		}
		m.cardIdx = -1
		if was {
			for i, c := range m.cards {
				if c.ID == id {
					m.cardIdx = i
					break
				}
			}
			m.onCard = m.cardIdx >= 0
		}
		m.rebuild()
	})
}

// SetFullFile chooses the full file or the hunks with context lines.
func (m *Model) SetFullFile(full bool, context int) {
	m.full, m.context = full, max(context, 0)
	m.preserveView(func() { m.rebuild() })
}

func (m *Model) FullFile() bool { return m.full }

// SetMessage shows s in place of the lines. An empty s removes it.
func (m *Model) SetMessage(s string) { m.message = s }

// Handle runs the action and returns false when the action does not apply.
func (m *Model) Handle(a keys.Action) bool {
	if m.handleMove(a) {
		return true
	}
	switch a {
	case keys.Top:
		m.goTop()
	case keys.Bottom:
		m.goBottom()
	case keys.ToggleWrap:
		m.SetWrap(!m.wrap)
	case keys.Select:
		return m.toggleSelect()
	case keys.ToggleContext:
		if m.file.Partial {
			return false
		}
		m.SetFullFile(!m.full, m.context)
	case keys.NextHunk:
		s, ok := diff.NextHunk(m.file, m.curLine)
		if !ok {
			return false
		}
		m.goLine(s, true)
	case keys.PreviousHunk:
		return m.goPreviousHunk()
	case keys.NextMatch:
		return m.stepMatch(1)
	case keys.PreviousMatch:
		return m.stepMatch(-1)
	case keys.NextComment:
		return m.stepCard(1)
	case keys.PreviousComment:
		return m.stepCard(-1)
	default:
		return false
	}
	return true
}

func (m *Model) handleMove(a keys.Action) bool {
	switch a {
	case keys.Down:
		m.moveBy(1, false)
	case keys.Up:
		m.moveBy(-1, false)
	case keys.HalfPageDown:
		m.moveBy(max(m.height/2, 1), true)
	case keys.HalfPageUp:
		m.moveBy(-max(m.height/2, 1), true)
	case keys.PageDown:
		m.moveBy(max(m.height, 1), true)
	case keys.PageUp:
		m.moveBy(-max(m.height, 1), true)
	default:
		return false
	}
	return true
}

func (m *Model) goTop() {
	if len(m.selRows) == 0 {
		return
	}
	m.setCursorRow(m.selRows[0])
	m.top, m.topRow = 0, 0
	if y, _ := m.cursorY(); !m.wrap || y >= m.height {
		m.reveal(m.curRow())
	}
}

func (m *Model) goBottom() {
	if len(m.selRows) == 0 {
		return
	}
	m.setCursorRow(m.selRows[len(m.selRows)-1])
	if m.wrap {
		m.top, m.topRow = m.maxPos()
		m.revealKeep(m.curRow())
	} else {
		m.top = m.maxTop()
		m.reveal(m.curRow())
	}
}

func (m *Model) toggleSelect() bool {
	if m.onCard || m.curLine < 0 {
		return false
	}
	if m.anchor >= 0 {
		m.anchor = -1
	} else {
		m.anchor = m.curLine
	}
	return true
}

func (m *Model) goPreviousHunk() bool {
	if m.curLine < 0 {
		return false
	}
	from := m.curLine
	if m.onCard {
		from++
	}
	s, ok := diff.PrevHunk(m.file, from)
	if !ok {
		return false
	}
	m.goLine(s, true)
	return true
}

// X returns the horizontal offset in cells.
func (m *Model) X() int { return m.x }

// ScrollX moves the horizontal offset by delta cells. It reports whether the offset changed.
func (m *Model) ScrollX(delta int) bool { return m.SetX(m.x + delta) }

// SetX sets the horizontal offset in cells. It reports whether the offset changed.
func (m *Model) SetX(x int) bool {
	if m.wrap {
		return false
	}
	x = max(0, x)
	if x > 0 {
		x = min(x, m.maxX())
	}
	if x == m.x {
		return false
	}
	m.x = x
	clear(m.cache)
	return true
}

func (m *Model) clampX() {
	if m.x > 0 {
		m.SetX(m.x)
	}
}

func (m *Model) textArea() int { return m.width - m.gutter }

// maxX returns the width of the widest shown code line less the text area. The width stays cached until the text or the rows change.
func (m *Model) maxX() int {
	tw := m.textArea()
	if tw <= 0 {
		return 0
	}
	if !m.maxWOK {
		w := 0
		for _, r := range m.rows {
			if r.kind != rowLine {
				continue
			}
			d := m.display(r.idx)
			if isASCII(d) {
				w = max(w, len(d))
			} else {
				w = max(w, text.Width(d))
			}
		}
		m.maxW, m.maxWOK = w, true
	}
	return max(0, m.maxW-tw)
}

func (m *Model) GoToFirstHunk() {
	if len(m.file.Hunks) > 0 {
		m.goLine(m.file.Hunks[0].Start, true)
	} else if len(m.selRows) > 0 {
		m.setCursorRow(m.selRows[0])
		m.top, m.topRow = 0, 0
		m.reveal(m.curRow())
	}
}

func (m *Model) GoToLastHunk() {
	if n := len(m.file.Hunks); n > 0 {
		m.goLine(m.file.Hunks[n-1].Start, true)
	} else if len(m.selRows) > 0 {
		m.setCursorRow(m.selRows[0])
		m.top, m.topRow = 0, 0
		m.reveal(m.curRow())
	}
}

// GoToNewLine moves the cursor to the line with the compare-side number n. A hidden line switches to the full file.
func (m *Model) GoToNewLine(n int) bool {
	if n <= 0 {
		return false
	}
	for i, l := range m.file.Lines {
		if l.New == n && l.Kind != diff.Gap {
			return m.GoToIndex(i)
		}
	}
	return false
}

// GoToIndex moves the cursor to the line idx of the file. It switches to the full file when the view hides the line.
func (m *Model) GoToIndex(idx int) bool {
	if idx < 0 || idx >= len(m.file.Lines) {
		return false
	}
	m.showLine(idx)
	m.goLine(idx, true)
	return true
}

func (m *Model) showLine(idx int) {
	if m.lineRow[idx] < 0 {
		m.SetFullFile(true, m.context)
	}
}

func (m *Model) GoToCard(id string) bool {
	for i, c := range m.cards {
		if c.ID == id && m.cardRow[i] >= 0 {
			m.setCursorRow(m.cardRow[i])
			m.reveal(m.cardRow[i])
			return true
		}
	}
	return false
}

// CursorLine returns the index in File.Lines when the cursor is on a code line.
func (m *Model) CursorLine() (index int, ok bool) {
	if m.onCard || m.curLine < 0 {
		return 0, false
	}
	return m.curLine, true
}

func (m *Model) CursorCard() (id string, ok bool) {
	if !m.onCard || m.cardIdx < 0 || m.cardIdx >= len(m.cards) {
		return "", false
	}
	return m.cards[m.cardIdx].ID, true
}

// ScreenRow returns the row of the component where the line with that index in File.Lines is drawn now.
func (m *Model) ScreenRow(index int) (y int, ok bool) {
	if index < 0 || index >= len(m.lineRow) {
		return 0, false
	}
	y, _, ok = m.rowAt(m.lineRow[index])
	return y, ok
}

// CardScreenRows returns the first row and the number of rows where the card is drawn now, cut to the component.
func (m *Model) CardScreenRows(id string) (y, height int, ok bool) {
	for i, c := range m.cards {
		if c.ID == id && i < len(m.cardRow) {
			y, height, ok = m.rowAt(m.cardRow[i])
			return y, height, ok
		}
	}
	return 0, 0, false
}

// LineScreenRows returns the first row and the number of rows where the line with that index in File.Lines is drawn now, cut to the component.
func (m *Model) LineScreenRows(index int) (y, height int, ok bool) {
	if index < 0 || index >= len(m.lineRow) {
		return 0, 0, false
	}
	return m.rowAt(m.lineRow[index])
}

func (m *Model) rowAt(r int) (y, height int, ok bool) {
	if r < m.top || r >= len(m.rows) || m.message != "" || m.width <= 0 {
		return 0, 0, false
	}
	y = -m.topRow
	for i := m.top; i < r && y < m.height; i++ {
		y += m.rowHeight(i)
	}
	if y >= m.height {
		return 0, 0, false
	}
	end := min(y+m.rowHeight(r), m.height)
	y = max(y, 0)
	return y, end - y, true
}

func (m *Model) HasSelection() bool { return m.anchor >= 0 }

func (m *Model) ClearSelection() bool {
	had := m.anchor >= 0
	m.anchor = -1
	return had
}

// Selection returns the half-open range of the selection, or of the cursor line. A cursor on a card ends the selection on the last line of that card. With no selection and the cursor on a card, it returns false. In the hunk form the range includes the hidden lines between its ends.
func (m *Model) Selection() (r diff.Range, ok bool) {
	if (m.onCard && m.anchor < 0) || m.curLine < 0 {
		return diff.Range{}, false
	}
	lo, hi := m.curLine, m.curLine
	if m.anchor >= 0 {
		lo, hi = min(m.anchor, m.curLine), max(m.anchor, m.curLine)
	}
	return diff.Range{Start: lo, End: hi + 1}, true
}

// CurrentHunk returns the hunk that contains the cursor line.
func (m *Model) CurrentHunk() (hunk int, ok bool) {
	if m.onCard || m.curLine < 0 {
		return 0, false
	}
	return diff.HunkAt(m.file, m.curLine)
}

// Click moves the cursor to the row at y.
func (m *Model) Click(y int) bool {
	if m.message != "" || y < 0 || y >= m.height {
		return false
	}
	at := -m.topRow
	for r := m.top; r < len(m.rows) && at < m.height; r++ {
		h := m.rowHeight(r)
		if y < at+h {
			if m.rows[r].pos < 0 {
				return false
			}
			m.setCursorRow(r)
			m.revealKeep(r)
			return true
		}
		at += h
	}
	return false
}

// Scroll moves the viewport by delta rows and keeps the cursor inside it.
func (m *Model) Scroll(delta int) {
	if len(m.rows) == 0 {
		return
	}
	if m.wrap {
		m.shift(delta)
		m.clampTop()
		m.keepCursorVisible()
		return
	}
	m.top += delta
	m.clampTop()
	cur := m.curRow()
	if cur < 0 {
		return
	}
	if cur < m.top {
		m.cursorNear(m.top, 1)
		return
	}
	last, h := m.top, 0
	for r := m.top; r < len(m.rows); r++ {
		h += m.rowHeight(r)
		if h > m.height && r > m.top {
			break
		}
		last = r
	}
	if cur > last {
		m.cursorNear(last, -1)
	}
}

func (m *Model) cursorNear(r, dir int) {
	p := sort.SearchInts(m.selRows, r)
	if dir > 0 {
		p = min(p, len(m.selRows)-1)
	} else {
		if p >= len(m.selRows) || m.selRows[p] > r {
			p--
		}
		p = max(p, 0)
	}
	if p >= 0 && p < len(m.selRows) {
		m.setCursorRow(m.selRows[p])
	}
}

func (m *Model) moveBy(delta int, scroll bool) {
	if len(m.selRows) == 0 {
		return
	}
	cur := m.curRow()
	if cur < 0 {
		m.setCursorRow(m.selRows[0])
		m.reveal(m.curRow())
		return
	}
	if scroll && m.wrap {
		m.pageWrapped(delta)
		return
	}
	p := min(max(m.rows[cur].pos+delta, 0), len(m.selRows)-1)
	next := m.selRows[p]
	if next == cur {
		if m.wrap && !scroll {
			m.nudge(delta)
		}
		return
	}
	m.setCursorRow(next)
	if scroll {
		m.top += next - cur
		m.clampTop()
	}
	m.reveal(next)
}

func (m *Model) goLine(idx int, third bool) {
	if idx < 0 || idx >= len(m.file.Lines) || m.lineRow[idx] < 0 {
		return
	}
	r := m.lineRow[idx]
	m.setCursorRow(r)
	if third {
		m.placeThird(r)
	} else {
		m.reveal(r)
	}
}

func (m *Model) stepCard(dir int) bool {
	cur := m.curRow()
	if cur < 0 {
		cur = -1
		if dir < 0 {
			cur = len(m.rows)
		}
	}
	best := -1
	for _, r := range m.cardRow {
		if r < 0 {
			continue
		}
		if dir > 0 && r > cur && (best < 0 || r < best) || dir < 0 && r < cur && r > best {
			best = r
		}
	}
	if best < 0 {
		return false
	}
	m.setCursorRow(best)
	m.reveal(best)
	return true
}

func (m *Model) GoToFirstCard() bool { return m.edgeCard(1) }

func (m *Model) GoToLastCard() bool { return m.edgeCard(-1) }

func (m *Model) edgeCard(dir int) bool {
	line, onCard, idx, id := m.curLine, m.onCard, m.cardIdx, m.cardID
	m.curLine, m.onCard = -1, false
	if m.stepCard(dir) {
		return true
	}
	m.curLine, m.onCard, m.cardIdx, m.cardID = line, onCard, idx, id
	return false
}

func (m *Model) setCursorRow(r int) {
	if r < 0 || r >= len(m.rows) {
		return
	}
	rw := m.rows[r]
	switch rw.kind {
	case rowLine:
		m.curLine, m.onCard = rw.idx, false
	case rowCard:
		m.onCard, m.cardIdx = true, rw.idx
		m.cardID = m.cards[rw.idx].ID
		m.curLine = m.cards[rw.idx].e
	}
}

func (m *Model) curRow() int {
	if m.onCard {
		if m.cardIdx >= 0 && m.cardIdx < len(m.cardRow) {
			return m.cardRow[m.cardIdx]
		}
		return -1
	}
	if m.curLine >= 0 && m.curLine < len(m.lineRow) {
		return m.lineRow[m.curLine]
	}
	return -1
}

func (m *Model) rowHeight(r int) int {
	switch rw := m.rows[r]; {
	case rw.kind == rowCard:
		return m.cardHeight(rw.idx)
	case rw.kind == rowLine && m.wrap:
		return m.layout(rw.idx).height()
	}
	return 1
}

func (m *Model) maxTop() int {
	n := len(m.rows)
	if n == 0 {
		return 0
	}
	t, h := n, 0
	for t > 0 {
		hh := m.rowHeight(t - 1)
		if h+hh > m.height {
			break
		}
		h += hh
		t--
	}
	return min(t, n-1)
}

func (m *Model) clampTop() {
	if m.wrap {
		m.clampPos()
		return
	}
	m.top, m.topRow = max(0, min(m.top, m.maxTop())), 0
}

func (m *Model) reveal(r int) {
	if r < 0 || r >= len(m.rows) {
		return
	}
	if m.wrap {
		m.showWrapped(r, true)
		return
	}
	if r < m.top {
		m.top = r
		return
	}
	h := 0
	for i := m.top; i <= r; i++ {
		h += m.rowHeight(i)
		if h > m.height {
			break
		}
	}
	if h <= m.height {
		return
	}
	if m.rowHeight(r) >= m.height {
		m.top = r
		return
	}
	h, t := 0, r
	for t >= 0 {
		h += m.rowHeight(t)
		if h > m.height {
			break
		}
		t--
	}
	m.top = t + 1
}

func (m *Model) placeThird(r int) {
	if m.wrap {
		m.placeAt(r, max(min(m.height/3, m.height-m.rowHeight(r)), 0))
		m.clampPos()
		m.showWrapped(r, true)
		return
	}
	t, h := r, 0
	for t > 0 && h < m.height/3 {
		t--
		h += m.rowHeight(t)
	}
	m.top, m.topRow = t, 0
	m.clampTop()
	m.reveal(r)
}

// revealKeep is reveal for a view change that is not a cursor move: it does not scroll a line that is taller than the screen and already shows.
func (m *Model) revealKeep(r int) {
	if m.wrap {
		m.showWrapped(r, false)
		return
	}
	m.reveal(r)
}

func (m *Model) settle() {
	m.clampTop()
	if r := m.curRow(); r >= 0 {
		m.revealKeep(r)
	}
}

func (m *Model) preserveView(f func()) {
	off := -1
	if r := m.curRow(); r >= 0 {
		off = r - m.top
	}
	var wrapY int
	var wrapOK bool
	if m.wrap {
		wrapY, wrapOK = m.cursorY()
	}
	f()
	r := m.curRow()
	if r >= 0 && m.wrap {
		if wrapOK {
			m.placeAt(r, wrapY)
		}
	} else if r >= 0 && off >= 0 {
		m.top = r - off
	}
	m.clampTop()
	if r >= 0 {
		m.revealKeep(r)
	}
}

func (m *Model) resetText() {
	m.disp = make([]dline, len(m.file.Lines))
	m.dropLayouts()
	m.dropMatches()
	m.maxWOK = false
	clear(m.cache)
}

func (m *Model) computeNumbers() {
	mx := 0
	for _, l := range m.file.Lines {
		mx = max(mx, l.Old, l.New)
	}
	m.nw = max(3, len(itoa(mx)))
	m.gutter = 2*m.nw + 5
	if m.file.Merged {
		m.gutter += 2
	}
}

func remapLine(old diff.File, cur int, f diff.File) int {
	n := len(f.Lines)
	if n == 0 {
		return -1
	}
	if cur < 0 || cur >= len(old.Lines) {
		return 0
	}
	l := old.Lines[cur]
	if l.New > 0 {
		if i := slices.IndexFunc(f.Lines, func(x diff.Line) bool { return x.New == l.New && x.Kind != diff.Gap }); i >= 0 {
			return i
		}
	}
	if l.Old > 0 {
		if i := slices.IndexFunc(f.Lines, func(x diff.Line) bool { return x.Old == l.Old && x.Kind != diff.Gap }); i >= 0 {
			return i
		}
	}
	return min(cur, n-1)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}

func spaces(n int) string { return strings.Repeat(" ", max(n, 0)) }
