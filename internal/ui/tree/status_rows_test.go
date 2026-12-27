package tree

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

const floorText = 4.5

// sgrColour reads a colour key of themetest: "2;r;g;b" or "5;n". The 16 colours of the terminal have no fixed value.
func sgrColour(key string) (color.Color, bool) {
	f := strings.Split(key, ";")
	num := func(i int) uint8 { n, _ := strconv.Atoi(f[i]); return uint8(n) }
	switch {
	case len(f) == 4 && f[0] == "2":
		return color.RGBA{num(1), num(2), num(3), 255}, true
	case len(f) == 2 && f[0] == "5":
		return ansi.IndexedColor(num(1)), true
	}
	return nil, false
}

func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		x := float64(v) / 65535
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrastRatio(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func TestStatusTextOnTreeRowStates(t *testing.T) {
	type state struct {
		name  string
		setup func(m *Model, path string)
	}
	states := []state{
		{"normal", func(m *Model, p string) {}},
		{"cursor", func(m *Model, p string) { m.SetFocused(true); m.MoveTo(p) }},
		{"idle", func(m *Model, p string) { m.MoveTo(p) }},
		{"current", func(m *Model, p string) { m.SetCurrent(p) }},
		{"selected", func(m *Model, p string) {
			m.SetFocused(true)
			m.MoveTo(p)
			m.Handle(keys.Select)
			m.Handle(keys.Down)
		}},
	}
	words := map[string]bool{"●": true, "○": true, "◐": true}
	for _, it := range changesItems() {
		words[strings.TrimPrefix(it.Path, "src/")] = true
		words[string(rune(it.Status))] = true
	}
	checked := 0
	for _, name := range theme.Names {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			for _, dark := range []bool{true, false} {
				for _, st := range states {
					for _, it := range changesItems() {
						if it.Status == 0 {
							continue
						}
						m := New(theme.New(name, dark, profile))
						m.SetSize(40, 16)
						m.SetItems(changesItems())
						st.setup(m, it.Path)
						for _, line := range strings.Split(m.View(), "\n") {
							for _, run := range themetest.Runs(line) {
								if !words[strings.TrimSpace(run.Text)] {
									continue
								}
								id := fmt.Sprintf("%s %v dark=%v %s %c: %q", name, profile, dark, st.name, it.Status, run.Text)
								fg, okFG := sgrColour(run.FG)
								bg, okBG := sgrColour(run.BG)
								if !okFG || !okBG {
									t.Errorf("%s: foreground %q or background %q is not a fixed colour", id, run.FG, run.BG)
									continue
								}
								checked++
								// The output writer, not the view, lowers a true colour to the profile.
								fg, bg = profile.Convert(fg), profile.Convert(bg)
								if r := contrastRatio(fg, bg); r < floorText {
									t.Errorf("%s: contrast %.2f, floor %.1f", id, r, floorText)
								}
							}
						}
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no text checked")
	}
}
