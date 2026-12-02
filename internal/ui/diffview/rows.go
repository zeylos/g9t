package diffview

import (
	"slices"
	"sort"

	"github.com/zeylos/g9t/internal/diff"
)

func (m *Model) visibleRanges() []diff.Range {
	n := len(m.file.Lines)
	whole := []diff.Range{{Start: 0, End: n}}
	if n == 0 {
		return nil
	}
	if m.full {
		return whole
	}
	rs := diff.Fold(m.file, m.context)
	for _, c := range m.cards {
		rs = append(rs, diff.Range{Start: c.s, End: c.e + 1})
	}
	if len(rs) == 0 {
		return whole
	}
	slices.SortFunc(rs, func(a, b diff.Range) int { return a.Start - b.Start })
	out := rs[:1]
	for _, r := range rs[1:] {
		last := &out[len(out)-1]
		if r.Start <= last.End {
			last.End = max(last.End, r.End)
		} else {
			out = append(out, r)
		}
	}
	return out
}

func (m *Model) prepareCards() {
	n := len(m.file.Lines)
	for i := range m.cards {
		c := &m.cards[i]
		c.s, c.e = c.Start, c.End
		if n == 0 {
			c.s, c.e = -1, -1
			continue
		}
		c.e = min(max(c.e, 0), n-1)
		c.s = min(max(c.s, 0), c.e)
	}
	m.order = m.order[:0]
	for i := range m.cards {
		m.order = append(m.order, i)
	}
	sort.SliceStable(m.order, func(a, b int) bool {
		x, y := m.cards[m.order[a]], m.cards[m.order[b]]
		if x.e != y.e {
			return x.e < y.e
		}
		return x.s < y.s
	})
}

func (m *Model) rebuild() {
	n := len(m.file.Lines)
	m.maxWOK = false
	m.hDirty = true
	m.prepareCards()
	m.rows = m.rows[:0]
	m.lineRow = resizeInts(m.lineRow, n)
	m.cardRow = resizeInts(m.cardRow, len(m.cards))
	m.inRange = resizeBools(m.inRange, n)
	for _, c := range m.cards {
		for i := c.s; i >= 0 && i <= c.e; i++ {
			m.inRange[i] = true
		}
	}
	ci := 0
	flush := func(upTo int) {
		for ci < len(m.order) && m.cards[m.order[ci]].e <= upTo {
			k := m.order[ci]
			m.cardRow[k] = len(m.rows)
			m.rows = append(m.rows, row{kind: rowCard, idx: k})
			ci++
		}
	}
	flush(-1)
	prev := 0
	for _, r := range m.visibleRanges() {
		if r.Start > prev {
			m.rows = append(m.rows, row{kind: rowSep, hidden: r.Start - prev})
		}
		for i := r.Start; i < r.End; i++ {
			if m.file.Lines[i].Kind == diff.Gap {
				m.rows = append(m.rows, row{kind: rowSep, idx: i, hidden: -1})
			} else {
				m.lineRow[i] = len(m.rows)
				m.rows = append(m.rows, row{kind: rowLine, idx: i})
			}
			flush(i)
		}
		prev = r.End
	}
	if n > prev {
		m.rows = append(m.rows, row{kind: rowSep, hidden: n - prev})
	}
	flush(n)
	m.selRows = m.selRows[:0]
	for i := range m.rows {
		if m.rows[i].kind == rowSep {
			m.rows[i].pos = -1
			continue
		}
		m.rows[i].pos = len(m.selRows)
		m.selRows = append(m.selRows, i)
	}
	m.fixCursor()
	m.recomputeMatches()
	m.clampX()
}

func (m *Model) fixCursor() {
	if m.onCard && (m.cardIdx < 0 || m.cardIdx >= len(m.cards)) {
		m.onCard = false
	}
	if m.onCard {
		m.curLine = m.cards[m.cardIdx].e
		return
	}
	n := len(m.file.Lines)
	if n == 0 {
		m.curLine = -1
	} else if m.curLine >= 0 {
		m.curLine = min(m.curLine, n-1)
		m.curLine = m.nearestLine(m.curLine)
	}
	if m.curLine < 0 && len(m.selRows) > 0 {
		m.setCursorRow(m.selRows[0])
	}
	if m.curLine >= 0 && m.lineRow[m.curLine] < 0 {
		m.curLine = -1
	}
}

func (m *Model) nearestLine(i int) int {
	n := len(m.lineRow)
	for d := 0; d < n; d++ {
		if i-d >= 0 && m.lineRow[i-d] >= 0 {
			return i - d
		}
		if i+d < n && m.lineRow[i+d] >= 0 {
			return i + d
		}
	}
	return -1
}

func resizeInts(s []int, n int) []int {
	if cap(s) < n {
		s = make([]int, n)
	}
	s = s[:n]
	for i := range s {
		s[i] = -1
	}
	return s
}

func resizeBools(s []bool, n int) []bool {
	if cap(s) < n {
		return make([]bool, n)
	}
	s = s[:n]
	clear(s)
	return s
}
