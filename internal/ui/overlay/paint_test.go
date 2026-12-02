package overlay

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

type paintCase struct {
	name    string
	surface theme.Surface
	extra   bool
	view    func(th *theme.Theme, w, h int) string
	fits    func(th *theme.Theme, w, h int) bool
}

func paintPicker(th *theme.Theme) *Picker {
	items := []PickerItem{{"a", "opencode · dark"}, {"b", "日本語の長い名前 " + longText}, {"c", "github · dark"}, {"d", "github · light"}, {"e", "e"}, {"f", "f"}, {"g", "g"}}
	return NewPicker(th, "Themes "+longText, items, "c")
}

const longText = "a very long line of text that the view must cut or wrap at the width of the box, with a Match inside"

func paintView(th *theme.Theme, surface theme.Surface, bare bool, title string) *TextView {
	v := NewTextView(th)
	v.SetSurface(surface)
	v.SetBare(bare)
	v.SetText(title, "first line\n\n"+longText+"\n\tindented\nmatch Match MATCH\n"+strings.Repeat("row\n", 30))
	v.AppendLines([]string{"appended"})
	v.SetTail("partial tail " + longText)
	return v
}

func paintCases() []paintCase {
	confirm := func(name string, mk func(th *theme.Theme) *Confirm) paintCase {
		return paintCase{name, theme.SurfaceDialog, true,
			func(th *theme.Theme, w, h int) string { return mk(th).View(w, h) },
			func(th *theme.Theme, w, h int) bool { return mk(th).FitsAll(w, h) }}
	}
	return []paintCase{
		confirm("confirm empty", func(th *theme.Theme) *Confirm { return NewConfirm(th, "Delete?", nil) }),
		confirm("confirm text", func(th *theme.Theme) *Confirm {
			return NewConfirm(th, "Delete the comment on "+longText+"?", []string{longText, "", "  indented " + longText})
		}),
		confirm("confirm stop", func(th *theme.Theme) *Confirm {
			return NewConfirm(th, "Stop?", []string{longText}).AsStop()
		}),
		confirm("confirm list", func(th *theme.Theme) *Confirm {
			items := []string{"a.go", "b.go", longText, "d.go", "e.go", "f.go"}
			return NewConfirmList(th, "Discard?", []string{"Discard these files", longText}, items, []string{"This cannot be undone"}, 4)
		}),
		{"picker", theme.SurfaceDialog, true, func(th *theme.Theme, w, h int) string { return paintPicker(th).View(w, h) }, func(th *theme.Theme, w, h int) bool {
			pw, _ := paintPicker(th).Size(w, h)
			return pw > 0
		}},
		{"textbox empty", theme.SurfaceDialog, false, func(th *theme.Theme, w, h int) string {
			b := NewTextBox(th, "Comment", "")
			b.SetSize(w, h)
			return b.View()
		}, nil},
		{"textbox text", theme.SurfaceDialog, false, func(th *theme.Theme, w, h int) string {
			b := NewTextBox(th, "Comment "+longText, "one\n\ttwo "+longText+"\n\n"+strings.Repeat("row\n", 12))
			b.SetSize(w, h)
			return b.View()
		}, nil},
		{"view window", theme.SurfaceDialog, false, func(th *theme.Theme, w, h int) string {
			v := paintView(th, theme.SurfaceDialog, false, "Title "+longText)
			v.SetSize(w, h)
			return v.View()
		}, nil},
		{"view window bare", theme.SurfaceDialog, false, func(th *theme.Theme, w, h int) string {
			v := paintView(th, theme.SurfaceDialog, true, "")
			v.SetSize(w, h)
			return v.View()
		}, nil},
		{"view full", theme.SurfaceBody, false, func(th *theme.Theme, w, h int) string {
			v := paintView(th, theme.SurfaceBody, false, "Title")
			v.SetSize(w, h)
			return v.View()
		}, nil},
		{"view no title", theme.SurfaceBody, false, func(th *theme.Theme, w, h int) string {
			v := paintView(th, theme.SurfaceBody, false, "")
			v.SetSize(w, h)
			return v.View()
		}, nil},
		{"view default surface", theme.SurfaceBody, false, func(th *theme.Theme, w, h int) string {
			v := NewTextView(th)
			v.SetText("T", longText)
			v.SetSize(w, h)
			return v.View()
		}, nil},
		{"view search", theme.SurfaceBody, true, func(th *theme.Theme, w, h int) string {
			v := paintView(th, theme.SurfaceBody, false, "Title")
			v.SetSize(w, h)
			v.SetSearch("match")
			v.Handle(keys.NextMatch)
			return v.View()
		}, nil},
		{"view search window", theme.SurfaceDialog, true, func(th *theme.Theme, w, h int) string {
			v := paintView(th, theme.SurfaceDialog, true, "")
			v.SetSize(w, h)
			v.SetSearch("line")
			return v.View()
		}, nil},
		{"rows", theme.SurfaceDialog, false, func(th *theme.Theme, w, _ int) string {
			plain := lipgloss.NewStyle()
			return BorderRow(th, theme.SurfaceDialog, plain, plain, "╭", "╮", w, "label "+longText) + "\n" +
				BorderRow(th, theme.SurfaceDialog, plain, plain, "╰", "╯", w, "") + "\n" +
				SideRow(th, theme.SurfaceDialog, plain, th.Fill(theme.SurfaceDialog).Render("x"))
		}, nil},
	}
}

// checkShape asserts that a view draws at the size and that each line has the exact width. A dialog (confirm, picker) is a box: it draws inside the limits with equal lines (a cut box is allowed), or it draws nothing and FitsAll is false.
func checkShape(t *testing.T, c paintCase, th *theme.Theme, ctx, view string, w, h int) {
	t.Helper()
	if c.name == "rows" {
		return
	}
	box := c.fits != nil
	if box {
		fits := c.fits(th, w, h)
		if view == "" && fits {
			t.Errorf("%s: empty output, but the dialog fits", ctx)
		}
		if rows := strings.Count(view, "\n") + 1; view != "" && rows > h {
			t.Errorf("%s: the dialog has %d rows, the limit is %d", ctx, rows, h)
		}
	} else if view == "" {
		if w > 0 && h > 0 {
			t.Errorf("%s: empty output", ctx)
		}
		return
	}
	if view == "" {
		return
	}
	lines := strings.Split(view, "\n")
	for i, line := range lines {
		got := ansi.StringWidth(line)
		switch {
		case box && (got > w || got != ansi.StringWidth(lines[0])):
			t.Errorf("%s: line %d has width %d, the first line has %d, the limit is %d", ctx, i+1, got, ansi.StringWidth(lines[0]), w)
		case !box && got != w:
			t.Errorf("%s: line %d has width %d", ctx, i+1, got)
		}
	}
}

func TestBorderRowWidth(t *testing.T) {
	th := theme.Default(true)
	plain := lipgloss.NewStyle()
	for _, w := range []int{2, 3, 4, 5, 20, 80} {
		for _, name := range []string{"", "label " + longText} {
			if got := ansi.StringWidth(BorderRow(th, theme.SurfaceDialog, plain, plain, "╭", "╮", w, name)); got != w {
				t.Errorf("width %d, name %q: row has width %d", w, name, got)
			}
		}
	}
}

func TestOverlayPainted(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := theme.Default(dark)
		for _, c := range paintCases() {
			want := themetest.Backgrounds(th.Fill(c.surface).Render(" "))
			for _, w := range []int{0, 1, 2, 3, 4, 5, 8, 19, 20, 21, 40, 80} {
				for _, h := range []int{0, 1, 3, 4, 5, 6, 8, 12, 30} {
					view := c.view(th, w, h)
					ctx := fmt.Sprintf("%s dark=%v %dx%d", c.name, dark, w, h)
					checkShape(t, c, th, ctx, view, w, h)
					if bad := themetest.Unpainted(view); len(bad) != 0 {
						t.Fatalf("%s: unpainted cells:\n%s", ctx, strings.Join(bad, "\n"))
					}
					if bad := themetest.NoForeground(view); len(bad) != 0 {
						t.Fatalf("%s: default foreground:\n%s", ctx, strings.Join(bad, "\n"))
					}
					got := themetest.Backgrounds(view)
					if len(got) == 0 {
						continue
					}
					if !c.extra && strings.Join(got, ",") != strings.Join(want, ",") {
						t.Fatalf("%s: backgrounds %v, want %v", ctx, got, want)
					}
					if c.extra && !strings.Contains(strings.Join(got, ","), want[0]) {
						t.Fatalf("%s: backgrounds %v lack %v", ctx, got, want)
					}
				}
			}
		}
	}
}

func TestOverlayUnpaintedHasNoBackground(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := theme.New("github", dark, colorprofile.ANSI)
		for _, c := range paintCases() {
			for _, size := range [][2]int{{30, 10}, {80, 30}, {5, 4}} {
				if view := c.view(th, size[0], size[1]); themetest.HasBackground(view) {
					t.Errorf("%s dark=%v %v: background code in an unpainted theme: %q", c.name, dark, size, view)
				}
			}
		}
	}
}

func TestSearchPaintsMatchAndCurrentMatchApart(t *testing.T) {
	v := NewTextView(theme.Default(true))
	v.SetText("T", "one hit\ntwo hit")
	v.SetSize(30, 6)
	v.SetSearch("hit")
	out := v.View()
	for name, want := range map[string]string{"current match": "48;2;227;179;65", "match": "48;2;99;82;40"} {
		if !strings.Contains(out, want) {
			t.Errorf("the %s background %s is missing: %q", name, want, out)
		}
	}
}
