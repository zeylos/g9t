package theme

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/highlight"
)

var allRows = []Row{RowPlain, RowAdded, RowRemoved, RowAddedStaged, RowRemovedStaged}

// Distances are the sums of the channel differences, so that the light themes, where the contrast ratio of a tint is near 1, are measured too.
const (
	minStagedFromBody = 12
	minStagedFromFull = 12
)

func TestStagedRowsAreBetweenBodyAndFullTint(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			body := th.Background(RowPlain, false, false).GetBackground()
			for _, p := range []struct {
				name         string
				staged, full Row
			}{{"added", RowAddedStaged, RowAdded}, {"removed", RowRemovedStaged, RowRemoved}} {
				staged, full := th.Background(p.staged, false, false).GetBackground(), th.Background(p.full, false, false).GetBackground()
				toBody, toFull, bodyToFull := distance(staged, body), distance(staged, full), distance(body, full)
				t.Logf("%s %s: staged %s, body %d away, full %d away", v.name, p.name, hexOf(staged), toBody, toFull)
				if toBody < minStagedFromBody || toFull < minStagedFromFull || toBody+toFull > bodyToFull+3 {
					t.Errorf("%s %s: the staged tint %s is %d from the body and %d from the full tint, want at least %d and %d, and between them", v.name, p.name, hexOf(staged), toBody, toFull, minStagedFromBody, minStagedFromFull)
				}
			}
		}
	})
}

func TestFullRowsKeepTheirColours(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			c := specs[name].dark
			if !v.dark {
				c = specs[name].light
			}
			th := rich(name, v.dark)
			if got := hexOf(th.Background(RowAdded, false, false).GetBackground()); got != c.diffAddedBg {
				t.Errorf("%s: added row %s, want %s", v.name, got, c.diffAddedBg)
			}
			if got := hexOf(th.Background(RowRemoved, false, false).GetBackground()); got != c.diffRemovedBg {
				t.Errorf("%s: removed row %s, want %s", v.name, got, c.diffRemovedBg)
			}
		}
	})
}

func TestStagedRowsIn256Colours(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := New(name, v.dark, colorprofile.ANSI256)
			view := viewFor(colorprofile.ANSI256)
			for _, row := range []Row{RowAddedStaged, RowRemovedStaged} {
				base := view(th.Background(row, false, false).GetBackground())
				idle := view(th.IdleBackground(row).GetBackground())
				cursor := view(th.Background(row, true, false).GetBackground())
				sel := view(th.Background(row, false, true).GetBackground())
				seen := map[string]string{}
				for _, s := range []namedColor{{"base", base}, {"idle", idle}, {"cursor", cursor}, {"selection", sel}, {"changed", view(th.changed[row].GetBackground())}} {
					if other, dup := seen[hexOf(s.c)]; dup {
						t.Errorf("%s row %d: %s and %s show one colour", v.name, row, other, s.name)
					}
					seen[hexOf(s.c)] = s.name
				}
				// Rule of the light 256 sets: a staged row has no tint, so it shows the plain row.
				for _, full := range []Row{RowPlain, RowAdded, RowRemoved} {
					same := hexOf(view(th.Background(full, false, false).GetBackground())) == hexOf(base)
					if same != (!v.dark && full == RowPlain) {
						t.Errorf("%s row %d: the staged row shows the colour of row %d: %v", v.name, row, full, same)
					}
				}
				lb, li, lc := luminanceOf(hexOf(base)), luminanceOf(hexOf(idle)), luminanceOf(hexOf(cursor))
				if v.dark && !(lb < li && li < lc) || !v.dark && !(lb > li && li > lc) {
					t.Errorf("%s row %d: the lightness must go base, idle, cursor: %.3f %.3f %.3f", v.name, row, lb, li, lc)
				}
			}
		}
	})
}

func TestStagedRowContrast(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, profile := range profiles {
			view := viewFor(profile)
			for _, v := range variants {
				th := New(name, v.dark, profile)
				var text, code, comment, gutter, changed lowest
				for _, row := range []Row{RowAddedStaged, RowRemovedStaged} {
					for _, rc := range rowCases() {
						if rc.row != row {
							continue
						}
						for c := highlight.Plain; c <= highlight.Error; c++ {
							st := rc.look(th, c, row)
							r := contrast(view(st.GetForeground()), view(st.GetBackground()))
							what := fmt.Sprintf("class %d on %s", c, rc.name)
							switch c {
							case highlight.Plain, highlight.Name:
								text.see(r, what)
							case highlight.Comment:
								comment.see(r, what)
							default:
								code.see(r, what)
							}
						}
					}
					for _, state := range gutterStates {
						for _, role := range gutterRoles {
							st := th.Gutter(role.role, row, state.cursor, state.sel, state.idle)
							gutter.see(contrast(view(st.GetForeground()), view(st.GetBackground())), fmt.Sprintf("gutter %s on %s row %d", role.name, state.name, row))
						}
					}
					for c := highlight.Plain; c <= highlight.Error; c++ {
						st := th.ChangedCode(c, row)
						floor := &code
						if c == highlight.Comment {
							floor = &comment
						}
						floor.see(contrast(view(st.GetForeground()), view(st.GetBackground())), fmt.Sprintf("class %d on changed row %d", c, row))
						changed.see(contrast(view(st.GetBackground()), view(th.Background(row, false, false).GetBackground())), fmt.Sprintf("changed row %d against its row", row))
					}
				}
				tag := fmt.Sprintf("%s %v staged", v.name, profile)
				text.check(t, tag, "plain", floorText)
				code.check(t, tag, "code", floorText)
				comment.check(t, tag, "comment", floorQuiet)
				gutter.check(t, tag, "gutter", floorQuiet)
				changed.check(t, tag, "changed part against its row", 1.25)
			}
		}
	})
}

// stagedWeakest names the sets where no share of the body keeps the changed part at minStrongRatio from the states of its row, so that it stays the full one.
var stagedWeakest = map[string]bool{}

const minWeakerDistance = 6

func TestStagedChangedPartIsWeakerThanFull(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			body := th.Background(RowPlain, false, false).GetBackground()
			for _, p := range []struct{ staged, full Row }{{RowAddedStaged, RowAdded}, {RowRemovedStaged, RowRemoved}} {
				changed, full := th.changed[p.staged].GetBackground(), th.changed[p.full].GetBackground()
				s, f := distance(changed, body), distance(full, body)
				others := []color.Color{th.Background(p.staged, false, false).GetBackground(), th.Background(p.staged, true, false).GetBackground(), th.IdleBackground(p.staged).GetBackground(), th.Background(p.staged, false, true).GetBackground()}
				canBeWeaker := false
				for step := 1; step <= stagedStrongSteps; step++ {
					weaker, ok := blend(hexOf(full), hexOf(body), float64(step)*stagedStrongStep), true
					for _, o := range others {
						ok = ok && contrastOf(weaker, hexOf(o)) >= minStrongRatio
					}
					canBeWeaker = canBeWeaker || ok
				}
				key := fmt.Sprintf("%s/%s/%d", name, v.name, p.staged)
				t.Logf("%s: changed part %s, %d from the body, full %s, %d; can be weaker: %v", key, hexOf(changed), s, hexOf(full), f, canBeWeaker)
				switch {
				case s > f:
					t.Errorf("%s: the staged changed part is stronger than the full one", key)
				case canBeWeaker && f-s < minWeakerDistance:
					t.Errorf("%s: the staged changed part is %d from the body, the full one %d, and a weaker value passes", key, s, f)
				case !canBeWeaker && hexOf(changed) != hexOf(full):
					t.Errorf("%s: no weaker value passes, so the changed part must be the full one", key)
				case !canBeWeaker && !stagedWeakest[key]:
					t.Errorf("%s: the changed part is the full one, but the set is not named in stagedWeakest", key)
				}
			}
		}
	})
}

const minStagedApart = 1.10

func TestStagedRowsApartFromPlainRowsIn256Colours(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := New(name, v.dark, colorprofile.ANSI256)
			view := viewFor(colorprofile.ANSI256)
			shown := func(row Row, cursor, sel bool) color.Color {
				return view(th.Background(row, cursor, sel).GetBackground())
			}
			plain := []namedColor{
				{"plain", shown(RowPlain, false, false)},
				{"plain idle", view(th.IdleBackground(RowPlain).GetBackground())},
				{"plain cursor", shown(RowPlain, true, false)},
				{"selection", shown(RowPlain, false, true)},
				{"added", shown(RowAdded, false, false)},
				{"added idle", view(th.IdleBackground(RowAdded).GetBackground())},
				{"added cursor", shown(RowAdded, true, false)},
				{"removed", shown(RowRemoved, false, false)},
				{"removed idle", view(th.IdleBackground(RowRemoved).GetBackground())},
				{"removed cursor", shown(RowRemoved, true, false)},
				{"added changed", view(th.changed[RowAdded].GetBackground())},
				{"removed changed", view(th.changed[RowRemoved].GetBackground())},
			}
			staged := []namedColor{
				{"staged", shown(RowAddedStaged, false, false)},
				{"staged idle", view(th.IdleBackground(RowAddedStaged).GetBackground())},
				{"staged cursor", shown(RowAddedStaged, true, false)},
				{"staged changed", view(th.changed[RowAddedStaged].GetBackground())},
			}
			for _, s := range staged {
				line := fmt.Sprintf("%s %-14s %s:", v.name, s.name, hexOf(s.c))
				for _, p := range plain {
					line += fmt.Sprintf(" %s=%.3f", p.name, contrast(s.c, p.c))
				}
				t.Log(line)
			}
			if !v.dark {
				// Rule of the light 256 sets: a staged state is exactly the plain state.
				for i, p := range plain[:3] {
					if hexOf(staged[i].c) != hexOf(p.c) {
						t.Errorf("%s: %s %s must equal %s %s", v.name, staged[i].name, hexOf(staged[i].c), p.name, hexOf(p.c))
					}
				}
				for _, p := range plain[:4] {
					if r := contrast(staged[3].c, p.c); r < minChangedRatio {
						t.Errorf("%s: staged changed %s is at ratio %.3f from %s, want at least %.2f", v.name, hexOf(staged[3].c), r, p.name, minChangedRatio)
					}
				}
				continue
			}
			for _, s := range staged[:3] {
				for _, p := range plain[:4] {
					if r := contrast(s.c, p.c); r < minStagedApart {
						t.Errorf("%s: %s %s is at ratio %.3f from %s %s, want at least %.2f", v.name, s.name, hexOf(s.c), r, p.name, hexOf(p.c), minStagedApart)
					}
				}
			}
			if hexOf(staged[1].c) == hexOf(staged[0].c) || hexOf(staged[2].c) == hexOf(staged[1].c) {
				t.Errorf("%s: the staged idle row must differ from the staged row, and the staged cursor row from the idle row", v.name)
			}
		}
	})
}
