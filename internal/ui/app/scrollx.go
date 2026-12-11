package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
)

const scrollStep = 8

// isScrollKey reports whether the action only moves the body. It does not read the view, so it neither enters nor clears the key queue.
func isScrollKey(act keys.Action) bool {
	return act == keys.ScrollLeft || act == keys.ScrollRight || act == keys.ScrollStart
}

type xMover interface {
	ScrollX(delta int) bool
	SetX(x int) bool
	X() int
}

// bodyScroller is an optional method of a screen: the part of the body that moves to the left and to the right.
type bodyScroller interface{ bodyX() xMover }

func (s *diffScreen) bodyX() xMover    { return s.dv }
func (s *tableScreen) bodyX() xMover   { return s.tb }
func (s *reviewScreen) bodyX() xMover  { return s.tbl }
func (s *prScreen) bodyX() xMover      { return s.tb }
func (s *remotesScreen) bodyX() xMover { return s.tb }
func (s *viewsScreen) bodyX() xMover   { return s.tb }
func (s *keysScreen) bodyX() xMover    { return s.tb }
func (s *textScreen) bodyX() xMover    { return s.tv }

// scrollKey moves the body of the top screen. It does nothing while the tree has the focus.
func (a *Model) scrollKey(act keys.Action) tea.Cmd {
	if !a.bodyFocus() {
		return nil
	}
	m := a.topBodyX()
	if m == nil {
		return nil
	}
	switch act {
	case keys.ScrollLeft:
		m.ScrollX(-scrollStep)
	case keys.ScrollRight:
		m.ScrollX(scrollStep)
	case keys.ScrollStart:
		m.SetX(0)
	}
	return nil
}

func (a *Model) topBodyX() xMover {
	if b, ok := a.top().(bodyScroller); ok {
		return b.bodyX()
	}
	return nil
}

// wheelXDelta returns the horizontal step of the horizontal wheel and of the vertical wheel with shift. It reports whether the event is one of them.
func wheelXDelta(m tea.Mouse) (int, bool) {
	switch m.Button {
	case tea.MouseWheelLeft:
		return -scrollStep, true
	case tea.MouseWheelRight:
		return scrollStep, true
	case tea.MouseWheelUp:
		return -scrollStep, m.Mod.Contains(tea.ModShift)
	case tea.MouseWheelDown:
		return scrollStep, m.Mod.Contains(tea.ModShift)
	}
	return 0, false
}

// wheelX handles the horizontal wheel and the vertical wheel with shift. It reports whether the event is one of them.
func (a *Model) wheelX(m tea.Mouse, pane string) bool {
	delta, ok := wheelXDelta(m)
	if !ok {
		return false
	}
	if pane == paneBody {
		if x := a.topBodyX(); x != nil {
			x.ScrollX(delta)
		}
	}
	return true
}
