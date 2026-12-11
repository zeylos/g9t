package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/testutil"
)

var (
	binOnce sync.Once
	binPath string
	binErr  error
)

// builtBinary builds the main package once, in a directory whose name has a space.
func builtBinary(t *testing.T) string {
	t.Helper()
	binOnce.Do(func() {
		dir, err := os.MkdirTemp("", "g9t bin ")
		if err != nil {
			binErr = err
			return
		}
		binPath = filepath.Join(dir, "g9t")
		cmd := exec.Command("go", "build", "-o", binPath, "../..")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			binErr = fmt.Errorf("go build: %v\n%s", err, out)
		}
	})
	if binErr != nil {
		t.Fatal(binErr)
	}
	return binPath
}

func quoted(s string) string { return shellQuote(s) }

func binaryEditor(t *testing.T) func(string) string {
	bin := builtBinary(t)
	return func(p string) string { return quoted(bin) + " sequence-editor " + quoted(p) }
}

func copyEditor(p string) string { return "cp " + quoted(p) }

type rebaseFixture struct {
	tr     *testutil.Repo
	r      *Repo
	hashes []string
}

// newRebaseFixture makes n commits with the author "Test User", then sets another identity in the repository config.
func newRebaseFixture(t *testing.T, n int) *rebaseFixture {
	t.Helper()
	isolate(t)
	tr := testutil.NewRepo(t)
	var hashes []string
	for i := 0; i < n; i++ {
		tr.Write("f"+strconv.Itoa(i)+".txt", "content "+strconv.Itoa(i)+"\n")
		tr.Write("shared.txt", strings.Repeat("line\n", i+1))
		hashes = append(hashes, tr.Commit("commit "+strconv.Itoa(i)+"\n\nbody "+strconv.Itoa(i)))
	}
	tr.Git("config", "user.name", "Rebaser")
	tr.Git("config", "user.email", "rebaser@example.invalid")
	tr.Git("config", "commit.gpgsign", "false")
	return &rebaseFixture{tr: tr, r: open(t, tr.Dir), hashes: hashes}
}

type commitData struct {
	hash, tree, authorName, authorEmail, authorDate, committerDate, message string
}

func readCommits(t *testing.T, tr *testutil.Repo) []commitData {
	t.Helper()
	out := tr.Git("log", "--reverse", "--format=%H%x00%T%x00%an%x00%ae%x00%at%x00%ct%x00%B%x01")
	var list []commitData
	for _, rec := range strings.Split(out, "\x01") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\x00", 7)
		if len(f) != 7 {
			t.Fatalf("bad log record %q", rec)
		}
		list = append(list, commitData{f[0], f[1], f[2], f[3], f[4], f[5], strings.TrimSpace(f[6])})
	}
	return list
}

func checkAndRun(t *testing.T, f *rebaseFixture, kind RebaseKind, selected []string, message string, editor func(string) string) (RebaseInfo, string, error) {
	t.Helper()
	info, err := f.r.RebaseCheck(context.Background(), kind, selected)
	if err != nil {
		t.Fatalf("RebaseCheck: %v", err)
	}
	var messages map[string]string
	if kind == RebaseReword {
		messages = map[string]string{}
		for _, h := range info.Selected {
			messages[h] = message
		}
	}
	out, err := f.r.RebaseRun(context.Background(), info, messages, editor)
	return info, out, err
}

func noRebaseState(t *testing.T, f *rebaseFixture) {
	t.Helper()
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(f.r.GitDir(), name)); err == nil {
			t.Errorf("%s exists: a rebase is in progress", name)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(f.r.GitDir(), "g9t"))
	if len(entries) > 0 {
		t.Errorf("temporary files remain: %v", entries)
	}
}

func TestRebaseResetAuthors(t *testing.T) {
	tests := []struct {
		name string
		sel  []int
	}{
		{"newest", []int{5}},
		{"old", []int{1}},
		{"middle selection", []int{2, 3, 4}},
		{"root", []int{0}},
		{"all", []int{0, 1, 2, 3, 4, 5}},
		{"gap", []int{1, 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRebaseFixture(t, 6)
			before := readCommits(t, f.tr)
			var selected []string
			isSel := map[int]bool{}
			for _, i := range tt.sel {
				selected = append(selected, f.hashes[i])
				isSel[i] = true
			}
			oldest := tt.sel[0]
			editor := copyEditor
			if tt.name == "middle selection" || tt.name == "root" {
				editor = binaryEditor(t)
			}
			info, out, err := checkAndRun(t, f, RebaseResetAuthors, selected, "ignored", editor)
			if err != nil {
				t.Fatalf("RebaseRun: %v\n%s", err, out)
			}
			if info.Rewritten != 6-oldest || info.Oldest != f.hashes[oldest] || info.Root != (oldest == 0) {
				t.Errorf("info %+v", info)
			}
			after := readCommits(t, f.tr)
			if len(after) != len(before) {
				t.Fatalf("%d commits, want %d", len(after), len(before))
			}
			for i := range before {
				b, a := before[i], after[i]
				if i < oldest {
					if a != b {
						t.Errorf("commit %d changed: %+v -> %+v", i, b, a)
					}
					continue
				}
				if a.hash == b.hash {
					t.Errorf("commit %d keeps its hash", i)
				}
				if a.tree != b.tree || a.message != b.message {
					t.Errorf("commit %d: tree or message changed", i)
				}
				if isSel[i] {
					if a.authorName != "Rebaser" || a.authorEmail != "rebaser@example.invalid" {
						t.Errorf("commit %d author %s <%s>", i, a.authorName, a.authorEmail)
					}
					if a.authorDate == b.authorDate {
						t.Errorf("commit %d keeps its author date", i)
					}
				} else if a.authorName != b.authorName || a.authorEmail != b.authorEmail || a.authorDate != b.authorDate {
					t.Errorf("commit %d author changed: %+v -> %+v", i, b, a)
				}
			}
			noRebaseState(t, f)
			if got := f.tr.Git("symbolic-ref", "--short", "HEAD"); got != "main" {
				t.Errorf("branch %q", got)
			}
		})
	}
}

func TestRebaseReword(t *testing.T) {
	message := "Subject with \"quotes\" and 'single'\n\nBody: $HOME `date` $(echo hi) \\n \\ ; & | > <\nUnicode: é ü 日本語 ✓\nlast line"
	for _, idx := range []int{5, 2, 0} {
		t.Run("commit "+strconv.Itoa(idx), func(t *testing.T) {
			f := newRebaseFixture(t, 6)
			before := readCommits(t, f.tr)
			editor := copyEditor
			if idx == 2 {
				editor = binaryEditor(t)
			}
			info, out, err := checkAndRun(t, f, RebaseReword, []string{f.hashes[idx]}, message, editor)
			if err != nil {
				t.Fatalf("RebaseRun: %v\n%s", err, out)
			}
			if info.Rewritten != 6-idx {
				t.Errorf("Rewritten %d", info.Rewritten)
			}
			after := readCommits(t, f.tr)
			for i := range before {
				b, a := before[i], after[i]
				if i < idx {
					if a != b {
						t.Errorf("commit %d changed", i)
					}
					continue
				}
				if a.hash == b.hash {
					t.Errorf("commit %d keeps its hash", i)
				}
				if a.tree != b.tree || a.authorName != b.authorName || a.authorEmail != b.authorEmail || a.authorDate != b.authorDate {
					t.Errorf("commit %d: tree or author changed", i)
				}
				if i == idx {
					if a.message != message {
						t.Errorf("message %q, want %q", a.message, message)
					}
				} else if a.message != b.message {
					t.Errorf("commit %d message changed", i)
				}
			}
			noRebaseState(t, f)
		})
	}
}

func dirtyState(t *testing.T, f *rebaseFixture) string {
	t.Helper()
	var parts []string
	parts = append(parts, f.tr.Git("status", "--porcelain=v1", "-uall"))
	parts = append(parts, f.tr.Git("diff"), f.tr.Git("diff", "--cached"))
	for _, name := range []string{"f1.txt", "new.txt", "untracked.txt"} {
		data, _ := os.ReadFile(filepath.Join(f.tr.Dir, name))
		parts = append(parts, name+"="+string(data))
	}
	return strings.Join(parts, "\n--\n")
}

func makeDirty(f *rebaseFixture) {
	f.tr.Write("f1.txt", "unstaged change\n")
	f.tr.Write("new.txt", "new file\n")
	f.tr.Write("untracked.txt", "untracked\n")
}

func TestRebaseKeepsUncommittedChanges(t *testing.T) {
	for _, kind := range []RebaseKind{RebaseResetAuthors, RebaseReword} {
		t.Run(strconv.Itoa(int(kind)), func(t *testing.T) {
			f := newRebaseFixture(t, 4)
			makeDirty(f)
			want := dirtyState(t, f)
			_, out, err := checkAndRun(t, f, kind, []string{f.hashes[1]}, "new text", copyEditor)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := dirtyState(t, f); got != want {
				t.Errorf("state changed:\n%s\nwant:\n%s", got, want)
			}
			if out := f.tr.Git("stash", "list"); out != "" {
				t.Errorf("stash left: %q", out)
			}
		})
	}
}

func writeHook(t *testing.T, f *rebaseFixture, name, script string) {
	t.Helper()
	path := filepath.Join(f.r.GitDir(), "hooks", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRebaseHooks(t *testing.T) {
	t.Run("pre-commit does not stop reset authors", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		writeHook(t, f, "pre-commit", "echo pre-commit says no >&2; exit 1")
		writeHook(t, f, "commit-msg", "exit 1")
		_, out, err := checkAndRun(t, f, RebaseResetAuthors, []string{f.hashes[1]}, "", copyEditor)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got := readCommits(t, f.tr)[1].authorName; got != "Rebaser" {
			t.Errorf("author %q", got)
		}
	})
	t.Run("commit-msg stops reword", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		makeDirty(f)
		writeHook(t, f, "commit-msg", "echo commit-msg says no >&2; exit 1")
		beforeHead := f.tr.Git("rev-parse", "HEAD")
		beforeCommits := readCommits(t, f.tr)
		beforeState := dirtyState(t, f)
		info, err := f.r.RebaseCheck(context.Background(), RebaseReword, []string{f.hashes[1]})
		if err != nil {
			t.Fatal(err)
		}
		out, err := f.r.RebaseRun(context.Background(), info, map[string]string{f.hashes[1]: "new text"}, copyEditor)
		if err == nil {
			t.Fatal("no error")
		}
		if !strings.Contains(out, "commit-msg says no") {
			t.Errorf("output %q lacks the hook text", out)
		}
		if got := f.tr.Git("rev-parse", "HEAD"); got != beforeHead {
			t.Errorf("HEAD %s, want %s", got, beforeHead)
		}
		if got := f.tr.Git("symbolic-ref", "--short", "HEAD"); got != "main" {
			t.Errorf("branch %q", got)
		}
		after := readCommits(t, f.tr)
		for i := range beforeCommits {
			if after[i] != beforeCommits[i] {
				t.Errorf("commit %d changed", i)
			}
		}
		if got := dirtyState(t, f); got != beforeState {
			t.Errorf("state changed:\n%s\nwant:\n%s", got, beforeState)
		}
		if got := f.tr.Git("stash", "list"); got != "" {
			t.Errorf("stash left: %q", got)
		}
		noRebaseState(t, f)
	})
}

func TestRebaseCheckRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("no commit", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		if _, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, nil); !errors.Is(err, ErrNoCommitSelected) {
			t.Errorf("error %v", err)
		}
	})
	t.Run("unknown hash", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		for _, h := range []string{strings.Repeat("ab", 20), "main", "--all", ""} {
			if _, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, []string{h}); !errors.Is(err, ErrUnknownCommit) {
				t.Errorf("%q: error %v", h, err)
			}
		}
	})
	t.Run("detached", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		f.tr.Git("checkout", "-q", "--detach")
		if _, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, f.hashes[:1]); !errors.Is(err, ErrDetachedHead) {
			t.Errorf("error %v", err)
		}
	})
	t.Run("other branch", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		f.tr.Git("switch", "-q", "-c", "side")
		f.tr.Write("side.txt", "side\n")
		side := f.tr.Commit("side")
		f.tr.Git("switch", "-q", "main")
		_, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, []string{side})
		if !errors.Is(err, ErrNotAncestor) {
			t.Errorf("error %v", err)
		}
		_, err = f.r.RebaseCheck(ctx, RebaseResetAuthors, []string{f.hashes[0], side})
		if !errors.Is(err, ErrNotAncestor) {
			t.Errorf("mixed selection: error %v", err)
		}
	})
	t.Run("merge in range", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		f.tr.Git("switch", "-q", "-c", "side")
		f.tr.Write("side.txt", "side\n")
		f.tr.Commit("side")
		f.tr.Git("switch", "-q", "main")
		f.tr.Write("main.txt", "main\n")
		after := f.tr.Commit("main after")
		f.tr.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
		merge := f.tr.Git("rev-parse", "HEAD")
		f.tr.Write("last.txt", "last\n")
		last := f.tr.Commit("last")
		for _, h := range []string{f.hashes[1], after, merge} {
			if _, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, []string{h}); !errors.Is(err, ErrMergeInRange) {
				t.Errorf("%s: error %v", h, err)
			}
		}
		info, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, []string{last})
		if err != nil || info.Rewritten != 1 {
			t.Errorf("after the merge: %+v, %v", info, err)
		}
	})
	t.Run("rebase in progress", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		f.tr.Git("switch", "-q", "-c", "side", f.hashes[0])
		f.tr.Write("shared.txt", "side conflict\n")
		f.tr.Commit("side")
		_, _ = f.tr.GitErr("rebase", "main")
		if _, err := os.Stat(filepath.Join(f.r.GitDir(), "rebase-merge")); err != nil {
			t.Fatalf("no rebase in progress: %v", err)
		}
		if _, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, f.hashes[:1]); !errors.Is(err, ErrOperationRunning) {
			t.Errorf("error %v", err)
		}
	})
	t.Run("merge in progress", func(t *testing.T) {
		f := newRebaseFixture(t, 2)
		f.tr.Git("switch", "-q", "-c", "side", f.hashes[0])
		f.tr.Write("shared.txt", "side conflict\n")
		f.tr.Commit("side")
		f.tr.Git("switch", "-q", "main")
		_, _ = f.tr.GitErr("merge", "side")
		if _, err := os.Stat(filepath.Join(f.r.GitDir(), "MERGE_HEAD")); err != nil {
			t.Fatalf("no merge in progress: %v", err)
		}
		if _, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, f.hashes[:1]); !errors.Is(err, ErrOperationRunning) {
			t.Errorf("error %v", err)
		}
	})
	for _, name := range []string{"CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG"} {
		t.Run(name, func(t *testing.T) {
			f := newRebaseFixture(t, 2)
			if err := os.WriteFile(filepath.Join(f.r.GitDir(), name), []byte(f.hashes[0]+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, f.hashes[:1]); !errors.Is(err, ErrOperationRunning) {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestRebaseCheckOrderAndAbbreviations(t *testing.T) {
	f := newRebaseFixture(t, 5)
	info, err := f.r.RebaseCheck(context.Background(), RebaseResetAuthors, []string{f.hashes[3], f.hashes[1][:10], f.hashes[2], f.hashes[3]})
	if err != nil {
		t.Fatal(err)
	}
	want := f.hashes[1:4]
	if strings.Join(info.Selected, " ") != strings.Join(want, " ") {
		t.Errorf("Selected %v, want %v", info.Selected, want)
	}
	if info.Oldest != f.hashes[1] || info.Parent != f.hashes[0] || info.Root || info.Rewritten != 4 {
		t.Errorf("info %+v", info)
	}
	root, err := f.r.RebaseCheck(context.Background(), RebaseReword, f.hashes[:1])
	if err != nil || !root.Root || root.Parent != "" || root.Rewritten != 5 {
		t.Errorf("root info %+v, %v", root, err)
	}
}

func TestRebaseCheckRunsNoWrite(t *testing.T) {
	f := newRebaseFixture(t, 3)
	before := f.tr.Git("rev-parse", "HEAD")
	if _, err := f.r.RebaseCheck(context.Background(), RebaseResetAuthors, f.hashes[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.r.GitDir(), "g9t")); err == nil {
		t.Error("RebaseCheck made the g9t directory")
	}
	if f.tr.Git("rev-parse", "HEAD") != before {
		t.Error("HEAD moved")
	}
}

func TestRebaseUpstream(t *testing.T) {
	f := newRebaseFixture(t, 5)
	bare := filepath.Join(t.TempDir(), "origin.git")
	f.tr.Git("init", "-q", "--bare", bare)
	f.tr.Git("remote", "add", "origin", bare)
	ctx := context.Background()

	info, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, f.hashes[:1])
	if err != nil || info.OnUpstream {
		t.Errorf("no upstream: %+v, %v", info, err)
	}

	f.tr.Git("push", "-q", "origin", f.hashes[2]+":refs/heads/main")
	f.tr.Git("fetch", "-q", "origin")
	f.tr.Git("branch", "-q", "--set-upstream-to=origin/main", "main")
	for i, want := range []bool{true, true, true, false, false} {
		info, err := f.r.RebaseCheck(ctx, RebaseResetAuthors, []string{f.hashes[i]})
		if err != nil {
			t.Fatal(err)
		}
		if info.OnUpstream != want || info.Rewritten != 5-i {
			t.Errorf("commit %d: OnUpstream %v Rewritten %d", i, info.OnUpstream, info.Rewritten)
		}
	}
	info, err = f.r.RebaseCheck(ctx, RebaseResetAuthors, []string{f.hashes[3], f.hashes[4]})
	if err != nil || info.OnUpstream || info.Rewritten != 2 {
		t.Errorf("unpushed selection: %+v, %v", info, err)
	}
}

func TestRebaseNotOnUpstream(t *testing.T) {
	f := newRebaseFixture(t, 5)
	bare := filepath.Join(t.TempDir(), "origin.git")
	f.tr.Git("init", "-q", "--bare", bare)
	f.tr.Git("remote", "add", "origin", bare)
	f.tr.Git("push", "-q", "origin", f.hashes[1]+":refs/heads/main")
	f.tr.Git("fetch", "-q", "origin")
	f.tr.Git("branch", "-q", "--set-upstream-to=origin/main", "main")
	ctx := context.Background()
	for _, tc := range []struct {
		sel       []string
		want, all int
	}{
		{[]string{f.hashes[0]}, 3, 5},
		{[]string{f.hashes[1], f.hashes[3]}, 3, 4},
		{[]string{f.hashes[3]}, 0, 2},
	} {
		info, err := f.r.RebaseCheck(ctx, RebaseReword, tc.sel)
		if err != nil {
			t.Fatal(err)
		}
		if info.NotOnUpstream != tc.want || info.Rewritten != tc.all {
			t.Errorf("%v: NotOnUpstream %d, Rewritten %d", tc.sel, info.NotOnUpstream, info.Rewritten)
		}
	}
}

func TestRebaseSpacesInPaths(t *testing.T) {
	isolate(t)
	tr := testutil.NewRepo(t)
	for i := 0; i < 3; i++ {
		tr.Write("f"+strconv.Itoa(i), "x"+strconv.Itoa(i))
		tr.Commit("c" + strconv.Itoa(i))
	}
	moved := filepath.Join(t.TempDir(), "a dir with 'quote' and space")
	if err := os.MkdirAll(moved, 0o755); err != nil {
		t.Fatal(err)
	}
	moved = filepath.Join(moved, "repo")
	if err := os.Rename(tr.Dir, moved); err != nil {
		t.Fatal(err)
	}
	tr.Dir = moved
	tr.Git("config", "user.name", "Rebaser")
	tr.Git("config", "user.email", "rebaser@example.invalid")
	tr.Git("config", "commit.gpgsign", "false")
	f := &rebaseFixture{tr: tr, r: open(t, moved)}
	hashes := strings.Fields(tr.Git("log", "--reverse", "--format=%H"))
	f.hashes = hashes
	if !strings.Contains(f.r.GitDir(), " ") {
		t.Fatalf("git dir %q has no space", f.r.GitDir())
	}
	_, out, err := checkAndRun(t, f, RebaseReword, hashes[1:2], "text with space", binaryEditor(t))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readCommits(t, tr)[1].message; got != "text with space" {
		t.Errorf("message %q", got)
	}
	_, out, err = checkAndRun(t, f, RebaseResetAuthors, hashes[:1], "", binaryEditor(t))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readCommits(t, tr)[0].authorName; got != "Rebaser" {
		t.Errorf("author %q", got)
	}
	noRebaseState(t, f)
}

func TestRebaseCancel(t *testing.T) {
	f := newRebaseFixture(t, 3)
	writeHook(t, f, "commit-msg", "exec sleep 20")
	beforeHead := f.tr.Git("rev-parse", "HEAD")
	info, err := f.r.RebaseCheck(context.Background(), RebaseReword, f.hashes[1:2])
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	_, err = f.r.RebaseRun(ctx, info, map[string]string{f.hashes[1]: "new text"}, copyEditor)
	if err == nil {
		t.Fatal("no error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
	noRebaseState(t, f)
	if got := f.tr.Git("rev-parse", "HEAD"); got != beforeHead {
		t.Errorf("HEAD %s, want %s", got, beforeHead)
	}
	if got := f.tr.Git("symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Errorf("branch %q", got)
	}
}

func TestRebaseRunHistoryChanged(t *testing.T) {
	f := newRebaseFixture(t, 3)
	info, err := f.r.RebaseCheck(context.Background(), RebaseResetAuthors, f.hashes[1:2])
	if err != nil {
		t.Fatal(err)
	}
	f.tr.Write("more.txt", "more\n")
	f.tr.Commit("more")
	if _, err := f.r.RebaseRun(context.Background(), info, nil, copyEditor); !errors.Is(err, ErrHistoryChanged) {
		t.Errorf("error %v", err)
	}
}

func TestRebaseEmptyCommit(t *testing.T) {
	f := newRebaseFixture(t, 2)
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "empty")
	empty := f.tr.Git("rev-parse", "HEAD")
	f.tr.Git("commit", "-q", "--allow-empty", "-m", "empty two")
	for _, kind := range []RebaseKind{RebaseResetAuthors, RebaseReword} {
		_, out, err := checkAndRun(t, f, kind, []string{empty}, "reworded empty", copyEditor)
		if err != nil {
			t.Fatalf("kind %d: %v\n%s", kind, err, out)
		}
		empty = f.tr.Git("rev-parse", "HEAD~1")
	}
	if got := readCommits(t, f.tr); got[2].message != "reworded empty" || got[2].authorName != "Rebaser" || len(got) != 4 {
		t.Errorf("commits %+v", got)
	}
}
