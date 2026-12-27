package theme

import (
	"fmt"
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/highlight"
)

// The changed part keeps a contrast ratio of 1.25 with the normal, cursor, selection and idle backgrounds of its row kind.
const minChangedRatio = 1.25

var changedRows = []struct {
	name string
	row  Row
}{{"added", RowAdded}, {"removed", RowRemoved}, {"staged added", RowAddedStaged}, {"staged removed", RowRemovedStaged}}

var profiles = []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256}

func viewFor(profile colorprofile.Profile) func(color.Color) color.Color {
	if profile == colorprofile.ANSI256 {
		return func(c color.Color) color.Color { return colorprofile.ANSI256.Convert(c) }
	}
	return func(c color.Color) color.Color { return c }
}

func TestChangedCodeContrast(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, profile := range profiles {
			view := viewFor(profile)
			for _, v := range variants {
				th := New(name, v.dark, profile)
				var text, code, comment lowest
				for _, r := range changedRows {
					for c := highlight.Plain; c <= highlight.Error; c++ {
						st := th.ChangedCode(c, r.row)
						ratio := contrast(view(st.GetForeground()), view(st.GetBackground()))
						what := fmt.Sprintf("class %d on changed %s", c, r.name)
						switch c {
						case highlight.Plain, highlight.Name:
							text.see(ratio, what)
						case highlight.Comment:
							comment.see(ratio, what)
						default:
							code.see(ratio, what)
						}
					}
				}
				tag := fmt.Sprintf("%s %v", v.name, profile)
				text.check(t, tag, "changed plain", floorText)
				code.check(t, tag, "changed code", floorText)
				comment.check(t, tag, "changed comment", floorQuiet)
			}
		}
	})
}

func TestChangedBackgroundStandsApart(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, profile := range profiles {
			view := viewFor(profile)
			for _, v := range variants {
				th := New(name, v.dark, profile)
				for _, r := range changedRows {
					strong := th.ChangedCode(highlight.Plain, r.row).GetBackground()
					others := []namedColor{
						{"normal", th.Background(r.row, false, false).GetBackground()},
						{"cursor", th.Background(r.row, true, false).GetBackground()},
						{"selection", th.Background(r.row, false, true).GetBackground()},
						{"idle", th.IdleBackground(r.row).GetBackground()},
					}
					for _, o := range others {
						if ratio := contrast(view(strong), view(o.c)); ratio < minChangedRatio {
							t.Errorf("%s %v %s: the changed background has contrast %.2f with %s, want at least %.2f", v.name, profile, r.name, ratio, o.name, minChangedRatio)
						}
						if profile == colorprofile.ANSI256 && view(strong) == view(o.c) {
							t.Errorf("%s %s: the changed background and %s have the same index", v.name, r.name, o.name)
						}
					}
				}
			}
		}
	})
}

func TestChangedCodeOnPlainRow(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			for c := highlight.Plain; c <= highlight.Error; c++ {
				if got, want := th.ChangedCode(c, RowPlain).Render("x"), th.Code(c, RowPlain, false, false).Render("x"); got != want {
					t.Errorf("%s class %d: a plain row gives %q, want %q", v.name, c, got, want)
				}
			}
		}
	})
}

func TestHasChanged(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			if !New(name, true, profile).HasChanged() {
				t.Errorf("profile %v: the painted theme must have a changed part", profile)
			}
		}
		for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII, colorprofile.NoTTY} {
			for _, dark := range []bool{true, false} {
				th := New(name, dark, profile)
				if th.HasChanged() {
					t.Errorf("profile %v: the unpainted theme must have no changed part", profile)
				}
				for _, row := range allRows {
					for c := highlight.Plain; c <= highlight.Error; c++ {
						var got, want lipgloss.Style = th.ChangedCode(c, row), th.Code(c, row, false, false)
						if got.Render("x") != want.Render("x") {
							t.Errorf("profile %v row %d class %d: the unpainted changed style must equal the code style", profile, row, c)
						}
					}
				}
			}
		}
	})
}
