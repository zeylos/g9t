package app

import (
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/testutil"
)

type deleteTable struct {
	name  string
	kind  string
	repo  func(t *testing.T) *testutil.Repo
	row   string
	title string
	flow  string
	state func(r *testutil.Repo) string
	// noTree is true for a table that has no preview tree.
	noTree bool
}

var deleteTables = []deleteTable{
	{"stash", "stash", func(t *testing.T) *testutil.Repo { return stashEntries(t, 3) }, "", "Drop the stash entry?", "Drop", stashList, false},
	{"branches", "branches", refRepo, "refs/heads/merged", "Delete the branch?", "Delete", branchList, false},
	{"tags", "tags", tagRepo, "refs/tags/v1", "Delete the tag?", "Delete", tagNames, false},
	{"remotes", "remotes", removeRepo, "", "Remove the remote?", "Remove", removeState, true},
}

func (d deleteTable) open(t *testing.T) (*testutil.Repo, *harness) {
	r := d.repo(t)
	return r, tableAt(t, r, d.kind, 120, d.row)
}

// A key that the user types before the dialog is on the screen must never answer it.
func TestDeleteKeysTypedBeforeTheDialogDoNotAnswerIt(t *testing.T) {
	for _, d := range deleteTables {
		for _, k := range []string{"y", "<CR>", "l", "<Tab>"} {
			t.Run(d.name+" "+k, func(t *testing.T) {
				t.Parallel()
				r, h := d.open(t)
				before := d.state(r)
				cmd := h.heldKeys("<C-x>")
				h.keysAtOnce(k)
				h.run(cmd)
				h.keysAtOnce("<CR>")
				h.finishAllOps()
				if got := d.state(r); got != before {
					t.Errorf("the state changed:\n%s\nbefore:\n%s", got, before)
				}
			})
		}
	}
}

func TestDeleteWhileAGitCommandRuns(t *testing.T) {
	for _, d := range deleteTables {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			r, h := d.open(t)
			before := d.state(r)
			h.startOp(okOp("Fetch"))
			h.keys("<C-x>")
			h.wantExactMessage("A git command runs")
			if h.a.input != nil {
				t.Errorf("input %T", h.a.input)
			}
			h.finishAllOps()
			if d.state(r) != before {
				t.Error("the state changed")
			}
		})
	}
}

func TestDeleteWhileTheViewLoads(t *testing.T) {
	for _, d := range deleteTables {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			r := d.repo(t)
			before := d.state(r)
			h := newTableHarness(t, r, 120, 40)
			h.keys(":")
			h.typeText(d.kind)
			cmd := h.hold(keyMsg("<CR>"))
			h.keys("<C-x>")
			h.wantExactMessage("The view is loading.")
			h.run(cmd)
			h.wantIdle()
			if d.state(r) != before {
				t.Error("the state changed")
			}
		})
	}
}

func TestDeleteInThePreviewTree(t *testing.T) {
	for _, d := range deleteTables {
		if d.noTree {
			continue
		}
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			r, h := d.open(t)
			before := d.state(r)
			h.keys("<Tab>", "<C-x>")
			h.wantExactMessage("Not available in the preview")
			h.wantIdle()
			if d.state(r) != before {
				t.Error("the state changed")
			}
		})
	}
}

// A key that came before the result of the check cancels the dialog, also when the key opened an input.
func TestDeleteWithAnInputOpenWhenTheCheckEnds(t *testing.T) {
	for _, d := range deleteTables {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			r, h := d.open(t)
			before := d.state(r)
			cmd := h.heldKeys("<C-x>")
			h.keys(":")
			prompt := h.a.input
			h.run(cmd)
			if h.a.input != prompt {
				t.Errorf("the result replaced the open input: %T", h.a.input)
			}
			h.wantExactMessage(d.flow + " was cancelled: a key came before the confirmation.")
			h.keys("<Esc>")
			h.keys("<C-x>")
			h.wantDialog(d.title)
			h.keys("n")
			if d.state(r) != before {
				t.Error("the state changed")
			}
		})
	}
}

// An input that opens with no key keeps its own text.
func TestDeleteWithAnInputThatOpenedWithNoKey(t *testing.T) {
	for _, d := range deleteTables {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			_, h := d.open(t)
			cmd := h.heldKeys("<C-x>")
			h.run(h.a.openGitPrompt())
			h.run(cmd)
			if _, ok := h.a.input.(*promptState); !ok {
				t.Errorf("input %T", h.a.input)
			}
			h.wantExactMessage(d.flow + " was cancelled: another input was open.")
		})
	}
}

func TestDeleteGraceOfTheDialog(t *testing.T) {
	for _, d := range deleteTables {
		for _, seq := range graceSequences {
			t.Run(d.name+" "+strings.Join(seq, " "), func(t *testing.T) {
				t.Parallel()
				r := d.repo(t)
				before := d.state(r)
				h, clock := graceHarness(t, r)
				h.command(d.kind)
				if d.row != "" {
					h.moveTo(d.row)
				}
				h.run(h.hold(keyMsg("<C-x>")))
				cs, ok := h.a.input.(*confirmState)
				if !ok {
					t.Fatalf("input = %T", h.a.input)
				}
				h.keysAtOnce(seq...)
				if h.a.input != inputState(cs) {
					t.Fatalf("a key in the grace time changed the input: %T", h.a.input)
				}
				h.noOp()
				*clock = clock.Add(dialogGrace + 1)
				h.keysAtOnce("<CR>")
				h.noOp()
				if d.state(r) != before {
					t.Error("the state changed")
				}
			})
		}
	}
}

func TestDeleteDialogSizes(t *testing.T) {
	cases := []struct {
		name string
		repo func(t *testing.T) *testutil.Repo
		kind string
		row  string
		sel  int
		want []string
		btn  string
	}{
		{"stash", func(t *testing.T) *testutil.Repo { return stashEntries(t, 5) }, "stash", "", 3,
			[]string{"Drop 3 stash entries?", "stash@{0}", "stash@{2}"}, "Drop"},
		{"tags", tagRepo, "tags", "refs/tags/lone2", 2,
			[]string{"Delete 2 tags?", onlyHere, localOnly}, "Delete"},
		{"branches", refRepo, "branches", "refs/heads/one-off", 3,
			[]string{"Delete 3 branches?", onlyHere}, "Delete"},
		{"remotes", removeRepo, "remotes", "", 3,
			[]string{"Remove 3 remotes?", removeLast}, "Remove"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			forEachDialogSize(t, func(t *testing.T, w, ht int) {
				r := c.repo(t)
				before := strings.TrimSpace(r.Git("for-each-ref"))
				h := newTableHarness(t, r, w, ht)
				h.command(c.kind)
				if c.row != "" {
					h.moveTo(c.row)
				}
				h.keys("V")
				for i := 1; i < c.sel; i++ {
					h.keys("j")
				}
				h.keys("<C-x>")
				if h.a.input == nil {
					wantRefused(t, h)
					if got := strings.TrimSpace(r.Git("for-each-ref")); got != before {
						t.Error("the refs changed")
					}
					return
				}
				wantWholeLines(t, h, c.want)
				h.wantButtons("Cancel", c.btn)
			})
		})
	}
}

func TestDeleteWithAFilterDeletesTheVisibleRowsOnly(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "base\n")
	r.Commit("base")
	for i, text := range []string{"keep a", "drop b", "keep c", "drop d"} {
		r.Write("a.txt", strings.Repeat("x", i+1)+"\n")
		r.Git("stash", "push", "-q", "-m", text)
	}
	h := tableAt(t, r, "stash", 120, "")
	h.keys("/")
	h.typeText("drop")
	h.keys("<CR>")
	h.keys("V", "j", "<C-x>")
	h.has("Drop 2 stash entries?", "On main: drop d", "On main: drop b")
	h.hasNot("keep")
	h.keys("y")
	h.finishOps()
	if got := stashList(r); got != "stash@{0} On main: keep c\nstash@{1} On main: keep a" {
		t.Errorf("stash list:\n%s", got)
	}
}

func TestDeleteKeysRows(t *testing.T) {
	for _, c := range []struct{ kind, hint string }{{"stash", "drop"}, {"branches", "delete"}, {"tags", "delete"}, {"remotes", "remove"}} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			h := tableAt(t, cleanRepo(t), c.kind, 140, "")
			h.keys("?")
			h.has("<C-x>", c.hint)
		})
	}
}

func TestDeleteNotInTheCommitsTable(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 1)
	h := tableAt(t, r, "commits", 120, "")
	head, stashes := r.Git("rev-parse", "HEAD"), stashList(r)
	h.keys("<C-x>")
	h.finishOps()
	h.wantDialog("Reset 1 commit?")
	h.keys("n")
	h.finishOps()
	if got := stashList(r); got != stashes {
		t.Errorf("stash list:\n%s", got)
	}
	if got := r.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD is %q", got)
	}
}

func TestDeleteStopAfterTheStopQuestion(t *testing.T) {
	t.Parallel()
	r := stashEntries(t, 2)
	h := tableAt(t, r, "stash", 120, "")
	h.keys("<C-x>", "y")
	h.keys("<C-c>")
	h.wantDialog("Stop Drop?")
}
