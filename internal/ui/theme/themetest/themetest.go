// Package themetest has helpers for the tests of the components that use a theme.
package themetest

import (
	"slices"
	"strconv"
	"strings"
)

// Unpainted returns the lines of an ANSI view with a visible cell that has no background colour, or a control character that moves the cursor over unpainted cells.
func Unpainted(view string) []string {
	return report(view, func(c cell, s string) bool {
		_, bg := c.shown()
		return bg == "" || hasControl(s)
	})
}

// Backgrounds returns the sorted set of the background colours of the visible cells of an ANSI view. A cell with no background counts as "none".
func Backgrounds(view string) []string {
	set := map[string]bool{}
	for _, line := range strings.Split(view, "\n") {
		visit(line, func(c cell, _ string) {
			if _, bg := c.shown(); bg == "" {
				set["none"] = true
			} else {
				set[bg] = true
			}
		})
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// NoForeground returns the lines of an ANSI view with a visible cell that has the default foreground of the terminal. Spaces do not count.
func NoForeground(view string) []string {
	return report(view, func(c cell, s string) bool {
		fg, _ := c.shown()
		return fg == "" && strings.TrimSpace(s) != ""
	})
}

// Run is a run of visible text of one line with the colours that the terminal draws.
type Run struct{ Text, FG, BG string }

// Runs splits one ANSI line into runs of visible text.
func Runs(line string) []Run {
	var out []Run
	visit(line, func(c cell, s string) {
		fg, bg := c.shown()
		out = append(out, Run{s, fg, bg})
	})
	return out
}

// HasBackground reports whether an ANSI view sets a background colour anywhere.
func HasBackground(view string) bool {
	return len(BackgroundSequences(view)) > 0
}

// BackgroundSequences returns the quoted SGR sequences of an ANSI view that set a background colour.
func BackgroundSequences(view string) []string {
	var found []string
	for _, m := range escape.FindAllStringSubmatch(view, -1) {
		if m[0][1] == '[' && (cell{}).apply(m[1]).bg != "" {
			found = append(found, strconv.Quote(m[0]))
		}
	}
	return found
}
