package git

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseStatus(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []StatusEntry
	}{
		{"modified in the working tree", "1 .M N... 100644 100644 100644 aaa bbb a.txt\x00", []StatusEntry{{Path: "a.txt", X: '.', Y: 'M'}}},
		{"staged", "1 M. N... 100644 100644 100644 aaa bbb a.txt\x00", []StatusEntry{{Path: "a.txt", X: 'M', Y: '.'}}},
		{"staged and modified", "1 MM N... 100644 100644 100644 aaa bbb a.txt\x00", []StatusEntry{{Path: "a.txt", X: 'M', Y: 'M'}}},
		{"deleted", "1 .D N... 100644 100644 000000 aaa bbb gone.txt\x00", []StatusEntry{{Path: "gone.txt", X: '.', Y: 'D'}}},
		{"untracked", "? new.txt\x00", []StatusEntry{{Path: "new.txt", X: '?', Y: '?', Untracked: true}}},
		{"ignored entry is dropped", "! ignored.txt\x00", nil},
		{"staged rename", "2 R. N... 100644 100644 100644 aaa bbb R100 new.txt\x00old.txt\x00? x\x00", []StatusEntry{{Path: "new.txt", OldPath: "old.txt", X: 'R', Y: '.'}, {Path: "x", X: '?', Y: '?', Untracked: true}}},
		{"conflict", "u UU N... 100644 100644 100644 100644 aaa bbb ccc both.txt\x00", []StatusEntry{{Path: "both.txt", X: 'U', Y: 'U', Unmerged: true}}},
		{"path with a space", "1 .M N... 100644 100644 100644 aaa bbb dir with space/a b.txt\x00? c d.txt\x00", []StatusEntry{{Path: "dir with space/a b.txt", X: '.', Y: 'M'}, {Path: "c d.txt", X: '?', Y: '?', Untracked: true}}},
		{"path with an accent", "1 .M N... 100644 100644 100644 aaa bbb café.txt\x00", []StatusEntry{{Path: "café.txt", X: '.', Y: 'M'}}},
		{"empty", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseStatus([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseStatusErrors(t *testing.T) {
	for _, in := range []string{"1 .M short\x00", "2 R. N... 1 1 1 a b R100 new\x00", "?\x00"} {
		if _, err := parseStatus([]byte(in)); err == nil {
			t.Errorf("no error for %q", in)
		}
	}
}

func TestParseNameStatus(t *testing.T) {
	in := "M\x00a.txt\x00A\x00dir/b c.txt\x00R088\x00old.txt\x00new.txt\x00D\x00café.txt\x00C075\x00s\x00t\x00"
	want := []FileChange{
		{Path: "a.txt", Status: 'M'},
		{Path: "dir/b c.txt", Status: 'A'},
		{Path: "new.txt", OldPath: "old.txt", Status: 'R'},
		{Path: "café.txt", Status: 'D'},
		{Path: "t", OldPath: "s", Status: 'C'},
	}
	got, err := parseNameStatus([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := parseNameStatus([]byte("R100\x00old\x00")); err == nil {
		t.Error("no error for a truncated rename")
	}
}

func TestParseBranches(t *testing.T) {
	rec := func(ref, hash, short, up, unix, head, symref, subject string) string {
		return strings.Join([]string{ref, hash, short, up, unix, head, symref, subject}, "\x00") + "\x00\n"
	}
	in := rec("refs/remotes/origin/HEAD", "h1", "h1", "", "300", " ", "refs/remotes/origin/main", "s") +
		rec("refs/remotes/origin/main", "h1", "h1", "", "300", " ", "", "remote main") +
		rec("refs/heads/topic", "h2", "h2", "origin/topic", "200", " ", "", "topic subject") +
		rec("refs/heads/main", "h3", "h3", "origin/main", "100", "*", "", "main subject")
	got, err := parseBranches([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Branch{
		{Name: "main", Ref: "refs/heads/main", Hash: "h3", Short: "h3", Upstream: "origin/main", Subject: "main subject", Time: time.Unix(100, 0), Current: true},
		{Name: "topic", Ref: "refs/heads/topic", Hash: "h2", Short: "h2", Upstream: "origin/topic", Subject: "topic subject", Time: time.Unix(200, 0)},
		{Name: "origin/main", Ref: "refs/remotes/origin/main", Hash: "h1", Short: "h1", Subject: "remote main", Time: time.Unix(300, 0), Remote: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseTags(t *testing.T) {
	rec := func(f ...string) string {
		return strings.Join(f, "\x00") + "\x00\n"
	}
	in := rec("refs/tags/v2", "tag", "tagobj", "tagshort", "commit", "c2", "c2s", "200", "annotated subject") +
		rec("refs/tags/v1", "commit", "c1", "c1s", "", "", "", "100", "commit subject") +
		rec("refs/tags/blob", "blob", "b", "bs", "", "", "", "50", "x") +
		rec("refs/tags/nested", "tag", "t", "ts", "tag", "t2", "t2s", "40", "x")
	got, err := parseTags([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Tag{
		{Name: "v2", Ref: "refs/tags/v2", Object: "tagobj", Hash: "c2", Short: "c2s", Subject: "annotated subject", Time: time.Unix(200, 0), Annotated: true},
		{Name: "v1", Ref: "refs/tags/v1", Object: "c1", Hash: "c1", Short: "c1s", Subject: "commit subject", Time: time.Unix(100, 0)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseCommits(t *testing.T) {
	in := "h2\x00h2s\x00Ann\x00200\x00p1 p2\x00merge it\x00h1\x00h1s\x00Bob\x00100\x00\x00root\x00"
	got, err := parseCommits([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Commit{
		{Hash: "h2", Short: "h2s", Author: "Ann", Time: time.Unix(200, 0), Parents: []string{"p1", "p2"}, Subject: "merge it"},
		{Hash: "h1", Short: "h1s", Author: "Bob", Time: time.Unix(100, 0), Subject: "root"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseStashes(t *testing.T) {
	in := "stash@{0}\x00h1\x00200\x00On feature: my note: with colon\x00stash@{1}\x00h2\x00100\x00WIP on main: abc1234 subject\x00"
	got, err := parseStashes([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Stash{
		{Name: "stash@{0}", Hash: "h1", Branch: "feature", Subject: "On feature: my note: with colon", Time: time.Unix(200, 0)},
		{Name: "stash@{1}", Hash: "h2", Branch: "main", Subject: "WIP on main: abc1234 subject", Time: time.Unix(100, 0)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestErrorFirstLine(t *testing.T) {
	e := &Error{Args: []string{"status"}, Stderr: "\n  \nfatal: boom\nmore\n", ExitCode: 128}
	if e.FirstLine() != "fatal: boom" {
		t.Errorf("FirstLine = %q", e.FirstLine())
	}
	if got := e.Error(); got != "git status: fatal: boom" {
		t.Errorf("Error = %q", got)
	}
	if got := (&Error{Args: []string{"x"}, ExitCode: 3}).Error(); got != "git x: exit code 3" {
		t.Errorf("Error = %q", got)
	}
}

func TestPendingChanges(t *testing.T) {
	tests := []struct {
		name             string
		in               []StatusEntry
		unstaged, staged bool
	}{
		{"no entry", nil, false, false},
		{"unstaged only", []StatusEntry{{X: '.', Y: 'M'}}, true, false},
		{"staged only", []StatusEntry{{X: 'M', Y: '.'}, {X: 'A', Y: '.'}}, false, true},
		{"staged and unstaged in one file", []StatusEntry{{X: 'M', Y: 'M'}}, true, false},
		{"staged and unstaged in two files", []StatusEntry{{X: 'M', Y: '.'}, {X: '.', Y: 'D'}}, true, true},
		{"untracked", []StatusEntry{{X: '?', Y: '?', Untracked: true}}, true, false},
		{"conflict", []StatusEntry{{X: 'U', Y: 'U', Unmerged: true}}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			unstaged, staged := pendingChanges(tt.in)
			if unstaged != tt.unstaged || staged != tt.staged {
				t.Fatalf("got %v, %v, want %v, %v", unstaged, staged, tt.unstaged, tt.staged)
			}
		})
	}
}
