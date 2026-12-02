package app

import (
	"fmt"
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func bgKey(c interface{ RGBA() (r, g, b, a uint32) }, keep float64) string {
	r, g, b, _ := c.RGBA()
	d := func(v uint32) int { return int(math.Round(float64(v>>8) * keep)) }
	return fmt.Sprintf("2;%d;%d;%d", d(r), d(g), d(b))
}

func cellBackground(t *testing.T, view string, x, y int) string {
	t.Helper()
	line := strings.Split(view, "\n")[y]
	got := themetest.Backgrounds(ansi.Cut(line, x, x+1))
	if len(got) != 1 {
		t.Fatalf("cell %d,%d has backgrounds %v", x, y, got)
	}
	return got[0]
}

func TestDimPageBehindConfirmation(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"github", "opencode"} {
		for _, dark := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s dark=%v", name, dark), func(t *testing.T) {
				t.Parallel()
				h := diffHarness(t, shortRepo(t))
				h.a.cfg.Theme.Name = name
				h.paint(dark)
				h.a.askConfirm("Discard", []string{"file a.go", "3 lines"}, "Discard", nil)
				view, faults := h.frame()
				if len(faults) > 0 {
					t.Fatal(faults)
				}
				if holes := themetest.Unpainted(view); len(holes) > 0 {
					t.Errorf("cells without a background: %v", holes[:min(3, len(holes))])
				}
				body := h.a.th.Fill(theme.SurfaceBody).GetBackground()
				dialog := h.a.th.Fill(theme.SurfaceDialog).GetBackground()
				g := h.a.geo
				row := g.bodyY + g.bodyH - 1
				if got, want := cellBackground(t, view, 0, row), bgKey(body, text.DimKeep); got != want {
					t.Errorf("base cell: got %s, want %s", got, want)
				}
				if got, want := cellBackground(t, view, g.bodyX+g.bodyW/2, g.bodyY+g.bodyH/2), bgKey(dialog, 1); got != want {
					t.Errorf("dialog cell: got %s, want %s", got, want)
				}
				t.Logf("dimmed body %s", bgKey(body, text.DimKeep))
			})
		}
	}
}

func TestDimPageOnlyForConfirmation(t *testing.T) {
	t.Parallel()
	opens := map[string]func(h *harness){
		"text box":   func(h *harness) { h.a.openTextBox("Comment", "text", nil) },
		"search bar": func(h *harness) { h.keys("/") },
		"no input":   func(h *harness) {},
	}
	for name, open := range opens {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := diffHarness(t, shortRepo(t))
			h.paint(true)
			open(h)
			view, _ := h.frame()
			g := h.a.geo
			want := bgKey(h.a.th.Fill(theme.SurfaceBody).GetBackground(), 1)
			if got := cellBackground(t, view, 0, g.bodyY+g.bodyH-1); got != want {
				t.Errorf("base cell: got %s, want %s", got, want)
			}
		})
	}
}

func TestDimPageNotInSixteenColours(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, shortRepo(t))
	h.a.askConfirm("Discard", []string{"file a.go"}, "Discard", nil)
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if h.a.th.Painted() {
		t.Fatal("a 16-colour profile gives a painted theme")
	}
	view, _ := h.frame()
	if strings.Contains(view, ";2;") {
		t.Error("the unpainted frame has a true colour")
	}
	if found := themetest.BackgroundSequences(view); len(found) > 0 {
		t.Errorf("background codes %v", found[:min(3, len(found))])
	}
}

func TestDimsPageCondition(t *testing.T) {
	t.Parallel()
	if dimsPage(nil) || dimsPage(&textBoxState{}) || dimsPage(&promptState{}) || !dimsPage(&confirmState{}) {
		t.Error("only a confirmation dims the page")
	}
}
