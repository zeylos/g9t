package diffview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/diff"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/keys"
)

var sizes = [][2]int{{80, 24}, {160, 50}}

const oddDiff = "diff --git a/odd.go b/odd.go\n--- a/odd.go\n+++ b/odd.go\n@@ -1,5 +1,6 @@\n" +
	" package odd\n" +
	"-\tvar a\t= 1\t// tab\n" +
	"+\tvar a\t= 2\t// tab\n" +
	" \tx := \"日本語のテキスト\" // wide\n" +
	" ctl \x01 char\n" +
	"+// A very long line that does not fit in the width of the screen, so the view cuts it with an ellipsis at the right edge of the component. Wide: 日本語日本語日本語日本語日本語日本語日本語日本語日本語日本語日本語\n" +
	" end\n"

func goldenSizes(t *testing.T, name string, setup func(m *Model)) {
	t.Helper()
	for _, s := range sizes {
		t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
			m := New(themeDark())
			m.setContentSize(s[0], s[1])
			m.SetFocused(true)
			setup(m)
			testutil.Golden(t, fmt.Sprintf("%s-%dx%d", name, s[0], s[1]), ansi.Strip(checkFull(t, m)))
		})
	}
}

func TestGolden(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
	}{
		{"full", func(m *Model) { m.SetFile(load(t, "modified"), false) }},
		{"hunks", func(m *Model) {
			m.SetFile(load(t, "modified"), false)
			m.SetFullFile(false, 3)
		}},
		{"added", func(m *Model) { m.SetFile(load(t, "added"), false) }},
		{"deleted", func(m *Model) { m.SetFile(load(t, "deleted"), false) }},
		{"cards", func(m *Model) {
			m.SetFile(load(t, "modified"), false)
			m.SetCards([]Card{
				draft("a", 3, 5, "Return the error. Do not log it here."),
				{ID: "b", Start: 7, End: 7, Label: "L8", Age: "2h", State: review.Sent, Body: "Sent comment\nwith two lines."},
				{ID: "c", Start: 9, End: 11, Label: "L10-12", Age: "3d", State: review.Draft, Flags: []string{"stale", "not in diff"},
					Body: "This comment has a long body that must wrap at the word boundaries of the box, and a verylongwordthatdoesnotfitinsideoneboxlineatall_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx.\n\nLast line."},
			})
		}},
		{"cards-cursor", func(m *Model) {
			m.SetFile(load(t, "modified"), false)
			m.SetCards([]Card{draft("a", 3, 5, "First card."), draft("b", 9, 11, "Second card.\nTwo lines.")})
			m.GoToCard("b")
		}},
		{"cards-hunks", func(m *Model) {
			m.SetFile(load(t, "modified"), false)
			m.SetFullFile(false, 3)
			m.SetCards([]Card{draft("a", 3, 5, "Visible."), draft("b", 80, 82, "A card far from every hunk.")})
		}},
		{"search", func(m *Model) {
			m.SetFile(load(t, "modified"), false)
			m.SetSearch("store")
			m.Handle(keys.NextMatch)
		}},
		{"selection", func(m *Model) {
			m.SetFile(load(t, "modified"), false)
			m.Handle(keys.Select)
			for range 4 {
				m.Handle(keys.Down)
			}
		}},
		{"partial", func(m *Model) { m.SetFile(load(t, "partial"), false) }},
		{"partial-hunks", func(m *Model) {
			m.SetFile(load(t, "partial"), false)
			m.SetFullFile(false, 1)
		}},
		{"binary", func(m *Model) {
			m.SetFile(load(t, "modified"), false)
			m.SetMessage("Binary file")
		}},
		{"empty", func(m *Model) {}},
		{"odd", func(m *Model) { m.SetFile(parse(t, oddDiff), false) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { goldenSizes(t, c.name, c.setup) })
	}
}

func TestGoldenANSI(t *testing.T) {
	setup := func(sel bool) *Model {
		f := load(t, "modified")
		m := newModel(t, 80, 24, f)
		o, n := goSpans(f)
		m.SetHighlight(o, n)
		if sel {
			m.Handle(keys.Select)
			m.Handle(keys.Down)
			m.Handle(keys.Down)
		}
		return m
	}
	t.Run("cursor", func(t *testing.T) {
		m := setup(false)
		testutil.Golden(t, "ansi-cursor-80x24", checkFull(t, m))
	})
	t.Run("cursor-without-focus", func(t *testing.T) {
		m := setup(false)
		m.SetFocused(false)
		testutil.Golden(t, "ansi-cursor-idle-80x24", checkFull(t, m))
	})
	t.Run("selection", func(t *testing.T) {
		m := setup(true)
		testutil.Golden(t, "ansi-selection-80x24", checkFull(t, m))
	})
	t.Run("cursor-is-on-added-line", func(t *testing.T) {
		m := setup(false)
		i, _ := m.CursorLine()
		if k := m.file.Lines[i].Kind; k != diff.Added {
			t.Fatalf("cursor on kind %v", k)
		}
	})
}

func TestNoEOLMarker(t *testing.T) {
	raw := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1,2 +1,2 @@\n x\n-y\n\\ No newline at end of file\n+y\n"
	f := parse(t, raw)
	const marker = "\\ No newline at end of file"
	m := newModel(t, 80, 10, f)
	view := plain(t, m)
	if !strings.Contains(view, "- y "+marker) || strings.Count(view, marker) != 1 {
		t.Fatalf("the marker must follow the removed line only:\n%s", view)
	}
	for _, l := range f.Lines {
		if strings.Contains(l.Text, "No newline") {
			t.Errorf("the marker is in the line text %q", l.Text)
		}
	}
	if n := m.SetSearch("newline"); n != 0 {
		t.Errorf("the search matches the marker in %d lines", n)
	}
	narrow := newModel(t, 14, 10, f)
	if v := plain(t, narrow); !strings.Contains(v, "…") || strings.Contains(v, "file") {
		t.Errorf("marker not cut at a small width:\n%s", v)
	}
}
