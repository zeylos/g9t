package overlay

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

type PickerItem struct{ ID, Label string }

type PickerEvent int

const (
	PickerNone PickerEvent = iota
	PickerMoved
	PickerChosen
	PickerCancelled
)

const (
	pickerBar  = "┃"
	pickerMark = "▪"
)

// Picker is a list dialog with a cursor.
type Picker struct {
	th      *theme.Theme
	title   string
	items   []PickerItem
	current string
	cursor  int
	offset  int
	noMark  bool
	limit   int
}

// NewPicker makes a picker. The item with the ID current gets the mark, and the cursor starts on it.
func NewPicker(th *theme.Theme, title string, items []PickerItem, current string) *Picker {
	p := &Picker{th: th, title: text.Clean(title), items: make([]PickerItem, len(items)), current: current}
	for i, it := range items {
		p.items[i] = PickerItem{ID: it.ID, Label: text.Clean(it.Label)}
		if it.ID == current {
			p.cursor = i
		}
	}
	return p
}

// SetItems replaces the items. The cursor stays on the item with the same ID, or goes to the first item.
func (p *Picker) SetItems(items []PickerItem) {
	id := p.Selected()
	p.items = make([]PickerItem, len(items))
	p.cursor = 0
	for i, it := range items {
		p.items[i] = PickerItem{ID: it.ID, Label: text.Clean(it.Label)}
		if it.ID == id {
			p.cursor = i
		}
	}
}

// HideMark removes the mark of the current item. The cursor still starts on it.
func (p *Picker) HideMark() *Picker {
	p.noMark = true
	return p
}

// WithMaxWidth lets the picker grow to limit cells, in place of the width of the other dialogs.
func (p *Picker) WithMaxWidth(limit int) *Picker {
	p.limit = limit
	return p
}

func (p *Picker) maxPanel() int {
	if p.limit > panelMaxWidth {
		return p.limit
	}
	return panelMaxWidth
}

func (p *Picker) SetTheme(th *theme.Theme) { p.th = th }

// Selected returns the ID of the item under the cursor.
func (p *Picker) Selected() string {
	if len(p.items) == 0 {
		return ""
	}
	return p.items[p.cursor].ID
}

func (p *Picker) Update(msg tea.Msg) PickerEvent {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return PickerNone
	}
	n := len(p.items)
	switch keys.Name(k) {
	case "<CR>":
		if n > 0 {
			return PickerChosen
		}
	case "<Esc>", "q":
		return PickerCancelled
	case "j", "<Down>", "<C-n>":
		return p.move((p.cursor + 1) % max(n, 1))
	case "k", "<Up>", "<C-p>":
		return p.move((p.cursor + n - 1) % max(n, 1))
	case "g", "<Home>":
		return p.move(0)
	case "G", "<End>":
		return p.move(max(n-1, 0))
	}
	return PickerNone
}

func (p *Picker) move(to int) PickerEvent {
	if len(p.items) == 0 || to == p.cursor {
		return PickerNone
	}
	p.cursor = to
	return PickerMoved
}

// pickerShape is the layout of the picker for a size.
type pickerShape struct {
	panel
	labelCol int
	listed   int
	blanks   blanks
}

func (p *Picker) shape(maxWidth, maxHeight int) (pickerShape, bool) {
	labelW := 0
	for _, it := range p.items {
		labelW = max(labelW, text.Width(it.Label))
	}
	titleNeed := text.Width(p.title) + len(escHint) + escGap
	base, ok := newPanelCap(p.th, maxWidth, p.maxPanel(), titleNeed, 1)
	inside := maxHeight - borderCells(p.th)
	if !ok || inside < 2 || len(p.items) == 0 {
		return pickerShape{}, false
	}
	labelCol := max(base.pad, 1) + 2
	pn, _ := newPanelCap(p.th, maxWidth, p.maxPanel(), max(titleNeed, labelCol+labelW-base.pad), 1)
	listed := min(len(p.items), inside-1)
	spare := inside - 1 - listed
	var b blanks
	for _, slot := range []*bool{&b.afterTitle, &b.top, &b.bottom} {
		if spare > 0 {
			*slot = true
			spare--
		}
	}
	return pickerShape{panel: pn, labelCol: labelCol, listed: listed, blanks: b}, true
}

func (s pickerShape) height() int {
	n := 1 + s.listed + 2*len(s.top())
	for _, b := range []bool{s.blanks.top, s.blanks.afterTitle, s.blanks.bottom} {
		if b {
			n++
		}
	}
	return n
}

// Size returns the size of the picker. It is 0x0 when the title row and one list row do not fit.
func (p *Picker) Size(maxWidth, maxHeight int) (w, h int) {
	s, ok := p.shape(maxWidth, maxHeight)
	if !ok {
		return 0, 0
	}
	return s.width, s.height()
}

// LabelRoom returns the widest label that the picker shows whole in a terminal of maxWidth cells.
func (p *Picker) LabelRoom(maxWidth int) int {
	room := min(p.maxPanel(), maxWidth) - borderCells(p.th)
	return max(room-(max(panelPad(room, 1), 1)+2), 0)
}

func (p *Picker) row(s pickerShape, i int) string {
	th := p.th
	rowW := s.inner + 2*s.pad
	label := text.Truncate(p.items[i].Label, max(rowW-s.labelCol, 0))
	markCol := s.labelCol - 2
	mark := " "
	if p.items[i].ID == p.current && !p.noMark {
		mark = pickerMark
	}
	body := th.Dialog(th.MenuText)
	markStyle := th.Dialog(th.PickerMark)
	bar := th.Dialog(lipgloss.NewStyle()).Render(" ")
	if i == p.cursor {
		body = th.ButtonFocus
		markStyle = th.PickerMark.Reverse(!th.Painted())
		if th.Painted() {
			markStyle = markStyle.Background(th.ButtonFocus.GetBackground())
		}
		bar = th.Dialog(th.PickerBar).Render(pickerBar)
	}
	budget := max(rowW-1, 0)
	lead := min(max(markCol-1, 0), budget)
	rest := body.Render(strings.Repeat(" ", lead))
	budget -= lead
	if markCol >= 1 && budget >= 1 {
		rest += markStyle.Render(mark)
		budget--
	}
	rest += body.Render(text.Fit(" "+label, budget))
	if th.Painted() {
		return bar + rest
	}
	return SideRow(th, theme.SurfaceDialog, th.DialogBorder, bar+rest)
}

func (p *Picker) View(maxWidth, maxHeight int) string {
	s, ok := p.shape(maxWidth, maxHeight)
	if !ok {
		return ""
	}
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+s.listed {
		p.offset = p.cursor - s.listed + 1
	}
	p.offset = max(min(p.offset, len(p.items)-s.listed), 0)
	blank := func(show bool) []string {
		if show {
			return []string{s.blank()}
		}
		return nil
	}
	out := append(s.top(), blank(s.blanks.top)...)
	out = append(out, s.titleRow(p.title, true))
	out = append(out, blank(s.blanks.afterTitle)...)
	for i := p.offset; i < p.offset+s.listed; i++ {
		out = append(out, p.row(s, i))
	}
	out = append(out, blank(s.blanks.bottom)...)
	out = append(out, s.bottom()...)
	return strings.Join(out, "\n")
}
