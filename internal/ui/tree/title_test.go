package tree

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/text"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

// referenceTitleLine is the reference drawing of a plain title line.
func (m *Model) referenceTitleLine() string {
	tail := ""
	if m.loading && m.width >= text.Width(loadingTail) {
		tail = loadingTail
	}
	w := m.width - text.Width(tail)
	label := " " + text.Clean(m.title)
	var line string
	if lw := text.Width(label); lw+2 <= w {
		line = m.th.Pane(m.th.TreeTitle).Render(label) + m.th.Pane(m.th.TreeGuide).Render(" "+strings.Repeat("─", w-lw-1))
	} else {
		line = m.th.Pane(m.th.TreeTitle).Render(text.Fit(label, w))
	}
	if tail != "" {
		line += m.th.Pane(m.th.TableDim).Render(tail)
	}
	return line
}

func styledCells(line string) string {
	var out []string
	for _, r := range themetest.Runs(line) {
		for _, ch := range r.Text {
			out = append(out, fmt.Sprintf("%c|%s|%s", ch, r.FG, r.BG))
		}
	}
	return strings.Join(out, ",")
}

var plainTitles = []string{"Commit a1b2c3d", "Base main", "Base 主分支名字很长的", "#12", "Base feat/x", "ab中文cd", "x", ""}

func TestPlainTitleLineMatchesReference(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI} {
		for _, title := range plainTitles {
			for width := 0; width <= 40; width++ {
				for _, loading := range []bool{false, true} {
					m := New(theme.New("github", true, profile))
					m.SetSize(width, 4)
					m.SetItems(items("a.txt:M"))
					m.SetTitle(title)
					m.SetLoading(loading)
					got, want := m.titleLine(), m.referenceTitleLine()
					if styledCells(got) != styledCells(want) {
						t.Errorf("%v %q width %d loading %v:\n got %q\nwant %q", profile, title, width, loading, got, want)
					}
				}
			}
		}
	}
}

func TestTitlesFillTheWidthAndShowAnEllipsisWhenCut(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI} {
		for _, title := range append(plainTitles, "") {
			for tabs := 0; tabs < 3; tabs++ {
				for width := 0; width <= 40; width++ {
					for _, loading := range []bool{false, true} {
						m := New(theme.New("github", true, profile))
						m.SetSize(width, 4)
						m.SetItems(items("a.txt:M"))
						m.SetTitle(title)
						if tabs < 2 {
							m.SetTabs(testTabs, tabs)
						}
						m.SetLoading(loading)
						line := ansi.Strip(m.titleLine())
						if text.Width(line) != width {
							t.Fatalf("%v %q tabs %d width %d loading %v: width %d %q", profile, title, tabs, width, loading, text.Width(line), line)
						}
						if tabs < 2 || title == "" || width == 0 || (loading && width == text.Width(loadingTail)) {
							continue
						}
						body := strings.TrimRight(strings.TrimSuffix(line, "(loading)"), " ─")
						if text.Width(" "+title) > text.Width(body) && !strings.Contains(line, "…") {
							t.Errorf("%v %q width %d loading %v: hidden text with no ellipsis: %q", profile, title, width, loading, line)
						}
					}
				}
			}
		}
	}
}
