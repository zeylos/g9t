package chrome

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

// Event tells the application what an Update call did.
type Event int

const (
	None Event = iota
	Changed
	Submitted
	Cancelled
)

// Input is a one-line text input in a box.
type Input struct {
	th        *theme.Theme
	sign      string
	cells     []cell
	cursor    int
	offset    int
	completer func(string) string
	history   []string
	pos       int
	draft     string
}

// cell is one grapheme cluster. Its width is the width of the cluster, not of its runes.
type cell struct {
	s string
	w int
}

// NewInput returns an empty input. The sign is ":", "!" or "/".
func NewInput(th *theme.Theme, sign string) *Input {
	return &Input{th: th, sign: sign}
}

func (in *Input) SetTheme(th *theme.Theme) { in.th = th }

// SetCompleter sets the function that returns the ghost text for a text.
func (in *Input) SetCompleter(fn func(text string) string) { in.completer = fn }

// SetHistory sets the history, oldest first, and moves the position to its end.
func (in *Input) SetHistory(h []string) {
	in.history = make([]string, len(h))
	for i, e := range h {
		in.history[i] = cleanInput(e)
	}
	in.pos = len(in.history)
	in.draft = ""
}

// Reset empties the text and moves the history position to its end.
func (in *Input) Reset() {
	in.cells, in.cursor, in.offset = nil, 0, 0
	in.pos = len(in.history)
	in.draft = ""
}

func (in *Input) Value() string { return joinCells(in.cells) }

// SetValue sets the text and puts the cursor at its end.
func (in *Input) SetValue(s string) {
	in.cells = splitCells(cleanInput(s))
	in.cursor = len(in.cells)
}

func cleanInput(s string) string {
	return text.Clean(strings.ReplaceAll(s, "\r\n", "\n"))
}

func splitCells(s string) []cell {
	var out []cell
	for s != "" {
		g, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if g == "" {
			break
		}
		out = append(out, cell{g, w})
		s = s[len(g):]
	}
	return out
}

func joinCells(c []cell) string {
	var b strings.Builder
	for _, x := range c {
		b.WriteString(x.s)
	}
	return b.String()
}

func cellsWidth(c []cell) int {
	n := 0
	for _, x := range c {
		n += x.w
	}
	return n
}

func cutCells(c []cell, w int) string {
	n := 0
	var b strings.Builder
	for _, x := range c {
		if n+x.w > w {
			break
		}
		b.WriteString(x.s)
		n += x.w
	}
	return b.String()
}

func (in *Input) ghost() string {
	if in.completer == nil || in.cursor != len(in.cells) {
		return ""
	}
	return cleanInput(in.completer(in.Value()))
}

// replace puts s in place of the clusters from to to. The text is split again, so a new cluster can form at a join.
func (in *Input) replace(from, to int, s string) {
	head := joinCells(in.cells[:from]) + s
	in.cursor = len(splitCells(head))
	in.cells = splitCells(head + joinCells(in.cells[to:]))
	in.cursor = min(in.cursor, len(in.cells))
}

func (in *Input) insert(s string) Event {
	s = cleanInput(s)
	if s == "" {
		return None
	}
	in.replace(in.cursor, in.cursor, s)
	return Changed
}

func (in *Input) deleteRange(from, to int) Event {
	if from >= to {
		return None
	}
	in.replace(from, to, "")
	return Changed
}

// Update handles a key press or a paste.
func (in *Input) Update(msg tea.Msg) Event {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		return in.insert(msg.Content)
	case tea.KeyPressMsg:
		return in.key(msg)
	}
	return None
}

func (in *Input) key(msg tea.KeyPressMsg) Event {
	switch keys.Name(msg) {
	case "<CR>":
		return Submitted
	case "<Esc>", "<C-c>":
		return Cancelled
	case "<Tab>":
		g := in.ghost()
		if g == "" {
			return None
		}
		return in.insert(g)
	case "<Up>":
		if in.pos == 0 {
			return None
		}
		if in.pos == len(in.history) {
			in.draft = in.Value()
		}
		in.pos--
		in.SetValue(in.history[in.pos])
		return Changed
	case "<Down>":
		if in.pos >= len(in.history) {
			return None
		}
		in.pos++
		if in.pos == len(in.history) {
			in.SetValue(in.draft)
		} else {
			in.SetValue(in.history[in.pos])
		}
		return Changed
	case "<BS>", "<C-h>":
		return in.deleteRange(max(in.cursor-1, 0), in.cursor)
	case "<Del>":
		return in.deleteRange(in.cursor, min(in.cursor+1, len(in.cells)))
	case "<Left>":
		in.cursor = max(in.cursor-1, 0)
	case "<Right>":
		in.cursor = min(in.cursor+1, len(in.cells))
	case "<Home>", "<C-a>":
		in.cursor = 0
	case "<End>", "<C-e>":
		in.cursor = len(in.cells)
	case "<C-u>":
		return in.deleteRange(0, in.cursor)
	case "<C-w>":
		i := in.cursor
		for i > 0 && in.cells[i-1].s == " " {
			i--
		}
		for i > 0 && in.cells[i-1].s != " " {
			i--
		}
		return in.deleteRange(i, in.cursor)
	default:
		k := tea.Key(msg)
		if k.Mod.Contains(tea.ModCtrl) || k.Mod.Contains(tea.ModAlt) {
			return None
		}
		return in.insert(k.Text)
	}
	return None
}

func (in *Input) layout(width int) (pad, textW int) {
	if width-2 >= 4 {
		pad = 1
	}
	return pad, max(width-2-2*pad-text.Width(in.sign), 0)
}

func (in *Input) scrolled(textW int) int {
	limit := max(textW-1, 0)
	offset := min(in.offset, in.cursor)
	for offset < in.cursor && cellsWidth(in.cells[offset:in.cursor]) > limit {
		offset++
	}
	for offset > 0 && cellsWidth(in.cells[offset-1:]) <= limit {
		offset--
	}
	return offset
}

// View returns 3 lines of width cells: a box around the text line.
func (in *Input) View(width int) string {
	if width <= 0 {
		return "\n\n"
	}
	fill := in.th.Fill(theme.SurfacePanel)
	if width < 3 {
		return blankRows(fill, width)
	}
	pad, textW := in.layout(width)
	in.offset = in.scrolled(textW)

	visible := cutCells(in.cells[in.offset:], textW)
	ghost := ""
	if g := in.ghost(); g != "" {
		ghost = cutCells(splitCells(g), textW-text.Width(visible))
	}
	used := text.Width(in.sign) + text.Width(visible) + text.Width(ghost)
	inner := width - 2

	border := in.th.Panel(in.th.PromptBorder)
	spaces := fill.Render(strings.Repeat(" ", pad))
	middle := border.Render("│") + spaces + border.Render(in.sign) + fill.Render(visible) +
		in.th.Panel(in.th.Ghost).Render(ghost) + fill.Render(strings.Repeat(" ", max(inner-2*pad-used, 0))) + spaces + border.Render("│")
	horizontal := strings.Repeat("─", inner)
	return border.Render("╭"+horizontal+"╮") + "\n" + middle + "\n" + border.Render("╰"+horizontal+"╯")
}

func blankRows(fill lipgloss.Style, width int) string {
	blank := fill.Render(strings.Repeat(" ", width))
	return blank + "\n" + blank + "\n" + blank
}

// Cursor returns the cell of the text cursor inside a View of the given width. It returns false when the text area has no cell.
func (in *Input) Cursor(width int) (x, y int, ok bool) {
	pad, textW := in.layout(width)
	if width < 3 || textW <= 0 {
		return 0, 0, false
	}
	offset := in.scrolled(textW)
	x = 1 + pad + text.Width(in.sign) + cellsWidth(in.cells[offset:in.cursor])
	return min(x, width-2), 1, true
}

// Bar returns the 3 lines of the idle input box: a border brighter than the dim text around s, cut to the width.
func Bar(th *theme.Theme, width int, s string) string {
	if width <= 0 {
		return "\n\n"
	}
	fill := th.Fill(theme.SurfacePanel)
	if width < 3 {
		return blankRows(fill, width)
	}
	in := &Input{th: th}
	pad, textW := in.layout(width)
	s = text.Truncate(text.Clean(s), textW)
	inner := width - 2
	spaces := fill.Render(strings.Repeat(" ", pad))
	border := th.Panel(th.BarBorder)
	middle := border.Render("│") + spaces + th.Panel(th.Ghost).Render(s) +
		fill.Render(strings.Repeat(" ", max(inner-2*pad-text.Width(s), 0))) + spaces + border.Render("│")
	horizontal := strings.Repeat("─", inner)
	return border.Render("╭"+horizontal+"╮") + "\n" + middle + "\n" + border.Render("╰"+horizontal+"╯")
}
