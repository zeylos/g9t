package git

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRebaseRunRefusesWhenAnotherRebaseRuns(t *testing.T) {
	f := newRebaseFixture(t, 3)
	info, err := f.r.RebaseCheck(bg, RebaseResetAuthors, f.hashes[1:2])
	if err != nil {
		t.Fatal(err)
	}
	// The user starts a rebase in a terminal: it stops at a break.
	f.tr.Git("-c", "sequence.editor=sed -i 1abreak", "rebase", "-i", f.hashes[0])
	f.tr.Write("userwork.txt", "resolved\n")
	f.tr.Git("add", "userwork.txt")
	f.tr.Git("commit", "-q", "-m", "user commit during rebase")
	head := f.tr.Git("rev-parse", "HEAD")
	log := f.tr.Git("log", "--format=%s")
	out, err := f.r.RebaseRun(bg, info, nil, copyEditor)
	if !errors.Is(err, ErrOperationRunning) {
		t.Fatalf("err = %v, out = %q", err, out)
	}
	if _, err := os.Stat(filepath.Join(f.r.GitDir(), "rebase-merge")); err != nil {
		t.Error("the rebase of the user is gone")
	}
	if got := f.tr.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD = %s, want %s", got, head)
	}
	if got := f.tr.Git("log", "--format=%s"); got != log {
		t.Errorf("log changed:\n%s\nwant:\n%s", got, log)
	}
}

func TestRebaseAbortsOnlyItsOwnRebase(t *testing.T) {
	f := newRebaseFixture(t, 2)
	state := filepath.Join(f.r.GitDir(), "rebase-merge")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if f.r.ownRebase(f.hashes[1]) {
		t.Error("a state without orig-head is not owned")
	}
	if err := os.WriteFile(filepath.Join(state, "orig-head"), []byte(f.hashes[0]+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f.r.ownRebase(f.hashes[1]) {
		t.Error("a state with another orig-head is not owned")
	}
	if out := f.r.abortRebase(f.hashes[1]); out != "" {
		t.Errorf("abort output %q", out)
	}
	if _, err := os.Stat(state); err != nil {
		t.Error("the foreign state was removed")
	}
	if err := os.WriteFile(filepath.Join(state, "orig-head"), []byte(f.hashes[1]+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !f.r.ownRebase(f.hashes[1]) {
		t.Error("a state with the same orig-head is owned")
	}
}

func TestRebaseRunHistoryChangedByAmend(t *testing.T) {
	for _, tc := range []struct {
		name string
		sel  []int
	}{{"last", []int{2}}, {"two", []int{1, 2}}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRebaseFixture(t, 3)
			var sel []string
			for _, i := range tc.sel {
				sel = append(sel, f.hashes[i])
			}
			info, err := f.r.RebaseCheck(bg, RebaseResetAuthors, sel)
			if err != nil {
				t.Fatal(err)
			}
			f.tr.Git("commit", "-q", "--amend", "-m", "amended elsewhere")
			amended := f.tr.Git("rev-parse", "HEAD")
			before := readCommits(t, f.tr)
			if _, err := f.r.RebaseRun(bg, info, nil, copyEditor); !errors.Is(err, ErrHistoryChanged) {
				t.Fatalf("err = %v", err)
			}
			if got := f.tr.Git("rev-parse", "HEAD"); got != amended {
				t.Errorf("HEAD = %s, want %s", got, amended)
			}
			after := readCommits(t, f.tr)
			for i := range before {
				if after[i] != before[i] {
					t.Errorf("commit %d changed", i)
				}
			}
			noRebaseState(t, f)
		})
	}
}

func TestRebaseRefusesStagedChanges(t *testing.T) {
	f := newRebaseFixture(t, 3)
	f.tr.Write("f0.txt", "staged change\n")
	f.tr.Git("add", "f0.txt")
	if _, err := f.r.RebaseCheck(bg, RebaseResetAuthors, f.hashes[1:2]); !errors.Is(err, ErrStagedChanges) {
		t.Errorf("check: err = %v", err)
	}
	if got := ErrStagedChanges.Error(); got != "Staged changes exist. Commit or unstage them first." {
		t.Errorf("text %q", got)
	}
	f.tr.Git("reset", "-q")
	info, err := f.r.RebaseCheck(bg, RebaseResetAuthors, f.hashes[1:2])
	if err != nil {
		t.Fatal(err)
	}
	f.tr.Git("add", "f0.txt")
	state := f.tr.Git("status", "--porcelain=v1")
	if _, err := f.r.RebaseRun(bg, info, nil, copyEditor); !errors.Is(err, ErrStagedChanges) {
		t.Errorf("run: err = %v", err)
	}
	if got := f.tr.Git("status", "--porcelain=v1"); got != state {
		t.Errorf("status = %q, want %q", got, state)
	}
	noRebaseState(t, f)
}

func TestRebaseEndToEndEditorRefusesOtherCommits(t *testing.T) {
	f := newRebaseFixture(t, 3)
	makeDirty(f)
	before := dirtyState(t, f)
	info, err := f.r.RebaseCheck(bg, RebaseResetAuthors, f.hashes[1:2])
	if err != nil {
		t.Fatal(err)
	}
	bin := builtBinary(t)
	// The todo of git has a commit that the prepared todo lacks: the case of a commit made after RebaseRun read the range.
	editor := func(prepared string) string {
		script := `echo "pick ` + f.hashes[0][:10] + ` extra" >> "$2"; exec ` + quoted(bin) + ` sequence-editor "$1" "$2"`
		return "sh -c " + quoted(script) + " sh " + quoted(prepared)
	}
	out, err := f.r.RebaseRun(bg, info, nil, editor)
	if err == nil {
		t.Fatalf("no error, out %q", out)
	}
	if !strings.Contains(out, "history changed") {
		t.Errorf("output %q does not say why", out)
	}
	if got := f.tr.Git("rev-list", "--count", "HEAD"); got != "3" {
		t.Errorf("commits = %s, want 3", got)
	}
	if got := f.tr.Git("symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Errorf("branch %q", got)
	}
	for i, c := range readCommits(t, f.tr) {
		if c.hash != f.hashes[i] || c.authorName != "Test User" {
			t.Errorf("commit %d changed", i)
		}
	}
	if got := dirtyState(t, f); got != before {
		t.Errorf("state changed:\n%s\nwant:\n%s", got, before)
	}
	if got := f.tr.Git("stash", "list"); got != "" {
		t.Errorf("stash left: %q", got)
	}
	noRebaseState(t, f)
}

func TestRebaseEmptyMessage(t *testing.T) {
	f := newRebaseFixture(t, 2)
	f.tr.Write("e.txt", "e\n")
	f.tr.Git("add", "e.txt")
	f.tr.Git("commit", "-q", "--allow-empty-message", "-m", "")
	empty := f.tr.Git("rev-parse", "HEAD")
	_, out, err := checkAndRun(t, f, RebaseResetAuthors, []string{empty}, "", copyEditor)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	noRebaseState(t, f)
	if got := readCommits(t, f.tr)[2]; got.authorName != "Rebaser" || got.message != "" {
		t.Errorf("commit = %+v", got)
	}
}

func TestRebaseKeepsHashLinesWithCleanupStrip(t *testing.T) {
	f := newRebaseFixture(t, 2)
	f.tr.Git("config", "commit.cleanup", "strip")
	f.tr.Git("-c", "commit.cleanup=whitespace", "commit", "-q", "--allow-empty", "-m", "#7 subject\n\n# a note")
	hashLines := f.tr.Git("rev-parse", "HEAD")
	_, out, err := checkAndRun(t, f, RebaseResetAuthors, []string{hashLines}, "", copyEditor)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readCommits(t, f.tr)[2]; got.message != "#7 subject\n\n# a note" || got.authorName != "Rebaser" {
		t.Errorf("reset authors: %+v", got)
	}
	_, out, err = checkAndRun(t, f, RebaseReword, []string{f.hashes[0]}, "#42 subject\n\nbody", copyEditor)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readCommits(t, f.tr)[0].message; got != "#42 subject\n\nbody" {
		t.Errorf("reword: %q", got)
	}
}

func TestRebaseErrorTextIsTheCause(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	f := newRebaseFixture(t, 3)
	makeDirty(f)
	writeHook(t, f, "commit-msg", "echo commit-msg says no >&2; exit 1")
	info, err := f.r.RebaseCheck(bg, RebaseReword, f.hashes[1:2])
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.r.RebaseRun(bg, info, map[string]string{f.hashes[1]: "new text"}, copyEditor)
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(out, "Created autostash") {
		t.Fatalf("output %q has no autostash line", out)
	}
	if strings.Contains(err.Error(), "Created autostash") || !strings.Contains(err.Error(), ": warning: execution failed") {
		t.Errorf("error text %q", err)
	}
	var gitErr *Error
	if !errors.As(err, &gitErr) {
		t.Errorf("error type %T", err)
	}
}

func TestRebaseCause(t *testing.T) {
	for _, tc := range []struct{ out, want string }{
		{"Created autostash: abc\nhook says no\nerror: could not apply x\nhint: more", "error: could not apply x"},
		{"Created autostash: abc\nfatal: bad thing\nerror: later", "fatal: bad thing"},
		{"Autoremisage créé : abc\nerreur\u00a0: échec de update_ref\nfatal\u00a0: autre", "erreur\u00a0: échec de update_ref"},
		{"Created autostash: abc\nhook says no\nwarning: execution failed: x\nYou can fix it\n\n  git rebase --continue\n", "warning: execution failed: x"},
		{"one\ntwo\n\n", "two"},
		{"", ""},
	} {
		if got := rebaseCause(tc.out); got != tc.want {
			t.Errorf("rebaseCause(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestRebaseRunRefusesAfterASwitchToAnotherBranchAtTheSameCommit(t *testing.T) {
	f := newRebaseFixture(t, 3)
	f.tr.Git("branch", "twin")
	info, err := f.r.RebaseCheck(bg, RebaseResetAuthors, f.hashes[1:2])
	if err != nil {
		t.Fatal(err)
	}
	if want := "refs/heads/" + f.tr.Git("symbolic-ref", "--short", "HEAD"); info.Branch != want {
		t.Errorf("branch = %q, want %q", info.Branch, want)
	}
	f.tr.Git("checkout", "-q", "twin")
	head := f.tr.Git("rev-parse", "twin")
	out, err := f.r.RebaseRun(bg, info, nil, copyEditor)
	if !errors.Is(err, ErrHistoryChanged) {
		t.Fatalf("err = %v, out = %q", err, out)
	}
	if got := f.tr.Git("rev-parse", "twin"); got != head {
		t.Error("the branch twin moved")
	}
}
