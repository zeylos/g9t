// Package theme holds the styles of g9t. A terminal with 256 or more colours gets a theme of opencode
// on a fixed background: the output layer converts the 24-bit colours to the profile of the terminal. Some 256-colour row backgrounds have a fixed index.
// A terminal with 16 colours gets the terminal colours, no background, and text attributes.
package theme

import (
	"fmt"
	"image/color"
	"sync"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/highlight"
)

// Theme has one style for each visual role.
type Theme struct {
	LegendLabel, LegendValue, LegendKey, LegendDesc lipgloss.Style
	Ghost, PromptBorder, Separator                  lipgloss.Style
	Message, Warning, ErrorText                     lipgloss.Style
	TableHeader, TableEmpty, TableID, TableName     lipgloss.Style
	TableDim, TableCurrent, TablePushed             lipgloss.Style
	BarBorder                                       lipgloss.Style
	Cursor, Selection, Match, MatchCurrent          lipgloss.Style
	StatusRenamed, StatusUntracked, StatusConflict  lipgloss.Style
	TreeGuide, TreeTitle, TreeFile, TreeMarker      lipgloss.Style
	Marked                                          lipgloss.Style
	TreeDir                                         lipgloss.Style
	StatusAdded, StatusChanged, StatusDeleted       lipgloss.Style
	TreeCurrent                                     lipgloss.Style
	LineNumber, SignAdded, SignRemoved, RangeSign   lipgloss.Style
	AddedLine, RemovedLine, GapLine                 lipgloss.Style
	CardBorder, CardSent, Flag                      lipgloss.Style
	ThreadBorder                                    lipgloss.Style
	MenuKey, MenuText, DialogBorder                 lipgloss.Style
	ButtonFocus, ButtonIdle, PickerBar, PickerMark  lipgloss.Style

	Syntax map[highlight.Class]lipgloss.Style

	rows    [4][5]lipgloss.Style
	changed [5]lipgloss.Style
	plainFg color.Color
	painted bool
	fills   [3]lipgloss.Style
	snap    bool
	rule    color.Color
	shades  *shadeCache
}

type shadeKey struct {
	fg, bg [3]uint8
	floor  float64
}

// shadeCache is copy-on-write: a lookup takes no lock, and a miss is rare.
type shadeCache struct {
	mu sync.Mutex
	m  atomic.Pointer[map[shadeKey]color.Color]
}

func (c *shadeCache) get(k shadeKey) (color.Color, bool) {
	m := c.m.Load()
	if m == nil {
		return nil, false
	}
	v, ok := (*m)[k]
	return v, ok
}

func (c *shadeCache) put(k shadeKey, v color.Color) {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := map[shadeKey]color.Color{k: v}
	if old := c.m.Load(); old != nil {
		for ok, ov := range *old {
			next[ok] = ov
		}
	}
	c.m.Store(&next)
}

func (c *shadeCache) size() int {
	if m := c.m.Load(); m != nil {
		return len(*m)
	}
	return 0
}

// Surface is one of the three backgrounds that a painted theme uses.
type Surface int

const (
	// SurfaceBody is the diff body, the tables, the file tree, the full-screen text views, and every cell that nothing else paints.
	SurfaceBody Surface = iota
	// SurfacePanel is the legend, the bars, the prompt, the message row and the menu hints.
	SurfacePanel
	// SurfaceDialog is the confirmation, the text box and the raw output window.
	SurfaceDialog
)

type rowState int

const (
	stateNormal rowState = iota
	stateCursor
	stateSelected
	stateIdle
)

// Row is the kind of a diff row.
type Row int

const (
	RowPlain Row = iota
	RowAdded
	RowRemoved
	RowAddedStaged
	RowRemovedStaged
)

// Default returns the 24-bit github theme for a dark or a light variant.
func Default(dark bool) *Theme { return New(Names[0], dark, colorprofile.TrueColor) }

// New returns the named theme for a terminal with the given colour profile. An unknown name gives github. A 16-colour profile gives the unpainted theme.
func New(name string, dark bool, profile colorprofile.Profile) *Theme {
	t := &Theme{shades: &shadeCache{}}
	switch profile {
	case colorprofile.ANSI, colorprofile.ASCII, colorprofile.NoTTY:
		t.setBasicChrome(dark)
		t.setBasic(dark)
	default:
		sp, ok := specs[name]
		if !ok {
			sp = specs[Names[0]]
		}
		c, fixed := sp.light, sp.light256
		if dark {
			c, fixed = sp.dark, sp.dark256
		}
		p := derive(c)
		if profile == colorprofile.ANSI256 {
			p = p.indexed(fixed)
			t.snap = true
		}
		t.setRich(p)
	}
	t.finish()
	return t
}

// Painted tells whether the theme sets a background on every cell. The unpainted theme sets no background and its surface helpers change nothing.
func (t *Theme) Painted() bool { return t.painted }

func (t *Theme) setBasicChrome(dark bool) {
	s := lipgloss.NewStyle
	dim := lipgloss.BrightBlack
	// Yellow has low contrast on a light background.
	warm := lipgloss.Yellow
	warning := lipgloss.Yellow
	bar := lipgloss.White
	if !dark {
		warm, warning, bar = lipgloss.Red, lipgloss.Magenta, lipgloss.Black
	}
	t.LegendLabel = s().Foreground(warm).Bold(true)
	t.LegendValue = s().Foreground(lipgloss.Cyan)
	t.LegendKey = s().Foreground(lipgloss.Magenta).Bold(true)
	t.LegendDesc = s().Foreground(dim)
	t.Ghost = s().Foreground(dim)
	t.PromptBorder = s().Foreground(lipgloss.Cyan)
	t.Separator = s().Foreground(dim)
	t.BarBorder = s().Foreground(bar)
	t.Message = s()
	t.Warning = s().Foreground(warning).Bold(true)
	t.ErrorText = s().Foreground(lipgloss.Red).Bold(true)
	t.RangeSign = s().Foreground(lipgloss.Magenta)
	t.CardBorder = s().Foreground(lipgloss.Magenta)
	t.CardSent = s().Foreground(dim)
	t.ThreadBorder = s().Foreground(lipgloss.Cyan)
	t.Flag = s().Foreground(lipgloss.Red).Bold(true)
	t.MenuKey = s().Foreground(lipgloss.Magenta).Bold(true)
	t.MenuText = s()
	t.DialogBorder = s().Foreground(warm)
	t.ButtonFocus = s().Reverse(true)
	t.ButtonIdle = s().Foreground(dim)
	t.PickerBar = s().Foreground(lipgloss.Cyan)
	t.PickerMark = s().Foreground(lipgloss.Cyan)
}

func (t *Theme) setRich(p palette) {
	s := lipgloss.NewStyle
	c := func(col string) lipgloss.Style { return s().Foreground(lipgloss.Color(col)) }
	bg := func(col string) lipgloss.Style { return s().Background(lipgloss.Color(col)) }

	t.painted = true
	t.plainFg = lipgloss.Color(p.text)
	t.rule = lipgloss.Color(p.border)
	t.fills = [3]lipgloss.Style{
		bg(p.background).Foreground(t.plainFg), bg(p.backgroundPanel).Foreground(t.plainFg), bg(p.backgroundElement).Foreground(t.plainFg),
	}

	t.LegendLabel = c(p.warning).Bold(true)
	t.LegendValue = c(p.primary)
	t.LegendKey = c(p.secondary).Bold(true)
	t.LegendDesc = c(p.textMuted)
	t.Ghost = c(p.textMuted)
	t.PromptBorder = c(p.primary)
	t.Separator = c(p.border)
	t.BarBorder = c(p.border)
	t.Message = c(p.text)
	t.Warning = c(p.warning).Bold(true)
	t.ErrorText = c(p.error).Bold(true)
	t.RangeSign = c(p.secondary)
	t.CardBorder = c(p.secondary)
	t.CardSent = c(p.textMuted)
	t.ThreadBorder = c(p.primary)
	t.Flag = c(p.error).Bold(true)
	t.MenuKey = c(p.secondary).Bold(true)
	t.MenuText = c(p.text)
	t.DialogBorder = c(p.warning)

	dialogBg := t.fills[SurfaceDialog].GetBackground()
	focusBg := lipgloss.Color(p.focus)
	t.ButtonFocus = bg(p.focus).Foreground(t.fit(t.plainFg, focusBg, minText))
	t.ButtonIdle = s().Foreground(t.fit(lipgloss.Color(p.textMuted), dialogBg, minText))
	t.PickerBar = s().Foreground(t.fit(lipgloss.Color(p.primary), dialogBg, minQuiet))
	t.PickerMark = s().Foreground(t.fit(t.fit(lipgloss.Color(p.primary), dialogBg, minQuiet), focusBg, minQuiet))

	t.TableHeader = c(p.warning).Bold(true)
	t.TableEmpty = c(p.textMuted).Italic(true)
	t.TableID = c(p.warning)
	t.TableName = c(p.primary)
	t.TableDim = c(p.textMuted)
	t.TableCurrent = c(p.success).Bold(true)
	t.TablePushed = c(p.success)
	t.Marked = c(p.warning).Bold(true)

	t.TreeDir = c(p.primary).Bold(true)
	t.TreeGuide = c(p.border)
	t.TreeTitle = c(p.secondary).Bold(true)
	t.TreeFile = c(p.text)
	t.TreeMarker = c(p.secondary).Bold(true)
	t.StatusAdded = c(p.diffAdded)
	t.StatusChanged = c(p.warning)
	t.StatusDeleted = c(p.diffRemoved)
	t.StatusRenamed = c(p.accent)
	t.StatusUntracked = c(p.secondary)
	t.StatusConflict = c(p.info).Bold(true)
	t.TreeCurrent = c(p.text).Bold(true)

	t.LineNumber = c(p.lineNumber)
	t.SignAdded = c(p.diffHighlightAdded)
	t.SignRemoved = c(p.diffHighlightRemoved)
	t.GapLine = c(p.diffHunkHeader).Italic(true)

	t.Match = bg(p.match).Foreground(t.fit(lipgloss.Color(p.matchFg), lipgloss.Color(p.match), minText)).Underline(true)
	t.MatchCurrent = bg(p.matchHere).Foreground(lipgloss.Color(p.matchHereFg)).Bold(true).Underline(true)

	sel := bg(p.selection)
	t.rows[stateNormal] = [5]lipgloss.Style{bg(p.background), bg(p.diffAddedBg), bg(p.diffRemovedBg), bg(p.stagedAdded), bg(p.stagedRemoved)}
	t.rows[stateCursor] = [5]lipgloss.Style{bg(p.cursor), bg(p.cursorAdded), bg(p.cursorRemoved), bg(p.cursorStagedAdded), bg(p.cursorStagedRemoved)}
	t.rows[stateSelected] = [5]lipgloss.Style{sel, sel, sel, sel, sel}
	t.rows[stateIdle] = [5]lipgloss.Style{bg(p.idle), bg(p.idleAdded), bg(p.idleRemoved), bg(p.idleStagedAdded), bg(p.idleStagedRemoved)}

	t.changed = [5]lipgloss.Style{bg(p.background), bg(p.diffAddedStrongBg), bg(p.diffRemovedStrongBg), bg(p.stagedAddedStrong), bg(p.stagedRemovedStrong)}

	t.Syntax = map[highlight.Class]lipgloss.Style{
		highlight.Plain:       c(p.text),
		highlight.Keyword:     c(p.syntaxKeyword),
		highlight.Name:        c(p.text),
		highlight.Function:    c(p.syntaxFunction),
		highlight.Type:        c(p.syntaxType),
		highlight.String:      c(p.syntaxString),
		highlight.Number:      c(p.syntaxNumber),
		highlight.Operator:    c(p.syntaxOperator),
		highlight.Punctuation: c(p.syntaxPunctuation),
		highlight.Comment:     c(p.syntaxComment).Italic(true),
		highlight.Error:       c(p.error).Underline(true),
	}
}

// setBasic uses the 16 palette colours and text attributes. It sets no background, so no text sits on a colour of the same hue.
func (t *Theme) setBasic(dark bool) {
	s := lipgloss.NewStyle
	dim := lipgloss.BrightBlack
	warm, changed, blue := lipgloss.Yellow, lipgloss.Yellow, lipgloss.Blue
	quiet, number := lipgloss.White, lipgloss.Yellow
	conflict, hit := lipgloss.Red, lipgloss.Yellow
	if dark {
		blue = lipgloss.BrightBlue
	} else {
		warm, changed, quiet, number = lipgloss.Red, lipgloss.Magenta, lipgloss.BrightBlack, lipgloss.Red
		hit = lipgloss.Magenta
	}

	t.TableHeader = s().Foreground(warm).Bold(true)
	t.TableEmpty = s().Foreground(dim).Italic(true)
	t.TableID = s().Foreground(warm)
	t.TableName = s().Foreground(lipgloss.Cyan)
	t.TableDim = s().Foreground(dim)
	t.TableCurrent = s().Foreground(lipgloss.Green).Bold(true)
	t.TablePushed = s().Foreground(lipgloss.Green)
	t.Marked = s().Foreground(changed).Bold(true)

	t.TreeDir = s().Foreground(blue).Bold(true)
	t.TreeGuide = s().Foreground(dim)
	t.TreeTitle = s().Foreground(lipgloss.Magenta).Bold(true)
	t.TreeFile = s()
	t.TreeMarker = s().Foreground(lipgloss.Magenta).Bold(true)
	t.StatusAdded = s().Foreground(lipgloss.Green)
	t.StatusChanged = s().Foreground(changed)
	t.StatusDeleted = s().Foreground(lipgloss.Red)
	t.StatusRenamed = s().Foreground(blue)
	t.StatusUntracked = s().Foreground(dim)
	t.StatusConflict = s().Foreground(conflict).Bold(true).Underline(true)
	t.TreeCurrent = s().Bold(true)

	t.LineNumber = s().Foreground(dim)
	t.SignAdded = s().Foreground(lipgloss.Green).Bold(true)
	t.SignRemoved = s().Foreground(lipgloss.Red).Bold(true)
	t.GapLine = s().Foreground(lipgloss.Cyan).Italic(true)

	t.Match = s().Bold(true).Underline(true)
	// Reverse(false) cuts the match out of the reversed cursor row, which is the only row where the diff view shows the current match.
	t.MatchCurrent = s().Foreground(hit).Reverse(false).Italic(true).Bold(true).Underline(true)

	green, red := s().Foreground(lipgloss.Green), s().Foreground(lipgloss.Red)
	t.rows[stateNormal] = [5]lipgloss.Style{s(), green, red, green, red}
	for i, row := range t.rows[stateNormal] {
		t.rows[stateCursor][i] = row.Reverse(true).Bold(true)
		t.rows[stateSelected][i] = row.Underline(true)
		t.rows[stateIdle][i] = row.Bold(true)
	}

	t.Syntax = map[highlight.Class]lipgloss.Style{
		highlight.Plain:       s(),
		highlight.Keyword:     s().Foreground(lipgloss.Magenta),
		highlight.Name:        s(),
		highlight.Function:    s().Foreground(blue),
		highlight.Type:        s().Foreground(lipgloss.Cyan),
		highlight.String:      s().Foreground(lipgloss.Green),
		highlight.Number:      s().Foreground(number),
		highlight.Operator:    s(),
		highlight.Punctuation: s().Foreground(quiet),
		highlight.Comment:     s().Foreground(quiet).Italic(true),
		highlight.Error:       s().Foreground(lipgloss.Red).Underline(true),
	}
}

func (t *Theme) finish() {
	t.Cursor = t.rows[stateCursor][RowPlain]
	t.Selection = t.rows[stateSelected][RowPlain]
	t.AddedLine = t.rows[stateNormal][RowAdded]
	t.RemovedLine = t.rows[stateNormal][RowRemoved]
}

// Code is the style of one code span: the syntax colour as foreground, and the style of the row. The cursor wins over the selection, which wins over the row tint. The cursor on an added or removed row blends both tints.
// The syntax colour moves towards black or white only as far as its contrast floor needs on the row background.
func (t *Theme) Code(class highlight.Class, row Row, cursor, selected bool) lipgloss.Style {
	bg := t.Background(row, cursor, selected)
	return bg.Inherit(t.syntaxOn(class, bg))
}

// IdleCode is Code for the cursor row of a pane with no focus.
func (t *Theme) IdleCode(class highlight.Class, row Row) lipgloss.Style {
	bg := t.IdleBackground(row)
	return bg.Inherit(t.syntaxOn(class, bg))
}

// ChangedCode is Code for the changed part of a line: the strong background of the added or removed row. A plain row and an unpainted theme give the normal code style.
func (t *Theme) ChangedCode(class highlight.Class, row Row) lipgloss.Style {
	if !t.painted || row == RowPlain {
		return t.Code(class, row, false, false)
	}
	bg := t.changed[row]
	return bg.Inherit(t.syntaxOn(class, bg))
}

// HasChanged tells whether the theme paints the changed part of a line. The unpainted theme does not.
func (t *Theme) HasChanged() bool { return t.painted }

func (t *Theme) syntaxOn(class highlight.Class, bg lipgloss.Style) lipgloss.Style {
	st, ok := t.Syntax[class]
	if !ok {
		st = t.Syntax[highlight.Plain]
	}
	floor := minText
	if class == highlight.Comment {
		floor = minQuiet
	}
	return st.Foreground(t.fit(st.GetForeground(), bg.GetBackground(), floor))
}

// fit returns fg when it reaches the floor on bg, and else the first step towards black or white that reaches it. A border line keeps its colour.
func (t *Theme) fit(fg, bg color.Color, floor float64) color.Color {
	if !t.painted || isNone(fg) || isNone(bg) || rgb8(fg) == rgb8(t.rule) {
		return fg
	}
	key := shadeKey{rgb8(fg), rgb8(bg), floor}
	if c, ok := t.shades.get(key); ok {
		return c
	}
	out := fg
	if hex := t.raiseOn(hexOf(fg), hexOf(bg), floor); hex != hexOf(fg) {
		out = lipgloss.Color(hex)
	}
	t.shades.put(key, out)
	return out
}

// raiseOn moves towards the extreme that is farther from bg. A mid-tone bg that this extreme cannot serve gets the other one.
func (t *Theme) raiseOn(fg, bg string, floor float64) string {
	view := t.view()
	if view == nil {
		view = func(hex string) string { return hex }
	}
	first := extreme(bg)
	hex := raise(fg, first, bg, floor, view)
	if contrastOf(view(hex), view(bg)) >= floor {
		return hex
	}
	other := "#000000"
	if first == other {
		other = "#ffffff"
	}
	if alt := raise(fg, other, bg, floor, view); contrastOf(view(alt), view(bg)) > contrastOf(view(hex), view(bg)) {
		return alt
	}
	return hex
}

// view maps a colour to the colour that the terminal shows.
func (t *Theme) view() func(string) string {
	if !t.snap {
		return nil
	}
	return func(hex string) string {
		return hexOf(colorprofile.ANSI256.Convert(lipgloss.Color(hex)))
	}
}

func rgb8(c color.Color) [3]uint8 {
	r, g, b, _ := c.RGBA()
	return [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

func hexOf(c color.Color) string {
	v := rgb8(c)
	return fmt.Sprintf("#%02x%02x%02x", v[0], v[1], v[2])
}

// Background is the style of the empty cells and the gutter of a row.
func (t *Theme) Background(row Row, cursor, selected bool) lipgloss.Style {
	switch {
	case cursor:
		return t.rows[stateCursor][row]
	case selected:
		return t.rows[stateSelected][row]
	}
	return t.rows[stateNormal][row]
}

// IdleBackground is Background for the cursor row of a pane with no focus.
func (t *Theme) IdleBackground(row Row) lipgloss.Style { return t.rows[stateIdle][row] }

// RowStyle adds the cursor or selection style to a style of a table row or a tree row. A style with no foreground gets the plain text colour when the row has a background.
func (t *Theme) RowStyle(base lipgloss.Style, cursor, selected bool) lipgloss.Style {
	return t.withRow(base, t.Background(RowPlain, cursor, selected))
}

// RowStyleIdle is RowStyle for the cursor row of a pane with no focus: normal text on a weaker style.
func (t *Theme) RowStyleIdle(base lipgloss.Style) lipgloss.Style {
	return t.withRow(base, t.IdleBackground(RowPlain))
}

// Pane adds the body background and the text colour to a style that lacks them. It is the identity in an unpainted theme.
func (t *Theme) Pane(st lipgloss.Style) lipgloss.Style { return t.On(SurfaceBody, st) }

// Panel is Pane for the panel surface: the legend, the bars, the prompt and the message row.
func (t *Theme) Panel(st lipgloss.Style) lipgloss.Style { return t.On(SurfacePanel, st) }

// Dialog is Pane for the dialog surface.
func (t *Theme) Dialog(st lipgloss.Style) lipgloss.Style { return t.On(SurfaceDialog, st) }

// On adds the background of a surface and the text colour to a style that lacks them.
func (t *Theme) On(s Surface, st lipgloss.Style) lipgloss.Style {
	if !t.painted {
		return st
	}
	if isNone(st.GetBackground()) {
		bg := t.fills[s].GetBackground()
		st = st.Background(bg)
		st = st.Foreground(t.fit(st.GetForeground(), bg, minText))
	}
	if isNone(st.GetForeground()) {
		st = st.Foreground(t.plainFg)
	}
	return st
}

// Fill is the style of the padding on a surface: its background and the text colour. It is the empty style in an unpainted theme.
func (t *Theme) Fill(s Surface) lipgloss.Style {
	if !t.painted {
		return lipgloss.NewStyle()
	}
	return t.fills[s]
}

func isNone(c color.Color) bool {
	_, none := c.(lipgloss.NoColor)
	return none
}

func (t *Theme) withRow(base, row lipgloss.Style) lipgloss.Style {
	if t.painted && isNone(base.GetBackground()) {
		base = t.fitted(base, row.GetBackground(), minText)
	}
	return base.Inherit(row)
}

func (t *Theme) fitted(st lipgloss.Style, bg color.Color, floor float64) lipgloss.Style {
	fg := st.GetForeground()
	if isNone(fg) {
		fg = t.plainFg
	}
	return st.Foreground(t.fit(fg, bg, floor))
}

// GutterRole is a mark in the gutter of a diff row.
type GutterRole int

const (
	GutterNumber GutterRole = iota
	GutterSign
	GutterRange
	GutterNoEOL
	GutterMarker
)

// Gutter is the style of a gutter mark on a row. The foreground reaches the contrast floor of a mark on the row background. The cursor row shows a plain line number in the text colour.
func (t *Theme) Gutter(role GutterRole, row Row, cursor, selected, idle bool) lipgloss.Style {
	bg := t.Background(row, cursor, selected)
	if idle {
		bg = t.IdleBackground(row)
	}
	var base lipgloss.Style
	floor := minQuiet
	switch {
	case role == GutterMarker:
		base, floor = lipgloss.NewStyle().Bold(true), minText
	case role == GutterRange:
		base = t.RangeSign
	case role == GutterNoEOL:
		base = t.TableDim
	case row == RowAdded || row == RowAddedStaged:
		base = t.SignAdded
	case row == RowRemoved || row == RowRemovedStaged:
		base = t.SignRemoved
	case role == GutterNumber && (cursor || idle) && t.painted:
		base = lipgloss.NewStyle().Foreground(t.plainFg)
	default:
		base = t.LineNumber
	}
	if t.painted {
		base = t.fitted(base, bg.GetBackground(), floor)
	}
	return bg.Inherit(base)
}

// Edge is the style of a card border on the body, or on the cursor row when cursor or idle is set. The line reaches the contrast floor of a mark on that background.
func (t *Theme) Edge(base lipgloss.Style, cursor, idle bool) lipgloss.Style {
	var bg lipgloss.Style
	switch {
	case idle:
		bg = t.IdleBackground(RowPlain)
	case cursor:
		bg = t.Cursor
	case t.painted:
		bg = lipgloss.NewStyle().Background(t.fills[SurfaceBody].GetBackground())
	default:
		return base
	}
	if t.painted {
		base = t.fitted(base, bg.GetBackground(), minQuiet)
	}
	return bg.Inherit(base)
}
