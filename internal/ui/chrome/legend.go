// Package chrome draws the fixed parts of the screen around the body: the legend, the separator row, the message row and the one-line input.
package chrome

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

const (
	// LegendRows is the number of rows of the legend. LegendColumns is the most hint columns that it draws.
	LegendRows    = 4
	LegendColumns = 5
	legendGap     = 3
	minValue      = 10
	tinyValue     = 3
)

// Context is one row of the context block of the legend.
type Context struct {
	Label, Value string
	Marked       bool
}

// Hint is one key hint of the legend. Key uses the notation of docs/keys.md.
type Hint struct{ Key, Desc string }

type legendLine struct {
	s    string
	w    int
	fill lipgloss.Style
}

func (l *legendLine) add(s string, st lipgloss.Style) {
	if s == "" {
		return
	}
	l.w += text.Width(s)
	l.s += st.Render(s)
}

func (l *legendLine) padTo(x int) {
	if l.w < x {
		l.s += l.fill.Render(strings.Repeat(" ", x-l.w))
		l.w = x
	}
}

type hintColumn struct {
	keys, descs []string
	keyW, w     int
}

func keyText(k string) string {
	if k == "" {
		return ""
	}
	if len(k) > 1 && strings.HasPrefix(k, "<") && strings.HasSuffix(k, ">") {
		return k
	}
	return "<" + k + ">"
}

// Legend returns 4 lines of width cells: the context block on the left and the columns of key hints on the right.
// A column holds at most 4 hints and the legend draws at most 5 columns. A Hint{} keeps its row and draws nothing. A column without a key takes no width.
func Legend(th *theme.Theme, width int, context []Context, columns [][]Hint) string {
	fill := th.Fill(theme.SurfacePanel)
	rows := make([]legendLine, LegendRows)
	for i := range rows {
		rows[i].fill = fill
	}
	if width > 0 {
		fillLegend(th, width, context, columns, rows)
	}
	lines := make([]string, LegendRows)
	for i := range rows {
		lines[i] = text.FitStyle(rows[i].s, width, fill)
	}
	return strings.Join(lines, "\n")
}

func fillLegend(th *theme.Theme, width int, context []Context, hintColumns [][]Hint, rows []legendLine) {
	if len(context) > LegendRows {
		context = context[:LegendRows]
	}

	var columns []hintColumn
	for _, hs := range hintColumns {
		hs = hs[:min(len(hs), LegendRows)]
		col := hintColumn{keys: make([]string, len(hs)), descs: make([]string, len(hs))}
		used, descW := false, 0
		for i, h := range hs {
			col.keys[i] = keyText(text.Clean(h.Key))
			col.descs[i] = text.Clean(h.Desc)
			used = used || col.keys[i] != ""
			col.keyW = max(col.keyW, text.Width(col.keys[i]))
			descW = max(descW, text.Width(col.descs[i]))
		}
		if used {
			col.w = col.keyW + 1 + descW
			columns = append(columns, col)
		}
	}
	columns = columns[:min(len(columns), LegendColumns)]

	labels := make([]string, len(context))
	values := make([]string, len(context))
	labelW, valueW := 0, 0
	for i, c := range context {
		labels[i] = text.Clean(c.Label)
		values[i] = text.Clean(c.Value)
		labelW = max(labelW, text.Width(labels[i])+1)
		valueW = max(valueW, text.Width(values[i]))
	}

	// The value gives way to the most hint columns that still fit. The first column keeps its place at any width.
	shown, valueMax := 0, max(width-labelW-1, minValue)
	for _, floor := range []int{minValue, tinyValue} {
		for n := len(columns); n > 0 && shown == 0; n-- {
			keysW := 0
			for _, col := range columns[:n] {
				keysW += legendGap + col.w
			}
			vm := max(width-labelW-1-keysW, floor)
			x := 0
			if len(context) > 0 {
				x = labelW + 1 + min(valueW, vm) + legendGap
			}
			if x+keysW-legendGap <= width {
				shown, valueMax = n, vm
			}
		}
	}
	if shown == 0 && len(columns) > 0 {
		shown, context = 1, nil
	}

	ctxW := 0
	for i, c := range context {
		rows[i].add(labels[i]+":", th.Panel(th.LegendLabel))
		rows[i].padTo(labelW + 1)
		st := th.Panel(th.LegendValue)
		if c.Marked {
			st = th.Panel(th.Marked)
		}
		rows[i].add(text.Truncate(values[i], valueMax), st)
		ctxW = max(ctxW, rows[i].w)
	}

	x := 0
	if len(context) > 0 {
		x = ctxW + legendGap
	}
	for _, col := range columns[:shown] {
		for i, key := range col.keys {
			if key == "" {
				continue
			}
			row := &rows[i]
			row.padTo(x)
			row.add(key, th.Panel(th.LegendKey))
			row.padTo(x + col.keyW + 1)
			row.add(col.descs[i], th.Panel(th.LegendDesc))
		}
		x += col.w + legendGap
	}
}
