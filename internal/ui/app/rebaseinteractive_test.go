package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/testutil"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

func (h *harness) wantRebaseExec(base string) {
	h.t.Helper()
	if len(h.execs) != 1 {
		h.t.Fatalf("got %d execs, want 1", len(h.execs))
	}
	c := h.execs[0]
	if c.Dir != h.a.repo.Root() {
		h.t.Errorf("dir is %q", c.Dir)
	}
	if got, want := c.Args[len(c.Args)-3], "rebase -i "+base; got != want {
		h.t.Errorf("command line is %q, want %q", got, want)
	}
	if want := rawEnviron(git.TerminalEnv(), nil); !slices.Equal(c.Env, want) {
		h.t.Errorf("the environment of the exec is not the terminal environment")
	}
	if h.a.input != nil {
		h.t.Errorf("input %T is open", h.a.input)
	}
	h.noOp()
}

func TestInteractiveRebaseKeyRunsGitWithTheTerminal(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	parent := rev(r, "HEAD~3")
	h := historyHarness(t, r)
	h.keys("j", "j", "<C-r>")
	h.wantRebaseExec(parent)
}

func TestInteractiveRebaseKeyOnTheRootCommit(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	root := strings.TrimSpace(r.Git("rev-list", "--max-parents=0", "HEAD"))
	h := historyHarness(t, r)
	h.moveTo(root)
	h.keys("<C-r>")
	h.wantRebaseExec("--root")
}

func TestInteractiveRebaseKeyWithASelection(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 6)
	parent := rev(r, "HEAD~4")
	h := historyHarness(t, r)
	h.keys("j", "V", "j", "j", "<C-r>")
	h.wantRebaseExec(parent)
}

func TestInteractiveRebaseRunsAndRefreshes(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	before := strings.Fields(r.Git("rev-list", "HEAD"))
	h := historyHarness(t, r)
	h.keys("j", "<C-r>")
	if len(h.execs) != 1 {
		t.Fatalf("got %d execs", len(h.execs))
	}
	c := h.execs[0]
	editor := filepath.Join(t.TempDir(), "editor.sh")
	script := "#!/bin/sh\nsed 1d \"$1\" > \"$1.new\" && mv \"$1.new\" \"$1\"\n"
	if err := os.WriteFile(editor, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Env = rawEnv(r, "GIT_SEQUENCE_EDITOR="+editor)
	if err := c.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	after := strings.Fields(r.Git("rev-list", "HEAD"))
	if len(after) != len(before)-1 {
		t.Fatalf("history has %d commits, want %d", len(after), len(before)-1)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "f2.txt")); err == nil {
		t.Error("the dropped commit left its file")
	}
	loads := h.loads["refs.names"]
	h.send(h.editorDoneFor(0, nil))
	h.wantExactMessage("The interactive rebase is complete")
	if h.a.msg.kind != chrome.Info {
		t.Errorf("kind is %v", h.a.msg.kind)
	}
	if h.loads["refs.names"] <= loads {
		t.Error("no refresh after the rebase")
	}
	if got := h.screen(); strings.Contains(got, "commit 2") {
		t.Errorf("the table shows the dropped commit:\n%s", got)
	}
}

func TestInteractiveRebaseDoneMessages(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	h.send(interactiveRebaseDone{stopped: true})
	h.wantExactMessage("The rebase stopped. Run !!rebase --continue or !!rebase --abort")
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("kind is %v", h.a.msg.kind)
	}
	h.send(interactiveRebaseDone{err: exitError(t, "3")})
	h.wantExactMessage("git rebase -i: exit code 3")
	if h.a.msg.kind != chrome.Warning {
		t.Errorf("kind is %v", h.a.msg.kind)
	}
	h.send(interactiveRebaseDone{})
	h.wantExactMessage("The interactive rebase is complete")
	if h.a.msg.kind != chrome.Info {
		t.Errorf("kind is %v", h.a.msg.kind)
	}
}

func TestInteractiveRebaseCallbackReadsTheStoppedState(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.keys("<C-r>")
	if err := os.Mkdir(filepath.Join(r.Dir, ".git", "rebase-merge"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.send(h.editorDoneFor(0, exitError(t, "1")))
	h.wantExactMessage("The rebase stopped. Run !!rebase --continue or !!rebase --abort")
}

func TestInteractiveRebaseRefusals(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup func(t *testing.T, r *testutil.Repo, h *harness)
		want  string
	}{
		"other branch": {
			setup: func(t *testing.T, r *testutil.Repo, h *harness) {
				h.keys("q")
				h.command("branches")
				h.moveTo("refs/heads/side")
				h.keys("c")
			},
			want: interactiveRebaseScope,
		},
		"operation running": {
			setup: func(t *testing.T, r *testutil.Repo, h *harness) {
				if err := os.Mkdir(filepath.Join(r.Dir, ".git", "rebase-merge"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			want: "A rebase or a merge is in progress",
		},
		"busy": {
			setup: func(t *testing.T, r *testutil.Repo, h *harness) { h.startOp(okOp("Other")) },
			want:  opBusyText,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := historyRepo(t, 3)
			r.Git("branch", "side")
			h := historyHarness(t, r)
			c.setup(t, r, h)
			h.keys("<C-r>")
			h.wantWarning(c.want)
			if len(h.execs) != 0 {
				t.Errorf("got %d execs", len(h.execs))
			}
		})
	}
}

func TestInteractiveRebaseIgnoredInThePreviewTree(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 3)
	h := historyHarness(t, r)
	h.keys("<Tab>", "<C-r>")
	h.finishOps()
	h.wantIdle()
	if len(h.execs) != 0 {
		t.Errorf("got %d execs", len(h.execs))
	}
}

func TestInteractiveRebaseNotAncestorRefusal(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	h := historyHarness(t, r)
	gone := rev(r, "HEAD")
	r.Git("reset", "--hard", "HEAD~1")
	h.moveTo(gone)
	h.keys("<C-r>")
	h.wantWarning("The commit is not in the history of HEAD")
	if len(h.execs) != 0 {
		t.Errorf("got %d execs", len(h.execs))
	}
}

func TestInteractiveRebaseUnknownCommitIsAWarning(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	info := h.table().rowOf(h.cursorID())
	info.hash = strings.Repeat("1", 40)
	h.keys("<C-r>")
	h.wantWarning("The commit is unknown")
	if len(h.execs) != 0 {
		t.Errorf("got %d execs", len(h.execs))
	}
}

func TestInteractiveRebaseCancelledByInput(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	_, cmd := h.a.Update(keyMsg("<C-r>"))
	h.a.input = &checkWaitState{}
	h.run(cmd)
	h.wantWarning("Rebase -i was cancelled: " + textInputOpen)
	if len(h.execs) != 0 {
		t.Errorf("got %d execs", len(h.execs))
	}
}

func TestInteractiveRebaseDroppedWhenTheViewChanged(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	_, cmd := h.a.Update(keyMsg("<C-r>"))
	h.command("branches")
	h.run(cmd)
	if len(h.execs) != 0 {
		t.Errorf("got %d execs", len(h.execs))
	}
}

func TestInteractiveRebaseWarnsWhenAnOperationStartsDuringTheCheck(t *testing.T) {
	t.Parallel()
	h := historyHarness(t, historyRepo(t, 3))
	_, cmd := h.a.Update(keyMsg("<C-r>"))
	h.startOp(okOp("Other"))
	h.run(cmd)
	h.wantWarning(opBusyText)
	if len(h.execs) != 0 {
		t.Errorf("got %d execs", len(h.execs))
	}
}

func TestInteractiveRebaseOnADetachedHead(t *testing.T) {
	t.Parallel()
	r := historyRepo(t, 4)
	parent := rev(r, "HEAD~2")
	r.Git("checkout", "-q", "--detach")
	h := historyHarness(t, r)
	h.keys("j", "<C-r>")
	h.wantRebaseExec(parent)
}
