package chrome

import (
	"strings"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

// Separator returns one line of width cells. It writes the label near the left end of the line.
func Separator(th *theme.Theme, width int, label string) string {
	if width <= 0 {
		return ""
	}
	fill := th.Fill(theme.SurfacePanel)
	rule := th.Panel(th.Separator)
	label = text.Clean(label)
	const lead = "── "
	// The line needs room for the lead, one space after the label, and one cell of rule.
	avail := width - text.Width(lead) - 2
	if label == "" || avail < 1 {
		return rule.Render(strings.Repeat("─", width))
	}
	label = text.Truncate(label, avail)
	rest := width - text.Width(lead) - text.Width(label) - 1
	return rule.Render("──") + fill.Render(" "+label+" ") + rule.Render(strings.Repeat("─", rest))
}

// MessageKind selects the style of a message.
type MessageKind int

const (
	Info MessageKind = iota
	Warning
	Failure
)

// Message returns one line of width cells with the first line of s.
func Message(th *theme.Theme, width int, kind MessageKind, s string) string {
	if width <= 0 {
		return ""
	}
	first, _, _ := strings.Cut(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	first = text.Clean(first)
	st := th.Message
	switch kind {
	case Warning:
		st = th.Warning
	case Failure:
		st = th.ErrorText
	}
	return th.Panel(st).Render(text.Fit(first, width))
}
