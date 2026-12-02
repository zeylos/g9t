package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	wheelRows       = 3
	doubleClickTime = 400 * time.Millisecond

	paneBody    = "body"
	paneTree    = "tree"
	paneLegend  = "legend"
	paneMessage = "message"
)

// wheeler is an optional method of a screen: the wheel over a pane. A positive delta is down.
type wheeler interface {
	wheel(a *Model, pane string, delta int)
}

// clicker is an optional method of a screen: a click on a row of a pane. A double click does the same as <CR>.
type clicker interface {
	click(a *Model, pane string, y int, double bool) tea.Cmd
}

// barScreen is an optional method of a screen: the column of a pane, relative to the pane, that holds a scrollbar. The column is display only.
type barScreen interface {
	barColumn(pane string) (col int, ok bool)
}

type mouseState struct {
	down *mouseDown
	last *mouseClick
}

type mouseClick struct {
	x, y int
	at   time.Time
}

// dropMouse ends a mouse selection when the release cannot come any more.
func (a *Model) dropMouse(msg tea.Msg) {
	switch m := msg.(type) {
	case tea.KeyPressMsg, tea.WindowSizeMsg, tea.FocusMsg, tea.BlurMsg, tea.MouseWheelMsg:
		a.ms.down = nil
	case tea.MouseClickMsg:
		if m.Button != tea.MouseLeft {
			a.ms.down = nil
		}
	}
}

// barX returns the screen column of the scrollbar of the pane, or -1.
func (a *Model) barX(pane string, rect Rect) int {
	if b, ok := a.top().(barScreen); ok {
		if col, ok := b.barColumn(pane); ok {
			return rect.X + col
		}
	}
	return -1
}

// paneAt returns the pane under the cell and its rectangle.
func (a *Model) paneAt(x, y int) (string, Rect) {
	if a.width <= 0 || a.height <= 0 {
		return "", Rect{}
	}
	switch {
	case a.rects.legend.Contains(x, y):
		return paneLegend, a.rects.legend
	case a.rects.body.Contains(x, y):
		return paneBody, a.rects.body
	case a.rects.tree.Contains(x, y):
		return paneTree, a.rects.tree
	}
	if a.geo.msgRows > 0 {
		r := Rect{0, a.height - 1, a.width, 1}
		if r.Contains(x, y) {
			return paneMessage, r
		}
	}
	return "", Rect{}
}

func (a *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	switch msg.(type) {
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		a.keyCount++
		if w, isWheel := msg.(tea.MouseWheelMsg); !isWheel {
			a.dropAnchor()
		} else if _, horizontal := wheelXDelta(w.Mouse()); !horizontal {
			a.dropAnchor()
		}
		if a.input == nil && (len(a.kq) > 0 || a.kqFull) {
			a.clearKeys()
			return tea.Batch(a.mouseInput(msg), a.noteDrop())
		}
	}
	return a.mouseInput(msg)
}

func (a *Model) mouseInput(msg tea.MouseMsg) tea.Cmd {
	if rw, ok := a.input.(*rawWinState); ok {
		if w, isWheel := msg.(tea.MouseWheelMsg); isWheel {
			switch w.Button {
			case tea.MouseWheelUp:
				rw.wheel(-wheelRows)
			case tea.MouseWheelDown:
				rw.wheel(wheelRows)
			}
		}
		return nil
	}
	if a.input != nil {
		return nil
	}
	m := msg.Mouse()
	switch msg.(type) {
	case tea.MouseWheelMsg:
		a.mouseWheel(m)
	case tea.MouseClickMsg:
		a.matcher.Reset()
		if m.Button == tea.MouseLeft {
			a.mousePress(m.X, m.Y)
		}
	case tea.MouseMotionMsg:
		if m.Button == tea.MouseLeft {
			a.mouseMove(m.X, m.Y)
		}
	case tea.MouseReleaseMsg:
		if m.Button == tea.MouseLeft {
			return a.mouseRelease()
		}
	}
	return nil
}

func (a *Model) mouseWheel(m tea.Mouse) {
	pane, _ := a.paneAt(m.X, m.Y)
	if a.wheelX(m, pane) {
		return
	}
	if pane != paneBody && pane != paneTree {
		return
	}
	delta := wheelRows
	switch m.Button {
	case tea.MouseWheelUp:
		delta = -wheelRows
	case tea.MouseWheelDown:
	default:
		return
	}
	if w, ok := a.top().(wheeler); ok {
		w.wheel(a, pane, delta)
	}
}

func (a *Model) mouseClickPane(pane string, y int, double bool) tea.Cmd {
	switch pane {
	case paneBody:
		a.setFocusBody(true)
	case paneTree:
		if !a.treeFocusable() {
			return nil
		}
		a.setFocusBody(false)
	default:
		return nil
	}
	a.sync()
	if c, ok := a.top().(clicker); ok {
		return c.click(a, pane, y, double)
	}
	return nil
}

func (a *Model) mouseRelease() tea.Cmd {
	d := a.ms.down
	a.ms.down = nil
	if d == nil {
		return nil
	}
	if d.selecting {
		if s := d.text(strings.Split(ansi.Strip(a.View().Content), "\n")); s != "" {
			return a.copy(s)
		}
		return nil
	}
	if d.pane != paneBody && d.pane != paneTree {
		return nil
	}
	now := a.now()
	double := false
	if l := a.ms.last; l != nil && l.x == d.x && l.y == d.y && now.Sub(l.at) <= doubleClickTime && now.Sub(l.at) >= 0 {
		double = true
		a.ms.last = nil
	} else {
		a.ms.last = &mouseClick{x: d.x, y: d.y, at: now}
	}
	return a.mouseClickPane(d.pane, d.y-d.rect.Y, double)
}
