package diffview

import (
	"sort"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/highlight"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	ellipsis        = "…"
	noNewlineMarker = " \\ No newline at end of file"
)

func sanitize(s string) string {
	if utf8.ValidString(s) && strings.IndexFunc(s, isBad) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isBad(r) {
			return '?'
		}
		return r
	}, s)
}

func isBad(r rune) bool { return r != '\t' && text.Unsafe(r) }

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func clean(s string, tab int) string { return text.ExpandTabs(sanitize(s), tab) }

func nextCluster(s string) (string, int) { return ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth) }

func (m *Model) display(i int) string {
	d := &m.disp[i]
	if !d.ok {
		d.text = clean(m.file.Lines[i].Text, m.tab)
		d.ok = true
	}
	return d.text
}

func (m *Model) spansFor(i int) []highlight.Span {
	l := m.file.Lines[i]
	side := func(s [][]highlight.Span, n int) []highlight.Span {
		if n >= 1 && n <= len(s) {
			return s[n-1]
		}
		return nil
	}
	switch l.Kind {
	case diff.Removed:
		return side(m.hlOld, l.Old)
	case diff.Added:
		return side(m.hlNew, l.New)
	case diff.Context:
		if sp := side(m.hlNew, l.New); sp != nil {
			return sp
		}
		return side(m.hlOld, l.Old)
	}
	return nil
}

func (m *Model) segments(i int) []seg {
	d := &m.disp[i]
	if d.segsOK {
		return d.segs
	}
	d.segsOK = true
	sp := m.spansFor(i)
	if len(sp) == 0 {
		return nil
	}
	raw := m.file.Lines[i].Text
	off := 0
	for _, s := range sp {
		if !strings.HasPrefix(raw[off:], s.Text) {
			return nil
		}
		off += len(s.Text)
	}
	if off != len(raw) {
		return nil
	}
	var b strings.Builder
	var segs []seg
	col := 0
	for _, s := range sp {
		var piece string
		piece, col = text.ExpandTabsFrom(sanitize(s.Text), col, m.tab)
		b.WriteString(piece)
		if b.Len() > 0 && (len(segs) == 0 || segs[len(segs)-1].end < b.Len()) {
			segs = append(segs, seg{b.Len(), s.Class})
		}
	}
	if b.String() != m.display(i) {
		return nil
	}
	d.segs = segs
	return segs
}

func (m *Model) flags(i int, isCur bool) uint8 {
	var f uint8
	if isCur {
		f |= fMarker
		if m.focused {
			f |= fCursorBg
		} else {
			f |= fCursorIdle
		}
		if m.matchSet != nil && m.matchSet[i] {
			f |= fMatchCurrent
		}
	}
	if m.anchor >= 0 && m.curLine >= 0 && i >= min(m.anchor, m.curLine) && i <= max(m.anchor, m.curLine) {
		f |= fSelected
	}
	if m.inRange[i] {
		f |= fRange
	}
	return f
}

func (m *Model) codeRow(i int, f uint8) string {
	return m.cached(rowKey{line: i, flags: f, stage: m.file.Lines[i].Stage}, func() string { return m.drawLine(i, f) })
}

func (m *Model) cached(key rowKey, draw func() string) string {
	if s, ok := m.cache[key]; ok {
		return s
	}
	s := draw()
	if len(m.cache) >= maxCache {
		clear(m.cache)
	}
	m.cache[key] = s
	return s
}

func (m *Model) numField(n int) string {
	if n == 0 {
		return spaces(m.nw)
	}
	s := itoa(n)
	return spaces(m.nw-len(s)) + s
}

type sgr struct{ pre, suf string }

func (s sgr) wrap(t string) string { return s.pre + t + s.suf }

const (
	roleBG uint8 = iota
	roleNumber
	roleSign
	roleMarker
	roleRange
	roleCode
	roleCardEdge
	roleCardBody
	roleCardMarker
	roleCardFlag
	roleCardDim
	roleNoEOL
)

type styleKey struct {
	role        uint8
	class       highlight.Class
	row         theme.Row
	cursor, sel bool
	idle        bool
	thread      bool
	changed     bool
}

func (m *Model) paint(k styleKey) sgr {
	if s, ok := m.styles[k]; ok {
		return s
	}
	th := m.th
	bg := th.Background(k.row, k.cursor, k.sel)
	if k.idle {
		bg = th.IdleBackground(k.row)
	}
	cur := th.Cursor
	if k.idle {
		cur = th.IdleBackground(theme.RowPlain)
	}
	edge := func(st lipgloss.Style) lipgloss.Style { return th.Edge(st, k.cursor, k.idle) }
	var st lipgloss.Style
	switch k.role {
	case roleBG:
		st = bg
	case roleNumber:
		st = th.Gutter(theme.GutterNumber, k.row, k.cursor, k.sel, k.idle)
	case roleSign:
		st = th.Gutter(theme.GutterSign, k.row, k.cursor, k.sel, k.idle)
	case roleMarker:
		st = th.Gutter(theme.GutterMarker, k.row, k.cursor, k.sel, k.idle)
	case roleRange:
		st = th.Gutter(theme.GutterRange, k.row, k.cursor, k.sel, k.idle)
	case roleCardEdge:
		st = th.CardBorder
		if k.thread {
			st = th.ThreadBorder
		}
		if k.sel {
			st = th.CardSent
		}
		st = edge(st)
	case roleCardBody:
		st = th.Pane(lipgloss.NewStyle())
		if k.sel {
			st = th.Pane(th.CardSent)
		}
	case roleCardMarker:
		st = th.Pane(lipgloss.NewStyle().Bold(true))
		if k.cursor {
			st = th.Pane(cur.Bold(true))
		}
	case roleCardFlag:
		st = th.Pane(th.Flag)
	case roleCardDim:
		st = th.Pane(th.TableDim)
	case roleNoEOL:
		st = th.Gutter(theme.GutterNoEOL, k.row, k.cursor, k.sel, k.idle)
	default:
		if k.changed {
			st = th.ChangedCode(k.class, k.row)
			break
		}
		st = m.codeStyle(k.class, k.row, k.cursor, k.sel, k.idle)
	}
	out := st.Render("x")
	i := strings.IndexByte(out, 'x')
	s := sgr{out[:i], out[i+1:]}
	m.styles[k] = s
	return s
}

// lineStyle holds what the colours of one drawn line depend on.
type lineStyle struct {
	kind                  theme.Row
	cursorBg, sel, idleBg bool
}

func (s lineStyle) key(role uint8) styleKey {
	return styleKey{role: role, row: s.kind, cursor: s.cursorBg, sel: s.sel, idle: s.idleBg}
}

// stageMark is the gutter mark of a merged file. Each mark is one cell wide.
func stageMark(s diff.Stage) string {
	switch s {
	case diff.Staged:
		return "●"
	case diff.Unstaged:
		return "○"
	case diff.IndexOnly:
		return "◐"
	}
	return " "
}

func newLineStyle(ln diff.Line, f uint8, merged bool) (lineStyle, string) {
	kind, sign := theme.RowPlain, " "
	staged := merged && ln.Stage == diff.Staged
	switch ln.Kind {
	case diff.Added:
		kind, sign = theme.RowAdded, "+"
		if staged {
			kind = theme.RowAddedStaged
		}
	case diff.Removed:
		kind, sign = theme.RowRemoved, "-"
		if staged {
			kind = theme.RowRemovedStaged
		}
	}
	idle := f&fCursorIdle != 0
	return lineStyle{kind: kind, cursorBg: f&fCursorBg != 0 || idle, sel: f&fSelected != 0, idleBg: idle}, sign
}

// writeGutter writes the cursor mark, the line numbers, the stage mark of a merged file and the sign. A row with no numbers has the same cells, empty.
func (m *Model) writeGutter(b *strings.Builder, ln diff.Line, f uint8, st lineStyle, sign string, numbers bool) {
	bg := m.paint(st.key(roleBG))
	switch {
	case f&fMarker != 0:
		b.WriteString(m.paint(st.key(roleMarker)).wrap(">"))
	case f&fRange != 0:
		b.WriteString(m.paint(st.key(roleRange)).wrap("|"))
	default:
		b.WriteString(bg.wrap(" "))
	}
	old, new := ln.Old, ln.New
	if !numbers {
		old, new, sign = 0, 0, " "
	}
	ns := m.paint(st.key(roleNumber))
	b.WriteString(ns.wrap(m.numField(old)))
	b.WriteString(bg.wrap(" "))
	b.WriteString(ns.wrap(m.numField(new)))
	b.WriteString(bg.wrap(" "))
	if m.file.Merged {
		if mark := stageMark(ln.Stage); mark != " " && sign != " " {
			b.WriteString(m.paint(st.key(roleSign)).wrap(mark))
		} else {
			b.WriteString(bg.wrap(" "))
		}
		b.WriteString(bg.wrap(" "))
	}
	if sign == " " {
		b.WriteString(bg.wrap(" "))
	} else {
		b.WriteString(m.paint(st.key(roleSign)).wrap(sign))
	}
	b.WriteString(bg.wrap(" "))
}

func (m *Model) drawLine(i int, f uint8) string {
	ln := m.file.Lines[i]
	st, sign := newLineStyle(ln, f, m.file.Merged)
	key := st.key
	bg := m.paint(key(roleBG))
	var b strings.Builder
	m.writeGutter(&b, ln, f, st, sign, true)
	tw := m.width - m.gutter
	if tw <= 0 {
		return ansi.Truncate(b.String(), m.width, "")
	}

	d := m.display(i)
	start, gap, ell := 0, 0, false
	if m.x > 0 {
		start, gap, ell = leftCut(d, m.x)
	}
	lead := gap
	if ell {
		lead++
	}
	if lead > tw {
		gap, lead = gap-(lead-tw), tw
	}
	var cutLen int
	var truncated bool
	var edges []int
	if rw := tw - lead; rw > 0 {
		cutLen, truncated, edges = clip(d[start:], rw)
	}
	shown := d[start : start+cutLen]
	if ell {
		code := key(roleCode)
		for _, sg := range m.segments(i) {
			if sg.end > start {
				code.class = sg.class
				break
			}
		}
		b.WriteString(m.paint(code).wrap(ellipsis))
	}
	if gap > 0 {
		b.WriteString(bg.wrap(spaces(gap)))
	}
	lastClass := m.writeCode(&b, i, d, start, cutLen, edges, f, st)
	used := lead + text.Width(shown)
	if truncated {
		code := key(roleCode)
		code.class = lastClass
		b.WriteString(m.paint(code).wrap(ellipsis))
		used += text.Width(ellipsis)
	}
	if ln.NoEOL && !truncated && used < tw {
		tail := text.Truncate(noNewlineMarker, tw-used)
		b.WriteString(m.paint(key(roleNoEOL)).wrap(tail))
		used += text.Width(tail)
	}
	if pad := tw - used; pad > 0 {
		b.WriteString(bg.wrap(spaces(pad)))
	}
	return b.String()
}

// writeCode writes d[start:start+cutLen] with the colours of the syntax and of the search matches. edges lists the cluster ends of that part, relative to start; nil means every offset is an edge. It returns the class of the last piece.
func (m *Model) writeCode(b *strings.Builder, i int, d string, start, cutLen int, edges []int, f uint8, st lineStyle) highlight.Class {
	up := func(off int) int { return start + snapTo(edges, off-start, cutLen, true) }
	down := func(off int) int { return start + snapTo(edges, off-start, cutLen, false) }
	segs := m.segments(i)
	var chg [][2]int
	if st.kind != theme.RowPlain && m.th.HasChanged() {
		chg = m.changed(i)
	}
	var ms [][2]int
	if m.matchSet != nil && m.matchSet[i] {
		if m.wrap {
			all := m.lineMatches(i)
			from := sort.Search(len(all), func(j int) bool { return all[j][1] > start })
			for _, mt := range all[from:] {
				if mt[0] >= start+cutLen {
					break
				}
				ms = append(ms, [2]int{down(mt[0]), up(mt[1])})
			}
		} else {
			lim := min(len(d), start+cutLen+4*len(m.needle))
			for lim < len(d) && !utf8.RuneStart(d[lim]) {
				lim++
			}
			ms = findAll(d[:lim], m.needle, m.fold)
			for k := range ms {
				ms[k][0], ms[k][1] = down(ms[k][0]), up(ms[k][1])
			}
		}
	}
	current := f&fMatchCurrent != 0
	pos, mi := start, 0
	si, ci := 0, 0
	if len(chg) > 0 {
		ci = sort.Search(len(chg), func(j int) bool { return chg[j][1] > start })
	}
	if segs != nil {
		si = sort.Search(len(segs), func(j int) bool { return segs[j].end > start })
	}
	lastClass := highlight.Plain
	hi := start + cutLen
	for pos < hi {
		end, class := hi, highlight.Plain
		if segs != nil {
			for si < len(segs) && up(segs[si].end) <= pos {
				si++
			}
			if si < len(segs) {
				end, class = min(up(segs[si].end), hi), segs[si].class
			}
		}
		inMatch := false
		for mi < len(ms) && ms[mi][1] <= pos {
			mi++
		}
		if mi < len(ms) {
			if ms[mi][0] <= pos {
				inMatch = true
				end = min(end, ms[mi][1])
			} else {
				end = min(end, ms[mi][0])
			}
		}
		inChg := false
		for ci < len(chg) && up(chg[ci][1]) <= pos {
			ci++
		}
		if ci < len(chg) {
			if cs := down(chg[ci][0]); cs <= pos {
				inChg = true
				end = min(end, up(chg[ci][1]))
			} else {
				end = min(end, cs)
			}
		}
		code := st.key(roleCode)
		code.class = class
		if inChg {
			code = styleKey{role: roleCode, class: class, row: st.kind, changed: true}
		}
		switch {
		case !inMatch:
			b.WriteString(m.paint(code).wrap(d[pos:end]))
		case current:
			b.WriteString(m.th.MatchCurrent.Inherit(m.codeStyle(class, st.kind, st.cursorBg, st.sel, st.idleBg)).Render(d[pos:end]))
		default:
			b.WriteString(m.th.Match.Inherit(m.codeStyle(class, st.kind, st.cursorBg, st.sel, st.idleBg)).Render(d[pos:end]))
		}
		pos, lastClass = end, class
	}
	return lastClass
}

func (m *Model) codeStyle(class highlight.Class, row theme.Row, cursor, selected, idle bool) lipgloss.Style {
	if idle {
		return m.th.IdleCode(class, row)
	}
	return m.th.Code(class, row, cursor, selected)
}

// clip returns the length of the part of d that shows in tw cells, and whether an ellipsis follows it. It reads only the first cells of d.
// For text that is not ASCII, edges lists the end offsets of the grapheme clusters of the shown part.
func clip(d string, tw int) (cutLen int, truncated bool, edges []int) {
	head := d[:min(len(d), tw+1)]
	if isASCII(head) {
		if len(d) <= tw {
			return len(d), false, nil
		}
		return tw - 1, true, nil
	}
	pos, w := 0, 0
	var ends []int
	for pos < len(d) && w <= tw {
		c, cw := nextCluster(d[pos:])
		pos += len(c)
		w += cw
		ends = append(ends, pos)
	}
	cutLen = pos
	if pos < len(d) || w > tw {
		cut := text.Truncate(d[:pos], tw)
		cutLen = len(cut)
		if strings.HasSuffix(cut, ellipsis) {
			cutLen -= len(ellipsis)
		}
		truncated = true
	}
	k := sort.SearchInts(ends, cutLen+1)
	ends = ends[:k]
	cutLen = 0
	if k > 0 {
		cutLen = ends[k-1]
	}
	return cutLen, truncated, ends
}

// leftCut finds where the text of d starts when the first x cells are hidden. start is a byte offset on a cluster edge.
// gap is the number of blank cells that stand for the visible half of a wide cluster that x cuts. ell reports that hidden text needs an ellipsis in the first cell.
func leftCut(d string, x int) (start, gap int, ell bool) {
	if isASCII(d[:min(len(d), x+2)]) {
		switch {
		case len(d) <= x:
			return len(d), 0, strings.TrimLeft(d, " ") != ""
		case strings.TrimLeft(d[:x], " ") == "":
			return x, 0, false
		}
		return x + 1, 0, true
	}
	pos, col := 0, 0
	walk := func(target int) {
		for pos < len(d) && col < target {
			c, w := nextCluster(d[pos:])
			pos += len(c)
			col += w
		}
	}
	walk(x)
	if pos == len(d) && col <= x {
		return len(d), 0, strings.TrimLeft(d, " ") != ""
	}
	if strings.TrimLeft(d[:pos], " ") == "" {
		return pos, col - x, false
	}
	walk(x + 1)
	if pos == len(d) && col < x+1 {
		return len(d), 0, false
	}
	return pos, col - (x + 1), true
}

// snapTo moves off to a cluster edge in edges: the next edge when up is true, the last edge otherwise. A nil edges means every offset is an edge.
func snapTo(edges []int, off, limit int, up bool) int {
	if edges == nil || off <= 0 || off >= limit {
		return min(max(off, 0), limit)
	}
	k := sort.SearchInts(edges, off)
	if k < len(edges) && edges[k] == off {
		return off
	}
	if up {
		if k < len(edges) {
			return edges[k]
		}
		return limit
	}
	if k == 0 {
		return 0
	}
	return edges[k-1]
}

func (m *Model) sepRow(r row) string {
	var label string
	switch {
	case r.hidden < 0:
		label = m.display(r.idx)
	case r.hidden == 1:
		label = "··· 1 line ···"
	default:
		label = "··· " + itoa(r.hidden) + " lines ···"
	}
	lead := min(m.gutter, m.width)
	t := text.Truncate(label, m.width-lead)
	bg := m.paint(styleKey{role: roleBG})
	return bg.wrap(spaces(lead)) + m.th.Pane(m.th.GapLine).Render(t) + bg.wrap(spaces(m.width-lead-text.Width(t)))
}

// View returns exactly height lines of exactly width cells.
func (m *Model) View() string {
	if m.height <= 0 {
		return ""
	}
	bg := m.paint(styleKey{role: roleBG})
	blank := bg.wrap(spaces(m.width))
	lines := make([]string, 0, m.height)
	msg := m.message
	if msg == "" && len(m.file.Lines) == 0 && len(m.cards) == 0 {
		msg = "No changes"
	}
	if m.width > 0 && msg != "" {
		t := text.Truncate(clean(msg, m.tab), m.width)
		lines = append(lines, m.th.Pane(m.th.TableEmpty).Render(t)+bg.wrap(spaces(m.width-text.Width(t))))
	} else if m.width > 0 {
		cur := m.curRow()
		for r := m.top; r < len(m.rows) && len(lines) < m.height; r++ {
			skip := 0
			if r == m.top {
				skip = m.topRow
			}
			switch rw := m.rows[r]; rw.kind {
			case rowLine:
				f := m.flags(rw.idx, r == cur)
				if !m.wrap {
					lines = append(lines, m.codeRow(rw.idx, f))
					break
				}
				for k, n := skip, m.layout(rw.idx).height(); k < n && len(lines) < m.height; k++ {
					lines = append(lines, m.wrapRow(rw.idx, k, f))
				}
			case rowSep:
				lines = append(lines, m.sepRow(rw))
			case rowCard:
				lines = append(lines, m.cardLines(rw.idx, r == cur)[skip:]...)
			}
		}
	}
	for len(lines) < m.height {
		lines = append(lines, blank)
	}
	return m.addScrollbar(lines[:m.height])
}

func (m *Model) wrapRow(i, k int, f uint8) string {
	return m.cached(rowKey{line: i, flags: f, row: k, stage: m.file.Lines[i].Stage}, func() string { return m.drawWrapRow(i, k, f) })
}

// clusterEdges returns the end offsets of the clusters of d[a:b], relative to a.
func clusterEdges(d string, a, b int) []int {
	var ends []int
	for pos := a; pos < b; {
		c, _ := nextCluster(d[pos:b])
		pos += len(c)
		ends = append(ends, pos-a)
	}
	return ends
}

// drawWrapRow draws row k of line i with wrap on.
func (m *Model) drawWrapRow(i, k int, f uint8) string {
	ln := m.file.Lines[i]
	st, sign := newLineStyle(ln, f, m.file.Merged)
	bg := m.paint(st.key(roleBG))
	var b strings.Builder
	m.writeGutter(&b, ln, f, st, sign, k == 0)
	tw := m.width - m.gutter
	if tw <= 0 {
		return ansi.Truncate(b.String(), m.width, "")
	}
	l := m.layout(i)
	d := m.display(i)
	used, capRow := 0, tw
	if k > 0 {
		used, capRow = l.ind, tw-l.ind
		b.WriteString(bg.wrap(spaces(l.ind)))
	}
	if k >= l.rows {
		tail := text.Truncate(noNewlineMarker, capRow)
		b.WriteString(m.paint(st.key(roleNoEOL)).wrap(tail))
		used += text.Width(tail)
	} else {
		a, e := l.rowRange(k)
		w := e - a
		if !l.ascii {
			w = text.Width(d[a:e])
		}
		if w <= capRow {
			var edges []int
			if !l.ascii {
				edges = clusterEdges(d, a, e)
			}
			m.writeCode(&b, i, d, a, e-a, edges, f, st)
			used += w
		} else if capRow > 0 {
			b.WriteString(m.paint(st.key(roleCode)).wrap(ellipsis))
			used++
		}
		if ln.NoEOL && k == l.rows-1 && !l.extra && used < tw {
			tail := text.Truncate(noNewlineMarker, tw-used)
			b.WriteString(m.paint(st.key(roleNoEOL)).wrap(tail))
			used += text.Width(tail)
		}
	}
	if pad := tw - used; pad > 0 {
		b.WriteString(bg.wrap(spaces(pad)))
	}
	return b.String()
}
