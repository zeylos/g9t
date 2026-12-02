package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/theme"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

// The picker, a notice, a focused action button and a long list must paint each cell in both themes and both variants.
func TestDialogsPickerAndNoticeHaveNoHole(t *testing.T) {
	t.Parallel()
	scenes := map[string]func(h *harness){
		"picker": func(h *harness) { h.command("theme"); h.keys("j") },
		"notice": func(h *harness) { h.a.askNotice("Submit review: ended", []string{"Submitted the review 漢字"}) },
		"focused action": func(h *harness) {
			h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard"))
			h.keys("<Tab>")
		},
		"long list": func(h *harness) {
			items := []string{"a.go", "漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字.go", "c.go", "d.go", "e.go", "f.go", "g.go"}
			h.a.askBox(overlay.NewConfirmList(h.a.th, "Discard "+strings.Repeat("long title ", 3)+"?", []string{"head"}, items, []string{"tail"}, 5).WithLabels("Discard", cancelLabel), nil)
		},
	}
	for name, open := range scenes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := diffHarness(t, longRepo(t))
			open(h)
			if h.a.input == nil {
				t.Fatalf("no input state")
			}
			for _, tn := range theme.Names {
				h.a.cfg.Theme.Name = tn
				for _, dark := range []bool{true, false} {
					h.paint(dark)
					for _, s := range []screenSize{{120, 40}, {80, 24}, {60, 14}, {50, 12}, {44, 10}} {
						h.resizeTo(s)
						view, faults := h.frame()
						at := fmt.Sprintf("%s dark=%v %dx%d", tn, dark, s.w, s.h)
						for _, f := range faults {
							t.Errorf("%s: %s", at, f)
						}
						for _, hole := range themetest.Unpainted(view) {
							t.Errorf("%s: unpainted %s", at, hole)
						}
						for _, row := range themetest.NoForeground(view) {
							t.Errorf("%s: default foreground %s", at, row)
						}
					}
				}
			}
		})
	}
}

// A new dialog gets a fresh focus on Cancel. A theme change, a resize and late colour messages keep the focus.
func TestDialogFocusSurvivesLateMessagesAndResetsOnANewDialog(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(fmt.Sprint(moved), func(t *testing.T) {
			h := diffHarness(t, longRepo(t))
			h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard"))
			if moved {
				h.keys("<Tab>")
			}
			h.send(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
			h.send(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
			h.resize(60, 12)
			h.resize(120, 40)
			h.run(h.a.applyTheme("opencode", "light"))
			h.keys("<CR>")
			if h.a.input != nil {
				t.Fatalf("input = %T", h.a.input)
			}
			if got := len(h.ops); (got == 1) != moved {
				t.Errorf("moved=%v: %d actions", moved, got)
			}
			h.finishAllOps()
			h.a.confirmOp("Discard a.go?", []string{"Discard"}, "Discard", okOp("Discard"))
			h.keys("<CR>")
			if len(h.ops) != 0 {
				t.Error("a new dialog took the focus of the old one")
			}
		})
	}
}

func TestLiveKeysInTheGraceTimeDoNotAnswerTheDialog(t *testing.T) {
	t.Parallel()
	r := stageRepo(t)
	h := newHarness(t, r, 120, 36)
	h.treeAt("sub")
	before := r.Git("status", "--porcelain")
	prep := h.hold(keyMsg("<C-x>"))
	if h.a.input != nil {
		t.Fatalf("the dialog opened at once: %T", h.a.input)
	}
	h.run(prep)
	if _, ok := h.a.input.(*confirmState); !ok {
		t.Fatalf("input = %T", h.a.input)
	}
	// The user typed l and <CR> to open a directory.
	h.keysAtOnce("l", "<CR>")
	h.finishAllOps()
	if got := r.Git("status", "--porcelain"); got != before {
		t.Errorf("l <CR> typed right after the open of the dialog discarded files:\n%s", got)
	}
}

// A picker that does not fit shows nothing. It must warn when it hides and on each ignored key.
// A terminal with fewer than 7 rows has no message line, so the 6 row case checks the message state.
func TestHiddenPickerWarns(t *testing.T) {
	t.Parallel()
	for _, rows := range []int{6, 7} {
		t.Run(fmt.Sprint(rows), func(t *testing.T) {
			h, _ := pickerHarness(t)
			h.resize(60, rows)
			if h.a.msg.text != tooSmallDialog {
				t.Errorf("no warning after the resize: %q", h.a.msg.text)
			}
			h.a.msg = message{id: h.a.msg.id}
			h.keys("j")
			if _, ok := h.a.input.(*pickerState); !ok {
				t.Fatalf("input = %T", h.a.input)
			}
			if h.a.msg.text != tooSmallDialog {
				t.Errorf("no warning after an ignored key: %q", h.a.msg.text)
			}
			if rows >= 7 && h.message() != tooSmallDialog {
				t.Errorf("message line %q:\n%s", h.message(), h.screen())
			}
			h.keys("<Esc>")
			if h.a.input != nil {
				t.Errorf("<Esc> did not close the hidden picker: %T", h.a.input)
			}
		})
	}
}

// A late background answer after <Esc> must not change a fixed mode that the cancel restored.
func TestPickerLateAnswerAfterCancelKeepsAFixedMode(t *testing.T) {
	t.Parallel()
	h := diffHarness(t, shortRepo(t))
	h.command("theme opencode dark")
	h.command("theme")
	h.keys("j", "j")
	if h.a.cfg.Theme.Mode != "auto" {
		t.Fatalf("mode %s", h.a.cfg.Theme.Mode)
	}
	h.keys("<Esc>")
	before, _ := h.frame()
	h.send(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	if after, _ := h.frame(); after != before {
		t.Error("a late answer changed the restored theme")
	}
}
