package themetest

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var escape = regexp.MustCompile("\x1b\\[([0-9;:]*)m|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")

// cell holds the SGR state that applies to a run of visible text.
type cell struct {
	fg, bg  string
	reverse bool
}

// shown returns the colours that the terminal draws: reverse video swaps them.
func (c cell) shown() (fg, bg string) {
	if c.reverse {
		return c.bg, c.fg
	}
	return c.fg, c.bg
}

// colour reads the colour that starts at args[i]. It returns the colour key, the index of the last parameter that it used, and whether the colour is valid.
func colour(args []string, i int) (string, int, bool) {
	if sub := strings.Split(args[i], ":"); len(sub) > 1 {
		switch {
		case sub[1] == "5" && len(sub) == 3 && sub[2] != "":
			return "5;" + sub[2], i, true
		case sub[1] == "2" && (len(sub) == 5 || len(sub) == 6) && !slices.Contains(sub[len(sub)-3:], ""):
			return "2;" + strings.Join(sub[len(sub)-3:], ";"), i, true
		}
		return "", i, false
	}
	if i+1 >= len(args) {
		return "", i, false
	}
	num := func(j int) (int, bool) {
		n, err := strconv.Atoi(args[j])
		return n, err == nil && n >= 0 && n <= 255
	}
	switch mode, _ := strconv.Atoi(args[i+1]); {
	case mode == 5 && i+2 < len(args):
		if n, ok := num(i + 2); ok {
			return "5;" + strconv.Itoa(n), i + 2, true
		}
	case mode == 2 && i+4 < len(args):
		r, ok1 := num(i + 2)
		g, ok2 := num(i + 3)
		b, ok3 := num(i + 4)
		if ok1 && ok2 && ok3 {
			return "2;" + strconv.Itoa(r) + ";" + strconv.Itoa(g) + ";" + strconv.Itoa(b), i + 4, true
		}
	}
	return "", i, false
}

func (c cell) apply(params string) cell {
	args := strings.Split(params, ";")
	for i := 0; i < len(args); i++ {
		head, _, _ := strings.Cut(args[i], ":")
		n, _ := strconv.Atoi(head)
		switch {
		case n == 0:
			c = cell{}
		case n == 7:
			c.reverse = true
		case n == 27:
			c.reverse = false
		case n == 39:
			c.fg = ""
		case n == 49:
			c.bg = ""
		case n == 38 || n == 48 || n == 58:
			key, end, ok := colour(args, i)
			i = end
			switch {
			case !ok || n == 58:
			case n == 38:
				c.fg = key
			default:
				c.bg = key
			}
		case n >= 30 && n <= 37, n >= 90 && n <= 97:
			c.fg = head
		case n >= 40 && n <= 47, n >= 100 && n <= 107:
			c.bg = head
		}
	}
	return c
}

// visit calls fn with the state of each run of visible text of one line.
func visit(line string, fn func(c cell, s string)) {
	var cur cell
	pos := 0
	for _, m := range escape.FindAllStringSubmatchIndex(line, -1) {
		if s := line[pos:m[0]]; s != "" {
			fn(cur, s)
		}
		pos = m[1]
		if m[2] >= 0 {
			cur = cur.apply(line[m[2]:m[3]])
		}
	}
	if s := line[pos:]; s != "" {
		fn(cur, s)
	}
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

func report(view string, bad func(c cell, s string) bool) []string {
	var out []string
	for i, line := range strings.Split(view, "\n") {
		found := false
		visit(line, func(c cell, s string) { found = found || bad(c, s) })
		if found {
			out = append(out, strconv.Itoa(i+1)+": "+escape.ReplaceAllString(line, ""))
		}
	}
	return out
}
