package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

// stashEntries makes a repository with n stash entries. The entry i has the text "entry i", and the newest entry is stash@{0}.
func stashEntries(t *testing.T, n int) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "base\n")
	r.Commit("base")
	for i := 1; i <= n; i++ {
		r.Write("a.txt", fmt.Sprintf("version %d\n", i))
		r.Git("stash", "push", "-q", "-m", fmt.Sprintf("entry %d", i))
	}
	return r
}

func stashList(r *testutil.Repo) string {
	return r.Git("stash", "list", "--format=%gd %gs")
}

func shortOf(r *testutil.Repo, ref string) string {
	return strings.TrimSpace(r.Git("rev-parse", "--short", ref))
}

// tableAt opens the table and puts the cursor on the row with the cell text.
func tableAt(t *testing.T, r *testutil.Repo, kind string, width int, row string) *harness {
	t.Helper()
	h := newTableHarness(t, r, width, 40)
	h.command(kind)
	if row != "" {
		h.moveTo(row)
	}
	return h
}

// dialogTexts returns the lines of the open dialog without blank lines. Each line has single spaces.
func (h *harness) dialogTexts() []string {
	h.t.Helper()
	var out []string
	for _, r := range dialogRows(h.t, h) {
		if r = squash(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// wantDialogLines checks the lines of the dialog between the title and the buttons.
func (h *harness) wantDialogLines(title string, body []string, cancel, action string) {
	h.t.Helper()
	got := h.dialogTexts()
	if len(got) < 2 || !strings.HasPrefix(got[0], title) {
		h.t.Fatalf("dialog is %q, want the title %q", got, title)
	}
	// The box wraps a long line, so the test compares the text of all lines with single spaces.
	if mid := strings.Join(got[1:len(got)-1], " "); mid != strings.Join(body, " ") {
		h.t.Errorf("dialog text:\n%s\nwant:\n%s", mid, strings.Join(body, " "))
	}
	h.wantButtons(cancel, action)
}

// wantNoDialogOps checks that nothing waits to run and that no dialog is open.
func (h *harness) wantIdle() {
	h.t.Helper()
	h.noOp()
	if h.a.input != nil {
		h.t.Errorf("input %T is open", h.a.input)
	}
}

func TestStashDropCursorRow(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("j")
	short := shortOf(r, "stash@{1}")
	hash := rev(r, "stash@{1}")
	h.keys("<C-x>")
	h.wantDialogLines("Drop the stash entry?", []string{"stash@{1} " + short + " On main: entry 2"}, "Cancel", "Drop")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Dropped stash@{1} (" + short + ")")
	if got := stashList(r); got != "stash@{0} On main: entry 3\nstash@{1} On main: entry 1" {
		t.Errorf("stash list:\n%s", got)
	}
	if h.top().name() != "stash" {
		t.Errorf("the top view is %s, want the table (one entry: no output view)", h.top().name())
	}
	if strings.Contains(r.Git("stash", "list", "--format=%H"), hash) {
		t.Error("the entry stays")
	}
	s := h.table()
	if len(s.rows) != 2 || s.tb.HasSelection() {
		t.Errorf("rows %d, selection %v", len(s.rows), s.tb.HasSelection())
	}
}

func TestStashDropSelectionOfThree(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 5)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("V", "j", "j")
	h.keys("<C-x>")
	body := []string{
		"stash@{0} " + shortOf(r, "stash@{0}") + " On main: entry 5",
		"stash@{1} " + shortOf(r, "stash@{1}") + " On main: entry 4",
		"stash@{2} " + shortOf(r, "stash@{2}") + " On main: entry 3",
	}
	h.wantDialogLines("Drop 3 stash entries?", body, "Cancel", "Drop")
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("Dropped 3 stash entries")
	if got := stashList(r); got != "stash@{0} On main: entry 2\nstash@{1} On main: entry 1" {
		t.Errorf("stash list:\n%s", got)
	}
}

func TestStashDropSelectionNotAtTheTop(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 4)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("j", "V", "j")
	h.keys("<C-x>")
	h.wantDialogLines("Drop 2 stash entries?", []string{
		"stash@{1} " + shortOf(r, "stash@{1}") + " On main: entry 3",
		"stash@{2} " + shortOf(r, "stash@{2}") + " On main: entry 2",
	}, "Cancel", "Drop")
	h.keys("y")
	h.finishOps()
	if got := stashList(r); got != "stash@{0} On main: entry 4\nstash@{1} On main: entry 1" {
		t.Errorf("the wrong entries stay:\n%s", got)
	}
}

func TestStashDropOutputViewOfTwoEntries(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 140, "")
	h0, h1 := rev(r, "stash@{0}"), rev(r, "stash@{1}")
	h.keys("V", "j", "<C-x>", "y")
	h.finishOps()
	h.wantExactMessage("Dropped 2 stash entries")
	if h.top().name() != "output" {
		t.Fatalf("the top view is %s, want the output view:\n%s", h.top().name(), h.screen())
	}
	h.has("stash@{0} "+h0, "stash@{1} "+h1, `To get an entry back: git stash store -m "<text>" <hash>`)
	h.keys("<Esc>")
	if h.top().name() != "stash" {
		t.Errorf("<Esc> leaves the view %s", h.top().name())
	}
}

func TestStashDropCancel(t *testing.T) {
	t.Parallel()
	for _, k := range [][]string{{"n"}, {"<Esc>"}, {"<CR>"}, {"<Tab>", "<Tab>", "<CR>"}} {
		t.Run(strings.Join(k, " "), func(t *testing.T) {
			t.Parallel()
			r := stashEntries(t, 2)
			before := stashList(r)
			h := tableAt(t, r, "stash", 120, "")
			h.keys("<C-x>")
			h.wantDialog("Drop the stash entry?")
			h.keys(k...)
			h.wantIdle()
			if got := stashList(r); got != before {
				t.Errorf("the stash changed:\n%s", got)
			}
		})
	}
}

func TestStashDropActionButtonWithEnter(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 2)
	h := tableAt(t, r, "stash", 120, "")
	short := shortOf(r, "stash@{0}")
	h.keys("<C-x>", "<Tab>", "<CR>")
	h.finishOps()
	h.wantExactMessage("Dropped stash@{0} (" + short + ")")
}

func TestStashChangedBetweenDialogAndYes(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 4)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("V", "j", "<C-x>")
	h.wantDialog("Drop 2 stash entries?")
	r.Git("stash", "drop", "-q", "stash@{1}")
	before := stashList(r)
	h.keys("y")
	h.finishOps()
	h.wantExactMessage("The stash changed. Try again.")
	if got := stashList(r); got != before {
		t.Errorf("the run dropped an entry:\n%s\nbefore:\n%s", got, before)
	}
	if h.top().name() != "stash" {
		t.Errorf("a refusal opened the view %s", h.top().name())
	}
}

func TestStashDropLastRowCursorMovesUp(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("G", "<C-x>", "y")
	h.finishOps()
	if got := h.cursorIndex(); got != 1 {
		t.Errorf("cursor is on row %d, want 1 (the last row)", got)
	}
}

func TestStashDropCursorKeepsItsIndex(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 5)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("j", "<C-x>", "y")
	h.finishOps()
	if got := h.cursorIndex(); got != 1 {
		t.Errorf("cursor is on row %d, want 1", got)
	}
	id := h.cursorID()
	if id != rev(r, "stash@{1}") {
		t.Errorf("the cursor is not on the entry that followed the dropped one")
	}
}

func TestStashDropClearsBaseMarkOfDroppedRow(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("j", "b")
	if !h.a.tables.mark.set() {
		t.Fatal("no mark")
	}
	h.keys("<C-x>", "y")
	h.finishOps()
	if h.a.tables.mark.set() {
		t.Errorf("the mark stays: %+v", h.a.tables.mark)
	}
}

func TestStashDropKeepsBaseMarkOfOtherRow(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 3)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("b", "j", "<C-x>", "y")
	h.finishOps()
	if !h.a.tables.mark.set() {
		t.Error("the mark is gone")
	}
}

func TestStashDropNoRow(t *testing.T) {
	t.Parallel()
	h := tableAt(t, cleanRepo(t), "stash", 120, "")
	h.keys("<C-x>")
	h.wantExactMessage("No stash entry under the cursor")
	h.wantIdle()
}

func TestTagDeleteNoRow(t *testing.T) {
	t.Parallel()
	h := tableAt(t, cleanRepo(t), "tags", 120, "")
	h.keys("<C-x>")
	h.wantExactMessage("No tag under the cursor")
	h.wantIdle()
}
