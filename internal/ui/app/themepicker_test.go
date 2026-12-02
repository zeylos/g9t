package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/ui/keys"
	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func pickerHarness(t *testing.T) (*harness, *pickerState) {
	t.Helper()
	h := diffHarness(t, shortRepo(t))
	h.command("theme")
	ps, ok := h.a.input.(*pickerState)
	if !ok {
		t.Fatalf("input = %T, want the theme picker:\n%s", h.a.input, h.screen())
	}
	return h, ps
}

func wantBodyInFrame(t *testing.T, h *harness, name string, dark bool) {
	t.Helper()
	view, faults := h.frame()
	if len(faults) > 0 {
		t.Fatal(faults)
	}
	want := bgKey(theme.New(name, dark, h.a.profile).Fill(theme.SurfaceBody).GetBackground(), 1)
	if !strings.Contains(strings.Join(themetest.Backgrounds(view), ","), want) {
		t.Errorf("the frame lacks the body colour %s of %s dark=%v", want, name, dark)
	}
	if holes := themetest.Unpainted(view); len(holes) > 0 {
		t.Errorf("cells without a background: %v", holes[:min(3, len(holes))])
	}
}

func TestThemeCommandOpensPicker(t *testing.T) {
	t.Parallel()
	h, ps := pickerHarness(t)
	if got := ps.p.Selected(); got != "github auto" {
		t.Errorf("the cursor starts on %q, want the present theme", got)
	}
	if h.message() != "" {
		t.Errorf("message %q", h.message())
	}
	var labels []string
	for _, it := range themeItems() {
		labels = append(labels, it.Label)
	}
	want := "opencode · dark|opencode · light|opencode · auto|github · dark|github · light|github · auto"
	if strings.Join(labels, "|") != want {
		t.Errorf("rows %q, want %q", strings.Join(labels, "|"), want)
	}
	s := h.screen()
	for _, l := range strings.Split(want, "|") {
		if !strings.Contains(s, l) {
			t.Errorf("the screen lacks %q:\n%s", l, s)
		}
	}
	if !strings.Contains(s, "Themes") {
		t.Errorf("no title:\n%s", s)
	}
}

func TestThemeCommandWithWordsOpensNoPicker(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"theme opencode", "theme light", "theme opencode light"} {
		h := diffHarness(t, shortRepo(t))
		h.command(line)
		if h.a.input != nil {
			t.Errorf("%s: input = %T", line, h.a.input)
		}
	}
}

func TestThemePickerRowsApplyTheirTheme(t *testing.T) {
	t.Parallel()
	h, ps := pickerHarness(t)
	dark := h.a.isDark()
	h.keys("g")
	for i, it := range themeItems() {
		if i > 0 {
			h.keys("j")
		}
		name, mode, _ := strings.Cut(it.ID, " ")
		if ps.p.Selected() != it.ID {
			t.Fatalf("row %d: selected %q, want %q", i, ps.p.Selected(), it.ID)
		}
		switch mode {
		case "dark":
			dark = true
		case "light":
			dark = false
		}
		if h.a.cfg.Theme.Name != name || h.a.cfg.Theme.Mode != mode {
			t.Errorf("%s: session has %s %s", it.Label, h.a.cfg.Theme.Name, h.a.cfg.Theme.Mode)
		}
		if h.a.isDark() != dark {
			t.Errorf("%s: dark = %v, want %v", it.Label, h.a.isDark(), dark)
		}
		wantBodyInFrame(t, h, name, dark)
	}
}

func newThemePickerForTest(a *Model) *overlay.Picker {
	return overlay.NewPicker(a.th, themePickerTitle, themeItems(), a.currentThemeKey())
}

func ansiPlain(s string) string { return ansi.Strip(s) }

func TestThemePickerEnterKeepsTheTheme(t *testing.T) {
	t.Parallel()
	h, _ := pickerHarness(t)
	h.keys("g", "j", "<CR>")
	if h.a.input != nil {
		t.Fatalf("input = %T", h.a.input)
	}
	if got := h.message(); got != "Theme: opencode, light" {
		t.Errorf("message %q", got)
	}
	if h.a.cfg.Theme.Name != "opencode" || h.a.cfg.Theme.Mode != "light" {
		t.Errorf("session has %s %s", h.a.cfg.Theme.Name, h.a.cfg.Theme.Mode)
	}
	wantBodyInFrame(t, h, "opencode", false)
}

func TestThemePickerCancelRestores(t *testing.T) {
	for _, cancel := range []string{"<Esc>", "q"} {
		t.Run(cancel, func(t *testing.T) {
			t.Parallel()
			h := diffHarness(t, shortRepo(t))
			before, _ := h.frame()
			wasDark := h.a.dark
			h.command("theme")
			h.keys("g", "j", "j", "j", "j")
			if h.a.cfg.Theme.Mode != "light" {
				t.Fatalf("the picker did not apply a row: %s", h.a.cfg.Theme.Mode)
			}
			h.keys(cancel)
			if h.a.input != nil {
				t.Fatalf("input = %T", h.a.input)
			}
			if h.a.cfg.Theme.Name != "github" || h.a.cfg.Theme.Mode != "auto" || h.a.dark != wasDark || h.a.bgSeen {
				t.Errorf("session has %s %s dark=%v seen=%v", h.a.cfg.Theme.Name, h.a.cfg.Theme.Mode, h.a.dark, h.a.bgSeen)
			}
			if h.message() != "" {
				t.Errorf("message %q", h.message())
			}
			if after, _ := h.frame(); after != before {
				t.Error("the frame after the cancel differs from the frame before the picker")
			}
		})
	}
}

func TestThemePickerCancelRestoresFixedMode(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, shortRepo(t))
	h.command("theme opencode light")
	h.keys("j")
	before, _ := h.frame()
	h.command("theme")
	h.keys("G", "k", "<Esc>")
	if h.a.cfg.Theme.Name != "opencode" || h.a.cfg.Theme.Mode != "light" {
		t.Errorf("session has %s %s", h.a.cfg.Theme.Name, h.a.cfg.Theme.Mode)
	}
	if after, _ := h.frame(); after != before {
		t.Error("the frame differs after the cancel")
	}
}

func TestThemePickerLateColourMessagesKeepTheRestore(t *testing.T) {
	for name, msg := range map[string]tea.Msg{
		"profile":    tea.ColorProfileMsg{Profile: colorprofile.TrueColor},
		"background": tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _ := pickerHarness(t)
			h.keys("g", "j", "j", "j")
			h.send(msg)
			if _, ok := h.a.input.(*pickerState); !ok {
				t.Fatalf("input = %T after the message", h.a.input)
			}
			h.send(msg)
			h.keys("<Esc>")
			if h.a.cfg.Theme.Name != "github" || h.a.cfg.Theme.Mode != "auto" {
				t.Errorf("session has %s %s, want github auto", h.a.cfg.Theme.Name, h.a.cfg.Theme.Mode)
			}
			wantBodyInFrame(t, h, "github", h.a.isDark())
		})
	}
}

func TestThemePickerBackgroundAnswerStaysAfterCancel(t *testing.T) {
	t.Parallel()
	h, _ := pickerHarness(t)
	h.keys("g")
	h.send(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	h.keys("<Esc>")
	if !h.a.bgSeen || h.a.dark {
		t.Errorf("the answer of the terminal is lost: seen=%v dark=%v", h.a.bgSeen, h.a.dark)
	}
	if h.a.isDark() {
		t.Error("the auto theme ignores the light terminal")
	}
}

func TestThemePickerAutoRowKeepsTheVariantAndAsksTheTerminal(t *testing.T) {
	t.Parallel()
	h, _ := pickerHarness(t)
	asked := 0
	h.a.requestBG = func() tea.Msg { asked++; return nil }
	h.keys("g", "j", "j")
	if h.a.cfg.Theme.Mode != "auto" || h.a.isDark() || asked != 1 {
		t.Errorf("mode %s, dark %v, asked %d", h.a.cfg.Theme.Mode, h.a.isDark(), asked)
	}
}

func TestThemePickerPaintedFrame(t *testing.T) {
	t.Parallel()
	h, _ := pickerHarness(t)
	view, faults := h.frame()
	if len(faults) > 0 {
		t.Fatal(faults)
	}
	if layers, _ := h.a.inputLayers(); len(layers) != 1 || strings.Contains(ansiPlain(layers[0].content), "╭") {
		t.Error("a painted picker has a border")
	}
	body := h.a.th.Fill(theme.SurfaceBody).GetBackground()
	g := h.a.geo
	if got, want := cellBackground(t, view, 0, g.bodyY+g.bodyH-1), bgKey(body, 1); got != want {
		t.Errorf("the page is dimmed: %s, want %s", got, want)
	}
	if dimsPage(h.a.input) {
		t.Error("the picker dims the page")
	}
}

func TestThemePickerUnpaintedFrame(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, shortRepo(t))
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if h.a.th.Painted() {
		t.Fatal("a 16-colour profile gives a painted theme")
	}
	h.command("theme")
	if _, ok := h.a.input.(*pickerState); !ok {
		t.Fatalf("input = %T", h.a.input)
	}
	view, faults := h.frame()
	if len(faults) > 0 {
		t.Fatal(faults)
	}
	layers, _ := h.a.inputLayers()
	if len(layers) != 1 || !strings.Contains(ansiPlain(layers[0].content), "╭") || !strings.Contains(ansiPlain(view), "Themes") {
		t.Errorf("no border or title:\n%s", ansiPlain(view))
	}
	if found := themetest.BackgroundSequences(view); len(found) > 0 {
		t.Errorf("background codes %v", found[:min(3, len(found))])
	}
	h.keys("j", "j")
	if h.a.cfg.Theme.Mode == "auto" && h.a.cfg.Theme.Name == "github" {
		t.Error("the cursor did not move")
	}
}

func TestThemePickerDoesNotOpenWhenItCannotShow(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, shortRepo(t))
	h.resize(60, 6)
	p := h.a.dialogW()
	if w, ht := newThemePickerForTest(h.a).Size(p, h.a.geo.bodyH); w > 0 && ht > 0 {
		t.Fatalf("the picker fits in %dx%d", p, h.a.geo.bodyH)
	}
	h.run(cmdTheme(h.a, nil))
	if h.a.input != nil {
		t.Errorf("input = %T", h.a.input)
	}
	if got := h.a.msg.text; got != "Theme: github, dark (auto)" {
		t.Errorf("message %q", got)
	}
}

func TestThemePickerDoesNotReplaceAnotherInput(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, shortRepo(t))
	h.a.askConfirm("Discard", []string{"file a.go"}, "Discard", nil)
	h.run(cmdTheme(h.a, nil))
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Errorf("input = %T, want the confirmation", h.a.input)
	}
}

func TestThemePickerShowsOnAThemeChangeOfTheTerminal(t *testing.T) {
	t.Parallel()
	h, _ := pickerHarness(t)
	h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if !strings.Contains(ansiPlain(h.raw()), "Themes") {
		t.Error("the picker does not show after the change of the profile")
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Errorf("input = %T", h.a.input)
	}
}

func TestThemePickerSurvivesALateViewChange(t *testing.T) {
	t.Parallel()
	h, _ := pickerHarness(t)
	h.keys("g")
	h.run(h.a.push(newTextScreen(h.a, "output", "late", "late text")))
	if _, ok := h.a.input.(*pickerState); !ok {
		t.Fatalf("input = %T after the view change", h.a.input)
	}
	h.keys("<Esc>")
	if h.a.cfg.Theme.Name != "github" || h.a.cfg.Theme.Mode != "auto" {
		t.Errorf("session has %s %s", h.a.cfg.Theme.Name, h.a.cfg.Theme.Mode)
	}
}

func TestThemePickerKeptKeysDoNotReachIt(t *testing.T) {
	for _, why := range []typedWhy{typedSaving, typedWait, typedReady} {
		t.Run(fmt.Sprint(why), func(t *testing.T) {
			t.Parallel()
			h, ps := pickerHarness(t)
			before := ps.p.Selected()
			var msgs []tea.Msg
			for _, k := range []string{"j", "j", "<Down>", "<CR>", "<Esc>", "q"} {
				msgs = append(msgs, keyMsg(k))
			}
			h.run(h.a.deliverTyped(typedKeys{why: why, msgs: msgs, view: h.a.top()}))
			if h.a.input != inputState(ps) || ps.p.Selected() != before {
				t.Errorf("a kept key reached the picker: input %T, row %q", h.a.input, ps.p.Selected())
			}
			if !strings.Contains(h.a.msg.text, textTypedDropped) {
				t.Errorf("message %q", h.a.msg.text)
			}
		})
	}
}

func TestThemePickerTypeAheadDoesNotReachIt(t *testing.T) {
	t.Parallel()
	h, ps := pickerHarness(t)
	before := ps.p.Selected()
	h.a.ahead, h.a.aheadFor = []keys.Action{keys.Down, keys.Down}, h.a.top()
	h.run(h.a.replayAhead())
	if ps.p.Selected() != before || len(h.a.ahead) != 0 {
		t.Errorf("row %q, %d kept actions", ps.p.Selected(), len(h.a.ahead))
	}
}

func TestThemeHelpSaysThatNoWordOpensThePicker(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for _, r := range commandHelp().rows {
		b.WriteString(strings.Join(r, " ") + "\n")
	}
	if !strings.Contains(b.String(), "no word, :theme opens the picker") {
		t.Errorf("the command help does not name the picker:\n%s", b.String())
	}
	var keysHelp strings.Builder
	for _, sec := range inputHelp() {
		keysHelp.WriteString(sec.title + "\n")
	}
	if !strings.Contains(keysHelp.String(), "Theme picker keys") {
		t.Error("no section of the picker keys")
	}
	if !strings.Contains(keysHelp.String(), "Directory picker keys") {
		t.Error("no section of the directory picker keys")
	}
}

func TestThemePickerIgnoresTheMouse(t *testing.T) {
	t.Parallel()
	h, ps := pickerHarness(t)
	before := ps.p.Selected()
	h.send(tea.MouseClickMsg{X: 10, Y: 10, Button: tea.MouseLeft})
	h.send(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelDown})
	if h.a.input != inputState(ps) || ps.p.Selected() != before {
		t.Errorf("the mouse acted: input %T, row %q", h.a.input, ps.p.Selected())
	}
}

func TestThemePickerThatDoesNotShowTakesOnlyTheCancelKeys(t *testing.T) {
	t.Parallel()
	h, ps := pickerHarness(t)
	h.keys("g")
	before, mode := ps.p.Selected(), h.a.cfg.Theme.Mode
	h.resize(60, 6)
	if w, ht := ps.p.Size(h.a.dialogW(), h.a.geo.bodyH); w > 0 && ht > 0 {
		t.Fatalf("the picker fits in %dx%d", h.a.dialogW(), h.a.geo.bodyH)
	}
	h.keys("j", "k", "G", "<CR>")
	if h.a.input != inputState(ps) || ps.p.Selected() != before || h.a.cfg.Theme.Mode != mode {
		t.Fatalf("a hidden picker acted: input %T, row %q, mode %s", h.a.input, ps.p.Selected(), h.a.cfg.Theme.Mode)
	}
	h.keys("<Esc>")
	if h.a.input != nil || h.a.cfg.Theme.Name != "github" || h.a.cfg.Theme.Mode != "auto" {
		t.Errorf("the cancel did not restore: input %T, %s %s", h.a.input, h.a.cfg.Theme.Name, h.a.cfg.Theme.Mode)
	}
}
