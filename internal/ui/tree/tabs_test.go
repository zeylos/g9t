package tree

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
)

var testTabs = []string{"Unstaged - 1", "Staged - 2"}

func tabsModel(width int, profile colorprofile.Profile, active int) *Model {
	m := New(theme.New("github", true, profile))
	m.SetSize(width, 4)
	m.SetItems(items("a.txt:M"))
	m.SetTabs(testTabs, active)
	return m
}

func titleOf(t *testing.T, m *Model) string {
	t.Helper()
	return strings.Split(view(t, m), "\n")[0]
}

func TestTabsShowBothViewsInThePaintedTitle(t *testing.T) {
	for active := range testTabs {
		title := titleOf(t, tabsModel(40, colorprofile.TrueColor, active))
		if !strings.HasPrefix(title, " Unstaged - 1   Staged - 2 ─") {
			t.Errorf("active %d: title %q", active, title)
		}
	}
}

func TestTabsStyleTheActiveTabAndDimTheOther(t *testing.T) {
	cell := func(raw, word string) string {
		i := strings.Index(raw, word)
		if i < 0 {
			t.Fatalf("no %q in %q", word, raw)
		}
		return raw[strings.LastIndex(raw[:i], "\x1b["):i]
	}
	first := strings.Split(tabsModel(40, colorprofile.TrueColor, 0).View(), "\n")[0]
	second := strings.Split(tabsModel(40, colorprofile.TrueColor, 1).View(), "\n")[0]
	if cell(first, "Unstaged - 1") == cell(second, "Unstaged - 1") {
		t.Error("the style of the tab 1 does not change with the active tab")
	}
	if cell(first, "Unstaged - 1") == cell(first, "Staged - 2") {
		t.Error("the two tabs have the same style")
	}
	if cell(first, "Unstaged - 1") != cell(second, "Staged - 2") {
		t.Errorf("the active tab does not have the same style in both positions: %q and %q", cell(first, "Unstaged - 1"), cell(second, "Staged - 2"))
	}
}

func TestTabsHaveBracketsWithoutPaintedColours(t *testing.T) {
	cases := []struct {
		active int
		want   string
	}{
		{0, "[Unstaged - 1]  Staged - 2"},
		{1, " Unstaged - 1  [Staged - 2]"},
	}
	for _, c := range cases {
		m := tabsModel(40, colorprofile.ANSI, c.active)
		if title := strings.TrimRight(strings.SplitN(titleOf(t, m), "─", 2)[0], " "); title != c.want {
			t.Errorf("active %d: title %q, want %q", c.active, title, c.want)
		}
	}
}

func TestTabsAreCutWhenTheTreeIsTooNarrow(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI} {
		for width := 0; width <= 28; width++ {
			for active := range testTabs {
				m := tabsModel(width, profile, active)
				m.SetLoading(width%2 == 0)
				m.View()
				if width == 0 {
					continue
				}
				for i, line := range strings.Split(m.View(), "\n") {
					if w := text.Width(line); w != width {
						t.Fatalf("width %d line %d has width %d", width, i, w)
					}
				}
			}
		}
	}
	title := titleOf(t, tabsModel(18, colorprofile.TrueColor, 0))
	if !strings.Contains(title, "…") || !strings.HasPrefix(title, " Unstaged - 1") {
		t.Errorf("title %q", title)
	}
}

func TestTabsKeepTheLoadingTail(t *testing.T) {
	m := tabsModel(40, colorprofile.TrueColor, 1)
	m.SetLoading(true)
	if title := titleOf(t, m); !strings.HasSuffix(title, "(loading)") || !strings.HasPrefix(title, " Unstaged - 1   Staged - 2 ─") {
		t.Errorf("title %q", title)
	}
}

func TestSetTitleRemovesTheTabs(t *testing.T) {
	m := tabsModel(40, colorprofile.TrueColor, 0)
	m.SetTitle("Commit a1b2c3d")
	if title := titleOf(t, m); !strings.HasPrefix(title, " Commit a1b2c3d ─") || strings.Contains(title, "Unstaged") {
		t.Errorf("title %q", title)
	}
}

func TestTabsAreCutWithAnEllipsisAtEachWidth(t *testing.T) {
	full := map[colorprofile.Profile][2]string{
		colorprofile.TrueColor: {" Unstaged - 1   Staged - 2", " Unstaged - 1   Staged - 2"},
		colorprofile.ANSI:      {"[Unstaged - 1]  Staged - 2", " Unstaged - 1  [Staged - 2]"},
	}
	for profile, texts := range full {
		for width := 1; width <= 32; width++ {
			for active := range testTabs {
				for _, loading := range []bool{false, true} {
					m := tabsModel(width, profile, active)
					m.SetLoading(loading)
					title := titleOf(t, m)
					if text.Width(title) != width {
						t.Fatalf("width %d: title width %d", width, text.Width(title))
					}
					body := strings.TrimSuffix(title, "(loading)")
					body = strings.TrimRight(body, " ─")
					if body != texts[active] && !strings.HasSuffix(body, "…") {
						t.Errorf("profile %v width %d active %d loading %v: title %q hides text with no ellipsis", profile, width, active, loading, title)
					}
				}
			}
		}
	}
}

func TestTabsKeepTheBracketsOfTheActiveTabWhenVisible(t *testing.T) {
	m := tabsModel(27, colorprofile.ANSI, 1)
	m.SetLoading(true)
	if title := titleOf(t, m); !strings.Contains(title, "[Staged - 2]") && !strings.Contains(title, "…") {
		t.Errorf("title %q", title)
	}
	m = tabsModel(20, colorprofile.ANSI, 0)
	m.SetLoading(true)
	if title := titleOf(t, m); !strings.HasPrefix(title, "[Unstaged - 1]") && !strings.Contains(title, "…") {
		t.Errorf("title %q", title)
	}
}
