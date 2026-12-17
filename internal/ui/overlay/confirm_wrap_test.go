package overlay

import (
	"fmt"
	"strings"
	"testing"
)

func TestConfirmWrapsLongLines(t *testing.T) {
	long := "Some of these commits are on the upstream. A normal push will fail."
	word := strings.Repeat("z", 50)
	c := NewConfirm(theTheme(), "Reset?", []string{long, "  " + long, word})
	for _, w := range []int{30, 40, 60} {
		if !c.FitsAll(w, 30) {
			t.Fatalf("width %d: does not fit", w)
		}
		out := plain(c.View(w, 30))
		if strings.Contains(out, "…") {
			t.Errorf("width %d: a line is cut:\n%s", w, out)
		}
		flat := strings.Join(strings.Fields(strings.ReplaceAll(out, "│", " ")), " ")
		if !strings.Contains(flat, strings.Join(strings.Fields(long), " ")) {
			t.Errorf("width %d: the text is lost:\n%s", w, out)
		}
		if got := strings.Count(strings.ReplaceAll(out, "\n", ""), "z"); got != len(word) {
			t.Errorf("width %d: %d letters of the long word, want %d", w, got, len(word))
		}
	}
}

func TestConfirmFitsAllCountsWrappedRows(t *testing.T) {
	long := strings.Repeat("word ", 20)
	c := NewConfirm(theTheme(), "T", []string{long})
	if !c.FitsAll(120, 5) {
		t.Error("two rows must fit in 5 rows")
	}
	if c.FitsAll(120, 3) || c.FitsAll(30, 5) {
		t.Error("the rows do not fit")
	}
	w, h := c.Size(30, 40)
	if c.FitsAll(30, h-5) || !c.FitsAll(30, h-4) || w != 30 {
		t.Errorf("size %dx%d is not the exact need", w, h)
	}
}

func TestConfirmListAdaptsToHeight(t *testing.T) {
	items := make([]string, 9)
	for i := range items {
		items[i] = fmt.Sprintf("  item %d", i+1)
	}
	c := NewConfirmList(theTheme(), "T", []string{"head"}, items, []string{"tail one", "tail two"}, 5)
	fixed := 6
	for h := fixed + 1; h <= 30; h++ {
		if !c.FitsAll(60, h) {
			t.Fatalf("height %d: does not fit", h)
		}
		out := plain(c.View(60, h))
		want := min(h-fixed, 5)
		if got := strings.Count(out, "item "); got != want {
			t.Errorf("height %d: %d items, want %d:\n%s", h, got, want, out)
		}
		for _, w := range []string{"head", "tail one", "tail two", fmt.Sprintf("and %d more", 9-want)} {
			if !strings.Contains(out, w) {
				t.Errorf("height %d: lacks %q:\n%s", h, w, out)
			}
		}
	}
	if c.FitsAll(60, fixed) {
		t.Error("the minimum form needs 1 item and the more line")
	}
}

func TestConfirmRefusedWhenButtonsDoNotFit(t *testing.T) {
	c := NewConfirm(theTheme(), "Stop?", nil)
	for w := 1; w < 10; w++ {
		if c.FitsAll(w, 30) {
			t.Errorf("width %d: the box fits and cuts the buttons", w)
		}
		if gw, gh := c.Size(w, 30); gw != 0 || gh != 0 {
			t.Errorf("width %d: size %dx%d, want 0x0", w, gw, gh)
		}
	}
	if !c.FitsAll(10, 30) {
		t.Error("width 10: the box does not fit")
	}
	if out := plain(c.View(10, 30)); !strings.Contains(out, "No") || !strings.Contains(out, "Yes") {
		t.Errorf("width 10: a button is cut:\n%s", out)
	}
}

func TestConfirmListKeepsTheRequiredItems(t *testing.T) {
	items := make([]string, 9)
	for i := range items {
		items[i] = fmt.Sprintf("  item %d", i+1)
	}
	c := NewConfirmList(theTheme(), "T", []string{"head"}, items, []string{"tail"}, 5).WithRequired(7, "more with no change")
	out := plain(c.View(60, 30))
	if got := strings.Count(out, "item "); got != 7 || !strings.Contains(out, "and 2 more with no change") {
		t.Errorf("%d items:\n%s", got, out)
	}
	if !c.FitsAll(60, 30) || c.FitsAll(60, 8) {
		t.Error("FitsAll must need the room for the required items")
	}
}
