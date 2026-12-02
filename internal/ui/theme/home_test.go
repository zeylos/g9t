package theme

import (
	"fmt"
	"image/color"
	"reflect"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/highlight"
)

type homeRole struct {
	name  string
	style lipgloss.Style
	key   string
}

func fieldHex(c palette, key string) string { return reflect.ValueOf(c).FieldByName(key).String() }

func bodyRoles(th *Theme) []homeRole {
	return []homeRole{
		{"line number", th.LineNumber, "lineNumber"}, {"sign added", th.SignAdded, "diffHighlightAdded"},
		{"sign removed", th.SignRemoved, "diffHighlightRemoved"}, {"range sign", th.RangeSign, "secondary"},
		{"gap", th.GapLine, "diffHunkHeader"}, {"table header", th.TableHeader, "warning"}, {"table empty", th.TableEmpty, "textMuted"},
		{"table id", th.TableID, "warning"}, {"table name", th.TableName, "primary"}, {"table dim", th.TableDim, "textMuted"},
		{"table current", th.TableCurrent, "success"}, {"table pushed", th.TablePushed, "success"}, {"marked", th.Marked, "warning"}, {"tree dir", th.TreeDir, "primary"},
		{"tree guide", th.TreeGuide, "border"}, {"tree title", th.TreeTitle, "secondary"}, {"tree file", th.TreeFile, "text"},
		{"tree marker", th.TreeMarker, "secondary"}, {"status added", th.StatusAdded, "diffAdded"},
		{"status changed", th.StatusChanged, "warning"}, {"status deleted", th.StatusDeleted, "diffRemoved"},
		{"status renamed", th.StatusRenamed, "accent"}, {"status untracked", th.StatusUntracked, "secondary"},
		{"status conflict", th.StatusConflict, "info"}, {"tree current", th.TreeCurrent, "text"},
	}
}

func frameRoles(th *Theme) []homeRole {
	return []homeRole{
		{"legend label", th.LegendLabel, "warning"}, {"legend value", th.LegendValue, "primary"}, {"legend key", th.LegendKey, "secondary"},
		{"legend desc", th.LegendDesc, "textMuted"}, {"ghost", th.Ghost, "textMuted"}, {"prompt border", th.PromptBorder, "primary"},
		{"separator", th.Separator, "border"}, {"bar border", th.BarBorder, "border"}, {"message", th.Message, "text"},
		{"warning", th.Warning, "warning"}, {"error", th.ErrorText, "error"}, {"card border", th.CardBorder, "secondary"},
		{"card sent", th.CardSent, "textMuted"}, {"thread border", th.ThreadBorder, "primary"}, {"flag", th.Flag, "error"},
		{"menu key", th.MenuKey, "secondary"}, {"menu text", th.MenuText, "text"}, {"dialog border", th.DialogBorder, "warning"},
	}
}

// homeExceptions lists the roles that sit below the floor on their home surface, with the value that replaces the palette value.
var homeExceptions = map[string]string{
	"light/dialog/legend label": "#926200", "light/dialog/warning": "#926200", "light/dialog/dialog border": "#926200",
}

func TestHomeSurfacesShowPaletteValues(t *testing.T) {
	syntax := map[highlight.Class]string{
		highlight.Plain: "text", highlight.Name: "text", highlight.Keyword: "syntaxKeyword", highlight.Function: "syntaxFunction",
		highlight.Type: "syntaxType", highlight.String: "syntaxString", highlight.Number: "syntaxNumber", highlight.Operator: "syntaxOperator",
		highlight.Punctuation: "syntaxPunctuation", highlight.Comment: "syntaxComment", highlight.Error: "error",
	}
	for _, name := range Names {
		for i, raw := range rawColors(name) {
			v := variants[i]
			p := derive(raw)
			th := rich(name, v.dark)
			check := func(where, role string, got color.Color, key string) {
				t.Helper()
				want := fieldHex(p, key)
				id := name + "/" + v.name + "/" + where + "/" + role
				if name == "github" {
					if raised, ok := homeExceptions[v.name+"/"+where+"/"+role]; ok {
						want = raised
					}
				} else if contrastOf(want, p.homeSurface(where)) < minText {
					t.Logf("%s: %s raised to %s", id, want, hexOf(got))
					return
				}
				if hexOf(got) != want {
					t.Errorf("%s: shows %s, want %s", id, hexOf(got), want)
				}
			}
			for class, key := range syntax {
				check("body", fmt.Sprintf("class %d", class), th.Code(class, RowPlain, false, false).GetForeground(), key)
			}
			for _, r := range bodyRoles(th) {
				check("body", r.name, th.Pane(r.style).GetForeground(), r.key)
				check("body", r.name+" row", th.RowStyle(r.style, false, false).GetForeground(), r.key)
			}
			for _, s := range []struct {
				name string
				s    Surface
			}{{"panel", SurfacePanel}, {"dialog", SurfaceDialog}} {
				for _, r := range frameRoles(th) {
					check(s.name, r.name, th.On(s.s, r.style).GetForeground(), r.key)
				}
			}
		}
	}
}

func (p palette) homeSurface(where string) string {
	switch where {
	case "panel":
		return p.backgroundPanel
	case "dialog":
		return p.backgroundElement
	}
	return p.background
}
