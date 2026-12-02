package theme

import (
	"image/color"
	"testing"

	"github.com/charmbracelet/colorprofile"
)

func TestDialogControlContrast(t *testing.T) {
	eachTheme(t, func(t *testing.T, name string) {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			for _, v := range variants {
				th := New(name, v.dark, profile)
				view := func(c color.Color) color.Color { return profile.Convert(c) }
				focus, dialog := th.ButtonFocus.GetBackground(), th.Fill(SurfaceDialog).GetBackground()
				var text, quiet lowest
				text.see(contrast(view(th.ButtonFocus.GetForeground()), view(focus)), "focused button")
				text.see(contrast(view(th.ButtonIdle.GetForeground()), view(dialog)), "idle button")
				quiet.see(contrast(view(th.PickerBar.GetForeground()), view(dialog)), "bar on dialog")
				quiet.see(contrast(view(th.PickerMark.GetForeground()), view(dialog)), "mark on dialog")
				quiet.see(contrast(view(th.PickerMark.GetForeground()), view(focus)), "mark on cursor row")
				text.check(t, v.name+" "+profile.String(), "dialog text", floorText)
				quiet.check(t, v.name+" "+profile.String(), "dialog marks", floorQuiet)
				if rgba(focus) == rgba(dialog) {
					t.Errorf("%s: the focused button must differ from the dialog", v.name)
				}
			}
		}
		th := New(name, true, colorprofile.ANSI)
		if !th.ButtonFocus.GetReverse() || !isNone(th.ButtonFocus.GetBackground()) {
			t.Error("unpainted: the focused button must be reverse video with no colour")
		}
	})
}
