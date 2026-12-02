// Package overlay holds the menu data, the confirmation box, the text box, and the text view.
package overlay

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

// BorderRow returns one border line of width cells. The border and the label get the background of the surface.
func BorderRow(th *theme.Theme, surface theme.Surface, border, label lipgloss.Style, left, right string, width int, name string) string {
	border, label = th.On(surface, border), th.On(surface, label)
	name = text.Clean(name)
	avail := width - 2
	rest := avail
	lab := ""
	if name != "" && avail > 2 {
		lab = text.Truncate(" "+name+" ", avail-1)
		rest = avail - 1 - text.Width(lab)
	}
	if lab == "" {
		return border.Render(left + strings.Repeat("─", max(rest, 0)) + right)
	}
	return border.Render(left+"─") + label.Render(lab) + border.Render(strings.Repeat("─", max(rest, 0))+right)
}

// SideRow returns the content between two border runes. The content must carry its own background.
func SideRow(th *theme.Theme, surface theme.Surface, border lipgloss.Style, content string) string {
	border = th.On(surface, border)
	return border.Render("│") + content + border.Render("│")
}
