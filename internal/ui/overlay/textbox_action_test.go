package overlay

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/testutil"
)

var ctrlA = tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}

const commitHint = "<C-s> save   <C-a> amend   <Esc> cancel   <C-e> editor"

func TestTextBoxActionEvent(t *testing.T) {
	b := NewTextBox(theTheme(), "Commit", "")
	b.SetAction("<C-a>", "<C-a> amend")
	b.SetSize(60, 10)
	typeText(b, "abc")
	if ev, _ := b.Update(ctrlA); ev != BoxAction {
		t.Fatalf("event = %v, want BoxAction", ev)
	}
	if got := b.Value(); got != "abc" {
		t.Errorf("value = %q", got)
	}
	if ev, _ := b.Update(press("<C-s>")); ev != BoxSaved {
		t.Errorf("save event = %v", ev)
	}
}

func TestTextBoxWithoutActionKeepsCtrlA(t *testing.T) {
	b := NewTextBox(theTheme(), "Comment", "")
	b.SetSize(60, 10)
	typeText(b, "abc")
	if ev, _ := b.Update(ctrlA); ev != BoxNone {
		t.Fatalf("event = %v, want BoxNone", ev)
	}
	typeText(b, "X")
	if got := b.Value(); got != "Xabc" {
		t.Errorf("value = %q: <C-a> must move to the start of the line", got)
	}
	if strings.Contains(plain(b.View()), "amend") {
		t.Error("the hint row names an action")
	}
}

func TestTextBoxActionHintRow(t *testing.T) {
	b := NewTextBox(theTheme(), "Commit on main", "")
	b.SetAction("<C-a>", "<C-a> amend")
	b.SetSize(60, 10)
	checkRect(t, b.View(), 60, 10)
	testutil.Golden(t, "textbox_commit_hint", plain(b.View())+"\n")
	rows := strings.Split(plain(b.View()), "\n")
	if !strings.Contains(rows[len(rows)-1], commitHint) {
		t.Errorf("hint row %q", rows[len(rows)-1])
	}
}

func TestTextBoxActionHintCutsCleanly(t *testing.T) {
	for w := minBoxWidth; w <= len(commitHint)+6; w++ {
		b := NewTextBox(theTheme(), "Commit", "")
		b.SetAction("<C-a>", "<C-a> amend")
		b.SetSize(w, minBoxHeight)
		checkRect(t, b.View(), w, minBoxHeight)
	}
}

func TestTextBoxActionHintCutTexts(t *testing.T) {
	var out strings.Builder
	for w := 43; w <= 58; w++ {
		b := NewTextBox(theTheme(), "Commit", "")
		b.SetAction("<C-a>", "<C-a> amend")
		b.SetSize(w, minBoxHeight)
		rows := strings.Split(plain(b.View()), "\n")
		fmt.Fprintf(&out, "%d %s\n", w, rows[len(rows)-1])
	}
	testutil.Golden(t, "textbox_commit_hint_cuts", out.String())
}

func TestTextBoxWithActionHomeMovesToTheStartOfTheLine(t *testing.T) {
	b := NewTextBox(theTheme(), "Commit", "")
	b.SetAction("<C-a>", "<C-a> amend")
	b.SetSize(60, 10)
	typeText(b, "abc")
	b.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	typeText(b, "X")
	if got := b.Value(); got != "Xabc" {
		t.Errorf("value = %q", got)
	}
}
