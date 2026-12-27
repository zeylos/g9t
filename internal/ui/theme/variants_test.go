package theme

import (
	"fmt"
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/highlight"
)

func hueGroup(c color.Color) int {
	switch v := c.(type) {
	case ansi.BasicColor:
		return int(v) % 8
	case ansi.IndexedColor:
		if v < 16 {
			return int(v) % 8
		}
	}
	return -1
}

func TestVariant16(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII, colorprofile.NoTTY} {
		for _, dark := range []bool{true, false} {
			th := New("github", dark, profile)
			name := fmt.Sprintf("%v dark=%v", profile, dark)
			for st := range th.rows {
				for row := range th.rows[st] {
					s := th.rows[st][row]
					if _, none := s.GetBackground().(lipgloss.NoColor); !none {
						t.Errorf("%s: row state %d/%d sets a background", name, st, row)
					}
					fg := hueGroup(s.GetForeground())
					if ((row == int(RowAdded) || row == int(RowAddedStaged)) && fg != int(lipgloss.Green)) || ((row == int(RowRemoved) || row == int(RowRemovedStaged)) && fg != int(lipgloss.Red)) {
						t.Errorf("%s: row state %d/%d has the wrong foreground", name, st, row)
					}
				}
			}
			cursor, sel, idle := th.Cursor, th.Selection, th.IdleBackground(RowPlain)
			if !cursor.GetReverse() || sel.GetReverse() || idle.GetReverse() || !sel.GetUnderline() || cursor.GetUnderline() || !idle.GetBold() || idle.GetUnderline() {
				t.Errorf("%s: cursor, selection and idle rows must differ by attributes", name)
			}
			if !th.Match.GetUnderline() || !th.MatchCurrent.GetUnderline() || th.Match.GetReverse() || th.Match.GetItalic() || th.Cursor.GetItalic() {
				t.Errorf("%s: matches must show by underline", name)
			}
			if !th.MatchCurrent.GetItalic() || th.Cursor.GetItalic() {
				t.Errorf("%s: the current match must be italic and the cursor row must not", name)
			}
			if th.MatchCurrent.Inherit(th.Code(highlight.Plain, RowPlain, true, false)).GetReverse() {
				t.Errorf("%s: the current match must not be reversed on the cursor row", name)
			}
			if _, none := th.MatchCurrent.GetForeground().(lipgloss.NoColor); none || hueGroup(th.MatchCurrent.GetForeground()) < 0 {
				t.Errorf("%s: the current match must have a palette colour", name)
			}
			if hueGroup(th.TablePushed.GetForeground()) != int(lipgloss.Green) || th.TablePushed.GetBold() || hueGroup(th.TableID.GetForeground()) == int(lipgloss.Green) {
				t.Errorf("%s: the pushed hash must be green, not bold, and differ from the hash style", name)
			}
			styles := []lipgloss.Style{th.SignAdded, th.SignRemoved, th.LineNumber, th.TableName, th.TableDim, th.TablePushed, th.GapLine, th.StatusDeleted, th.TreeDir}
			for c := highlight.Plain; c <= highlight.Error; c++ {
				styles = append(styles, th.Syntax[c])
			}
			for _, s := range styles {
				if _, none := s.GetBackground().(lipgloss.NoColor); !none {
					t.Errorf("%s: a text style sets a background", name)
				}
			}
			for c := highlight.Plain; c <= highlight.Error; c++ {
				for row := RowPlain; row <= RowRemovedStaged; row++ {
					for _, sx := range []bool{false, true} {
						st := th.Code(c, row, sx, false)
						fg, bg := hueGroup(st.GetForeground()), hueGroup(st.GetBackground())
						if fg >= 0 && fg == bg {
							t.Errorf("%s: class %d puts a foreground on a background of the same hue", name, c)
						}
					}
				}
			}
		}
	}
}

func TestProfileChoosesVariant(t *testing.T) {
	tc := New("github", true, colorprofile.TrueColor)
	if _, ok := tc.AddedLine.GetBackground().(color.RGBA); !ok || !tc.Painted() {
		t.Errorf("true colour theme must be painted with 24-bit backgrounds: %T", tc.AddedLine.GetBackground())
	}
	if th := New("github", true, colorprofile.Unknown); rgba(th.AddedLine.GetBackground()) != rgba(tc.AddedLine.GetBackground()) || !th.Painted() {
		t.Error("an unknown profile must give the painted 24-bit theme")
	}
	if th := New("github", true, colorprofile.ANSI256); !th.Painted() || rgba(th.Fill(SurfaceBody).GetBackground()) != rgba(tc.Fill(SurfaceBody).GetBackground()) {
		t.Error("a 256-colour profile must give the painted theme with the 24-bit body background")
	}
	for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII, colorprofile.NoTTY} {
		th := New("github", true, profile)
		if !isNone(th.AddedLine.GetBackground()) || th.Painted() {
			t.Errorf("profile %v must give the unpainted theme", profile)
		}
	}
}

func TestMatchHasAttributeInEveryVariant(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
		for _, dark := range []bool{true, false} {
			th := New("github", dark, profile)
			if !th.Match.GetUnderline() || !th.MatchCurrent.GetUnderline() || !th.MatchCurrent.GetBold() {
				t.Errorf("%v dark=%v: matches need underline, the current match bold", profile, dark)
			}
			for row := RowPlain; row <= RowRemovedStaged; row++ {
				for _, cursor := range []bool{false, true} {
					base := th.Code(highlight.Plain, row, cursor, false)
					match, current := th.Match.Inherit(base), th.MatchCurrent.Inherit(base)
					if look(match) == look(current) {
						t.Errorf("%v dark=%v row=%d cursor=%t: the current match looks like a match", profile, dark, row, cursor)
					}
					if cursor && look(base) == look(current) {
						t.Errorf("%v dark=%v row=%d: the current match looks like the cursor row", profile, dark, row)
					}
				}
			}
		}
	}
}

func look(s lipgloss.Style) string {
	return fmt.Sprint(s.GetBold(), s.GetItalic(), s.GetUnderline(), s.GetReverse(), s.GetFaint(), rgba(s.GetForeground()), rgba(s.GetBackground()))
}
