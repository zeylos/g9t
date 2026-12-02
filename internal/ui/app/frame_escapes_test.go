package app

import (
	"regexp"
	"sort"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

var (
	frameEscape = regexp.MustCompile(`\x1b(\[[0-9;:?<>=]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|.)`)
	frameDigits = regexp.MustCompile(`[0-9]+`)
)

// TestRealFrameEscapes lists the escape forms of a real painted frame and checks that the parser finds no hole in it.
func TestRealFrameEscapes(t *testing.T) {
	for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		h := newHarness(t, dirtyRepo(t), 100, 30)
		h.send(tea.ColorProfileMsg{Profile: p})
		view := h.a.View().Content
		forms := map[string]int{}
		for _, m := range frameEscape.FindAllString(view, -1) {
			forms[frameDigits.ReplaceAllString(m, "n")]++
		}
		var keys []string
		for k := range forms {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			t.Logf("%v %q x%d", p, k, forms[k])
		}
		if holes := themetest.Unpainted(view); len(holes) != 0 {
			t.Errorf("%v: holes %q", p, holes)
		}
	}
}
