package theme

import (
	"fmt"
	"image/color"
	"sync"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/highlight"
)

func profileView(profile colorprofile.Profile) func(color.Color) color.Color {
	if profile == colorprofile.ANSI256 {
		return func(c color.Color) color.Color { return colorprofile.ANSI256.Convert(c) }
	}
	return func(c color.Color) color.Color { return c }
}

// TestRowStateContrastFloors logs the shown colours and contrasts of the row states and checks the floors.
func TestRowStateContrastFloors(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		for _, dark := range []bool{true, false} {
			th := New("github", dark, profile)
			view := profileView(profile)
			name := fmt.Sprintf("%v dark=%v", profile, dark)
			type state struct {
				label             string
				cursor, sel, idle bool
			}
			states := []state{{"normal", false, false, false}, {"cursor", true, false, false}, {"idle", true, false, true}, {"selected", false, true, false}, {"cursor+selected", true, true, false}, {"idle+selected", true, true, true}}
			for _, row := range []Row{RowPlain, RowAdded, RowRemoved} {
				base := view(th.Background(row, false, false).GetBackground())
				for _, s := range states {
					var bg lipgloss.Style
					var code func(highlight.Class) lipgloss.Style
					if s.idle {
						bg = th.IdleBackground(row)
						code = func(c highlight.Class) lipgloss.Style { return th.IdleCode(c, row) }
					} else {
						bg = th.Background(row, s.cursor, s.sel)
						code = func(c highlight.Class) lipgloss.Style { return th.Code(c, row, s.cursor, s.sel) }
					}
					b := view(bg.GetBackground())
					line := fmt.Sprintf("%s row %d %-15s bg %s (vs base %.2f)", name, row, s.label, hexOf(b), contrast(b, base))
					for _, c := range []struct {
						n     string
						cl    highlight.Class
						floor float64
					}{{"text", highlight.Plain, 4.5}, {"comment", highlight.Comment, 3}, {"keyword", highlight.Keyword, 4.5}, {"string", highlight.String, 4.5}, {"type", highlight.Type, 4.5}} {
						st := code(c.cl)
						r := contrast(view(st.GetForeground()), view(st.GetBackground()))
						line += fmt.Sprintf(" %s %.2f", c.n, r)
						if r < c.floor-0.005 {
							t.Errorf("%s row %d %s: %s contrast %.2f under %.1f", name, row, s.label, c.n, r, c.floor)
						}
					}
					for _, g := range []struct {
						n     string
						role  GutterRole
						floor float64
					}{{"num", GutterNumber, 3}, {"sign", GutterSign, 3}, {"range", GutterRange, 3}, {"noeol", GutterNoEOL, 3}, {"marker", GutterMarker, 4.5}} {
						st := th.Gutter(g.role, row, s.cursor, s.sel, s.idle)
						if hexOf(view(st.GetBackground())) != hexOf(b) {
							t.Errorf("%s row %d %s: gutter %s background %s differs from the row %s", name, row, s.label, g.n, hexOf(view(st.GetBackground())), hexOf(b))
						}
						r := contrast(view(st.GetForeground()), view(st.GetBackground()))
						line += fmt.Sprintf(" %s %.2f", g.n, r)
						if r < g.floor-0.005 {
							t.Errorf("%s row %d %s: gutter %s contrast %.2f under %.1f", name, row, s.label, g.n, r, g.floor)
						}
					}
					t.Log(line)
				}
			}
			sel := view(th.Selection.GetBackground())
			cur := view(th.Cursor.GetBackground())
			idle := view(th.IdleBackground(RowPlain).GetBackground())
			m := view(th.Match.GetBackground())
			mh := view(th.MatchCurrent.GetBackground())
			t.Logf("%s selection %s cursor %s idle %s match %s here %s: sel/cur %.2f sel/idle %.2f cur/idle %.2f match/here %.2f", name, hexOf(sel), hexOf(cur), hexOf(idle), hexOf(m), hexOf(mh), contrast(sel, cur), contrast(sel, idle), contrast(cur, idle), contrast(m, mh))
		}
	}
}

// TestCursorAndIdleRowsVisibleIn256Colours checks that the cursor and idle rows differ from the row in 256 colours, where fixed indexes decide.
func TestCursorAndIdleRowsVisibleIn256Colours(t *testing.T) {
	view := profileView(colorprofile.ANSI256)
	for _, dark := range []bool{true, false} {
		th := New("github", dark, colorprofile.ANSI256)
		for _, row := range []Row{RowPlain, RowAdded, RowRemoved} {
			base := view(th.Background(row, false, false).GetBackground())
			cur := contrast(view(th.Background(row, true, false).GetBackground()), base)
			idle := contrast(view(th.IdleBackground(row).GetBackground()), base)
			t.Logf("256 dark=%v row %d: cursor %.3f idle %.3f", dark, row, cur, idle)
			if cur < 1.10 || idle < 1.03 {
				t.Errorf("256 dark=%v row %d: cursor %.3f idle %.3f: a state is hard to see", dark, row, cur, idle)
			}
		}
	}
}

// TestFitPicksBetterExtremeOnMidTone checks that a mid-tone background gets the better extreme.
func TestFitPicksBetterExtremeOnMidTone(t *testing.T) {
	th := Default(true)
	for _, c := range []struct{ fg, bg string }{{"#777777", "#767676"}, {"#808080", "#7a7a7a"}, {"#ff0000", "#888888"}, {"#000000", "#595959"}, {"#ffffff", "#949494"}} {
		got := th.fit(lipgloss.Color(c.fg), lipgloss.Color(c.bg), 4.5)
		r := contrastOf(hexOf(got), c.bg)
		ideal := max(contrastOf("#000000", c.bg), contrastOf("#ffffff", c.bg))
		t.Logf("fit %s on %s -> %s %.2f (best extreme %.2f)", c.fg, c.bg, hexOf(got), r, ideal)
		if r < 4.5 && r < ideal-0.01 {
			t.Errorf("fit %s on %s gives %.2f, but an extreme gives %.2f", c.fg, c.bg, r, ideal)
		}
	}
}

// TestFitCacheKeepsKeysUnderConcurrency runs fit from many goroutines and then checks that every key stays in the cache.
func TestFitCacheKeepsKeysUnderConcurrency(t *testing.T) {
	th := Default(true)
	var wg sync.WaitGroup
	const workers, keys = 16, 200
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < keys; i++ {
				fg := lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", i, (i*7+w)%256, 40))
				_ = th.fit(fg, lipgloss.Color("#0d1117"), 4.5)
				_ = th.Gutter(GutterRole(i%5), Row(i%3), i%2 == 0, i%3 == 0, i%4 == 0)
			}
		}(w)
	}
	wg.Wait()
	for w := 0; w < workers; w++ {
		for i := 0; i < keys; i++ {
			fg := lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", i, (i*7+w)%256, 40))
			if _, ok := th.shades.get(shadeKey{rgb8(fg), rgb8(lipgloss.Color("#0d1117")), 4.5}); !ok {
				t.Fatalf("the cache lost the key of worker %d item %d", w, i)
			}
		}
	}
	t.Logf("cache size %d", th.shades.size())
}

// TestRowStyleKeepsOwnBackground checks that a style with its own background is unchanged.
func TestRowStyleKeepsOwnBackground(t *testing.T) {
	th := Default(false)
	m := th.Match
	got := th.RowStyle(m, true, true)
	if hexOf(got.GetForeground()) != hexOf(m.GetForeground()) || hexOf(got.GetBackground()) != hexOf(m.GetBackground()) {
		t.Errorf("RowStyle changed a style with its own background: %s on %s -> %s on %s", hexOf(m.GetForeground()), hexOf(m.GetBackground()), hexOf(got.GetForeground()), hexOf(got.GetBackground()))
	}
}

func BenchmarkFitCacheMiss(b *testing.B) {
	for i := 0; i < b.N; i++ {
		th := Default(true)
		for j := 0; j < 64; j++ {
			_ = th.fit(lipgloss.Color(fmt.Sprintf("#%02x4040", j*3)), lipgloss.Color("#0d1117"), 4.5)
		}
	}
}
