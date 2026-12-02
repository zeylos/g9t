package app

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/config"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const themePickerTitle = "Themes"

// themeWas is the theme state that <Esc> brings back. dark is the answer of the terminal.
type themeWas struct {
	name, mode string
	dark       bool
}

type pickerState struct {
	p   *overlay.Picker
	was themeWas
}

func themeKey(name, mode string) string { return name + " " + mode }

func themeItems() []overlay.PickerItem {
	first := config.Default().Theme.Name
	names := slices.Clone(theme.Names)
	if i := slices.Index(names, first); i > 0 {
		names = slices.Insert(slices.Delete(names, i, i+1), 0, first)
	}
	var items []overlay.PickerItem
	for _, n := range names {
		for _, m := range []string{"dark", "light", "auto"} {
			items = append(items, overlay.PickerItem{ID: themeKey(n, m), Label: n + " · " + m})
		}
	}
	return items
}

func (a *Model) currentThemeKey() string {
	mode := "auto"
	if !a.autoTheme() {
		mode = a.cfg.Theme.Mode
	}
	return themeKey(a.cfg.Theme.Name, mode)
}

// openThemePicker opens the theme picker. It returns false and opens nothing when an input state is open or the picker does not fit.
func (a *Model) openThemePicker() bool {
	if a.input != nil {
		return false
	}
	p := overlay.NewPicker(a.th, themePickerTitle, themeItems(), a.currentThemeKey())
	if w, h := p.Size(a.dialogW(), a.geo.bodyH); w <= 0 || h <= 0 {
		return false
	}
	a.input = &pickerState{p: p, was: themeWas{
		name: a.cfg.Theme.Name, mode: a.cfg.Theme.Mode, dark: a.dark,
	}}
	return true
}

// fits reports whether the picker shows. A picker that does not show only takes the keys that cancel it.
func (s *pickerState) fits(a *Model) bool {
	w, h := s.p.Size(a.dialogW(), a.geo.bodyH)
	return w > 0 && h > 0
}

func (s *pickerState) update(a *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok && !s.fits(a) {
		if name := keys.Name(k); name != "<Esc>" && name != "q" {
			return a.warn(tooSmallDialog)
		}
	}
	switch s.p.Update(msg) {
	case overlay.PickerMoved:
		name, mode, _ := strings.Cut(s.p.Selected(), " ")
		return a.applyTheme(name, mode)
	case overlay.PickerChosen:
		a.closeInput()
		return a.info(themeState(a))
	case overlay.PickerCancelled:
		a.closeInput()
		a.cfg.Theme.Name, a.cfg.Theme.Mode = s.was.name, s.was.mode
		a.dark = s.was.dark
		a.setTheme(a.buildTheme())
	}
	return nil
}
