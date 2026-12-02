package app

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const (
	reverseOn  = "\x1b[7m"
	reverseOff = "\x1b[27m"
)

// mouseDown is a pressed left button. It becomes a mouse selection at the first motion to another cell.
type mouseDown struct {
	x, y       int
	pane       string
	rect       Rect
	selecting  bool
	endX, endY int
	barX       int
}

func (a *Model) mousePress(x, y int) {
	a.ms.down = nil
	pane, rect := a.paneAt(x, y)
	if pane == "" {
		return
	}
	barX := a.barX(pane, rect)
	if x == barX {
		return
	}
	a.ms.down = &mouseDown{x: x, y: y, pane: pane, rect: rect, endX: x, endY: y, barX: barX}
}

func (a *Model) mouseMove(x, y int) {
	d := a.ms.down
	if d == nil {
		return
	}
	x = max(d.rect.X, min(x, d.rect.X+d.rect.W-1))
	y = max(d.rect.Y, min(y, d.rect.Y+d.rect.H-1))
	if !d.selecting && x == d.x && y == d.y {
		return
	}
	d.selecting = true
	d.endX, d.endY = x, y
}

// span returns the cells [from, to) of the selection on the screen row y.
func (d *mouseDown) span(y int) (from, to int, ok bool) {
	x1, y1, x2, y2 := d.x, d.y, d.endX, d.endY
	if y1 > y2 || y1 == y2 && x1 > x2 {
		x1, y1, x2, y2 = x2, y2, x1, y1
	}
	if y < y1 || y > y2 {
		return 0, 0, false
	}
	from, to = d.rect.X, d.rect.X+d.rect.W
	if y == y1 {
		from = x1
	}
	if y == y2 {
		to = x2 + 1
	}
	if d.barX >= 0 {
		to = min(to, d.barX)
	}
	return from, to, from < to
}

func (d *mouseDown) text(frame []string) string {
	var out []string
	for y := d.rect.Y; y < d.rect.Y+d.rect.H; y++ {
		from, to, ok := d.span(y)
		if !ok || y >= len(frame) {
			continue
		}
		out = append(out, strings.TrimRight(cellText(frame[y], from, to), " "))
	}
	s := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// paintMouse shows the mouse selection in reverse video on the lines of the frame.
func (a *Model) paintMouse(lines []string) []string {
	d := a.ms.down
	if d == nil || !d.selecting {
		return lines
	}
	out := make([]string, len(lines))
	copy(out, lines)
	for y := range out {
		if from, to, ok := d.span(y); ok {
			out[y] = reverseCells(out[y], from, to)
		}
	}
	return out
}

// walkCells calls fn for each grapheme with its first cell and its width, and for each escape sequence with a width of 0.
func walkCells(s string, fn func(seq string, x, w int)) {
	var p ansi.Parser
	state, x := byte(0), 0
	for len(s) > 0 {
		seq, w, n, st := ansi.DecodeSequence(s, state, &p)
		state, s = st, s[n:]
		fn(seq, x, w)
		x += w
	}
}

func selected(x, w, from, to int) bool { return x < to && x+w > from }

// cellText returns the plain text of the cells [from, to). A wide character that is half inside counts as inside.
func cellText(s string, from, to int) string {
	var b strings.Builder
	walkCells(s, func(seq string, x, w int) {
		if w > 0 && selected(x, w, from, to) {
			b.WriteString(seq)
		}
	})
	return b.String()
}

func isSGR(seq string) bool {
	return strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m")
}

// reverseCells shows the cells [from, to) of a styled line in reverse video.
func reverseCells(s string, from, to int) string {
	var b strings.Builder
	on := false
	walkCells(s, func(seq string, x, w int) {
		if w == 0 {
			b.WriteString(seq)
			if on && isSGR(seq) {
				b.WriteString(reverseOn)
			}
			return
		}
		sel := selected(x, w, from, to)
		switch {
		case sel && !on:
			b.WriteString(reverseOn)
		case !sel && on:
			b.WriteString(reverseOff)
		}
		on = sel
		b.WriteString(seq)
	})
	if on {
		b.WriteString(reverseOff)
	}
	return b.String()
}
