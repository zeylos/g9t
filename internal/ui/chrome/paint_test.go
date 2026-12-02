package chrome

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

const paintLong = "a very long text that the function must cut at the width of the row, with wide 世界 cells"

func typed(t *theme.Theme, value, ghost string, cursor int) *Input {
	in := NewInput(t, ":")
	in.SetValue(value)
	for range cursor {
		in.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	}
	if ghost != "" {
		in.SetCompleter(func(string) string { return ghost })
	}
	return in
}

func paintViews() map[string]func(t *theme.Theme, w int) string {
	ctx := []Context{{"Base", "main", false}, {"Compare", paintLong, true}, {"View", "x", false}}
	hints := []Hint{{"q", "quit"}, {"<C-d>", "half page down"}, {"j", paintLong}, {"k", "up"}, {"g", "top"}, {"G", "bottom"}}
	return map[string]func(t *theme.Theme, w int) string{
		"legend empty":   func(t *theme.Theme, w int) string { return Legend(t, w, nil, nil) },
		"legend context": func(t *theme.Theme, w int) string { return Legend(t, w, ctx, nil) },
		"legend hints":   func(t *theme.Theme, w int) string { return Legend(t, w, nil, byFour(hints)) },
		"legend both":    func(t *theme.Theme, w int) string { return Legend(t, w, ctx, byFour(hints)) },
		"legend empty row": func(t *theme.Theme, w int) string {
			return Legend(t, w, ctx, [][]Hint{{{"!", "git"}, {}, {"?", "help"}}, {{}, {"k", paintLong}}, {{"q", "quit"}}})
		},
		"legend short first column": func(t *theme.Theme, w int) string {
			return Legend(t, w, ctx, [][]Hint{{{"!", "git"}}, {{"j", "down"}, {"k", "up"}}})
		},
		"separator empty":   func(t *theme.Theme, w int) string { return Separator(t, w, "") },
		"separator label":   func(t *theme.Theme, w int) string { return Separator(t, w, "diff") },
		"separator long":    func(t *theme.Theme, w int) string { return Separator(t, w, paintLong) },
		"message info":      func(t *theme.Theme, w int) string { return Message(t, w, Info, paintLong) },
		"message warning":   func(t *theme.Theme, w int) string { return Message(t, w, Warning, "warn\nsecond") },
		"message failure":   func(t *theme.Theme, w int) string { return Message(t, w, Failure, "") },
		"bar empty":         func(t *theme.Theme, w int) string { return Bar(t, w, "") },
		"bar text":          func(t *theme.Theme, w int) string { return Bar(t, w, paintLong) },
		"input empty":       func(t *theme.Theme, w int) string { return NewInput(t, "/").View(w) },
		"input text":        func(t *theme.Theme, w int) string { return typed(t, "hello", "", 0).View(w) },
		"input long":        func(t *theme.Theme, w int) string { return typed(t, paintLong, "", 3).View(w) },
		"input ghost":       func(t *theme.Theme, w int) string { return typed(t, "he", "llo world", 0).View(w) },
		"input ghost long":  func(t *theme.Theme, w int) string { return typed(t, "he", paintLong, 0).View(w) },
		"input ghost empty": func(t *theme.Theme, w int) string { return typed(t, "", "ghost", 0).View(w) },
	}
}

func TestChromePainted(t *testing.T) {
	for _, dark := range []bool{true, false} {
		pt := theme.Default(dark)
		want := strings.Join(themetest.Backgrounds(pt.Fill(theme.SurfacePanel).Render(" ")), ",")
		for name, view := range paintViews() {
			for _, w := range []int{0, 1, 2, 3, 4, 5, 6, 10, 20, 40, 80, 200} {
				out := view(pt, w)
				ctx := fmt.Sprintf("%s dark=%v width=%d", name, dark, w)
				if out == "" && w > 0 {
					t.Errorf("%s: empty output", ctx)
				}
				for i, line := range strings.Split(out, "\n") {
					if out != "" && ansi.StringWidth(line) != w {
						t.Errorf("%s: line %d has width %d", ctx, i+1, ansi.StringWidth(line))
					}
				}
				if bad := themetest.Unpainted(out); len(bad) != 0 {
					t.Fatalf("%s: unpainted cells:\n%s", ctx, strings.Join(bad, "\n"))
				}
				if bad := themetest.NoForeground(out); len(bad) != 0 {
					t.Fatalf("%s: default foreground:\n%s", ctx, strings.Join(bad, "\n"))
				}
				got := themetest.Backgrounds(out)
				if len(got) != 0 && strings.Join(got, ",") != want {
					t.Fatalf("%s: backgrounds %v, want %v", ctx, got, want)
				}
			}
		}
	}
}

func TestChromeUnpaintedHasNoBackground(t *testing.T) {
	for _, dark := range []bool{true, false} {
		ut := theme.New("github", dark, colorprofile.ANSI)
		for name, view := range paintViews() {
			for _, w := range []int{3, 10, 40, 120} {
				if out := view(ut, w); themetest.HasBackground(out) {
					t.Errorf("%s dark=%v width=%d: background code in an unpainted theme: %q", name, dark, w, out)
				}
			}
		}
	}
}
