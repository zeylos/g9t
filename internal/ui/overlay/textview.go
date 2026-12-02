package overlay

import (
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const viewTabWidth = 4

type TextView struct {
	th            *theme.Theme
	surface       theme.Surface
	title, raw    string
	lines         []string
	width, height int
	top           int
	search        string
	matchLines    []int
	current       int
	searching     bool
	bare          bool
	tail          string
	pinned        int
	x             int
	widest        int
	widestValid   bool
	wrap          bool
	topRow        int
	rowCache      map[int][]text.WrapRow
	layouts       int
}

func NewTextView(th *theme.Theme) *TextView { return &TextView{th: th} }

func (v *TextView) SetTheme(th *theme.Theme) { v.th = th }

// SetSurface sets the background of the view. The default is the body. A view inside a window must use the dialog surface.
func (v *TextView) SetSurface(s theme.Surface) { v.surface = s }

func (v *TextView) fill() lipgloss.Style { return v.th.Fill(v.surface) }

func (v *TextView) SetSize(width, height int) {
	oldWidth := v.width
	v.width, v.height = max(width, 0), max(height, 0)
	if v.wrap && v.width != oldWidth {
		v.rewrap(oldWidth)
	} else if v.width != oldWidth {
		v.rowCache = nil
	}
	v.clamp()
	v.clampX()
}

func (v *TextView) SetText(title, s string) {
	v.title, v.raw = text.Clean(title), s
	body := strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	parts := strings.Split(body, "\n")
	v.lines = make([]string, len(parts))
	for i, p := range parts {
		v.lines[i] = cleanLine(p)
	}
	v.top, v.tail, v.pinned, v.x, v.widestValid = 0, "", 0, 0, false
	v.topRow, v.rowCache = 0, nil
	v.search, v.matchLines, v.current, v.searching = "", nil, 0, false
}

// CleanLine removes the control characters of one line and keeps its tabs.
func CleanLine(p string) string {
	pieces := strings.Split(p, "\t")
	for i, piece := range pieces {
		pieces[i] = text.Clean(piece)
	}
	return strings.Join(pieces, "\t")
}

// cleanLine removes the control characters before it expands the tabs, so that the tab stops stay right.
func cleanLine(p string) string { return text.ExpandTabs(CleanLine(p), viewTabWidth) }

// SetBare removes the title row. The text then uses the whole height.
func (v *TextView) SetBare(bare bool) {
	v.bare = bare
	v.clamp()
}

// AppendLines adds lines at the end. Each line is cleaned.
func (v *TextView) AppendLines(lines []string) {
	for _, l := range lines {
		c := cleanLine(l)
		v.lines = append(v.lines, c)
		v.noteWidth(c)
	}
}

// noteWidth keeps the width cache right after a line is added. At offset 0 it drops the cache instead of measuring.
func (v *TextView) noteWidth(line string) {
	if v.x > 0 && v.widestValid {
		v.widest = max(v.widest, text.Width(line))
	} else {
		v.widestValid = false
	}
}

// SetTail sets a last line that is not complete yet. An empty s removes it.
func (v *TextView) SetTail(s string) {
	if s == "" {
		v.tail = ""
		v.clampX()
		return
	}
	v.tail = cleanLine(s)
	v.clamp()
	v.clampX()
}

// Pin puts s as a first line that DropFront keeps.
func (v *TextView) Pin(s string) {
	if v.pinned > 0 {
		return
	}
	c := cleanLine(s)
	v.lines = append([]string{c}, v.lines...)
	v.noteWidth(c)
	v.pinned = 1
	v.rowCache = nil
	if v.top > 0 || v.topRow > 0 {
		v.top++
	}
}

// DropFront removes the n oldest lines after the pinned ones.
func (v *TextView) DropFront(n int) {
	n = min(n, len(v.lines)-v.pinned)
	if n <= 0 {
		return
	}
	v.lines = slices.Delete(v.lines, v.pinned, v.pinned+n)
	if v.top < n {
		v.topRow = 0
	}
	v.rowCache = nil
	v.top = max(v.top-n, 0)
	v.widestValid = false
	v.clamp()
	v.clampX()
}

// WidthMeasured reports whether the cache of the widest line is valid.
func (v *TextView) WidthMeasured() bool { return v.widestValid }

func (v *TextView) ToBottom() {
	if v.wrap {
		v.top, v.topRow = v.maxPos()
		return
	}
	v.top = v.maxTop()
}

func (v *TextView) AtBottom() bool {
	if v.wrap {
		line, row := v.maxPos()
		return v.top > line || v.top == line && v.topRow >= row
	}
	return v.top >= v.maxTop()
}

// Rows returns the lines of the text, with the tail last.
func (v *TextView) Rows() []string {
	out := slices.Clone(v.lines)
	if v.tail != "" {
		out = append(out, v.tail)
	}
	return out
}

func (v *TextView) total() int {
	if v.tail != "" {
		return len(v.lines) + 1
	}
	return len(v.lines)
}

func (v *TextView) Text() string { return v.raw }

func (v *TextView) textHeight() int {
	if v.bare {
		return v.height
	}
	return max(v.height-1, 0)
}

func (v *TextView) maxTop() int { return max(v.total()-v.textHeight(), 0) }

func (v *TextView) clamp() {
	if v.wrap {
		v.clampRow()
		return
	}
	v.top = min(max(v.top, 0), v.maxTop())
}

func (v *TextView) Scroll(delta int) {
	if v.wrap {
		v.moveRows(delta)
		return
	}
	v.top += delta
	v.clamp()
}

// contentWidth returns the display width of the widest line, with the tail. The width of the lines is cached.
func (v *TextView) contentWidth() int {
	if !v.widestValid {
		v.widest = 0
		for _, l := range v.lines {
			v.widest = max(v.widest, text.Width(l))
		}
		v.widestValid = true
	}
	return max(v.widest, text.Width(v.tail))
}

func (v *TextView) maxX() int {
	if v.width <= 0 {
		return 0
	}
	return max(v.contentWidth()-v.width, 0)
}

func (v *TextView) clampX() {
	if v.x > 0 {
		v.x = min(v.x, v.maxX())
	}
}

// ScrollX moves the offset by delta cells. It reports a change.
func (v *TextView) ScrollX(delta int) bool { return v.SetX(v.x + delta) }

// SetX sets the offset in cells. It reports a change.
func (v *TextView) SetX(x int) bool {
	if v.wrap {
		return false
	}
	old := v.x
	v.x = 0
	if x > 0 {
		v.x = min(x, v.maxX())
	}
	return v.x != old
}

// X returns the offset in cells.
func (v *TextView) X() int { return v.x }

func (v *TextView) Handle(a keys.Action) bool {
	page := max(v.textHeight(), 1)
	switch a {
	case keys.Down:
		v.Scroll(1)
	case keys.Up:
		v.Scroll(-1)
	case keys.Top:
		v.top, v.topRow = 0, 0
	case keys.Bottom:
		v.ToBottom()
	case keys.HalfPageDown:
		v.Scroll(max(page/2, 1))
	case keys.HalfPageUp:
		v.Scroll(-max(page/2, 1))
	case keys.PageDown:
		v.Scroll(page)
	case keys.PageUp:
		v.Scroll(-page)
	case keys.NextMatch:
		return v.step(1)
	case keys.PreviousMatch:
		return v.step(-1)
	case keys.ToggleWrap:
		v.SetWrap(!v.wrap)
	default:
		return false
	}
	return true
}

func (v *TextView) step(d int) bool {
	n := len(v.matchLines)
	if n == 0 {
		return false
	}
	v.current = (v.current + d + n) % n
	v.reveal()
	return true
}

func (v *TextView) reveal() {
	line := v.matchLines[v.current]
	if v.wrap {
		v.revealRow(line)
		return
	}
	if line < v.top || line >= v.top+v.textHeight() {
		v.top = line
		v.clamp()
	}
	v.revealX(line)
}

// revealX moves the offset only when the first match of the line is not inside the columns that the ellipses leave free.
func (v *TextView) revealX(line int) {
	if v.width <= 0 {
		return
	}
	spans := v.spansOf(v.lines[line])
	if len(spans) == 0 {
		return
	}
	cells := viewCells(v.lines[line], spans[:1])
	c0 := slices.IndexFunc(cells, func(c text.Cell) bool { return c.Tag != 0 })
	if c0 < 0 {
		return
	}
	c1 := c0
	for c1 < len(cells) && cells[c1].Tag != 0 {
		c1++
	}
	leftBad := v.x > 0 && c0 < v.x+1
	rightBad := v.x+v.width < v.contentWidth() && c1 > v.x+v.width-1
	if !leftBad && !rightBad {
		return
	}
	if c1-c0+2 > v.width || c0 < v.x {
		v.SetX(c0 - 1)
	} else {
		v.SetX(c1 + 1 - v.width)
	}
}

// SetSearch marks the lines that contain s and returns their number.
func (v *TextView) SetSearch(s string) int {
	v.search, v.matchLines, v.current, v.searching = "", nil, 0, false
	s = text.Clean(s)
	if s == "" {
		return 0
	}
	v.search, v.searching = s, true
	for i, l := range v.lines {
		if text.Contains(l, s) {
			v.matchLines = append(v.matchLines, i)
		}
	}
	if len(v.matchLines) == 0 {
		return 0
	}
	for i, line := range v.matchLines {
		if line >= v.top {
			v.current = i
			break
		}
	}
	v.reveal()
	return len(v.matchLines)
}

// MatchCount returns the number of lines that match the search.
func (v *TextView) MatchCount() int { return len(v.matchLines) }

func (v *TextView) ClearSearch() bool {
	was := v.searching
	v.search, v.matchLines, v.current, v.searching = "", nil, 0, false
	return was
}

func (v *TextView) renderLine(i int) string {
	if i >= len(v.lines) {
		return v.paint(v.tail, nil, lipgloss.NewStyle())
	}
	line := v.lines[i]
	spans, st := v.matchOf(i)
	return v.paint(line, spans, st)
}

// matchOf returns the match spans of line i and their style. A line with no match has no span.
func (v *TextView) matchOf(i int) ([][2]int, lipgloss.Style) {
	if i >= len(v.lines) {
		return nil, lipgloss.NewStyle()
	}
	if _, ok := slices.BinarySearch(v.matchLines, i); !ok {
		return nil, lipgloss.NewStyle()
	}
	st := v.th.Match
	if v.matchLines[v.current] == i {
		st = v.th.MatchCurrent
	}
	return v.spansOf(v.lines[i]), st
}

func (v *TextView) spansOf(line string) [][2]int {
	sensitive := text.HasUpper(v.search)
	hay, needle := foldRunes([]rune(line), sensitive), foldRunes([]rune(v.search), sensitive)
	var spans [][2]int
	for j := 0; j+len(needle) <= len(hay); {
		if slices.Equal(hay[j:j+len(needle)], needle) {
			spans = append(spans, [2]int{j, j + len(needle)})
			j += len(needle)
		} else {
			j++
		}
	}
	return spans
}

// viewCells splits the line in display cells. The spans count runes. A cell in a span has the tag 1.
func viewCells(line string, spans [][2]int) []text.Cell {
	return text.AppendCells(nil, line, func(r int) int {
		if slices.ContainsFunc(spans, func(sp [2]int) bool { return r >= sp[0] && r < sp[1] }) {
			return 1
		}
		return 0
	})
}

// paintShifted draws the line from the offset. Each ellipsis keeps the fill.
func (v *TextView) paintShifted(line string, spans [][2]int, match lipgloss.Style) string {
	fill := v.fill()
	match = v.th.On(v.surface, match)
	win := text.Window(viewCells(line, spans), v.x, v.width, func(text.Cell) int { return 0 })
	var b strings.Builder
	for i := 0; i < len(win); {
		j, run := i, strings.Builder{}
		for ; j < len(win) && win[j].Tag == win[i].Tag; j++ {
			run.WriteString(win[j].S)
		}
		if win[i].Tag != 0 {
			b.WriteString(match.Render(run.String()))
		} else {
			b.WriteString(fill.Render(run.String()))
		}
		i = j
	}
	return b.String()
}

// paint cuts the line to the width and gives each cell a background. The cut is done on the plain text, so the ellipsis keeps the fill.
func (v *TextView) paint(line string, spans [][2]int, match lipgloss.Style) string {
	if v.x > 0 && v.width > 0 {
		return v.paintShifted(line, spans, match)
	}
	fill := v.fill()
	cut := text.Truncate(line, v.width)
	tail := ""
	if cut != line {
		cut, tail = strings.TrimSuffix(cut, "…"), "…"
	}
	runes := []rune(cut)
	match = v.th.On(v.surface, match)
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		if sp[0] >= len(runes) {
			break
		}
		b.WriteString(fill.Render(string(runes[pos:sp[0]])))
		b.WriteString(match.Render(string(runes[sp[0]:min(sp[1], len(runes))])))
		pos = min(sp[1], len(runes))
	}
	b.WriteString(fill.Render(string(runes[pos:]) + tail))
	return text.FitStyle(b.String(), v.width, fill)
}

func foldRunes(s []rune, sensitive bool) []rune {
	if sensitive {
		return s
	}
	out := make([]rune, len(s))
	for i, r := range s {
		out[i] = unicode.ToLower(r)
	}
	return out
}

func (v *TextView) View() string {
	if v.height <= 0 {
		return ""
	}
	fill := v.fill()
	rows := make([]string, 0, v.height)
	if !v.bare {
		switch {
		case v.title != "":
			rows = append(rows, v.th.On(v.surface, v.th.TableHeader).Render(text.Fit(v.title, v.width)))
		case v.th.Painted():
			rows = append(rows, text.FitStyle("", v.width, fill))
		default:
			rows = append(rows, "")
		}
	}
	if v.wrap {
		rows = v.appendWrapped(rows)
	} else {
		for r := 0; r < v.textHeight(); r++ {
			if i := v.top + r; i < v.total() {
				rows = append(rows, v.renderLine(i))
			} else {
				rows = append(rows, text.FitStyle("", v.width, fill))
			}
		}
	}
	return strings.Join(rows, "\n")
}

// Wrap reports whether long lines continue on the next rows.
func (v *TextView) Wrap() bool { return v.wrap }

// SetWrap turns the wrap mode on or off. The first line on the screen stays. A wrap turns the offset to 0.
func (v *TextView) SetWrap(on bool) {
	if on == v.wrap {
		return
	}
	v.wrap, v.topRow = on, 0
	if on {
		v.x = 0
	}
	v.clamp()
}

// rowsOf returns the rows of line i at the present width. The rows of the lines are cached; the tail is not.
// The cache survives a wrap toggle, so each change of the text or of the width must drop it, also with wrap off.
func (v *TextView) rowsOf(i int) []text.WrapRow {
	if i >= len(v.lines) {
		v.layouts++
		return text.WrapRows(v.tail, v.width)
	}
	if r, ok := v.rowCache[i]; ok {
		return r
	}
	v.layouts++
	r := text.WrapRows(v.lines[i], v.width)
	if v.rowCache == nil {
		v.rowCache = make(map[int][]text.WrapRow)
	}
	v.rowCache[i] = r
	return r
}

// rewrap keeps the first byte of the top row when the width changes.
func (v *TextView) rewrap(oldWidth int) {
	start := 0
	if v.topRow > 0 {
		saved := v.width
		v.width = oldWidth
		if rows := v.rowsOf(v.top); v.topRow < len(rows) {
			start = rows[v.topRow].Start
		}
		v.width = saved
	}
	v.rowCache, v.topRow = nil, 0
	if start > 0 {
		rows := v.rowsOf(v.top)
		v.topRow = max(sort.Search(len(rows), func(i int) bool { return rows[i].Start > start })-1, 0)
	}
}

// maxPos returns the last position of the top row: the one that shows the end of the text at the bottom of the screen.
func (v *TextView) maxPos() (line, row int) {
	need := max(v.textHeight(), 1)
	for line = v.total() - 1; line > 0; line-- {
		n := len(v.rowsOf(line))
		if n >= need {
			return line, n - need
		}
		need -= n
	}
	if line < 0 {
		return 0, 0
	}
	return 0, max(len(v.rowsOf(0))-need, 0)
}

func (v *TextView) clampRow() {
	if v.total() == 0 {
		v.top, v.topRow = 0, 0
		return
	}
	v.top = min(max(v.top, 0), v.total()-1)
	v.topRow = min(max(v.topRow, 0), len(v.rowsOf(v.top))-1)
	if line, row := v.maxPos(); v.top > line || v.top == line && v.topRow > row {
		v.top, v.topRow = line, row
	}
}

// moveRows moves the top row by delta screen rows and stops at the ends of the text.
func (v *TextView) moveRows(delta int) {
	v.clampRow()
	defer v.clampRow()
	if delta > 0 {
		endLine, endRow := v.maxPos()
		for delta > 0 {
			if v.top > endLine || v.top == endLine && v.topRow >= endRow {
				v.top, v.topRow = endLine, endRow
				return
			}
			rest := len(v.rowsOf(v.top)) - 1 - v.topRow
			if delta <= rest {
				v.topRow += delta
				return
			}
			delta -= rest + 1
			v.top++
			v.topRow = 0
		}
		return
	}
	for delta = -delta; delta > 0; {
		if delta <= v.topRow {
			v.topRow -= delta
			return
		}
		if v.top == 0 {
			v.topRow = 0
			return
		}
		delta -= v.topRow + 1
		v.top--
		v.topRow = len(v.rowsOf(v.top)) - 1
	}
}

// visibleRow reports whether row of line is on the screen.
func (v *TextView) visibleRow(line, row int) bool {
	if line < v.top || line == v.top && row < v.topRow {
		return false
	}
	rel, first := 0, v.topRow
	for i := v.top; i < line; i++ {
		rel += len(v.rowsOf(i)) - first
		first = 0
		if rel >= v.textHeight() {
			return false
		}
	}
	return rel+row-first < v.textHeight()
}

// rowOfRune returns the index of the row that holds the rune r.
func rowOfRune(rows []text.WrapRow, r int) int {
	return max(sort.Search(len(rows), func(i int) bool { return rows[i].Rune > r })-1, 0)
}

// revealRow shows the row that holds the start of the first match of the line, and the row of its end when both fit.
func (v *TextView) revealRow(line int) {
	rows := v.rowsOf(line)
	first, last := 0, 0
	if spans := v.spansOf(v.lines[line]); len(spans) > 0 {
		first = rowOfRune(rows, spans[0][0])
		last = rowOfRune(rows, max(spans[0][1]-1, spans[0][0]))
	}
	if v.visibleRow(line, first) && (last == first || v.textHeight() < 2 || v.visibleRow(line, last)) {
		return
	}
	v.top, v.topRow = line, first
	v.clamp()
}

// appendWrapped adds the rows of the text area, from the top row down.
func (v *TextView) appendWrapped(out []string) []string {
	want := v.height
	for i, first := v.top, v.topRow; len(out) < want && i < v.total(); i, first = i+1, 0 {
		line := v.tail
		if i < len(v.lines) {
			line = v.lines[i]
		}
		spans, st := v.matchOf(i)
		rows := v.rowsOf(i)
		for r := first; r < len(rows) && len(out) < want; r++ {
			out = append(out, v.paintRow(line, rows[r], spans, st))
		}
	}
	blank := text.FitStyle("", v.width, v.fill())
	for len(out) < want {
		out = append(out, blank)
	}
	return out
}

// paintRow draws one row of a wrapped line. The spans of the line are cut to the row.
func (v *TextView) paintRow(line string, row text.WrapRow, spans [][2]int, match lipgloss.Style) string {
	part := line[row.Start:row.End]
	end := row.Rune + utf8.RuneCountInString(part)
	var cut [][2]int
	for _, sp := range spans {
		if sp[0] >= end {
			break
		}
		if sp[1] > row.Rune {
			cut = append(cut, [2]int{max(sp[0], row.Rune) - row.Rune + row.Indent, min(sp[1], end) - row.Rune + row.Indent})
		}
	}
	return v.paint(strings.Repeat(" ", row.Indent)+part, cut, match)
}
