package overlay

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	minBoxWidth  = 20
	minBoxHeight = 5
	hintSave     = "<C-s> save"
	hintRest     = "<Esc> cancel   <C-e> editor"
)

type BoxEvent int

const (
	BoxNone BoxEvent = iota
	BoxSaved
	BoxCancelled
	BoxCancelAsk
	BoxEditor
	BoxAction
)

// TextBox is a multi-line text entry in a box. A tab in the text becomes spaces.
type TextBox struct {
	th            *theme.Theme
	title         string
	initial       string
	ta            textarea.Model
	width, height int
	actionKey     string
	actionHint    string
}

func NewTextBox(th *theme.Theme, title, initial string) *TextBox {
	ta := textarea.New()
	ta.SetVirtualCursor(false)
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.MaxHeight = 0
	ta.MaxWidth = 0
	ta.MaxContentHeight = 0

	km := &ta.KeyMap
	km.LineEnd = key.NewBinding(key.WithKeys("end"))
	km.LineNext = key.NewBinding(key.WithKeys("down"))
	km.LinePrevious = key.NewBinding(key.WithKeys("up"))
	km.DeleteCharacterForward = key.NewBinding(key.WithKeys("delete"))
	for _, b := range []*key.Binding{
		&km.Paste, &km.CopySelection, &km.SelectAll, &km.TransposeCharacterBackward,
		&km.UppercaseWordForward, &km.LowercaseWordForward, &km.CapitalizeWordForward,
		&km.DeleteAfterCursor, &km.DeleteBeforeCursor,
		&km.SelectCharacterForward, &km.SelectCharacterBackward, &km.SelectWordForward,
		&km.SelectWordBackward, &km.SelectLineUp, &km.SelectLineDown,
	} {
		*b = key.Binding{}
	}

	b := &TextBox{th: th, title: title, ta: ta}
	b.applyStyles()
	b.ta.SetValue(newlines(initial))
	b.initial = b.ta.Value()
	b.ta.Focus()
	b.SetSize(minBoxWidth, minBoxHeight)
	return b
}

// SetAction gives the box a second action. The key name is in the notation of the keys package. The hint is the text of the hint row, such as "<C-a> amend".
func (b *TextBox) SetAction(keyName, hint string) {
	b.actionKey, b.actionHint = keyName, hint
}

func (b *TextBox) hint() string {
	if b.actionHint == "" {
		return hintSave + "   " + hintRest
	}
	return hintSave + "   " + b.actionHint + "   " + hintRest
}

func (b *TextBox) applyStyles() {
	st := b.ta.Styles()
	plain := b.th.Dialog(b.th.MenuText)
	muted := b.th.Dialog(b.th.TableDim)
	for _, s := range []*textarea.StyleState{&st.Focused, &st.Blurred} {
		s.Base = plain
		s.CursorLine = plain
		s.Text = plain
		s.EndOfBuffer = plain
		s.LineNumber = muted
		s.CursorLineNumber = muted
		s.Placeholder = muted
		s.Prompt = plain
		s.Selection = b.th.Dialog(b.th.Selection)
	}
	b.ta.SetStyles(st)
}

func (b *TextBox) SetTheme(th *theme.Theme) {
	b.th = th
	b.applyStyles()
}

func newlines(s string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
}

// SetSize sets the size of the box. A size below 20x5 is too small to draw a box.
func (b *TextBox) SetSize(width, height int) {
	b.width, b.height = max(width, 0), max(height, 0)
	if b.fits() {
		b.ta.SetWidth(b.width - 4)
		b.ta.SetHeight(b.height - 2)
	}
}

// TextBoxFits reports whether a box of this size draws.
func TextBoxFits(width, height int) bool { return width >= minBoxWidth && height >= minBoxHeight }

func (b *TextBox) fits() bool { return b.width >= minBoxWidth && b.height >= minBoxHeight }

func (b *TextBox) Value() string { return b.ta.Value() }

// SetValue sets the text. It does not change the initial text.
func (b *TextBox) SetValue(s string) { b.ta.SetValue(newlines(s)) }

func (b *TextBox) Changed() bool { return b.ta.Value() != b.initial }

func (b *TextBox) Update(msg tea.Msg) (BoxEvent, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		name := keys.Name(m)
		if b.actionKey != "" && name == b.actionKey {
			return BoxAction, nil
		}
		switch name {
		case "<C-s>":
			return BoxSaved, nil
		case "<Esc>", "<C-c>":
			if b.Changed() {
				return BoxCancelAsk, nil
			}
			return BoxCancelled, nil
		case "<C-e>":
			return BoxEditor, nil
		}
	case tea.PasteMsg:
		m.Content = newlines(m.Content)
		msg = m
	}
	var cmd tea.Cmd
	b.ta, cmd = b.ta.Update(msg)
	return BoxNone, cmd
}

func (b *TextBox) View() string {
	if b.height <= 0 {
		return ""
	}
	fill := b.th.Fill(theme.SurfaceDialog)
	if !b.fits() {
		blank := text.FitStyle("", b.width, fill)
		return strings.Repeat(blank+"\n", b.height-1) + blank
	}
	border := b.th.DialogBorder
	inner := b.width - 4
	body := text.BlockStyle(strings.Split(b.ta.View(), "\n"), inner, b.height-2, fill)
	gap := fill.Render(" ")
	rows := make([]string, 0, b.height)
	rows = append(rows, BorderRow(b.th, theme.SurfaceDialog, border, b.th.Warning, "╭", "╮", b.width, b.title))
	for _, l := range body {
		rows = append(rows, SideRow(b.th, theme.SurfaceDialog, border, gap+l+gap))
	}
	rows = append(rows, BorderRow(b.th, theme.SurfaceDialog, border, b.th.TableDim, "╰", "╯", b.width, b.hint()))
	return strings.Join(rows, "\n")
}

func (b *TextBox) Cursor() (x, y int, ok bool) {
	if !b.fits() {
		return 0, 0, false
	}
	c := b.ta.Cursor()
	if c == nil {
		return 0, 0, false
	}
	x, y = c.Position.X, c.Position.Y
	if y < 0 || y >= b.height-2 {
		return 0, 0, false
	}
	return 2 + min(x, b.width-5), 1 + y, true
}
