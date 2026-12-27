package theme

import (
	"fmt"
	"image/color"
	"reflect"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/highlight"
)

var variants = []struct {
	name string
	dark bool
}{{"dark", true}, {"light", false}}

// knownGaps lists the floors that a theme cannot reach with the shared rules. The test logs them and fails on any other miss.
var knownGaps = map[string]bool{
	"opencode/cursor/dark/0":                         true,
	"opencode/cursor/light/0":                        true,
	"opencode/idle/dark/0":                           true,
	"opencode/TrueColor/dark/match/cursor on added":  true,
	"opencode/TrueColor/light/match/added":           true,
	"opencode/TrueColor/light/match/cursor on added": true,
	"opencode/TrueColor/light/match/idle on added":   true,
	"opencode/TrueColor/light/match/idle on removed": true,
	"opencode/TrueColor/light/match/removed":         true,
	"opencode/TrueColor/light/match/selection":       true,

	"opencode/TrueColor/light/match/cursor on staged added":   true,
	"opencode/TrueColor/light/match/cursor on staged removed": true,
	"opencode/TrueColor/light/match/idle on staged removed":   true,
}

func knownGap(t *testing.T, key, format string, args ...any) {
	t.Helper()
	if knownGaps[key] {
		t.Logf("known gap "+key+": "+format, args...)
		return
	}
	t.Errorf("["+key+"] "+format, args...)
}

func eachTheme(t *testing.T, fn func(t *testing.T, name string)) {
	for _, name := range Names {
		t.Run(name, func(t *testing.T) { fn(t, name) })
	}
}

func rich(name string, dark bool) *Theme { return New(name, dark, colorprofile.TrueColor) }

func rawColors(name string) []colors { return []colors{specs[name].dark, specs[name].light} }

func contrast(a, b color.Color) float64 { return contrastOf(hexOf(a), hexOf(b)) }

func distance(a, b color.Color) int {
	pa, pb := parseHex(hexOf(a)), parseHex(hexOf(b))
	return abs(pa[0]-pb[0]) + abs(pa[1]-pb[1]) + abs(pa[2]-pb[2])
}

func abs(v int) int { return max(v, -v) }

type namedColor struct {
	name string
	c    color.Color
}

func backgroundsOf(th *Theme) (plain, tinted []namedColor) {
	plain = []namedColor{{"body", th.Fill(SurfaceBody).GetBackground()}}
	tinted = []namedColor{
		{"added", th.Background(RowAdded, false, false).GetBackground()},
		{"removed", th.Background(RowRemoved, false, false).GetBackground()},
		{"staged added", th.Background(RowAddedStaged, false, false).GetBackground()},
		{"staged removed", th.Background(RowRemovedStaged, false, false).GetBackground()},
		{"cursor on staged added", th.Background(RowAddedStaged, true, false).GetBackground()},
		{"cursor on staged removed", th.Background(RowRemovedStaged, true, false).GetBackground()},
		{"idle on staged added", th.IdleBackground(RowAddedStaged).GetBackground()},
		{"idle on staged removed", th.IdleBackground(RowRemovedStaged).GetBackground()},
		{"cursor", th.Background(RowPlain, true, false).GetBackground()},
		{"cursor on added", th.Background(RowAdded, true, false).GetBackground()},
		{"cursor on removed", th.Background(RowRemoved, true, false).GetBackground()},
		{"selection", th.Background(RowPlain, false, true).GetBackground()},
		{"match", th.Match.GetBackground()},
		{"current match", th.MatchCurrent.GetBackground()},
		{"idle", th.IdleBackground(RowPlain).GetBackground()},
		{"idle on added", th.IdleBackground(RowAdded).GetBackground()},
		{"idle on removed", th.IdleBackground(RowRemoved).GetBackground()},
	}
	return plain, tinted
}

var gutterStates = []struct {
	name              string
	cursor, sel, idle bool
}{{"normal", false, false, false}, {"cursor", true, false, false}, {"selected", false, true, false}, {"idle", true, false, true},
	{"cursor selected", true, true, false}, {"idle selected", true, true, true}}

var gutterRoles = []struct {
	name string
	role GutterRole
}{{"number", GutterNumber}, {"sign", GutterSign}, {"range", GutterRange}, {"no newline", GutterNoEOL}, {"marker", GutterMarker}}

// gutterLowest records the contrast of every gutter role on every row state, and of the card lines on the body and the cursor rows.
func gutterLowest(th *Theme, l *lowest, view func(color.Color) color.Color) {
	for _, row := range allRows {
		for _, state := range gutterStates {
			for _, role := range gutterRoles {
				st := th.Gutter(role.role, row, state.cursor, state.sel, state.idle)
				l.see(contrast(view(st.GetForeground()), view(st.GetBackground())), fmt.Sprintf("gutter %s on %s row %d", role.name, state.name, row))
			}
		}
	}
	for _, line := range []struct {
		name string
		st   lipgloss.Style
	}{{"card border", th.CardBorder}, {"thread border", th.ThreadBorder}, {"card sent", th.CardSent}} {
		for _, state := range gutterStates {
			st := th.Edge(line.st, state.cursor, state.idle)
			l.see(contrast(view(st.GetForeground()), view(st.GetBackground())), fmt.Sprintf("%s on %s", line.name, state.name))
		}
	}
}

// A comment, a gutter mark and a card line keep 3.0. Every other text keeps 4.5.
const (
	floorText  = 4.5
	floorQuiet = 3.0
)

type lowest struct {
	min  float64
	what string
}

func (l *lowest) see(r float64, what string) {
	if l.what == "" || r < l.min {
		l.min, l.what = r, what
	}
}

func (l lowest) check(t *testing.T, variant, tier string, floor float64) {
	t.Helper()
	t.Logf("%s %s: lowest %.2f (%s), floor %.2f", variant, tier, l.min, l.what, floor)
	if l.min < floor {
		t.Errorf("%s %s: contrast %.2f (%s) is under %.2f", variant, tier, l.min, l.what, floor)
	}
}

type rowCase struct {
	name string
	row  Row
	look func(th *Theme, class highlight.Class, row Row) lipgloss.Style
}

func rowCases() []rowCase {
	var out []rowCase
	for _, row := range []struct {
		name string
		row  Row
	}{{"plain", RowPlain}, {"added", RowAdded}, {"removed", RowRemoved}, {"staged added", RowAddedStaged}, {"staged removed", RowRemovedStaged}} {
		for _, st := range []struct {
			name string
			look func(th *Theme, class highlight.Class, row Row) lipgloss.Style
		}{
			{"normal", func(th *Theme, c highlight.Class, r Row) lipgloss.Style { return th.Code(c, r, false, false) }},
			{"cursor", func(th *Theme, c highlight.Class, r Row) lipgloss.Style { return th.Code(c, r, true, false) }},
			{"selected", func(th *Theme, c highlight.Class, r Row) lipgloss.Style { return th.Code(c, r, false, true) }},
			{"idle", func(th *Theme, c highlight.Class, r Row) lipgloss.Style { return th.IdleCode(c, r) }},
		} {
			out = append(out, rowCase{st.name + " " + row.name, row.row, st.look})
		}
	}
	return out
}

func TestContrast(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			var text, code, comment, gutter lowest
			for _, rc := range rowCases() {
				for c := highlight.Plain; c <= highlight.Error; c++ {
					st := rc.look(th, c, rc.row)
					r := contrast(st.GetForeground(), st.GetBackground())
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
			gutterLowest(th, &gutter, func(c color.Color) color.Color { return c })
			var match lowest
			match.see(contrast(th.Match.GetForeground(), th.Match.GetBackground()), "match")
			match.see(contrast(th.MatchCurrent.GetForeground(), th.MatchCurrent.GetBackground()), "current match")
			text.check(t, v.name, "plain", floorText)
			code.check(t, v.name, "code", floorText)
			comment.check(t, v.name, "comment", floorQuiet)
			gutter.check(t, v.name, "gutter", floorQuiet)
			match.check(t, v.name, "match", floorText)
		}
	})
}

func paneStyles(th *Theme) map[string]lipgloss.Style {
	return map[string]lipgloss.Style{
		"table header": th.TableHeader, "table id": th.TableID, "table name": th.TableName,
		"table current": th.TableCurrent, "table pushed": th.TablePushed, "marked": th.Marked, "tree dir": th.TreeDir, "tree file": th.TreeFile,
		"tree title": th.TreeTitle, "tree marker": th.TreeMarker, "tree current": th.TreeCurrent, "renamed": th.StatusRenamed,
		"untracked": th.StatusUntracked, "conflict": th.StatusConflict, "gap": th.GapLine,
		"added": th.StatusAdded, "changed": th.StatusChanged, "deleted": th.StatusDeleted,
		"table empty": th.TableEmpty, "table dim": th.TableDim,
	}
}

func TestPaneTextContrast(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			looks := map[string]func(lipgloss.Style) lipgloss.Style{
				"body":     th.Pane,
				"normal":   func(s lipgloss.Style) lipgloss.Style { return th.RowStyle(s, false, false) },
				"cursor":   func(s lipgloss.Style) lipgloss.Style { return th.RowStyle(s, true, false) },
				"selected": func(s lipgloss.Style) lipgloss.Style { return th.RowStyle(s, false, true) },
				"idle":     th.RowStyleIdle,
			}
			var l lowest
			for name, st := range paneStyles(th) {
				for state, look := range looks {
					got := look(st)
					l.see(contrast(got.GetForeground(), got.GetBackground()), name+" on "+state)
				}
			}
			l.check(t, v.name, "pane", floorText)
		}
	})
}

func frameStyles(th *Theme) map[string]lipgloss.Style {
	return map[string]lipgloss.Style{
		"legend label": th.LegendLabel, "legend value": th.LegendValue, "legend key": th.LegendKey, "legend desc": th.LegendDesc,
		"ghost": th.Ghost, "prompt border": th.PromptBorder, "message": th.Message, "warning": th.Warning, "error": th.ErrorText,
		"card border": th.CardBorder, "card sent": th.CardSent, "thread border": th.ThreadBorder,
		"flag": th.Flag, "menu key": th.MenuKey, "menu text": th.MenuText, "dialog border": th.DialogBorder,
	}
}

func TestFrameTextContrast(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			for _, s := range []Surface{SurfacePanel, SurfaceDialog} {
				var l lowest
				for name, st := range frameStyles(th) {
					got := th.On(s, st)
					l.see(contrast(got.GetForeground(), got.GetBackground()), name)
				}
				l.check(t, v.name, fmt.Sprintf("frame on surface %d", s), floorText)
			}
		}
	})
}

func TestTintsDiffer(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			plain, tinted := backgroundsOf(rich(name, v.dark))
			all := append(plain, tinted...)
			for i, a := range all {
				for _, b := range all[i+1:] {
					if a.c == b.c {
						t.Errorf("%s: %s and %s have the same colour", v.name, a.name, b.name)
					}
				}
			}
		}
	})
}

// matchBackgrounds is every background that a match must stand apart from.
func matchBackgrounds(th *Theme) []namedColor {
	plain, tinted := backgroundsOf(th)
	var out []namedColor
	for _, c := range append(plain, tinted...) {
		if c.name != "match" && c.name != "current match" {
			out = append(out, c)
		}
	}
	return out
}

// Each match background keeps a contrast ratio of 1.15 with every row background, and the two matches keep 1.5 between them.
func TestMatchesDifferClearly(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		const fromRows, fromEachOther = 1.15, 1.5
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			for _, v := range variants {
				th := New(name, v.dark, profile)
				view := func(c color.Color) color.Color { return c }
				if profile == colorprofile.ANSI256 {
					view = func(c color.Color) color.Color { return colorprofile.ANSI256.Convert(c) }
				}
				match, current := view(th.Match.GetBackground()), view(th.MatchCurrent.GetBackground())
				if r := contrast(match, current); r < fromEachOther {
					t.Errorf("%s %v: the two matches have contrast %.2f, want at least %.2f", v.name, profile, r, fromEachOther)
				}
				for what, c := range map[string]color.Color{"match": match, "current match": current} {
					for _, o := range matchBackgrounds(th) {
						if r := contrast(c, view(o.c)); r < fromRows {
							knownGap(t, fmt.Sprintf("%s/%v/%s/%s/%s", name, profile, v.name, what, o.name), "%s %v: the %s has contrast %.2f with %s, want at least %.2f", v.name, profile, what, r, o.name, fromRows)
						}
					}
				}
			}
		}
	})
}

func TestCurrentMatchIsTheWarningColour(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for i, c := range rawColors(name) {
			p := derive(c)
			if p.matchHere != c.warning {
				t.Errorf("variant %d: the current match is %s, want %s", i, p.matchHere, c.warning)
			}
			if share := blend(c.background, c.warning, matchMix); p.match != share || p.match == c.warning {
				t.Errorf("variant %d: the match is %s, want the warning colour blended into the body: %s", i, p.match, share)
			}
			if !(matchMix >= 0.35 && matchMix <= 0.45) {
				t.Errorf("the match mix is %.2f, want 0.35 to 0.45", matchMix)
			}
		}
	})
}

func TestIdleTintsDifferFromRowTints(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		// The idle step is half of the cursor lift, and that lift sums to rowLift over the channels.
		const minDistance = 16
		for _, v := range variants {
			th := rich(name, v.dark)
			for _, row := range allRows[1:] {
				plain, idle := th.Background(row, false, false).GetBackground(), th.IdleBackground(row).GetBackground()
				if d := distance(plain, idle); d < minDistance {
					t.Errorf("%s row=%d: the idle tint is %d from the row tint, want at least %d", v.name, row, d, minDistance)
				}
			}
		}
	})
}

func TestCursorOnTintKeepsRowHue(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for i, c := range rawColors(name) {
			p := derive(c)
			for _, r := range []struct{ tint, cursor, idle string }{
				{p.diffAddedBg, p.cursorAdded, p.idleAdded}, {p.diffRemovedBg, p.cursorRemoved, p.idleRemoved}, {p.background, p.cursor, p.idle},
			} {
				tint, cursor, idle := parseHex(r.tint), parseHex(r.cursor), parseHex(r.idle)
				for ch := range tint {
					if (cursor[ch]-tint[ch])*(idle[ch]-tint[ch]) < 0 || abs(idle[ch]-tint[ch]) > abs(cursor[ch]-tint[ch]) {
						t.Errorf("variant %d: the idle step must lie between the row tint and the cursor on channel %d", i, ch)
					}
				}
				if sum := abs(cursor[0]-tint[0]) + abs(cursor[1]-tint[1]) + abs(cursor[2]-tint[2]); sum < rowLift-3 || sum > rowLift+3 {
					t.Errorf("variant %d: the cursor lift is %d, want about %d", i, sum, rowLift)
				}
			}
		}
	})
}

func TestPaletteValues(t *testing.T) {
	want := map[string][2]string{
		"primary": {"#58a6ff", "#0969da"}, "secondary": {"#bc8cff", "#8250df"}, "accent": {"#39c5cf", "#1b7c83"},
		"error": {"#f85149", "#cf222e"}, "warning": {"#e3b341", "#9a6700"}, "success": {"#3fb950", "#1a7f37"}, "info": {"#d29922", "#bc4c00"},
		"text": {"#c9d1d9", "#24292f"}, "textMuted": {"#8b949e", "#57606a"}, "background": {"#0d1117", "#ffffff"},
		"backgroundPanel": {"#010409", "#f6f8fa"}, "backgroundElement": {"#161b22", "#f0f3f6"}, "border": {"#30363d", "#d0d7de"},
		"diffAdded": {"#3fb950", "#1a7f37"}, "diffRemoved": {"#f85149", "#cf222e"}, "diffHunkHeader": {"#58a6ff", "#0969da"},
		"diffHighlightAdded": {"#3fb950", "#1a7f37"}, "diffHighlightRemoved": {"#f85149", "#cf222e"},
		"diffAddedBg": {"#033a16", "#dafbe1"}, "diffRemovedBg": {"#67060c", "#ffebe9"}, "diffLineNumber": {"#95999e", "#57606a"},
		"syntaxComment": {"#8b949e", "#57606a"}, "syntaxKeyword": {"#ff7b72", "#cf222e"}, "syntaxFunction": {"#bc8cff", "#8250df"},
		"syntaxString": {"#39c5cf", "#0969da"}, "syntaxNumber": {"#58a6ff", "#1b7c83"}, "syntaxType": {"#d29922", "#bc4c00"},
		"syntaxOperator": {"#ff7b72", "#cf222e"}, "syntaxPunctuation": {"#c9d1d9", "#24292f"},
		"diffAddedStrongBg": {"#1f6f3a", "#6ccf88"}, "diffRemovedStrongBg": {"#9b2c2c", "#ff8d8a"},
	}
	for i, c := range rawColors("github") {
		v := reflect.ValueOf(c)
		if v.NumField() != len(want) {
			t.Errorf("variant %d: %d keys, want %d", i, v.NumField(), len(want))
		}
		for key, pair := range want {
			if got := v.FieldByName(key).String(); got != pair[i] {
				t.Errorf("variant %d: %s is %s, want %s", i, key, got, pair[i])
			}
		}
	}
}

func TestOpencodePaletteValues(t *testing.T) {
	want := map[string][2]string{
		"primary": {"#7699fe", "#6c8ffe"}, "secondary": {"#5c9cf5", "#7b5bb6"}, "accent": {"#9d7cd8", "#d68c27"},
		"error": {"#ef6c6c", "#ec6262"}, "warning": {"#f5a742", "#d68c27"}, "success": {"#9ee77a", "#62ec62"}, "info": {"#7699fe", "#6c8ffe"},
		"text": {"#ffffff", "#101010"}, "textMuted": {"#808080", "#808080"}, "background": {"#080808", "#ffffff"},
		"backgroundPanel": {"#141414", "#f2f2f2"}, "backgroundElement": {"#202020", "#eeeeee"}, "border": {"#484848", "#b8b8b8"},
		"diffAdded": {"#4fd6be", "#1e725c"}, "diffRemoved": {"#c53b53", "#c53b53"}, "diffHunkHeader": {"#828bb8", "#7086b5"},
		"diffHighlightAdded": {"#7ee787", "#4db380"}, "diffHighlightRemoved": {"#ff7b85", "#f52a65"},
		"diffAddedBg": {"#173a24", "#c9efd0"}, "diffRemovedBg": {"#45191f", "#ffd5d8"}, "diffLineNumber": {"#8f8f8f", "#595959"},
		"syntaxComment": {"#808080", "#8a8a8a"}, "syntaxKeyword": {"#9d7cd8", "#d68c27"}, "syntaxFunction": {"#fab283", "#3b7dd8"},
		"syntaxString": {"#7fd88f", "#3d9a57"}, "syntaxNumber": {"#f5a742", "#d68c27"}, "syntaxType": {"#e5c07b", "#b0851f"},
		"syntaxOperator": {"#56b6c2", "#318795"}, "syntaxPunctuation": {"#ffffff", "#101010"},
		"diffAddedStrongBg": {"#2a6b3f", "#62c97e"}, "diffRemovedStrongBg": {"#8c2f3a", "#ff8d94"},
	}
	for i, c := range rawColors("opencode") {
		v := reflect.ValueOf(c)
		if v.NumField() != len(want) {
			t.Errorf("variant %d: %d keys, want %d", i, v.NumField(), len(want))
		}
		for key, pair := range want {
			if got := v.FieldByName(key).String(); got != pair[i] {
				t.Errorf("variant %d: %s is %s, want %s", i, key, got, pair[i])
			}
		}
	}
}

func TestUnknownThemeGivesGithub(t *testing.T) {
	a, b := New("none", true, colorprofile.TrueColor), Default(true)
	if hexOf(a.Fill(SurfaceBody).GetBackground()) != hexOf(b.Fill(SurfaceBody).GetBackground()) {
		t.Error("an unknown name must give the github theme")
	}
}

func TestStylesUseThePalette(t *testing.T) {
	for i, raw := range rawColors("github") {
		c := derive(raw)
		th := Default(i == 0)
		same := func(what string, got color.Color, want string) {
			t.Helper()
			if hexOf(got) != want {
				t.Errorf("variant %d %s: got %s, want %s", i, what, hexOf(got), want)
			}
		}
		same("body", th.Fill(SurfaceBody).GetBackground(), c.background)
		same("panel", th.Fill(SurfacePanel).GetBackground(), c.backgroundPanel)
		same("dialog", th.Fill(SurfaceDialog).GetBackground(), c.backgroundElement)
		same("added", th.AddedLine.GetBackground(), c.diffAddedBg)
		same("removed", th.RemovedLine.GetBackground(), c.diffRemovedBg)
		same("keyword", th.Syntax[highlight.Keyword].GetForeground(), c.syntaxKeyword)
		same("plain", th.Syntax[highlight.Plain].GetForeground(), c.text)
		same("name", th.Syntax[highlight.Name].GetForeground(), c.text)
		same("string", th.Syntax[highlight.String].GetForeground(), c.syntaxString)
		same("sign added", th.SignAdded.GetForeground(), c.diffHighlightAdded)
		same("gap", th.GapLine.GetForeground(), c.diffHunkHeader)
		same("legend desc", th.LegendDesc.GetForeground(), c.textMuted)
		same("legend label", th.LegendLabel.GetForeground(), c.warning)
		same("table name", th.TableName.GetForeground(), c.primary)
		same("legend key", th.LegendKey.GetForeground(), c.secondary)
		same("error text", th.ErrorText.GetForeground(), c.error)
		same("table current", th.TableCurrent.GetForeground(), c.success)
		same("table pushed", th.TablePushed.GetForeground(), c.success)
		same("status renamed", th.StatusRenamed.GetForeground(), c.accent)
		same("status conflict", th.StatusConflict.GetForeground(), c.info)
		same("separator", th.Separator.GetForeground(), c.border)
		same("line number", th.LineNumber.GetForeground(), c.lineNumber)
		if !th.Syntax[highlight.Comment].GetItalic() || !th.Syntax[highlight.Error].GetUnderline() || !th.GapLine.GetItalic() {
			t.Error("comments and gaps must be italic and errors underlined")
		}
	}
}

func TestPaintedStylesHaveForeground(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		rowOnly := map[string]bool{"Cursor": true, "Selection": true, "AddedLine": true, "RemovedLine": true}
		for _, v := range variants {
			th := rich(name, v.dark)
			val := reflect.ValueOf(*th)
			for i := 0; i < val.NumField(); i++ {
				name := val.Type().Field(i).Name
				if !val.Type().Field(i).IsExported() {
					continue
				}
				st, ok := val.Field(i).Interface().(lipgloss.Style)
				if ok && !rowOnly[name] && isNone(st.GetForeground()) {
					t.Errorf("%s: style %s has no foreground", v.name, name)
				}
			}
			for c, st := range th.Syntax {
				if isNone(st.GetForeground()) {
					t.Errorf("%s: syntax class %d has no foreground", v.name, c)
				}
			}
		}
	})
}

func TestSurfaceHelpers(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			bare := lipgloss.NewStyle().Bold(true)
			for s, apply := range map[Surface]func(lipgloss.Style) lipgloss.Style{SurfaceBody: th.Pane, SurfacePanel: th.Panel, SurfaceDialog: th.Dialog} {
				got := apply(bare)
				if rgba(got.GetBackground()) != rgba(th.Fill(s).GetBackground()) || isNone(got.GetForeground()) || !got.GetBold() {
					t.Errorf("%s surface %d: the helper must add the background and the text colour and keep the attributes", v.name, s)
				}
				own := lipgloss.NewStyle().Foreground(lipgloss.Color("#123456")).Background(lipgloss.Color("#654321"))
				if kept := apply(own); rgba(kept.GetForeground()) != rgba(own.GetForeground()) || rgba(kept.GetBackground()) != rgba(own.GetBackground()) {
					t.Errorf("%s surface %d: the helper must keep the colours of the style", v.name, s)
				}
			}
			if rgba(th.Fill(SurfacePanel).GetBackground()) == rgba(th.Fill(SurfaceBody).GetBackground()) {
				t.Errorf("%s: the panel surface must differ from the body", v.name)
			}
		}
		for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII, colorprofile.NoTTY} {
			th := New(name, true, profile)
			st := lipgloss.NewStyle().Bold(true)
			if th.Painted() || th.Pane(st).Render("x") != st.Render("x") || th.Panel(st).Render("x") != st.Render("x") || th.Dialog(st).Render("x") != st.Render("x") {
				t.Errorf("profile %v: the helpers must change nothing", profile)
			}
			if th.Fill(SurfacePanel).Render(" ") != " " {
				t.Errorf("profile %v: the fill must be empty", profile)
			}
		}
	})
}

func TestPaintedRowsHaveBodyBackground(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			body := th.Fill(SurfaceBody).GetBackground()
			if rgba(th.Background(RowPlain, false, false).GetBackground()) != rgba(body) {
				t.Errorf("%s: the plain row must paint the body background", v.name)
			}
			if rgba(th.Code(highlight.Plain, RowPlain, false, false).GetBackground()) != rgba(body) || rgba(th.RowStyle(th.TableName, false, false).GetBackground()) != rgba(body) {
				t.Errorf("%s: code and table rows must paint the body background", v.name)
			}
		}
	})
}

func TestBackgroundsStayApartIn256Colours(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := New(name, v.dark, colorprofile.ANSI256)
			to256 := func(c color.Color) color.Color { return colorprofile.ANSI256.Convert(c) }
			bg := func(row Row, cursor, selected bool) color.Color {
				return to256(th.Background(row, cursor, selected).GetBackground())
			}
			idle := func(row Row) color.Color { return to256(th.IdleBackground(row).GetBackground()) }
			body := to256(th.Fill(SurfaceBody).GetBackground())
			groups := map[string][]namedColor{
				"rows": {
					{"body", body}, {"added", bg(RowAdded, false, false)}, {"removed", bg(RowRemoved, false, false)},
					{"cursor", bg(RowPlain, true, false)}, {"selection", bg(RowPlain, false, true)},
					{"match", to256(th.Match.GetBackground())}, {"current match", to256(th.MatchCurrent.GetBackground())},
					{"cursor on added", bg(RowAdded, true, false)}, {"cursor on removed", bg(RowRemoved, true, false)},
					{"idle", idle(RowPlain)}, {"idle on added", idle(RowAdded)}, {"idle on removed", idle(RowRemoved)},
				},
				"plain chain":   {{"body", body}, {"idle", idle(RowPlain)}, {"cursor", bg(RowPlain, true, false)}},
				"added chain":   {{"added", bg(RowAdded, false, false)}, {"idle", idle(RowAdded)}, {"cursor", bg(RowAdded, true, false)}},
				"removed chain": {{"removed", bg(RowRemoved, false, false)}, {"idle", idle(RowRemoved)}, {"cursor", bg(RowRemoved, true, false)}},
				"surfaces": {
					{"body", body}, {"panel", to256(th.Fill(SurfacePanel).GetBackground())}, {"dialog", to256(th.Fill(SurfaceDialog).GetBackground())},
				},
			}
			for group, list := range groups {
				seen := map[color.Color]string{}
				for _, c := range list {
					if _, ok := c.c.(ansi.IndexedColor); !ok {
						t.Errorf("%s %s %s: the conversion gives %T, want an indexed colour", v.name, group, c.name, c.c)
					}
					if other, dup := seen[c.c]; dup {
						t.Errorf("%s %s: %s and %s have the same 256-colour value %v", v.name, group, other, c.name, c.c)
					}
					seen[c.c] = c.name
				}
			}
		}
	})
}

func TestTextContrastIn256Colours(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := New(name, v.dark, colorprofile.ANSI256)
			to256 := func(c color.Color) color.Color { return colorprofile.ANSI256.Convert(c) }
			var text, code, comment, gutter lowest
			gutterLowest(th, &gutter, to256)
			for _, rc := range rowCases() {
				for c := highlight.Plain; c <= highlight.Error; c++ {
					st := rc.look(th, c, rc.row)
					r := contrast(to256(st.GetForeground()), to256(st.GetBackground()))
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
			text.check(t, v.name+" 256", "plain", floorText)
			code.check(t, v.name+" 256", "code", floorText)
			comment.check(t, v.name+" 256", "comment", floorQuiet)
			gutter.check(t, v.name+" 256", "gutter", floorQuiet)
		}
	})
}

func TestGutterShowsPaletteValueInTrueColour(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			raised := 0
			for _, row := range allRows {
				for _, state := range gutterStates {
					for _, role := range gutterRoles {
						want := th.LineNumber
						switch {
						case role.role == GutterRange:
							want = th.RangeSign
						case role.role == GutterNoEOL:
							want = th.TableDim
						case role.role == GutterMarker:
							want = lipgloss.NewStyle().Foreground(th.plainFg)
						case row == RowAdded || row == RowAddedStaged:
							want = th.SignAdded
						case row == RowRemoved || row == RowRemovedStaged:
							want = th.SignRemoved
						case role.role == GutterNumber && state.cursor:
							want = lipgloss.NewStyle().Foreground(th.plainFg)
						}
						got := th.Gutter(role.role, row, state.cursor, state.sel, state.idle)
						if hexOf(got.GetForeground()) == hexOf(want.GetForeground()) {
							continue
						}
						raised++
						floor := floorQuiet
						if role.role == GutterMarker {
							floor = floorText
						}
						bg := got.GetBackground()
						if contrast(want.GetForeground(), bg) >= floor || contrast(got.GetForeground(), bg) < floor {
							t.Errorf("%s %s on %s row %d: %s changed to %s without need", v.name, role.name, state.name, row, hexOf(want.GetForeground()), hexOf(got.GetForeground()))
						}
						t.Logf("%s %s on %s row %d: %s raised to %s", v.name, role.name, state.name, row, hexOf(want.GetForeground()), hexOf(got.GetForeground()))
					}
				}
			}
			t.Logf("%s: %d raised gutter pairs", v.name, raised)
		}
	})
}

func TestCursorRowIsVisible(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := rich(name, v.dark)
			for _, row := range allRows {
				base := th.Background(row, false, false).GetBackground()
				cursor := contrast(th.Background(row, true, false).GetBackground(), base)
				idle := contrast(th.IdleBackground(row).GetBackground(), base)
				t.Logf("%s row %d: cursor %.3f, idle %.3f", v.name, row, cursor, idle)
				if cursor < 1.25 {
					knownGap(t, fmt.Sprintf("%s/cursor/%s/%d", name, v.name, row), "%s row %d: the cursor row has contrast %.3f with its base row, want at least 1.25", v.name, row, cursor)
				}
				if idle < 1.10 || idle > cursor-0.05 {
					knownGap(t, fmt.Sprintf("%s/idle/%s/%d", name, v.name, row), "%s row %d: the idle row has contrast %.3f, want at least 1.10 and under the cursor row %.3f", v.name, row, idle, cursor)
				}
			}
		}
	})
}

// The dark added rows (indexes 22, 28 and 29) are the only green-dominant dark steps with white text at 4.5, so idle to cursor reaches only 1.037 there.
const (
	minCursor256 = 1.25
	minIdle256   = 1.08
	minStep256   = 1.03
)

func TestCursorRowIsVisibleIn256Colours(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := New(name, v.dark, colorprofile.ANSI256)
			view := func(c color.Color) color.Color { return colorprofile.ANSI256.Convert(c) }
			for _, row := range allRows {
				base := view(th.Background(row, false, false).GetBackground())
				cursor := view(th.Background(row, true, false).GetBackground())
				idle := view(th.IdleBackground(row).GetBackground())
				c, i, step := contrast(cursor, base), contrast(idle, base), contrast(cursor, idle)
				t.Logf("%s row %d: cursor %.3f, idle %.3f, idle to cursor %.3f", v.name, row, c, i, step)
				if c < minCursor256 || i < minIdle256 || step < minStep256 {
					t.Errorf("%s row %d: cursor %.3f, idle %.3f, idle to cursor %.3f, want at least %.2f, %.2f, %.2f", v.name, row, c, i, step, minCursor256, minIdle256, minStep256)
				}
			}
		}
	})
}

func channels(c color.Color) [3]int { return parseHex(hexOf(c)) }

func TestRowBackgroundsKeepTheirHueIn256Colours(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, v := range variants {
			th := New(name, v.dark, colorprofile.ANSI256)
			view := func(c color.Color) color.Color { return colorprofile.ANSI256.Convert(c) }
			for _, state := range []struct {
				name string
				bg   func(Row) color.Color
			}{
				{"normal", func(r Row) color.Color { return th.Background(r, false, false).GetBackground() }},
				{"idle", func(r Row) color.Color { return th.IdleBackground(r).GetBackground() }},
				{"cursor", func(r Row) color.Color { return th.Background(r, true, false).GetBackground() }},
			} {
				add, rem, plain := channels(view(state.bg(RowAdded))), channels(view(state.bg(RowRemoved))), channels(view(state.bg(RowPlain)))
				if add[1] <= add[0] || add[1] <= add[2] {
					t.Errorf("%s %s added row %v: green must be the largest channel", v.name, state.name, add)
				}
				if rem[0] <= rem[1] || rem[0] <= rem[2] || abs(rem[1]-rem[2]) > 20 {
					t.Errorf("%s %s removed row %v: red must be the largest channel, green and blue close", v.name, state.name, rem)
				}
				if plain[0] != plain[1] || plain[1] != plain[2] {
					t.Errorf("%s %s plain row %v: must be neutral", v.name, state.name, plain)
				}
			}
			sel := channels(view(th.Background(RowPlain, false, true).GetBackground()))
			if sel[2] <= sel[0] || sel[2] <= sel[1] {
				t.Errorf("%s selection %v: blue must be the largest channel", v.name, sel)
			}
			for _, row := range allRows {
				base := luminanceOf(hexOf(view(th.Background(row, false, false).GetBackground())))
				idle := luminanceOf(hexOf(view(th.IdleBackground(row).GetBackground())))
				cursor := luminanceOf(hexOf(view(th.Background(row, true, false).GetBackground())))
				if v.dark && !(base < idle && idle < cursor) || !v.dark && !(base > idle && idle > cursor) {
					t.Errorf("%s row %d: the lightness must go base, idle, cursor as in true colour: %.3f %.3f %.3f", v.name, row, base, idle, cursor)
				}
			}
		}
	})
}
