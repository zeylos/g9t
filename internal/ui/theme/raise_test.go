package theme

import (
	"fmt"
	"image/color"
	"math"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/highlight"
)

func hueOf(hex string) float64 {
	c := parseHex(hex)
	r, g, b := float64(c[0]), float64(c[1]), float64(c[2])
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	if hi == lo {
		return 0
	}
	d := hi - lo
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return math.Mod(h*60+360, 360)
}

func hueGap(a, b string) float64 {
	d := math.Abs(hueOf(a) - hueOf(b))
	return math.Min(d, 360-d)
}

func mixAt(from, to string, step int) string {
	a, b := parseHex(from), parseHex(to)
	var m [3]int
	for i := range m {
		m[i] = a[i] + int(math.Round(float64(b[i]-a[i])*float64(step)/20))
	}
	return fmt.Sprintf("#%02x%02x%02x", m[0], m[1], m[2])
}

type raisedCase struct {
	id        string
	from, got color.Color
	bg        color.Color
	floor     float64
}

func raisedCases(th *Theme) []raisedCase {
	var out []raisedCase
	for _, rc := range rowCases() {
		for c := highlight.Plain; c <= highlight.Error; c++ {
			floor := floorText
			if c == highlight.Comment {
				floor = floorQuiet
			}
			st := rc.look(th, c, rc.row)
			out = append(out, raisedCase{fmt.Sprintf("class %d on %s", c, rc.name), th.Syntax[c].GetForeground(), st.GetForeground(), st.GetBackground(), floor})
		}
	}
	looks := map[string]func(lipgloss.Style) lipgloss.Style{
		"cursor":   func(s lipgloss.Style) lipgloss.Style { return th.RowStyle(s, true, false) },
		"selected": func(s lipgloss.Style) lipgloss.Style { return th.RowStyle(s, false, true) },
		"idle":     th.RowStyleIdle,
	}
	for name, st := range paneStyles(th) {
		for state, look := range looks {
			got := look(st)
			out = append(out, raisedCase{name + " on " + state, st.GetForeground(), got.GetForeground(), got.GetBackground(), floorText})
		}
	}
	for _, s := range []Surface{SurfacePanel, SurfaceDialog} {
		for name, st := range frameStyles(th) {
			got := th.On(s, st)
			out = append(out, raisedCase{fmt.Sprintf("%s on surface %d", name, s), st.GetForeground(), got.GetForeground(), got.GetBackground(), floorText})
		}
	}
	return out
}

func TestRaisedColourStaysCloseToOrigin(t *testing.T) {
	for _, v := range variants {
		th := Default(v.dark)
		raised := 0
		for _, c := range raisedCases(th) {
			from, got, bg := hexOf(c.from), hexOf(c.got), hexOf(c.bg)
			if from == got {
				if contrastOf(from, bg) < c.floor {
					t.Errorf("%s %s: %s is under %.1f and stays unchanged", v.name, c.id, from, c.floor)
				}
				continue
			}
			raised++
			if contrastOf(got, bg) < c.floor {
				t.Errorf("%s %s: %s has contrast %.2f, want %.1f", v.name, c.id, got, contrastOf(got, bg), c.floor)
			}
			if gap := hueGap(from, got); gap > 4 {
				t.Errorf("%s %s: the hue moves by %.1f degrees from %s to %s", v.name, c.id, gap, from, got)
			}
			to := extreme(bg)
			step := -1
			for k := 1; k <= 20; k++ {
				if mixAt(from, to, k) == got {
					step = k
					break
				}
			}
			switch {
			case step < 0:
				t.Errorf("%s %s: %s is not on the way from %s to %s", v.name, c.id, got, from, to)
			case contrastOf(mixAt(from, to, step-1), bg) >= c.floor:
				t.Errorf("%s %s: the step before %s already has contrast %.1f", v.name, c.id, got, c.floor)
			}
		}
		if raised == 0 {
			t.Errorf("%s: no colour is raised, the test checks nothing", v.name)
		}
	}
}
