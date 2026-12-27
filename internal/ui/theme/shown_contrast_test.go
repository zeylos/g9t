package theme

import (
	"image/color"
	"strings"
	"sync"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/highlight"
)

type shownPair struct {
	name   string
	fg, bg color.Color
	floor  float64
}

func shownPairs(th *Theme) []shownPair {
	var out []shownPair
	rows := map[string]lipgloss.Style{}
	for _, r := range []struct {
		n string
		r Row
	}{{"plain", RowPlain}, {"added", RowAdded}, {"removed", RowRemoved}, {"staged added", RowAddedStaged}, {"staged removed", RowRemovedStaged}} {
		rows["normal "+r.n] = th.Background(r.r, false, false)
		rows["cursor "+r.n] = th.Background(r.r, true, false)
		rows["selected "+r.n] = th.Background(r.r, false, true)
		rows["idle "+r.n] = th.IdleBackground(r.r)
	}
	for rn, bg := range rows {
		b := bg.GetBackground()
		row, cursor, sel, idle := namedRowState(rn)
		for _, g := range gutterRoles {
			if g.role == GutterMarker || g.role == GutterSign && row == RowPlain {
				continue
			}
			st := th.Gutter(g.role, row, cursor, sel, idle)
			out = append(out, shownPair{"gutter " + g.name + " on " + rn, st.GetForeground(), st.GetBackground(), minQuiet})
		}
		out = append(out, shownPair{"marker (Pane on row) on " + rn, th.Gutter(GutterMarker, row, cursor, sel, idle).GetForeground(), b, minText})
	}
	for _, s := range []struct {
		n string
		s Surface
	}{{"body", SurfaceBody}, {"panel", SurfacePanel}, {"dialog", SurfaceDialog}} {
		b := th.Fill(s.s).GetBackground()
		out = append(out, shownPair{"textMuted raw on " + s.n, th.TableDim.GetForeground(), b, minText})
		out = append(out, shownPair{"match fg/bg (on " + s.n + ")", th.On(s.s, th.Match).GetForeground(), th.On(s.s, th.Match).GetBackground(), minText})
		out = append(out, shownPair{"match bg vs surface " + s.n, th.Match.GetBackground(), b, 1.5})
	}
	out = append(out, shownPair{"current match fg/bg", th.MatchCurrent.GetForeground(), th.MatchCurrent.GetBackground(), minText})
	out = append(out, shownPair{"current match bg vs body", th.MatchCurrent.GetBackground(), th.Fill(SurfaceBody).GetBackground(), 1.5})
	return out
}

func namedRowState(name string) (row Row, cursor, sel, idle bool) {
	switch {
	case strings.HasSuffix(name, "staged added"):
		row = RowAddedStaged
	case strings.HasSuffix(name, "staged removed"):
		row = RowRemovedStaged
	case strings.HasSuffix(name, "added"):
		row = RowAdded
	case strings.HasSuffix(name, "removed"):
		row = RowRemoved
	}
	switch {
	case strings.HasPrefix(name, "cursor"):
		cursor = true
	case strings.HasPrefix(name, "selected"):
		sel = true
	case strings.HasPrefix(name, "idle"):
		cursor, idle = true, true
	}
	return
}

func terminalColour(th *Theme, c color.Color) string {
	if th.snap {
		return hexOf(colorprofile.ANSI256.Convert(c))
	}
	return hexOf(c)
}

// TestGutterAndChromeContrastAsShown lists every gutter and chrome pair under its floor, as the terminal shows it.
func TestGutterAndChromeContrastAsShown(t *testing.T) {
	for _, prof := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		for _, dark := range []bool{true, false} {
			th := New("github", dark, prof)
			for _, p := range shownPairs(th) {
				fg, bg := terminalColour(th, p.fg), terminalColour(th, p.bg)
				r := contrastOf(fg, bg)
				if r < p.floor {
					t.Errorf("%s dark=%v: %s: %s on %s = %.2f < %.1f", prof, dark, p.name, fg, bg, r, p.floor)
				}
			}
		}
	}
}

// TestCursorRowContrastByProfile prints the contrast of the cursor and idle rows against the body, in each profile.
func TestCursorRowContrastByProfile(t *testing.T) {
	for _, prof := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		for _, dark := range []bool{true, false} {
			th := New("github", dark, prof)
			body := terminalColour(th, th.Fill(SurfaceBody).GetBackground())
			for _, r := range allRows {
				base := terminalColour(th, th.Background(r, false, false).GetBackground())
				cur := terminalColour(th, th.Background(r, true, false).GetBackground())
				idle := terminalColour(th, th.IdleBackground(r).GetBackground())
				sel := terminalColour(th, th.Background(r, false, true).GetBackground())
				t.Logf("%s dark=%v row=%d body=%s base=%s cursor=%s (%.3f) idle=%s (%.3f) sel=%s (%.3f)",
					prof, dark, r, body, base, cur, contrastOf(cur, base), idle, contrastOf(idle, base), sel, contrastOf(sel, base))
				if cur == base || idle == base || idle == cur {
					t.Errorf("%s dark=%v row=%d: the terminal shows two row states with one colour", prof, dark, r)
				}
			}
		}
	}
}

// TestOnKeepsOwnBackground checks that On does not raise the foreground of a style that has its own background.
func TestOnKeepsOwnBackground(t *testing.T) {
	th := Default(true)
	st := lipgloss.NewStyle().Foreground(lipgloss.Color("#101010")).Background(lipgloss.Color("#202020"))
	got := th.Panel(st)
	if hexOf(got.GetForeground()) != "#101010" {
		t.Errorf("On changed the foreground of a style with its own background: %s", hexOf(got.GetForeground()))
	}
}

// TestShadeCacheSharedAcrossGoroutines checks that the cache is safe under parallel use and that it does not grow per call.
func TestShadeCacheSharedAcrossGoroutines(t *testing.T) {
	th := Default(true)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := highlight.Plain; c <= highlight.Error; c++ {
				_ = th.Code(c, RowAdded, true, false)
			}
		}()
	}
	wg.Wait()
	n := th.shades.size()
	for i := 0; i < 100; i++ {
		_ = th.Code(highlight.Keyword, RowAdded, true, false)
	}
	if th.shades.size() != n {
		t.Errorf("the cache grows on repeated calls: %d -> %d", n, th.shades.size())
	}
	cp := *th
	if cp.shades != th.shades {
		t.Error("unexpected")
	}
	t.Logf("cache entries after all classes: %d", n)
}

// TestOnlyCommentIsItalic checks that only the comment is italic.
func TestOnlyCommentIsItalic(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := Default(dark)
		if !th.Syntax[highlight.Comment].GetItalic() {
			t.Errorf("dark=%v: the comment is not italic", dark)
		}
		if th.Syntax[highlight.Keyword].GetItalic() {
			t.Errorf("dark=%v: the keyword is italic", dark)
		}
	}
}

// TestDialogNoColourForeground checks that a style with NoColor foreground on purpose gets the text colour from On.
func TestDialogNoColourForeground(t *testing.T) {
	th := Default(false)
	got := th.Dialog(lipgloss.NewStyle().Bold(true))
	if hexOf(got.GetForeground()) != githubLight.text {
		t.Errorf("want the text colour, got %s", hexOf(got.GetForeground()))
	}
}
