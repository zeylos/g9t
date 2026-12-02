package overlay

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/ui/theme"
)

func TestStopQuestionNamesTheButtons(t *testing.T) {
	c := NewConfirm(theTheme(), "Stop Push?", nil).AsStop()
	if !c.FitsAll(40, 10) {
		t.Fatal("the stop question does not fit")
	}
	out := plain(c.View(40, 10))
	if !strings.Contains(out, "Stop") || !strings.Contains(out, "Continue") || strings.Contains(out, "esc") {
		t.Errorf("wrong buttons or an esc hint:\n%s", out)
	}
	if c.FitsAll(16, 10) || !c.FitsAll(17, 10) {
		t.Error("the buttons need 17 cells")
	}
}

func TestConfirmLabels(t *testing.T) {
	c := NewConfirm(theTheme(), "Reset?", nil).WithLabels("Reset", "Keep")
	out := plain(c.View(60, 10))
	if !strings.Contains(out, "Keep") || !strings.Contains(out, "Reset") || strings.Contains(out, "Yes") {
		t.Errorf("custom labels are missing:\n%s", out)
	}
	stop := NewConfirm(theTheme(), "Stop?", nil).WithLabels("Halt", "").AsStop()
	out = plain(stop.View(60, 10))
	if !strings.Contains(out, "Halt") || !strings.Contains(out, "Continue") {
		t.Errorf("the caller label must win over the stop label:\n%s", out)
	}
	notice := plain(NewConfirm(theTheme(), "Done", []string{"ok"}).AsNotice().View(60, 10))
	if !strings.Contains(notice, "OK") || strings.Contains(notice, "No") {
		t.Errorf("a notice has one OK button:\n%s", notice)
	}
}

func TestConfirmFocusMoves(t *testing.T) {
	for _, key := range []string{"<Left>", "<Right>", "<Tab>", "<S-Tab>", "h", "l"} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI} {
			th := theme.New("github", true, profile)
			c := NewConfirm(th, "Delete?", nil)
			start := focusedButton(t, c, th)
			if start != "No" {
				t.Fatalf("%s: the focus starts on %q, want No", key, start)
			}
			if c.Update(press(key)) != Pending {
				t.Errorf("%s: a focus key must be pending", key)
			}
			if got := focusedButton(t, c, th); got != "Yes" {
				t.Errorf("%s: the focus is on %q, want Yes", key, got)
			}
			c.Update(press(key))
			if got := focusedButton(t, c, th); got != "No" {
				t.Errorf("%s: the second press leaves the focus on %q, want No", key, got)
			}
		}
	}
	th := theme.Default(true)
	if got := focusedButton(t, NewConfirm(th, "Stop?", nil).AsStop(), th); got != "Stop" {
		t.Errorf("a stop question starts on %q, want Stop", got)
	}
}

// focusedButton names the button that the view draws with the focus style.
func focusedButton(t *testing.T, c *Confirm, th *theme.Theme) string {
	t.Helper()
	yes, no := c.labels()
	open, shut := " ", " "
	if !th.Painted() {
		open, shut = "[", "]"
	}
	focus := th.ButtonFocus.Render(open + yes + shut)
	other := th.ButtonFocus.Render(open + no + shut)
	view := c.View(60, 10)
	switch {
	case strings.Contains(view, focus) && !strings.Contains(view, other):
		return yes
	case strings.Contains(view, other) && !strings.Contains(view, focus):
		return no
	}
	t.Fatalf("no single focused button:\n%q", view)
	return ""
}

func TestUnpaintedFocusShowsWithoutStyle(t *testing.T) {
	th := theme.New("github", true, colorprofile.ANSI)
	c := NewConfirm(th, "Discard?", nil).WithLabels("Discard", "Cancel")
	focused := func() string {
		out := plain(c.View(80, 30))
		switch {
		case strings.Contains(out, "[Cancel]") && strings.Contains(out, " Discard "):
			return "no"
		case strings.Contains(out, "[Discard]") && strings.Contains(out, " Cancel "):
			return "yes"
		}
		t.Fatalf("no single focused button in:\n%s", out)
		return ""
	}
	if got := focused(); got != "no" {
		t.Errorf("focus before Tab is %s, want no", got)
	}
	c.Update(press("<Tab>"))
	if got := focused(); got != "yes" {
		t.Errorf("focus after Tab is %s, want yes", got)
	}
}
