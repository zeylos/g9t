package overlay

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

type Answer int

const (
	Pending Answer = iota
	Yes
	No
)

type Confirm struct {
	th       *theme.Theme
	title    string
	lines    []string
	items    []string
	limit    int
	must     int
	more     string
	tail     []string
	stop     bool
	notice   bool
	focusYes bool
	yes, no  string
}

func NewConfirm(th *theme.Theme, title string, lines []string) *Confirm {
	return &Confirm{th: th, title: text.Clean(title), lines: cleanAll(lines)}
}

// NewConfirmList makes a confirmation with a list. The box shows the head, then as many items as it can (at most limit, at least one),
// then the line "  and <n> more" when items are left out, then the tail. The head and the tail always show in full.
func NewConfirmList(th *theme.Theme, title string, head, items, tail []string, limit int) *Confirm {
	return &Confirm{
		th: th, title: text.Clean(title), lines: cleanAll(head),
		items: cleanAll(items), limit: max(limit, 1), tail: cleanAll(tail),
	}
}

// WithRequired sets the count of first items that the box always lists. When they do not fit, FitsAll is false.
// The word moreWord ends the line of the items left out: "and <n> <moreWord>". An empty moreWord keeps "more".
func (c *Confirm) WithRequired(n int, moreWord string) *Confirm {
	c.must, c.more = n, moreWord
	return c
}

func cleanAll(lines []string) []string {
	clean := make([]string, len(lines))
	for i, l := range lines {
		clean[i] = text.Clean(ansi.Strip(l))
	}
	return clean
}

func (c *Confirm) SetTheme(th *theme.Theme) { c.th = th }

const maxLabel = 20

func buttonLabel(s string) string { return text.Truncate(text.Clean(s), maxLabel) }

// WithLabels sets the labels of the buttons for the answers Yes and No. An empty label keeps the default.
func (c *Confirm) WithLabels(yes, no string) *Confirm {
	if yes != "" {
		c.yes = buttonLabel(yes)
	}
	if no != "" {
		c.no = buttonLabel(no)
	}
	return c
}

// AsStop makes the box a stop question: the focus starts on Stop, and <Esc> does nothing.
func (c *Confirm) AsStop() *Confirm {
	c.stop = true
	c.focusYes = true
	return c
}

// AsNotice makes the box a notice with one button. Every answer key closes it.
func (c *Confirm) AsNotice() *Confirm {
	c.notice = true
	c.focusYes = true
	return c
}

// FocusNo puts the start focus on the button of the answer No.
func (c *Confirm) FocusNo() *Confirm {
	c.focusYes = false
	return c
}

func (c *Confirm) labels() (yes, no string) {
	yes, no = c.yes, c.no
	switch {
	case c.notice && yes == "":
		yes = "OK"
	case c.stop:
		yes, no = cmp.Or(yes, "Stop"), cmp.Or(no, "Continue")
	}
	return cmp.Or(yes, "Yes"), cmp.Or(no, "No")
}

func (c *Confirm) Update(msg tea.Msg) Answer {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return Pending
	}
	switch keys.Name(k) {
	case "<Left>", "<Right>", "<Tab>", "<S-Tab>", "h", "l":
		c.focusYes = c.notice || !c.focusYes
	case "<CR>":
		if c.focusYes {
			return Yes
		}
		return No
	case "y":
		return Yes
	case "n":
		return No
	case "<Esc>":
		if !c.stop {
			return No
		}
	}
	return Pending
}

// shown returns the lines of the box when it lists k items.
func (c *Confirm) shown(k int) []string {
	if len(c.items) == 0 {
		return c.lines
	}
	k = min(k, len(c.items))
	out := append(slices.Clone(c.lines), c.items[:k]...)
	if n := len(c.items) - k; n > 0 {
		out = append(out, "  and "+strconv.Itoa(n)+" "+cmp.Or(c.more, "more"))
	}
	return append(out, c.tail...)
}

func buttonWidth(label string) int { return text.Width(label) + 2 }

func (c *Confirm) buttonsWidth() int {
	yes, no := c.labels()
	if c.notice {
		return buttonWidth(yes)
	}
	return buttonWidth(no) + 1 + buttonWidth(yes)
}

// wrapLine breaks a line at spaces to rows of at most width cells. A longer word is cut. A row keeps the indent of the line.
func wrapLine(line string, width int) []string {
	if width < 1 || text.Width(line) <= width {
		return []string{line}
	}
	body := strings.TrimLeft(line, " ")
	indent := len(line) - len(body)
	if indent >= width {
		indent = 0
	}
	gap := strings.Repeat(" ", indent)
	rows := strings.Split(ansi.Wrap(body, width-indent, ""), "\n")
	for i := range rows {
		rows[i] = gap + strings.TrimRight(rows[i], " ")
	}
	return rows
}

func wrapAll(lines []string, width int) []string {
	var out []string
	for _, l := range lines {
		out = append(out, wrapLine(l, width)...)
	}
	return out
}

// shape is the layout of the box for a size: the wrapped rows and the blank rows that show.
type shape struct {
	panel
	title  []string
	esc    bool
	rows   []string
	blanks blanks
	full   bool
}

func (s shape) height() int {
	n := len(s.title) + len(s.rows) + 1 + 2*(len(s.top()))
	for _, b := range []bool{s.blanks.top, s.blanks.afterTitle, s.blanks.beforeLast, s.blanks.bottom} {
		if b {
			n++
		}
	}
	return n
}

// shape lays out the box with k listed items. It returns false when not even the title and the buttons fit. full tells whether every row shows.
func (c *Confirm) shape(maxWidth, maxHeight, k int) (shape, bool) {
	lines := c.shown(k)
	buttons := c.buttonsWidth()
	esc := !c.stop
	wanted := max(text.Width(c.title), 1)
	if esc {
		wanted += len(escHint) + escGap
	}
	for _, l := range lines {
		wanted = max(wanted, text.Width(l))
	}
	p, ok := newPanel(c.th, maxWidth, wanted, buttons)
	inside := maxHeight - borderCells(c.th)
	if !ok || inside < 2 {
		return shape{}, false
	}
	tw, esc := titleWidth(p.inner, esc)
	s := shape{panel: p, esc: esc, title: wrapLine(c.title, tw)}
	rows := wrapAll(lines, p.inner)
	s.title = s.title[:min(len(s.title), inside-1)]
	room := inside - len(s.title) - 1
	if len(rows) <= room {
		s.rows = rows
		s.blanks = spareBlanks(room-len(rows), len(rows) > 0)
		s.full = len(s.title) == len(wrapLine(c.title, tw))
		return s, true
	}
	if room >= 1 {
		keep := room - 1
		s.rows = append(rows[:keep:keep], moreLines(len(rows)-keep))
	}
	return s, true
}

func moreLines(n int) string {
	if n == 1 {
		return "… 1 more line"
	}
	return fmt.Sprintf("… %d more lines", n)
}

// listed returns the most items that the box draws in maxWidth and maxHeight. It never returns less than 1 for a list, or less than the required count.
func (c *Confirm) listed(maxWidth, maxHeight int) int {
	if len(c.items) == 0 {
		return 0
	}
	floor := max(min(c.must, len(c.items)), 1)
	for k := min(len(c.items), max(c.limit, c.must)); k > floor; k-- {
		if s, ok := c.shape(maxWidth, maxHeight, k); ok && s.full {
			return k
		}
	}
	return floor
}

// FitsAll reports whether the box draws its title, every line and the buttons in maxWidth and maxHeight. For a list it needs only the head, one item, and the tail.
func (c *Confirm) FitsAll(maxWidth, maxHeight int) bool {
	s, ok := c.shape(maxWidth, maxHeight, c.listed(maxWidth, maxHeight))
	return ok && s.full
}

// Size returns the size of the box. It is 0x0 when the box does not fit in maxWidth and maxHeight.
func (c *Confirm) Size(maxWidth, maxHeight int) (width, height int) {
	s, ok := c.shape(maxWidth, maxHeight, c.listed(maxWidth, maxHeight))
	if !ok {
		return 0, 0
	}
	return s.width, s.height()
}

func (c *Confirm) buttons(s shape) string {
	yes, no := c.labels()
	th := c.th
	button := func(label string, focus bool) string {
		st := th.Dialog(th.ButtonIdle)
		if focus {
			st = th.ButtonFocus
		}
		open, shut := " ", " "
		if focus && !th.Painted() {
			open, shut = "[", "]"
		}
		return st.Render(open + label + shut)
	}
	if c.notice {
		return s.space(s.inner-buttonWidth(yes)) + button(yes, true)
	}
	return s.space(s.inner-c.buttonsWidth()) + button(no, !c.focusYes) + s.space(1) + button(yes, c.focusYes)
}

func (c *Confirm) View(maxWidth, maxHeight int) string {
	s, ok := c.shape(maxWidth, maxHeight, c.listed(maxWidth, maxHeight))
	if !ok {
		return ""
	}
	blank := func(show bool) []string {
		if show {
			return []string{s.blank()}
		}
		return nil
	}
	out := append(s.top(), blank(s.blanks.top)...)
	for i, l := range s.title {
		out = append(out, s.titleRow(l, s.esc && i == 0))
	}
	out = append(out, blank(s.blanks.afterTitle)...)
	for _, l := range s.rows {
		out = append(out, s.line(s.text(c.th.MenuText, l, s.inner)))
	}
	out = append(out, blank(s.blanks.beforeLast)...)
	out = append(out, s.line(c.buttons(s)))
	out = append(out, blank(s.blanks.bottom)...)
	out = append(out, s.bottom()...)
	return strings.Join(out, "\n")
}
