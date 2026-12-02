package diffview

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/ui/text"
)

// changesOf is a variable so that a test can count the calls.
var changesOf = diff.Changes

// changed returns the changed ranges of line i as display offsets. It computes the whole hunk of the line on the first call.
func (m *Model) changed(i int) [][2]int {
	if !m.disp[i].chgOK {
		m.fillChanged(i)
	}
	return m.disp[i].chg
}

func (m *Model) fillChanged(i int) {
	m.disp[i].chgOK = true
	hs := m.file.Hunks
	k := sort.Search(len(hs), func(j int) bool { return hs[j].End > i })
	if k == len(hs) || hs[k].Start > i || hs[k].End > len(m.disp) {
		return
	}
	h := hs[k]
	res := changesOf(&m.file, h)
	for n := h.Start; n < h.End; n++ {
		m.disp[n].chgOK = true
		if n-h.Start < len(res) && len(res[n-h.Start]) > 0 {
			m.disp[n].chg = m.mapSpans(n, res[n-h.Start])
		}
	}
}

// mapSpans converts byte ranges of the raw text of line i to byte ranges of m.display(i), or nil when the pieces do not expand to the display text.
func (m *Model) mapSpans(i int, spans []diff.Span) [][2]int {
	raw, disp := m.file.Lines[i].Text, m.display(i)
	spans = snapSpans(raw, spans)
	out := make([][2]int, 0, len(spans))
	pos, dl, col := 0, 0, 0
	piece := func(to int) bool {
		if to < pos || to > len(raw) {
			return false
		}
		var p string
		p, col = text.ExpandTabsFrom(sanitize(raw[pos:to]), col, m.tab)
		if !strings.HasPrefix(disp[dl:], p) {
			return false
		}
		pos, dl = to, dl+len(p)
		return true
	}
	for _, s := range spans {
		if !piece(s.Start) {
			return nil
		}
		from := dl
		if !piece(s.End) {
			return nil
		}
		if dl > from {
			out = append(out, [2]int{from, dl})
		}
	}
	if !piece(len(raw)) || dl != len(disp) {
		return nil
	}
	return out
}

// snapSpans widens each span to the grapheme cluster edges of raw, because a split cluster has another width than the whole one.
func snapSpans(raw string, spans []diff.Span) []diff.Span {
	ascii := true
	for k := 0; k < len(raw) && ascii; k++ {
		ascii = raw[k] < utf8.RuneSelf
	}
	prev := 0
	for _, s := range spans {
		if s.Start < prev || s.End < s.Start || s.End > len(raw) {
			return spans
		}
		prev = s.End
	}
	if ascii {
		return spans
	}
	edges := []int{0}
	for pos := 0; pos < len(raw); {
		c, _ := nextCluster(raw[pos:])
		if c == "" {
			return spans
		}
		pos += len(c)
		edges = append(edges, pos)
	}
	out := make([]diff.Span, 0, len(spans))
	for _, s := range spans {
		lo, hi := edges[sort.SearchInts(edges, s.Start+1)-1], edges[sort.SearchInts(edges, s.End)]
		if n := len(out); n > 0 && lo <= out[n-1].End {
			out[n-1].End = max(out[n-1].End, hi)
			continue
		}
		out = append(out, diff.Span{Start: lo, End: hi})
	}
	return out
}
