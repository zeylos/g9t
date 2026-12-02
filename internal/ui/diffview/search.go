package diffview

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/ui/text"
)

const matchContext = 8

// SetSearch marks the matches of s and moves the cursor to the first match at or after the cursor line, or after the card under the cursor. It returns the number of lines that match.
func (m *Model) SetSearch(s string) int {
	m.search = s
	m.needle, m.fold = s, false
	if s != "" && !strings.ContainsFunc(s, unicode.IsUpper) {
		m.fold = true
		m.needle = strings.ToLower(s)
	}
	clear(m.cache)
	m.recomputeMatches()
	if len(m.matches) == 0 {
		return 0
	}
	p := 0
	for p < len(m.matches) && (m.matches[p] < m.curLine || m.onCard && m.matches[p] == m.curLine) {
		p++
	}
	if p == len(m.matches) {
		p = 0
	}
	m.showLine(m.matches[p])
	m.goLine(m.matches[p], false)
	m.showMatchX(m.matches[p])
	return len(m.matches)
}

// MatchCount returns the number of lines that match the search.
func (m *Model) MatchCount() int { return len(m.matches) }

func (m *Model) Search() string { return m.search }

func (m *Model) ClearSearch() bool {
	if m.search == "" {
		return false
	}
	m.search, m.needle, m.fold = "", "", false
	m.matches, m.matchSet = nil, nil
	m.dropMatches()
	clear(m.cache)
	return true
}

func (m *Model) recomputeMatches() {
	m.dropMatches()
	m.matches = m.matches[:0]
	if m.search == "" {
		m.matchSet = nil
		return
	}
	m.matchSet = resizeBools(m.matchSet, len(m.file.Lines))
	nr := []rune(m.needle)
	for i, l := range m.file.Lines {
		if l.Kind == diff.Gap || m.file.Partial && m.lineRow[i] < 0 {
			continue
		}
		if hasMatch(m.display(i), m.needle, nr, m.fold) {
			m.matches = append(m.matches, i)
			m.matchSet[i] = true
		}
	}
	clear(m.cache)
}

func (m *Model) stepMatch(dir int) bool {
	n := len(m.matches)
	if n == 0 {
		return false
	}
	var target int
	if dir > 0 {
		target = m.matches[0]
		for _, l := range m.matches {
			if l > m.curLine {
				target = l
				break
			}
		}
	} else {
		target = m.matches[n-1]
		for k := n - 1; k >= 0; k-- {
			if l := m.matches[k]; l < m.curLine || m.onCard && l == m.curLine {
				target = l
				break
			}
		}
	}
	m.showLine(target)
	m.goLine(target, false)
	m.showMatchX(target)
	return true
}

// showMatchX changes the offset only when no match of line i is inside the visible columns.
func (m *Model) showMatchX(i int) {
	if m.wrap {
		m.showMatchRow(i)
		return
	}
	tw := m.textArea()
	if tw <= 0 {
		return
	}
	d := m.display(i)
	ms := findAll(d, m.needle, m.fold)
	if len(ms) == 0 {
		return
	}
	lo, hi := m.x, m.x+tw
	if m.x > 0 {
		lo++
	}
	if text.Width(d) > m.x+tw {
		hi--
	}
	for _, r := range ms {
		if a, b := text.Width(d[:r[0]]), text.Width(d[:r[1]]); a >= lo && b <= hi {
			return
		}
	}
	a, b := text.Width(d[:ms[0][0]]), text.Width(d[:ms[0][1]])
	ctx := min(matchContext, max((tw-(b-a))/2, 1))
	m.SetX(a - ctx)
}

func hasMatch(s, needle string, nr []rune, fold bool) bool {
	if !fold {
		return strings.Contains(s, needle)
	}
	if isASCII(s) {
		return strings.Contains(strings.ToLower(s), needle)
	}
	i, _ := foldIndex(s, nr, 0)
	return i >= 0
}

func findAll(s, needle string, fold bool) [][2]int {
	if needle == "" {
		return nil
	}
	var out [][2]int
	if fold && !isASCII(s) {
		nr := []rune(needle)
		for off := 0; ; {
			i, j := foldIndex(s, nr, off)
			if i < 0 {
				return out
			}
			out = append(out, [2]int{i, j})
			off = j
		}
	}
	hay := s
	if fold {
		hay = strings.ToLower(s)
	}
	for off := 0; ; {
		i := strings.Index(hay[off:], needle)
		if i < 0 {
			return out
		}
		out = append(out, [2]int{off + i, off + i + len(needle)})
		off += i + len(needle)
	}
}

// foldIndex finds the first match at or after byte from. It compares rune by rune on s, so offsets are always offsets of s.
func foldIndex(s string, nr []rune, from int) (start, end int) {
	if len(nr) == 0 {
		return -1, -1
	}
	for i := from; i < len(s); {
		j, k := i, 0
		for k < len(nr) && j < len(s) {
			r, w := utf8.DecodeRuneInString(s[j:])
			if unicode.ToLower(r) != nr[k] {
				break
			}
			j += w
			k++
		}
		if k == len(nr) {
			return i, j
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	return -1, -1
}
