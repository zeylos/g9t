package diffview

import (
	"strings"
	"unicode/utf8"
)

// fenwick is a binary indexed tree of the heights of the rows.
type fenwick struct {
	v []int
	t []int
}

func (f *fenwick) build(vals []int) {
	n := len(vals)
	f.v = append(f.v[:0], vals...)
	f.t = append(f.t[:0], vals...)
	for i := 1; i <= n; i++ {
		if j := i + i&-i; j <= n {
			f.t[j-1] += f.t[i-1]
		}
	}
}

func (f *fenwick) set(i, v int) {
	d := v - f.v[i]
	f.v[i] = v
	for j := i + 1; j <= len(f.t); j += j & -j {
		f.t[j-1] += d
	}
}

// prefix returns the sum of the first n values.
func (f *fenwick) prefix(n int) int {
	s := 0
	for j := min(n, len(f.t)); j > 0; j -= j & -j {
		s += f.t[j-1]
	}
	return s
}

func (f *fenwick) total() int { return f.prefix(len(f.t)) }

type heightKey struct {
	tw, bw, tab, height int
	wrap                bool
}

type thumbMemo struct {
	ok     bool
	epoch  uint32
	height int
	top    int
	topRow int
	start  int
}

func (m *Model) heightKeyNow() heightKey {
	return heightKey{tw: m.textArea(), bw: m.bodyWidth(), tab: m.tab, height: m.height, wrap: m.wrap}
}

// syncKey drops the heights that a change of the width, the wrap or the tab width made wrong.
func (m *Model) syncKey() {
	k := m.heightKeyNow()
	if k == m.hKey && len(m.lineH) == len(m.file.Lines) {
		return
	}
	if k.tw != m.hKey.tw || k.tab != m.hKey.tab || k.wrap != m.hKey.wrap || len(m.lineH) != len(m.file.Lines) {
		m.lineH = make([]int32, len(m.file.Lines))
	}
	m.hKey = k
	m.hDirty = true
}

func (m *Model) syncHeights() {
	m.syncKey()
	if !m.hDirty {
		return
	}
	vals := m.hBuf[:0]
	for r := range m.rows {
		vals = append(vals, m.estHeight(r))
	}
	m.hBuf = vals
	m.hts.build(vals)
	m.hDirty = false
	m.hEpoch++
}

func (m *Model) noteLine(i, h int) {
	if !m.wrap {
		return
	}
	m.syncKey()
	m.lineH[i] = int32(h)
	if m.hDirty || i >= len(m.lineRow) {
		return
	}
	if r := m.lineRow[i]; r >= 0 && r < len(m.rows) && m.rows[r].kind == rowLine && m.rows[r].idx == i {
		m.hts.set(r, h)
	}
}

func (m *Model) noteCard(ci int) {
	m.syncKey()
	if m.hDirty || ci >= len(m.cardRow) {
		return
	}
	if r := m.cardRow[ci]; r >= 0 && r < len(m.rows) && m.rows[r].kind == rowCard && m.rows[r].idx == ci {
		m.hts.set(r, m.cardHeight(ci))
	}
}

// estHeight returns the screen rows of row r. It uses an exact height when one is known, and estimates the others.
func (m *Model) estHeight(r int) int {
	rw := m.rows[r]
	switch rw.kind {
	case rowCard:
		c := &m.cards[rw.idx]
		limit := max(3, m.height-1)
		if bw := m.bodyWidth(); c.laid && c.lw == bw && c.lt == m.tab {
			return min(2+len(c.lines), limit)
		}
		n := strings.Count(c.Body, "\n") + 1 + utf8.RuneCountInString(c.Body)/max(m.bodyWidth(), 1)
		return min(2+n, limit)
	case rowLine:
		if !m.wrap {
			return 1
		}
		tw := m.textArea()
		if tw <= 0 {
			return 1
		}
		if l := &m.disp[rw.idx].lay; l.gen == m.layGen && l.tw == tw {
			return l.height()
		}
		if h := m.lineH[rw.idx]; h > 0 {
			return int(h)
		}
		return m.lineEst(rw.idx, tw)
	}
	return 1
}

// estLine estimates the rows of a line from the cell widths of its text.
func (m *Model) estLine(raw string, tw int) int {
	cells, indent := m.estCells(raw)
	return estRows(cells, indent, tw)
}

// estCells returns the cells of a line and its leading indent cells. Neither depends on the text width. A tab inside the text counts as half a tab stop.
func (m *Model) estCells(raw string) (cells, indent int) {
	rest := strings.TrimLeft(raw, " \t")
	if n := len(raw) - len(rest); n > 0 {
		cells = n + strings.Count(raw[:n], "\t")*(m.tab-1)
		indent = cells
	}
	if isASCII(rest) {
		return cells + len(rest) + strings.Count(rest, "\t")*(max(m.tab/2, 1)-1), indent
	}
	for {
		seg, tail, found := strings.Cut(rest, "\t")
		cells += estWidth(seg)
		if !found {
			break
		}
		cells += max(m.tab/2, 1)
		rest = tail
	}
	return cells, indent
}

func estRows(cells, indent, tw int) int {
	if cells <= tw {
		return 1
	}
	lead := min(indent, tw/2)
	return 1 + (cells-tw+tw-lead-1)/(tw-lead)
}

// estWidth counts one cell per rune, two for the wide East Asian and emoji ranges, and none for combining marks. It skips the grapheme clusters, which cost 8 us per line.
func estWidth(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case r < 0x300:
			n++
		case r < 0x370, r >= 0x200B && r <= 0x200F, r >= 0xFE00 && r <= 0xFE0F:
		case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
			r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE6F, r >= 0xFF00 && r <= 0xFF60,
			r >= 0xFFE0 && r <= 0xFFE6, r >= 0x1F300 && r <= 0x1F64F, r >= 0x1F900 && r <= 0x1F9FF,
			r >= 0x20000 && r <= 0x3FFFD:
			n += 2
		default:
			n++
		}
	}
	return n
}

// lineEst returns the estimated rows of line i. The cells are cached because the width of the text changes on each resize.
func (m *Model) lineEst(i, tw int) int {
	d := &m.disp[i]
	if d.estCells == 0 {
		c, ind := m.estCells(m.file.Lines[i].Text)
		d.estCells, d.estIndent = int32(c+1), int32(ind)
	}
	return estRows(int(d.estCells-1), int(d.estIndent), tw)
}

// rowTotals returns the number of screen rows of all items and the number of rows above the viewport. Away from the layouts that exist the numbers are estimates.
func (m *Model) rowTotals() (total, above int) {
	if !m.wrap && len(m.cards) == 0 {
		return len(m.rows), m.top
	}
	m.syncHeights()
	return m.hts.total(), m.hts.prefix(m.top) + m.topRow
}

// steadyThumb keeps the thumb from moving against the scroll while estimates become exact heights.
func (m *Model) steadyThumb(start, size int, ends bool) int {
	b := &m.thumb
	free := m.height - size
	if !ends && b.ok && b.epoch == m.hEpoch && b.height == m.height {
		switch {
		case m.top > b.top || m.top == b.top && m.topRow > b.topRow:
			start = max(start, b.start)
		case m.top < b.top || m.topRow < b.topRow:
			start = min(start, b.start)
		default:
			start = b.start
		}
		if free >= 2 {
			start = max(1, min(start, free-1))
		}
	}
	start = max(0, min(start, free))
	*b = thumbMemo{ok: true, epoch: m.hEpoch, height: m.height, top: m.top, topRow: m.topRow, start: start}
	return start
}
