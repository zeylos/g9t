package diffview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func TestForcedStyleLeavesNoHole(t *testing.T) {
	f := fileOf(" a", " b", "-c", "+d", "@@ gap", " e", "+f", " g", " h", " i", " j")
	for _, dark := range []bool{true, false} {
		m := New(theme.New("github", dark, colorprofile.TrueColor))
		m.setContentSize(40, 30)
		m.SetFocused(true)
		m.SetFile(f, false)
		m.SetCards([]Card{draft("a", 3, 3, "Body of the card.\nSecond."), {ID: "b", Start: 6, End: 6, State: review.Sent, Flags: []string{"stale"}, Body: "x"}})
		m.Handle(keys.Down)
		m.Handle(keys.Down)
		for _, focused := range []bool{true, false} {
			m.SetFocused(focused)
			if bad := themetest.Unpainted(check(t, m)); len(bad) != 0 {
				t.Errorf("dark=%v focused=%v: unpainted cells:\n%s", dark, focused, strings.Join(bad, "\n"))
			}
		}
	}
}

func TestReadOnlyCardBorder(t *testing.T) {
	f := fileOf(" a", " b", " c", " d")
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI} {
		m := New(theme.New("github", true, profile))
		m.setContentSize(40, 20)
		m.SetFile(f, false)
		m.SetCards([]Card{
			{ID: "mine", Start: 0, End: 0, State: review.Draft, Body: "mine"},
			{ID: "thread", Start: 2, End: 2, Label: "thread · L3 · bob", Body: "theirs", ReadOnly: true},
		})
		edge := func(marker string) string {
			for _, l := range strings.Split(m.View(), "\n") {
				if strings.Contains(ansi.Strip(l), marker) {
					return l[:strings.Index(l, "╭")]
				}
			}
			t.Fatalf("no card row with %q", marker)
			return ""
		}
		if edge("draft") == edge("thread") {
			t.Errorf("profile %v: the card of a thread has the border of a card of the user", profile)
		}
	}
}
