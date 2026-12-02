package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/ui/keys"
)

func (s *diffScreen) wheel(_ *Model, pane string, delta int) {
	if pane == paneTree {
		s.tr.Scroll(delta)
		return
	}
	s.dv.Scroll(delta)
}

func (s *diffScreen) barColumn(pane string) (int, bool) {
	if pane != paneBody {
		return 0, false
	}
	return s.dv.BarColumn()
}

func (s *diffScreen) click(a *Model, pane string, y int, double bool) tea.Cmd {
	if pane == paneBody {
		s.dv.Click(y)
		return nil
	}
	s.tr.Click(y)
	if !double {
		return nil
	}
	_, cmd := s.handle(a, keys.Open)
	return cmd
}

func (s *textScreen) wheel(_ *Model, pane string, delta int) {
	if pane == paneBody {
		s.tv.Scroll(delta)
	}
}
