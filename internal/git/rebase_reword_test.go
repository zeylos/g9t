package git

import (
	"context"
	"errors"
	"testing"
)

func rewordMany(t *testing.T, f *rebaseFixture, selected []string, messages map[string]string) (RebaseInfo, string, error) {
	t.Helper()
	info, err := f.r.RebaseCheck(context.Background(), RebaseReword, selected)
	if err != nil {
		t.Fatalf("RebaseCheck: %v", err)
	}
	out, err := f.r.RebaseRun(context.Background(), info, messages, copyEditor)
	return info, out, err
}

func sameExceptMessage(t *testing.T, before, after []commitData, changed map[int]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("%d commits, want %d", len(after), len(before))
	}
	for i := range before {
		if after[i].tree != before[i].tree || after[i].authorName != before[i].authorName || after[i].authorDate != before[i].authorDate {
			t.Errorf("commit %d: tree or author changed", i)
		}
		want := before[i].message
		if m, ok := changed[i]; ok {
			want = m
		}
		if after[i].message != want {
			t.Errorf("commit %d: message %q, want %q", i, after[i].message, want)
		}
	}
}

func TestRebaseRewordMany(t *testing.T) {
	t.Run("two adjacent commits", func(t *testing.T) {
		f := newRebaseFixture(t, 4)
		before := readCommits(t, f.tr)
		_, out, err := rewordMany(t, f, f.hashes[1:3], map[string]string{f.hashes[1]: "one new", f.hashes[2]: "two new\n\nbody"})
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		sameExceptMessage(t, before, readCommits(t, f.tr), map[int]string{1: "one new", 2: "two new\n\nbody"})
		noRebaseState(t, f)
	})
	t.Run("three commits including the root", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		before := readCommits(t, f.tr)
		_, out, err := rewordMany(t, f, f.hashes, map[string]string{f.hashes[0]: "a", f.hashes[1]: "b", f.hashes[2]: "c"})
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		sameExceptMessage(t, before, readCommits(t, f.tr), map[int]string{0: "a", 1: "b", 2: "c"})
	})
	t.Run("a subset has a new text", func(t *testing.T) {
		f := newRebaseFixture(t, 4)
		before := readCommits(t, f.tr)
		_, out, err := rewordMany(t, f, f.hashes[:3], map[string]string{f.hashes[1]: "only this"})
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		after := readCommits(t, f.tr)
		sameExceptMessage(t, before, after, map[int]string{1: "only this"})
		if after[0].hash != before[0].hash {
			t.Error("the unchanged oldest commit got a new hash")
		}
	})
	t.Run("commits that are not adjacent", func(t *testing.T) {
		f := newRebaseFixture(t, 5)
		before := readCommits(t, f.tr)
		_, out, err := rewordMany(t, f, []string{f.hashes[3], f.hashes[1]}, map[string]string{f.hashes[1]: "x", f.hashes[3]: "y"})
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		sameExceptMessage(t, before, readCommits(t, f.tr), map[int]string{1: "x", 3: "y"})
	})
	t.Run("a message for a commit that is not selected", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		before := readCommits(t, f.tr)
		_, _, err := rewordMany(t, f, f.hashes[:2], map[string]string{f.hashes[2]: "x"})
		if err == nil {
			t.Fatal("no error")
		}
		sameExceptMessage(t, before, readCommits(t, f.tr), nil)
		noRebaseState(t, f)
	})
	t.Run("a merge in the range", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		f.tr.Git("checkout", "-q", "-b", "side", f.hashes[0])
		f.tr.Write("side.txt", "side\n")
		f.tr.Commit("side")
		f.tr.Git("checkout", "-q", "main")
		f.tr.Git("merge", "--no-ff", "-q", "-m", "merge", "side")
		if _, err := f.r.RebaseCheck(context.Background(), RebaseReword, []string{f.hashes[1], f.hashes[2]}); !errors.Is(err, ErrMergeInRange) {
			t.Errorf("error %v", err)
		}
	})
	t.Run("commit-msg stops the rebase", func(t *testing.T) {
		f := newRebaseFixture(t, 3)
		writeHook(t, f, "commit-msg", "echo no >&2; exit 1")
		before := readCommits(t, f.tr)
		head := f.tr.Git("rev-parse", "HEAD")
		_, _, err := rewordMany(t, f, f.hashes[1:], map[string]string{f.hashes[1]: "a", f.hashes[2]: "b"})
		if err == nil {
			t.Fatal("no error")
		}
		if f.tr.Git("rev-parse", "HEAD") != head {
			t.Error("HEAD changed")
		}
		sameExceptMessage(t, before, readCommits(t, f.tr), nil)
		noRebaseState(t, f)
	})
}
