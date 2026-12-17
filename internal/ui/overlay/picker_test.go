package overlay

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/theme"
)

func themeItems() []PickerItem {
	return []PickerItem{{"oc-dark", "opencode · dark"}, {"oc-light", "opencode · light"}, {"gh-dark", "github · dark"}, {"gh-light", "github · light"}}
}

func TestPickerMovesAndWraps(t *testing.T) {
	p := NewPicker(theTheme(), "Themes", themeItems(), "gh-dark")
	if p.Selected() != "gh-dark" {
		t.Fatalf("the cursor starts on %q, want the current item", p.Selected())
	}
	for _, tc := range []struct {
		key  string
		want PickerEvent
		id   string
	}{
		{"j", PickerMoved, "gh-light"}, {"<Down>", PickerMoved, "oc-dark"}, {"<C-n>", PickerMoved, "oc-light"},
		{"k", PickerMoved, "oc-dark"}, {"<Up>", PickerMoved, "gh-light"}, {"<C-p>", PickerMoved, "gh-dark"},
		{"g", PickerMoved, "oc-dark"}, {"g", PickerNone, "oc-dark"}, {"<Home>", PickerNone, "oc-dark"},
		{"G", PickerMoved, "gh-light"}, {"G", PickerNone, "gh-light"}, {"<End>", PickerNone, "gh-light"},
		{"<Home>", PickerMoved, "oc-dark"}, {"<End>", PickerMoved, "gh-light"},
		{"x", PickerNone, "gh-light"}, {"<Tab>", PickerNone, "gh-light"}, {"J", PickerNone, "gh-light"},
		{"<CR>", PickerChosen, "gh-light"}, {"<Esc>", PickerCancelled, "gh-light"}, {"q", PickerCancelled, "gh-light"},
	} {
		if got := p.Update(press(tc.key)); got != tc.want {
			t.Errorf("%s: event %d, want %d", tc.key, got, tc.want)
		}
		if p.Selected() != tc.id {
			t.Errorf("%s: selected %q, want %q", tc.key, p.Selected(), tc.id)
		}
	}
	if p.Update(nil) != PickerNone {
		t.Error("a message that is not a key must give PickerNone")
	}
}

func TestPickerWithOneItemOrNone(t *testing.T) {
	one := NewPicker(theTheme(), "T", []PickerItem{{"a", "A"}}, "zzz")
	if one.Update(press("j")) != PickerNone || one.Update(press("k")) != PickerNone || one.Selected() != "a" {
		t.Error("one item: no move is possible")
	}
	none := NewPicker(theTheme(), "T", nil, "")
	for _, k := range []string{"j", "k", "g", "G", "<CR>"} {
		if none.Update(press(k)) != PickerNone {
			t.Errorf("no items: %s must give PickerNone", k)
		}
	}
	if none.Selected() != "" {
		t.Error("no items: nothing is selected")
	}
	if w, h := none.Size(80, 20); w != 0 || h != 0 || none.View(80, 20) != "" {
		t.Error("no items: nothing shows")
	}
}

func TestPickerShowsMarkAndCursor(t *testing.T) {
	p := NewPicker(theTheme(), "Themes", themeItems(), "gh-dark")
	rows := strings.Split(plain(p.View(80, 20)), "\n")
	var marked, cursor []string
	labelCols := map[int]bool{}
	for _, r := range rows {
		if strings.Contains(r, "▪") {
			marked = append(marked, r)
		}
		if strings.Contains(r, "┃") {
			cursor = append(cursor, r)
		}
		if i := strings.Index(r, " · "); i >= 0 {
			labelCols[len([]rune(r[:i]))-len([]rune(strings.Fields(r[:i])[len(strings.Fields(r[:i]))-1]))] = true
		}
	}
	if len(marked) != 1 || !strings.Contains(marked[0], "github · dark") {
		t.Errorf("the mark is on %q, want one row with github · dark", marked)
	}
	if len(cursor) != 1 || !strings.Contains(cursor[0], "github · dark") || !strings.HasPrefix(cursor[0], "┃") {
		t.Errorf("the bar is on %q, want the first cell of github · dark", cursor)
	}
	if len(labelCols) != 1 {
		t.Errorf("the labels start in %d columns, want 1:\n%s", len(labelCols), strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[1], "Themes") || !strings.Contains(rows[1], "esc") {
		t.Errorf("the title row lacks the title or esc: %q", rows[1])
	}
	p.Update(press("j"))
	if out := plain(p.View(80, 20)); !strings.Contains(out, "┃") || strings.Count(out, "▪") != 1 {
		t.Errorf("the mark must stay on the current item when the cursor moves:\n%s", out)
	}
}

func TestPickerHideMarkKeepsTheCursorStart(t *testing.T) {
	p := NewPicker(theTheme(), "Remotes", themeItems(), "gh-dark").HideMark()
	out := plain(p.View(80, 20))
	if strings.Contains(out, "▪") || p.Selected() != "gh-dark" || !strings.Contains(out, "┃") {
		t.Errorf("selected %q:\n%s", p.Selected(), out)
	}
}

func TestPickerScrollsWithSmallHeight(t *testing.T) {
	items := make([]PickerItem, 10)
	for i := range items {
		items[i] = PickerItem{fmt.Sprint("id", i), fmt.Sprint("item ", i)}
	}
	p := NewPicker(theTheme(), "T", items, "id0")
	visible := func(h int) (first, last int, cursor string) {
		t.Helper()
		first, last = -1, -1
		for _, r := range strings.Split(plain(p.View(40, h)), "\n") {
			var n int
			if i := strings.Index(r, "item "); i >= 0 {
				fmt.Sscan(r[i+5:], &n)
				if first < 0 {
					first = n
				}
				last = n
				if strings.Contains(r, "┃") {
					cursor = fmt.Sprint(n)
				}
			}
		}
		return
	}
	if w, h := p.Size(40, 5); w == 0 || h != 5 {
		t.Fatalf("size %dx%d, want height 5", w, h)
	}
	if f, l, c := visible(5); f != 0 || l != 3 || c != "0" {
		t.Errorf("start: rows %d-%d, cursor %q", f, l, c)
	}
	for range 4 {
		p.Update(press("j"))
	}
	if f, l, c := visible(5); f != 1 || l != 4 || c != "4" {
		t.Errorf("after 4 moves: rows %d-%d, cursor %q, want 1-4 and 4", f, l, c)
	}
	p.Update(press("G"))
	if f, l, c := visible(5); f != 6 || l != 9 || c != "9" {
		t.Errorf("last: rows %d-%d, cursor %q", f, l, c)
	}
	p.Update(press("k"))
	if f, l, c := visible(5); f != 6 || l != 9 || c != "8" {
		t.Errorf("one up: rows %d-%d, cursor %q, want no scroll", f, l, c)
	}
	p.Update(press("g"))
	if f, l, c := visible(3); f != 0 || l != 1 || c != "0" {
		t.Errorf("height 3: rows %d-%d, cursor %q", f, l, c)
	}
	if w, h := p.Size(40, 1); w != 0 || h != 0 {
		t.Errorf("height 1: %dx%d, want 0x0", w, h)
	}
	if w, h := p.Size(40, 2); w == 0 || h != 2 {
		t.Errorf("height 2: %dx%d, want the title and one row", w, h)
	}
}

func TestPickerAndConfirmWidthWithWideRunes(t *testing.T) {
	wide := "日本語の長いラベル日本語の長いラベル"
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI} {
		th := theme.New("opencode", true, profile)
		p := NewPicker(th, wide, []PickerItem{{"a", wide}, {"b", "x"}, {"c", "👩‍💻 " + wide}}, "b")
		c := NewConfirm(th, wide, []string{wide}).WithLabels("削除する日本語", "やめる")
		n := NewConfirm(th, wide, nil).AsNotice().WithLabels("了解", "")
		for h := 0; h <= 14; h++ {
			for w := 0; w <= 80; w++ {
				for name, v := range map[string]interface {
					Size(int, int) (int, int)
					View(int, int) string
				}{"picker": p, "confirm": c, "notice": n} {
					sw, sh := v.Size(w, h)
					if sw > w || sh > h {
						t.Fatalf("%s %dx%d: size %dx%d", name, w, h, sw, sh)
					}
					checkGeometry(t, fmt.Sprintf("%s %v %dx%d", name, profile, w, h), v.View(w, h), sw, sh)
				}
			}
		}
	}
}

func TestPickerSetTheme(t *testing.T) {
	p := NewPicker(theTheme(), "T", themeItems(), "")
	dark := p.View(40, 12)
	p.SetTheme(theme.Default(false))
	if p.View(40, 12) == dark {
		t.Error("the new theme must change the styles")
	}
}

func TestRenderedDialogs(t *testing.T) {
	th := theTheme()
	discard := NewConfirm(th, "Discard?", []string{"internal/forge/gitlab.go", "12 added lines, 3 removed lines"}).WithLabels("Discard", "Cancel")
	stop := NewConfirm(th, "Stop the push?", []string{"The push is running."}).AsStop()
	pick := NewPicker(th, "Themes", themeItems(), "gh-dark")
	pick.Update(press("g"))
	unpainted := theme.New("github", true, colorprofile.ANSI)
	for name, view := range map[string]string{
		"confirm_discard":   discard.View(80, 30),
		"confirm_stop":      stop.View(80, 30),
		"confirm_unpainted": NewConfirm(unpainted, "Discard?", []string{"internal/forge/gitlab.go"}).View(80, 30),
		"picker_themes":     pick.View(80, 30),
		"picker_unpainted":  NewPicker(unpainted, "Themes", themeItems(), "gh-dark").View(80, 30),
	} {
		testutil.Golden(t, name, plain(view)+"\n")
	}
}

func TestPickerWithMaxWidthGrowsPastTheDialogWidth(t *testing.T) {
	label := strings.Repeat("x", 90)
	items := []PickerItem{{"a", label}}
	narrow := NewPicker(theTheme(), "Title", items, "a")
	wide := NewPicker(theTheme(), "Title", items, "a").WithMaxWidth(100)
	nw, _ := narrow.Size(160, 20)
	ww, _ := wide.Size(160, 20)
	if nw > panelMaxWidth || ww <= panelMaxWidth || ww > 100 {
		t.Errorf("widths %d and %d", nw, ww)
	}
	if room := wide.LabelRoom(160); room < 90 {
		t.Errorf("room %d does not fit the label", room)
	}
	if room := wide.LabelRoom(50); room >= 50 || room <= 0 {
		t.Errorf("room %d in 50 cells", room)
	}
	if !strings.Contains(wide.View(160, 20), label) {
		t.Error("the wide picker cuts the label")
	}
}
