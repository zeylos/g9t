package overlay

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	panelMinWidth = 44
	panelMaxWidth = 60
	escHint       = "esc"
	escGap        = 1
)

// panel draws the rows of a dialog on the dialog surface. A painted theme draws no border. An unpainted theme has no background, so it draws a border.
type panel struct {
	th                *theme.Theme
	width, pad, inner int
}

func borderCells(th *theme.Theme) int {
	if th.Painted() {
		return 0
	}
	return 2
}

// panelPad gives the side padding for the room that the panel has: 3 cells, then 2, then 1, then none. The buttons need minInner cells.
func panelPad(room, minInner int) int {
	pad := 0
	switch {
	case room >= 30:
		pad = 3
	case room >= 20:
		pad = 2
	case room >= 12:
		pad = 1
	}
	for pad > 0 && room-2*pad < minInner {
		pad--
	}
	return pad
}

// newPanel sizes a panel for wanted cells of content. It returns false when minInner cells do not fit in maxWidth.
func newPanel(th *theme.Theme, maxWidth, wanted, minInner int) (panel, bool) {
	return newPanelCap(th, maxWidth, panelMaxWidth, wanted, minInner)
}

// newPanelCap is newPanel with a widest panel of limit cells.
func newPanelCap(th *theme.Theme, maxWidth, limit, wanted, minInner int) (panel, bool) {
	border := borderCells(th)
	room := min(limit, maxWidth) - border
	if room < max(minInner, 1) {
		return panel{}, false
	}
	pad := panelPad(room, minInner)
	inner := min(max(wanted, minInner, panelMinWidth-border-2*pad), room-2*pad)
	return panel{th: th, width: inner + 2*pad + border, pad: pad, inner: inner}, true
}

func (p panel) space(n int) string {
	return p.th.Fill(theme.SurfaceDialog).Render(strings.Repeat(" ", max(n, 0)))
}

func (p panel) text(st lipgloss.Style, s string, width int) string {
	return p.th.Dialog(st).Render(text.Fit(s, width))
}

// line wraps content of p.inner cells with the side padding and the side border.
func (p panel) line(content string) string {
	row := p.space(p.pad) + content + p.space(p.pad)
	if p.th.Painted() {
		return row
	}
	return SideRow(p.th, theme.SurfaceDialog, p.th.DialogBorder, row)
}

func (p panel) blank() string { return p.line(p.space(p.inner)) }

func (p panel) top() []string {
	if p.th.Painted() {
		return nil
	}
	return []string{BorderRow(p.th, theme.SurfaceDialog, p.th.DialogBorder, p.th.DialogBorder, "╭", "╮", p.width, "")}
}

func (p panel) bottom() []string {
	if p.th.Painted() {
		return nil
	}
	return []string{BorderRow(p.th, theme.SurfaceDialog, p.th.DialogBorder, p.th.DialogBorder, "╰", "╯", p.width, "")}
}

// titleWidth is the width of the title rows, and whether the first one has the esc hint.
func titleWidth(inner int, esc bool) (int, bool) {
	if esc && inner-len(escHint)-escGap >= 1 {
		return inner - len(escHint) - escGap, true
	}
	return inner, false
}

// titleRow puts the title at the left and the esc hint at the right. The title wraps in titleWidth cells.
func (p panel) titleRow(title string, esc bool) string {
	bold := p.th.MenuText.Bold(true)
	if _, ok := titleWidth(p.inner, esc); !ok {
		return p.line(p.text(bold, title, p.inner))
	}
	left := p.text(bold, title, p.inner-len(escHint))
	return p.line(left + p.text(p.th.TableDim, escHint, len(escHint)))
}

// blanks tells which blank rows show. Space goes first to the row before the last row, then to the row after the title, then to the top row, then to the bottom row.
type blanks struct{ top, afterTitle, beforeLast, bottom bool }

func spareBlanks(spare int, hasBody bool) blanks {
	var b blanks
	for _, slot := range []*bool{&b.beforeLast, &b.afterTitle, &b.top, &b.bottom} {
		if slot == &b.afterTitle && !hasBody {
			continue
		}
		if spare > 0 {
			*slot = true
			spare--
		}
	}
	return b
}
