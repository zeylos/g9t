package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangesDiscardStagedRefusesAStaleFile(t *testing.T) {
	t.Parallel()
	for _, c := range outsideChanges {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := writeStaleRepo(t)
			h := changesView(t, r)
			h.openBody("f.txt")
			h.goTo("+SS3")
			h.keys("<C-x>")
			h.wantDialog(stagedTitle)
			c.do(r)
			after := repoSnapshot(t, r)
			h.keys("y")
			h.finishAllOps()
			h.wantExactMessage("The file changed. Try again.")
			if got := repoSnapshot(t, r); got != after {
				t.Errorf("the discard wrote:\n%s\nwas:\n%s", got, after)
			}
		})
	}
}

// The index is locked after the dialog. g9t sees the lock before the first write: neither side changes.
func TestChangesDiscardStagedFailureOfTheIndexWrite(t *testing.T) {
	t.Parallel()
	head := stageLines(20, nil)
	adds := stageLines(20, map[int]string{5: "l05\nA1\nA2"})
	r := trioRepo(t, map[string]trio{"m.txt": {head: head, index: adds, work: adds}})
	h := changesView(t, r)
	h.openBody("m.txt")
	h.goTo("+SA1")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle)
	lock := filepath.Join(r.Dir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h.keys("y")
	h.finishAllOps()
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if h.top().name() != "output" || !strings.Contains(h.screen(), "index.lock") {
		t.Errorf("the error does not show the index lock:\n%s", h.screen())
	}
	wantState(t, r, "m.txt", trio{head: head, index: adds, work: adds})
	h.keys("<Esc>")
	h.finishAllOps()
	h.wantChangesScreen()
	h.openBody("m.txt")
	var rows []string
	for _, l := range h.rows() {
		if strings.Contains(l, "A") {
			rows = append(rows, l)
		}
	}
	if got := strings.Join(rows, "|"); got != "+SA1|+SA2" {
		t.Errorf("rows after the refusal %q, want the lines as staged rows", got)
	}
}

// A symbolic link has a one line text: git restores the link in the working tree and the index.
func TestChangesDiscardStagedOfASymbolicLink(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"m.txt": {head: "x\n", index: "x\n", work: "x\n"}})
	link := filepath.Join(r.Dir, "ln")
	if err := os.Symlink("old-target", link); err != nil {
		t.Fatal(err)
	}
	r.Git("add", "ln")
	r.Commit("link")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("new-target", link); err != nil {
		t.Fatal(err)
	}
	r.Git("add", "ln")
	h := changesView(t, r)
	h.openBody("ln")
	h.keys("gg", "<C-x>")
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	if got, err := os.Readlink(link); err != nil || got != "old-target" {
		t.Errorf("the working tree link is %q, %v", got, err)
	}
	if got, want := r.Git("ls-files", "-s", "ln"), "120000 "+strings.TrimSpace(r.Git("rev-parse", "HEAD:ln"))+" 0\tln"; got != want {
		t.Errorf("index entry %q, want %q", got, want)
	}
}

// The index has no final newline and the working tree has one: the discard works, and each side keeps its own final line end.
func TestChangesDiscardStagedKeepsEachFinalLineEnd(t *testing.T) {
	t.Parallel()
	r := trioRepo(t, map[string]trio{"a.txt": {head: "h1\nh2\nh3\nh4\n", index: "h1\nh2\ni1\ni2\ni3", work: "h1\nh2\ni1\ni2\ni3\n"}})
	h := changesView(t, r)
	h.openBody("a.txt")
	h.selectRows("-Sh3", "-Sh4")
	h.keys("<C-x>")
	h.wantDialog(stagedTitle)
	h.keys("y")
	h.finishAllOps()
	wantState(t, r, "a.txt", trio{index: "h1\nh2\nh3\nh4\ni1\ni2\ni3", work: "h1\nh2\nh3\nh4\ni1\ni2\ni3\n"})
}
