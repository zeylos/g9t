package diffview

import (
	"strings"

	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/text"
)

func (m *Model) boxWidth() int { return m.width - 2 }

func (m *Model) bodyWidth() int { return max(m.boxWidth()-4, 0) }

func (m *Model) cardBody(ci int) []string {
	c := &m.cards[ci]
	if bw := m.bodyWidth(); !c.laid || c.lw != bw || c.lt != m.tab {
		c.lines, c.lw, c.lt, c.laid = wrapBody(c.Body, bw, m.tab), bw, m.tab, true
		m.noteCard(ci)
	}
	return c.lines
}

func (m *Model) cardHeight(ci int) int {
	return min(2+len(m.cardBody(ci)), max(3, m.height-1))
}

func wrapBody(body string, width, tab int) []string {
	body = strings.TrimRight(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var out []string
	for _, src := range strings.Split(body, "\n") {
		src = clean(src, tab)
		if width < 1 {
			out = append(out, "")
			continue
		}
		for _, l := range wrapLine(src, width) {
			if text.Width(l) > width {
				l = text.Truncate(l, width)
			}
			out = append(out, l)
		}
	}
	return out
}

func wrapLine(src string, width int) []string {
	var out []string
	cur, curW := "", 0
	first := true
	flush := func() {
		out = append(out, cur)
		cur, curW, first = "", 0, false
	}
	rest := src
	for rest != "" {
		sp := len(rest) - len(strings.TrimLeft(rest, " "))
		gap := sp
		rest = rest[sp:]
		wl := strings.IndexByte(rest, ' ')
		if wl < 0 {
			wl = len(rest)
		}
		word := rest[:wl]
		rest = rest[wl:]
		if word == "" {
			break
		}
		ww := text.Width(word)
		if curW+gap+ww <= width {
			cur += spaces(gap) + word
			curW += gap + ww
			continue
		}
		if cur != "" {
			flush()
		}
		if !first {
			gap = 0
		}
		gap = min(gap, width)
		if gap+ww <= width {
			cur, curW = spaces(gap)+word, gap+ww
			continue
		}
		piece, pw := spaces(gap), gap
		for w := word; w != ""; {
			cl, cw := nextCluster(w)
			w = w[len(cl):]
			if pw+cw > width && piece != "" {
				if strings.Trim(piece, " ") != "" {
					cur = piece
					flush()
				}
				piece, pw = "", 0
			}
			piece += cl
			pw += cw
		}
		cur, curW = piece, pw
	}
	if cur != "" || len(out) == 0 {
		out = append(out, cur)
	}
	return out
}

type piece struct {
	s  string
	st sgr
}

func renderPieces(ps []piece) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.st.wrap(p.s))
	}
	return b.String()
}

func (m *Model) cardStyles(c cardInfo, isCur bool) (edge, body, marker sgr) {
	sent := c.State == review.Sent
	return m.paint(styleKey{role: roleCardEdge, cursor: isCur, idle: isCur && !m.focused, sel: sent, thread: c.ReadOnly}),
		m.paint(styleKey{role: roleCardBody, sel: sent}),
		m.paint(styleKey{role: roleCardMarker, cursor: true, idle: !m.focused})
}

func (m *Model) cardLines(ci int, isCur bool) []string {
	c := m.cards[ci]
	h := m.cardHeight(ci)
	out := make([]string, 0, h)
	bw := m.boxWidth()
	if bw < 2 {
		for k := 0; k < h; k++ {
			lead := " "
			if isCur && k == 0 {
				lead = ">"
			}
			lead = text.Truncate(lead, m.width)
			out = append(out, m.paint(styleKey{role: roleBG}).wrap(lead+spaces(m.width-text.Width(lead))))
		}
		return out
	}
	edge, body, marker := m.cardStyles(c, isCur)
	dim := m.paint(styleKey{role: roleCardDim})
	bg := m.paint(styleKey{role: roleBG})
	line := func(k int, content string) string {
		lead := bg.wrap(" ")
		if isCur && k == 0 {
			lead = marker.wrap(">")
		}
		return lead + bg.wrap(" ") + content
	}
	lines := m.cardBody(ci)
	rows := h - 2
	shown, more := len(lines), 0
	if len(lines) > rows {
		shown = rows - 1
		more = len(lines) - shown
	}
	out = append(out, line(0, m.cardTop(c, bw, edge)))
	iw := m.bodyWidth()
	for k := 0; k < rows; k++ {
		var content string
		if bw >= 5 {
			t, st := "", body
			if k < shown {
				t = lines[k]
			} else {
				t, st = "… "+itoa(more)+" more lines", dim
			}
			t = text.Truncate(t, iw)
			content = edge.wrap("│") + bg.wrap(" ") + st.wrap(t) + bg.wrap(spaces(iw-text.Width(t))+" ") + edge.wrap("│")
		} else {
			content = edge.wrap("│") + bg.wrap(spaces(bw-2)) + edge.wrap("│")
		}
		out = append(out, line(k+1, content))
	}
	out = append(out, line(h-1, edge.wrap("╰"+strings.Repeat("─", bw-2)+"╯")))
	return out
}

func (m *Model) cardTop(c cardInfo, bw int, edge sgr) string {
	if bw < 8 {
		return edge.wrap("╭" + strings.Repeat("─", bw-2) + "╮")
	}
	border := edge
	var parts []string
	for _, p := range []string{string(c.State), c.Label, c.Age} {
		if p = clean(p, m.tab); p != "" {
			parts = append(parts, p)
		}
	}
	flag := m.paint(styleKey{role: roleCardFlag})
	ps := []piece{{strings.Join(parts, " · "), border}}
	for _, f := range c.Flags {
		ps = append(ps, piece{" · ", border}, piece{clean(f, m.tab), flag})
	}
	avail := bw - 6
	used := 0
	var hdr []piece
	for _, p := range ps {
		w := text.Width(p.s)
		if used+w > avail {
			cut := text.Truncate(p.s, avail-used)
			hdr = append(hdr, piece{cut, p.st})
			used += text.Width(cut)
			break
		}
		hdr = append(hdr, p)
		used += w
	}
	head := renderPieces(hdr)
	fill := bw - 5 - used
	return edge.wrap("╭─ ") + head + edge.wrap(" "+strings.Repeat("─", fill)+"╮")
}
