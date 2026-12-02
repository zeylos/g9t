package review

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func mk(id, path string, start, end int, st State) Comment {
	return Comment{ID: id, State: st, Path: path, StartLine: start, EndLine: end, Source: Source{Kind: SourceWorktree}}
}

func TestAddSetsFields(t *testing.T) {
	var r Review
	c := r.Add(Comment{Path: "a", State: Sent}, t0.Add(time.Millisecond))
	if len(c.ID) != 8 || c.State != Draft || !c.CreatedAt.Equal(t0) || !c.UpdatedAt.Equal(t0) {
		t.Fatalf("%+v", c)
	}
	d := r.Add(Comment{ID: "keep"}, t0)
	if d.ID != "keep" || len(r.Comments) != 2 {
		t.Fatalf("%+v", d)
	}
}

func TestEdit(t *testing.T) {
	r := Review{Comments: []Comment{mk("a", "p", 1, 1, Sent)}}
	later := t0.Add(time.Hour)
	if err := r.Edit("a", "new", later); err != nil {
		t.Fatal(err)
	}
	c, _ := r.Find("a")
	if c.Body != "new" || c.State != Draft || !c.UpdatedAt.Equal(later) {
		t.Fatalf("%+v", c)
	}
	if err := r.Edit("zz", "x", later); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestRemove(t *testing.T) {
	r := Review{Comments: []Comment{mk("a", "p", 1, 1, Draft), mk("b", "p", 2, 2, Draft)}}
	if err := r.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Find("a"); ok || len(r.Comments) != 1 {
		t.Fatal("not removed")
	}
	if err := r.Remove("a"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestResolve(t *testing.T) {
	r := Review{Comments: []Comment{mk("a", "p", 1, 1, Draft), mk("b", "p", 2, 2, Sent)}}
	if err := r.Resolve("a"); !errors.Is(err, ErrNotSent) {
		t.Fatal(err)
	}
	if err := r.Resolve("b"); err != nil {
		t.Fatal(err)
	}
	if err := r.Resolve("b"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if len(r.Comments) != 1 {
		t.Fatal("wrong count")
	}
}

func TestMarkSent(t *testing.T) {
	r := Review{Comments: []Comment{mk("a", "p", 1, 1, Draft), mk("b", "p", 2, 2, Draft), mk("c", "p", 3, 3, Draft)}}
	r.MarkSent([]string{"a", "c", "none"}, t0)
	for id, want := range map[string]State{"a": Sent, "b": Draft, "c": Sent} {
		if c, _ := r.Find(id); c.State != want {
			t.Fatalf("%s is %s", id, c.State)
		}
	}
}

func TestClear(t *testing.T) {
	r := Review{Comments: []Comment{mk("a", "p", 1, 1, Draft), mk("b", "p", 2, 2, Sent), mk("c", "p", 3, 3, Sent)}}
	if n := r.ClearSent(); n != 2 || len(r.Comments) != 1 || r.Comments[0].ID != "a" {
		t.Fatalf("%d %+v", n, r.Comments)
	}
	if n := r.ClearAll(); n != 1 || len(r.Comments) != 0 {
		t.Fatal(n)
	}
	if n := r.ClearAll(); n != 0 {
		t.Fatal(n)
	}
}

func TestDraftsAndSort(t *testing.T) {
	r := Review{Comments: []Comment{
		mk("e", "b", 1, 1, Draft),
		mk("d", "a", 5, 5, Draft),
		mk("s", "a", 1, 1, Sent),
		mk("c", "a", 2, 9, Draft),
		mk("b", "a", 2, 3, Draft),
		mk("a", "a", 2, 3, Draft),
	}}
	var ids []string
	for _, c := range r.Drafts() {
		ids = append(ids, c.ID)
	}
	if want := []string{"a", "b", "c", "d", "e"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("drafts %v", ids)
	}
	cs := append([]Comment(nil), r.Comments...)
	Sort(cs)
	ids = nil
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	if want := []string{"s", "a", "b", "c", "d", "e"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("sort %v", ids)
	}
}

func TestCounts(t *testing.T) {
	cs := []Comment{mk("a", "p", 1, 1, Draft), mk("b", "p", 1, 1, Sent), mk("c", "p", 1, 1, Draft)}
	d, s, st := Counts(cs, map[string]bool{"a": true, "c": true, "x": true})
	if d != 2 || s != 1 || st != 2 {
		t.Fatal(d, s, st)
	}
}

func TestShows(t *testing.T) {
	wt := SideID{Kind: SourceWorktree}
	ix := SideID{Kind: SourceIndex}
	cm := func(h, ref string) SideID { return SideID{Kind: SourceCommit, Hash: h, Ref: ref} }
	src := func(k SourceKind, h, ref string) Comment {
		return Comment{Source: Source{Kind: k, Hash: h, Ref: ref}}
	}
	tests := []struct {
		name          string
		c             Comment
		base, compare SideID
		want          Where
	}{
		{"worktree on compare", src(SourceWorktree, "", ""), cm("a", ""), wt, OnCompare},
		{"worktree on base", src(SourceWorktree, "", ""), wt, cm("a", ""), OnBase},
		{"worktree hidden", src(SourceWorktree, "", ""), ix, cm("a", ""), Hidden},
		{"index on compare", src(SourceIndex, "", ""), cm("a", ""), ix, OnCompare},
		{"index on base", src(SourceIndex, "", ""), ix, wt, OnBase},
		{"index hidden", src(SourceIndex, "", ""), cm("a", ""), wt, Hidden},
		{"ref same hash", src(SourceCommit, "a", "refs/heads/x"), cm("z", ""), cm("a", "refs/heads/x"), OnCompare},
		{"ref moved", src(SourceCommit, "a", "refs/heads/x"), cm("z", ""), cm("b", "refs/heads/x"), OnCompare},
		{"ref moved on base", src(SourceCommit, "a", "refs/heads/x"), cm("b", "refs/heads/x"), wt, OnBase},
		{"ref other branch", src(SourceCommit, "a", "refs/heads/x"), cm("a", "refs/heads/y"), wt, Hidden},
		{"ref pr-head", src(SourceCommit, "a", "pr-head"), cm("z", ""), cm("b", "pr-head"), OnCompare},
		{"hash on base", src(SourceCommit, "a", ""), cm("a", ""), wt, OnBase},
		{"hash on compare", src(SourceCommit, "a", ""), ix, cm("a", ""), OnCompare},
		{"hash differs", src(SourceCommit, "a", ""), cm("b", ""), wt, Hidden},
		{"hash with branch side", src(SourceCommit, "a", ""), cm("b", ""), cm("a", "refs/heads/x"), OnCompare},
		{"both match", src(SourceWorktree, "", ""), wt, wt, OnCompare},
		{"both hash match", src(SourceCommit, "a", ""), cm("a", ""), cm("a", ""), OnCompare},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Shows(tt.c, tt.base, tt.compare); got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestLineRange(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		start, end int
		want       []string
		ok         bool
	}{
		{"start", "a\nb\nc\n", 1, 2, []string{"a", "b"}, true},
		{"middle", "a\nb\nc\nd\n", 2, 3, []string{"b", "c"}, true},
		{"end", "a\nb\nc\n", 3, 3, []string{"c"}, true},
		{"no final newline", "a\nb\nc", 2, 3, []string{"b", "c"}, true},
		{"crlf", "a\r\nb\r\nc\r\n", 1, 2, []string{"a", "b"}, true},
		{"past end", "a\nb\n", 2, 3, nil, false},
		{"empty file", "", 1, 1, nil, false},
		{"empty line", "\n", 1, 1, []string{""}, true},
		{"zero start", "a\n", 0, 1, nil, false},
		{"reversed", "a\nb\n", 2, 1, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := LineRange([]byte(tt.content), tt.start, tt.end)
			if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %q %v", got, ok)
			}
		})
	}
}

func TestIsStale(t *testing.T) {
	c := Comment{StartLine: 2, EndLine: 3, LineText: []string{"b", "c"}}
	tests := []struct {
		name    string
		content string
		exists  bool
		want    bool
	}{
		{"same", "a\nb\nc\nd\n", true, false},
		{"same no final newline", "a\nb\nc", true, false},
		{"same crlf", "a\r\nb\r\nc\r\n", true, false},
		{"one character", "a\nb\ncx\n", true, true},
		{"past end", "a\nb\n", true, true},
		{"missing file", "", false, true},
		{"moved lines", "x\na\nb\nc\n", true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsStale(c, []byte(tt.content), tt.exists); got != tt.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestIsStaleCommitWithoutRef(t *testing.T) {
	c := Comment{Source: Source{Kind: SourceCommit, Hash: "abc"}, StartLine: 1, EndLine: 1, LineText: []string{"a"}}
	for _, content := range []string{"", "b\n", "a\n"} {
		if IsStale(c, []byte(content), false) || IsStale(c, []byte(content), true) {
			t.Fatalf("stale for %q", content)
		}
	}
	c.Source.Ref = "refs/heads/x"
	if !IsStale(c, nil, false) {
		t.Fatal("commit with Ref and no content must be stale")
	}
}

func TestDraftsUseSortOrder(t *testing.T) {
	r := &Review{Comments: []Comment{
		{ID: "a", State: Draft, Path: "p", StartLine: 1, EndLine: 9},
		{ID: "b", State: Draft, Path: "p", StartLine: 1, EndLine: 2},
		{ID: "c", State: Draft, Path: "a", StartLine: 5, EndLine: 5},
	}}
	got := r.Drafts()
	if got[0].ID != "c" || got[1].ID != "b" || got[2].ID != "a" {
		t.Fatalf("got %+v", got)
	}
}

func TestEditSameBodyChangesNothing(t *testing.T) {
	r := &Review{Comments: []Comment{{ID: "a", State: Sent, Body: "x", UpdatedAt: t0}}}
	if err := r.Edit("a", "x", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if c := r.Comments[0]; c.State != Sent || !c.UpdatedAt.Equal(t0) {
		t.Fatalf("changed: %+v", c)
	}
}

func TestPullRequestHead(t *testing.T) {
	if RefPRHead != "pr-head" {
		t.Fatal(RefPRHead)
	}
	c := Comment{Source: Source{Kind: SourceCommit, Hash: "old", Ref: RefPRHead}, StartLine: 2, EndLine: 2, LineText: []string{"b"}}
	head := SideID{Kind: SourceCommit, Hash: "new", Ref: RefPRHead}
	merge := SideID{Kind: SourceCommit, Hash: "base"}
	if got := Shows(c, merge, head); got != OnCompare {
		t.Fatalf("after the head moved: %d", got)
	}
	if got := Shows(c, head, SideID{Kind: SourceWorktree}); got != OnBase {
		t.Fatalf("on base: %d", got)
	}
	if got := Shows(c, merge, SideID{Kind: SourceCommit, Hash: "old", Ref: "refs/heads/x"}); got != Hidden {
		t.Fatalf("branch with the same hash: %d", got)
	}
	if IsStale(c, []byte("a\nb\n"), true) {
		t.Fatal("same text is stale")
	}
	if !IsStale(c, []byte("a\nB\n"), true) || !IsStale(c, nil, false) {
		t.Fatal("changed text must be stale")
	}
}

func TestMarkSentIf(t *testing.T) {
	var r Review
	a := r.Add(Comment{Path: "p", StartLine: 1, EndLine: 1, Body: "one"}, t0)
	b := r.Add(Comment{Path: "p", StartLine: 2, EndLine: 2, Body: "two"}, t0)
	c := r.Add(Comment{Path: "p", StartLine: 3, EndLine: 3, Body: "three"}, t0)
	d := r.Add(Comment{Path: "p", StartLine: 4, EndLine: 4, Body: "four"}, t0)
	sent := map[string]SentMark{a.ID: MarkOf(a), b.ID: MarkOf(b), c.ID: MarkOf(c), d.ID: MarkOf(d), "gone": {Body: "x", UpdatedAt: t0}}
	later := t0.Add(time.Minute)
	if err := r.Edit(b.ID, "two edited", later); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(c.ID); err != nil {
		t.Fatal(err)
	}
	changed := r.MarkSentIf(sent, later.Add(time.Minute))
	if len(changed) != 1 || changed[0] != b.ID {
		t.Fatalf("changed = %v, want only %s", changed, b.ID)
	}
	for id, want := range map[string]State{a.ID: Sent, b.ID: Draft, d.ID: Sent} {
		if got, _ := r.Find(id); got.State != want {
			t.Errorf("%s is %s, want %s", id, got.State, want)
		}
	}
	if got, _ := r.Find(b.ID); got.Body != "two edited" {
		t.Errorf("body = %q", got.Body)
	}
}

func TestMarkSentIfSameBodyNewTime(t *testing.T) {
	var r Review
	a := r.Add(Comment{Path: "p", StartLine: 1, EndLine: 1, Body: "one"}, t0)
	sent := map[string]SentMark{a.ID: MarkOf(a)}
	r.Comments[0].UpdatedAt = t0.Add(time.Hour)
	if changed := r.MarkSentIf(sent, t0.Add(2*time.Hour)); len(changed) != 1 {
		t.Fatalf("changed = %v", changed)
	}
	if r.Comments[0].State != Draft {
		t.Error("a comment with a new update time must stay draft")
	}
}

func TestChangedSince(t *testing.T) {
	var r Review
	a := r.Add(Comment{Path: "p", StartLine: 1, EndLine: 1, Body: "one"}, t0)
	b := r.Add(Comment{Path: "p", StartLine: 2, EndLine: 2, Body: "two"}, t0)
	sent := map[string]SentMark{a.ID: MarkOf(a), b.ID: MarkOf(b)}
	if got := r.ChangedSince(sent); len(got) != 0 {
		t.Fatalf("changed = %v", got)
	}
	if err := r.Remove(b.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.ChangedSince(sent); len(got) != 1 || got[0] != b.ID {
		t.Fatalf("a removed comment must be a change: %v", got)
	}
}
