package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zeylos/g9t/internal/ui/overlay"
	"github.com/zeylos/g9t/internal/ui/theme/themetest"
)

func pickerCdHarness(t *testing.T) (*harness, string, string) {
	t.Helper()
	h, first, second := cdHarness(t)
	parent := filepath.Dir(first)
	if filepath.Dir(second) != parent {
		t.Skip("the two repositories have different parents")
	}
	h.a.dirLister = func(dir string) ([]overlay.DirEntry, error) {
		if dir != parent {
			return nil, nil
		}
		return []overlay.DirEntry{
			{Name: filepath.Base(first), Repo: true},
			{Name: filepath.Base(second), Repo: true},
			{Name: "plain"},
		}, nil
	}
	return h, first, second
}

func dirPickerOf(t *testing.T, h *harness) *dirPickerState {
	t.Helper()
	s, ok := h.a.input.(*dirPickerState)
	if !ok {
		t.Fatalf("input = %T, want the directory picker:\n%s", h.a.input, h.screen())
	}
	return s
}

func TestCdOpensPickerAtParent(t *testing.T) {
	h, first, _ := pickerCdHarness(t)
	h.command("cd")
	s := dirPickerOf(t, h)
	if got := s.p.Dir(); got != filepath.Dir(first) {
		t.Errorf("dir %q, want %q", got, filepath.Dir(first))
	}
	h.keys("<C-o>")
	if h.a.repo.Root() != first {
		t.Errorf("root %q", h.a.repo.Root())
	}
	h.command("cd")
	h.keys("<CR>")
	if h.a.input != nil {
		t.Fatalf("input = %T", h.a.input)
	}
	if got := h.message(); got != "Repository: "+first {
		t.Errorf("message %q: the cursor was not on the current repository", got)
	}
}

func TestCdPickerChoosesAnotherRepository(t *testing.T) {
	h, _, second := pickerCdHarness(t)
	h.command("cd")
	dirPickerOf(t, h)
	h.keys("<Down>", "<CR>")
	if h.a.input != nil {
		t.Fatalf("input = %T", h.a.input)
	}
	if got := h.a.repo.Root(); got != second {
		t.Fatalf("root %q, want %q", got, second)
	}
	if s := h.screen(); !strings.Contains(s, "only2.txt") {
		t.Errorf("the screen does not show the second repository:\n%s", s)
	}
}

func TestCdPickerCancelKeepsRepository(t *testing.T) {
	for _, cancel := range []string{"<Esc>", "<C-c>"} {
		h, first, _ := pickerCdHarness(t)
		h.command("cd")
		h.keys("<Down>", cancel)
		if h.a.input != nil {
			t.Errorf("%s: input = %T", cancel, h.a.input)
		}
		if h.a.repo.Root() != first {
			t.Errorf("%s: root %q", cancel, h.a.repo.Root())
		}
	}
}

func TestCdPickerPlainDirectoryWarns(t *testing.T) {
	h, first, _ := pickerCdHarness(t)
	plain := filepath.Join(filepath.Dir(first), "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	h.command("cd")
	h.keys("<Down>", "<Down>", "<Tab>", "<C-o>")
	if h.a.input != nil {
		t.Fatalf("input = %T", h.a.input)
	}
	if h.a.repo.Root() != first {
		t.Errorf("root %q", h.a.repo.Root())
	}
	if got, want := h.message(), "Not a git repository: "+plain; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
}

func TestCdPickerRefusedWhileBusy(t *testing.T) {
	h, first, _ := pickerCdHarness(t)
	h.a.op = &opRun{}
	h.command("cd")
	if h.a.input != nil {
		t.Errorf("input = %T", h.a.input)
	}
	if got := h.message(); got != opBusyText {
		t.Errorf("message %q", got)
	}
	if h.a.repo.Root() != first {
		t.Errorf("root %q", h.a.repo.Root())
	}
}

func TestCdPickerFramePainted(t *testing.T) {
	h, _, _ := pickerCdHarness(t)
	h.command("cd")
	dirPickerOf(t, h)
	view, faults := h.frame()
	if len(faults) > 0 {
		t.Fatal(faults)
	}
	if holes := themetest.Unpainted(view); len(holes) > 0 {
		t.Errorf("cells without a background: %v", holes[:min(3, len(holes))])
	}
	if !strings.Contains(h.screen(), "plain") {
		t.Errorf("the screen lacks the rows:\n%s", h.screen())
	}
}

func TestCdPickerSurvivesThemeChangeAndPaste(t *testing.T) {
	h, _, second := pickerCdHarness(t)
	h.command("cd")
	h.send(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	dirPickerOf(t, h)
	h.send(tea.PasteMsg{Content: "pla"})
	view, faults := h.frame()
	if len(faults) > 0 {
		t.Fatal(faults)
	}
	if holes := themetest.Unpainted(view); len(holes) > 0 {
		t.Errorf("cells without a background: %v", holes[:min(3, len(holes))])
	}
	if s := h.screen(); !strings.Contains(s, "plain") || strings.Contains(s, filepath.Base(second)) {
		t.Errorf("the paste did not filter:\n%s", s)
	}
}

func TestCdPickerTooSmallRefusesPaste(t *testing.T) {
	h, _, second := pickerCdHarness(t)
	h.command("cd")
	h.width, h.height = 100, 8
	h.send(tea.WindowSizeMsg{Width: 100, Height: 8})
	h.a.msg = message{id: h.a.msg.id}
	h.send(tea.PasteMsg{Content: "pla"})
	if got := h.message(); got != tooSmallDialog {
		t.Errorf("message %q", got)
	}
	h.width, h.height = 100, 30
	h.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	if s := h.screen(); !strings.Contains(s, filepath.Base(second)) {
		t.Errorf("the refused paste filtered the rows:\n%s", s)
	}
}

func TestCdPickerTooSmallWarns(t *testing.T) {
	h, first, second := pickerCdHarness(t)
	h.command("cd")
	h.width, h.height = 100, 8
	h.send(tea.WindowSizeMsg{Width: 100, Height: 8})
	h.a.msg = message{id: h.a.msg.id}
	h.keys("x")
	if got := h.message(); got != tooSmallDialog {
		t.Errorf("message %q", got)
	}
	h.width, h.height = 100, 30
	h.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	s := h.screen()
	for _, row := range []string{"plain", filepath.Base(first), filepath.Base(second)} {
		if !strings.Contains(s, row) {
			t.Errorf("row %q is missing after the refused key:\n%s", row, s)
		}
	}
	h.keys("<Esc>")
	if h.a.input != nil {
		t.Errorf("input = %T", h.a.input)
	}
}
