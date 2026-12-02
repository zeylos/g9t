package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zeylos/g9t/internal/testutil"
)

var dialogSizes = [][2]int{{80, 24}, {80, 20}, {100, 30}, {60, 16}}

// dialogRows returns the inner text of the confirmation box on the screen, one string for each row.
func dialogRows(t *testing.T, h *harness) []string {
	t.Helper()
	rows, ok := dialogLines(h)
	if !ok {
		t.Fatalf("no confirmation:\n%s", h.screen())
	}
	return rows
}

// dialogLines returns the rows of the open confirmation without the page around it.
func dialogLines(h *harness) ([]string, bool) {
	h.screen()
	layers, _ := h.a.inputLayers()
	if _, ok := h.a.input.(*confirmState); !ok || len(layers) != 1 {
		return nil, false
	}
	var rows []string
	for _, l := range strings.Split(ansi.Strip(layers[0].content), "\n") {
		rows = append(rows, strings.TrimSpace(strings.Trim(l, "╭╮╰╯─│ ")))
	}
	return rows, true
}

// wantButtons checks the buttons of the confirmation on the screen: the cancel button, then the button of the action.
// With an empty cancel label, the box is a notice with one button.
func (h *harness) wantButtons(cancel, action string) {
	h.t.Helper()
	rows := dialogRows(h.t, h)
	last := ""
	for i := len(rows) - 1; i >= 0 && last == ""; i-- {
		last = strings.Join(strings.Fields(rows[i]), " ")
	}
	want := strings.TrimSpace(cancel + " " + action)
	if last != want {
		h.t.Errorf("buttons %q, want %q:\n%s", last, want, h.screen())
	}
}

// wantWholeLines checks that each fixed line shows in full, that no row has an ellipsis and that y works.
func wantWholeLines(t *testing.T, h *harness, fixed []string) {
	t.Helper()
	rows := dialogRows(t, h)
	for _, r := range rows {
		if strings.Contains(r, "…") {
			t.Errorf("a row is cut: %q\n%s", r, h.screen())
		}
	}
	flat := strings.Join(strings.Fields(strings.Join(rows, " ")), " ")
	for _, f := range fixed {
		if !strings.Contains(flat, strings.Join(strings.Fields(f), " ")) {
			t.Errorf("the dialog lacks %q:\n%s", f, h.screen())
		}
	}
}

func wantRefused(t *testing.T, h *harness) {
	t.Helper()
	if h.a.input != nil {
		t.Fatalf("the dialog opened:\n%s", h.screen())
	}
	h.wantExactMessage(tooSmallDialog)
}

func forEachDialogSize(t *testing.T, f func(t *testing.T, w, ht int)) {
	for _, sz := range dialogSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			t.Parallel()
			f(t, sz[0], sz[1])
		})
	}
}

func TestDialogResetAuthorsOnUpstream(t *testing.T) {
	t.Parallel()
	forEachDialogSize(t, func(t *testing.T, w, ht int) {
		r := historyRepo(t, 9)
		addRemote(t, r)
		h := newTableHarness(t, r, w, ht)
		h.a.executable = testBinary(t)
		h.command("commits")
		h.keys("V", "j", "j", "j", "j", "j", "j", "j", "R")
		if w == 60 {
			wantRefused(t, h)
			return
		}
		wantWholeLines(t, h, []string{
			"Reset authors?", "Branch: main", "8 selected commits", "8 commits get a new hash",
			"The author becomes New Owner <owner@example.invalid>", upstreamWarning,
		})
		h.wantButtons("Cancel", "Reset authors")
		h.keys("y")
		h.finishOps()
		h.wantExactMessage("Reset the authors of 8 commits")
	})
}

func TestDialogForcePush(t *testing.T) {
	t.Parallel()
	forEachDialogSize(t, func(t *testing.T, w, ht int) {
		r, _ := remoteRepo(t, true)
		r.Write("b.txt", "two\n")
		r.Commit("second")
		h := newHarness(t, r, w, ht)
		h.keys("<C-p>")
		wantWholeLines(t, h, []string{
			"Force push?", "main to origin/main", "The remote branch gets the local commits.",
			"The push fails when the remote has commits that you did not fetch.",
		})
		h.wantButtons("Cancel", "Force push")
		h.keys("y")
		h.finishOps()
		h.wantExactMessage("Force pushed main to origin/main")
	})
}

func TestDialogDiscardNineUntrackedFiles(t *testing.T) {
	t.Parallel()
	forEachDialogSize(t, func(t *testing.T, w, ht int) {
		r := testutil.NewRepo(t)
		r.Write("a.txt", "a\n")
		r.Commit("first")
		for i := 0; i < 9; i++ {
			r.Write(fmt.Sprintf("d/n%d.txt", i), "x\n")
		}
		h := newHarness(t, r, w, ht)
		h.treeAt("d")
		h.keys("<C-x>")
		wantWholeLines(t, h, []string{"Discard?", "d/", "9 untracked files will be deleted", "d/n0.txt"})
		h.wantButtons("Cancel", "Discard")
		h.keys("y")
		h.finishOps()
		if got := strings.TrimSpace(r.Git("status", "--porcelain")); got != "" {
			t.Errorf("files stay:\n%s", got)
		}
	})
}

func TestDialogFirstPush(t *testing.T) {
	t.Parallel()
	forEachDialogSize(t, func(t *testing.T, w, ht int) {
		r, _ := remoteRepo(t, false)
		h := newHarness(t, r, w, ht)
		h.keys("P")
		wantWholeLines(t, h, []string{"Push main to origin and set the upstream?"})
		h.wantButtons("Cancel", "Push")
		h.keys("y")
		h.finishOps()
		h.wantExactMessage("Pushed main to origin/main")
	})
}
