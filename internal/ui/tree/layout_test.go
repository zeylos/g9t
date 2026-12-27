package tree

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func cellAt(line string, col int) string {
	x := 0
	for _, r := range line {
		w := text.Width(string(r))
		if x == col && w > 0 {
			return string(r)
		}
		x += w
	}
	return ""
}

func TestDuplicatePathKeepsTheMarkOfTheConflict(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(12, 3)
	m.SetItems([]Item{{"a.go", 'M', MarkStaged}, {"a.go", 'U', MarkUnstaged}})
	if got := rowsOf(t, m)[0]; got != " a.go    U ○" {
		t.Errorf("row %q", got)
	}
}

func TestUnknownMarkKeepsTheLetterLayout(t *testing.T) {
	m := New(theme.Default(true))
	m.SetSize(12, 3)
	m.SetItems([]Item{{"a.go", 'M', Mark(4)}})
	row := view(t, m)
	line := strings.Split(row, "\n")[1]
	if text.Width(line) != 12 || strings.TrimRight(line, " ") != " a.go      M" {
		t.Errorf("row %q, width %d", line, text.Width(line))
	}
}

func TestMarkNeedsOneCellForTheName(t *testing.T) {
	for w := 3; w <= 8; w++ {
		m := New(theme.Default(true))
		m.SetSize(w, 3)
		m.SetItems([]Item{{"ab.go", 'M', MarkStaged}})
		line := strings.Split(view(t, m), "\n")[1]
		id := fmt.Sprintf("width %d row %q", w, line)
		if text.Width(line) != w {
			t.Errorf("%s: cell width %d", id, text.Width(line))
		}
		switch {
		case w < 6:
			if cellAt(line, w-1) != "M" || strings.Contains(line, "●") {
				t.Errorf("%s: want the letter only", id)
			}
			if w >= 4 && strings.TrimSpace(strings.TrimSuffix(line, " M")) == "" {
				t.Errorf("%s: the name is lost", id)
			}
		default:
			if !strings.HasSuffix(strings.TrimRight(line, " "), "M ●") {
				t.Errorf("%s: want the letter and the mark", id)
			}
			if strings.TrimSpace(line[:len(line)-4]) == "" {
				t.Errorf("%s: no cell for the name", id)
			}
		}
	}
}
