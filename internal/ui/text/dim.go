package text

import (
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// DimKeep is the part of a colour that stays under a black layer with an alpha of 150 out of 255.
const DimKeep = 105.0 / 255.0

var xterm16 = [16][3]uint8{
	{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
	{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
}

var cubeLevels = [6]uint8{0, 95, 135, 175, 215, 255}

func indexRGB(n int) [3]uint8 {
	switch {
	case n < 16:
		return xterm16[n]
	case n < 232:
		n -= 16
		return [3]uint8{cubeLevels[n/36], cubeLevels[n/6%6], cubeLevels[n%6]}
	}
	g := uint8(8 + 10*(n-232))
	return [3]uint8{g, g, g}
}

// Dim returns the line with each foreground and background colour moved towards black. Each channel is multiplied by keep.
func Dim(line string, keep float64) string {
	if !strings.Contains(line, "\x1b[") {
		return line
	}
	var b strings.Builder
	b.Grow(len(line) + 16)
	var p ansi.Parser
	state := byte(0)
	for rest := line; len(rest) > 0; {
		seq, _, n, st := ansi.DecodeSequence(rest, state, &p)
		state, rest = st, rest[n:]
		if len(seq) > 3 && seq[0] == '\x1b' && seq[1] == '[' && seq[len(seq)-1] == 'm' {
			if out, ok := dimSGR(seq[2:len(seq)-1], keep); ok {
				b.WriteString(out)
				continue
			}
		}
		b.WriteString(seq)
	}
	return b.String()
}

// dimSGR rewrites the parameters of one SGR sequence. It returns false when the sequence has no colour to change.
func dimSGR(params string, keep float64) (string, bool) {
	for i := 0; i < len(params); i++ {
		if c := params[i]; c != ';' && c != ':' && (c < '0' || c > '9') {
			return "", false
		}
	}
	args := strings.Split(params, ";")
	var out strings.Builder
	out.WriteString("\x1b[")
	changed := false
	emit := func(s string) {
		if out.Len() > 2 {
			out.WriteByte(';')
		}
		out.WriteString(s)
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		head, _, colon := strings.Cut(a, ":")
		n, err := strconv.Atoi(head)
		if err != nil {
			emit(a)
			continue
		}
		switch {
		case n >= 30 && n <= 37 && !colon:
			emit(dimColour(38, indexRGB(n-30), keep))
			changed = true
		case n >= 90 && n <= 97 && !colon:
			emit(dimColour(38, indexRGB(n-90+8), keep))
			changed = true
		case n >= 40 && n <= 47 && !colon:
			emit(dimColour(48, indexRGB(n-40), keep))
			changed = true
		case n >= 100 && n <= 107 && !colon:
			emit(dimColour(48, indexRGB(n-100+8), keep))
			changed = true
		case n == 58 && !colon:
			_, last, ok := readColour(args, i)
			if !ok {
				last = i
			}
			for ; i <= last; i++ {
				emit(args[i])
			}
			i--
		case n == 38 || n == 48:
			rgb, last, ok := readColour(args, i)
			if !ok {
				for _, r := range args[i:] {
					emit(r)
				}
				i = len(args)
				break
			}
			emit(dimColour(n, rgb, keep))
			changed = true
			i = last
		default:
			emit(a)
		}
	}
	if !changed {
		return "", false
	}
	out.WriteByte('m')
	return out.String(), true
}

// readColour reads the colour after the parameter args[i]. It returns the colour and the index of the last parameter used.
func readColour(args []string, i int) ([3]uint8, int, bool) {
	if sub := strings.Split(args[i], ":"); len(sub) > 1 {
		switch {
		case sub[1] == "5" && len(sub) == 3:
			if v, ok := channel(sub[2]); ok {
				return indexRGB(int(v)), i, true
			}
		case sub[1] == "2" && (len(sub) == 5 || len(sub) == 6):
			t := sub[len(sub)-3:]
			r, ok1 := channel(t[0])
			g, ok2 := channel(t[1])
			b, ok3 := channel(t[2])
			if ok1 && ok2 && ok3 {
				return [3]uint8{r, g, b}, i, true
			}
		}
		return [3]uint8{}, i, false
	}
	if i+2 < len(args) && args[i+1] == "5" {
		if v, ok := channel(args[i+2]); ok {
			return indexRGB(int(v)), i + 2, true
		}
	}
	if i+4 < len(args) && args[i+1] == "2" {
		r, ok1 := channel(args[i+2])
		g, ok2 := channel(args[i+3])
		b, ok3 := channel(args[i+4])
		if ok1 && ok2 && ok3 {
			return [3]uint8{r, g, b}, i + 4, true
		}
	}
	return [3]uint8{}, i, false
}

func channel(s string) (uint8, bool) {
	v, err := strconv.Atoi(s)
	return uint8(v), err == nil && v >= 0 && v <= 255
}

func dimColour(base int, rgb [3]uint8, keep float64) string {
	d := func(v uint8) string { return strconv.Itoa(int(math.Round(float64(v) * keep))) }
	return strconv.Itoa(base) + ";2;" + d(rgb[0]) + ";" + d(rgb[1]) + ";" + d(rgb[2])
}
