package review

import (
	"reflect"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

func prComment(id, path string, start, end int, ref, body string) Comment {
	c := mk(id, path, start, end, Draft)
	c.Source = Source{Kind: SourceCommit, Hash: "abc", Ref: ref}
	c.Body = body
	return c
}

var testSides = Sides{Head: "head", Base: "abc"}

func TestBuildPlan(t *testing.T) {
	f := twoHunks(t, "-U3")
	files := map[string]diff.File{"a.txt": f}
	sent := prComment("s", "a.txt", 8, 8, RefPRHead, "sent")
	sent.State = Sent
	cs := []Comment{
		prComment("z", "z.txt", 3, 3, RefPRHead, "no diff for this file\n"),
		prComment("d", "a.txt", 25, 25, "", "removed line"),
		prComment("c", "a.txt", 20, 21, RefPRHead, "outside"),
		prComment("b", "a.txt", 25, 25, RefPRHead, "context"),
		prComment("a", "a.txt", 8, 12, RefPRHead, "range"),
		prComment("w", "a.txt", 8, 8, "", "old side, line 8 is context"),
		prComment("t", "a.txt", 9, 9, RefPRHead, "stale one"),
		prComment("x", "a.txt", 9, 9, "refs/heads/x", "other ref"),
		sent,
	}
	p := BuildPlan(cs, files, testSides, map[string]bool{"t": true}, diff.DefaultTemplates())

	var inline []string
	for _, it := range p.Inline {
		inline = append(inline, it.Comment.ID)
	}
	if want := []string{"w", "a", "b", "d"}; !reflect.DeepEqual(inline, want) {
		t.Fatalf("inline %v, want %v", inline, want)
	}
	if got := p.Inline[1]; got.Side != SideNew || got.StartLine != 8 || got.EndLine != 12 || got.OldLine != 12 || got.NewLine != 12 {
		t.Errorf("range item %+v", got)
	}
	if got := p.Inline[3]; got.Side != SideOld || got.OldLine != 25 || got.NewLine != 0 || got.Body != "removed line" {
		t.Errorf("removed item %+v", got)
	}
	if got := p.Inline[2]; got.OldLine != 26 || got.NewLine != 25 {
		t.Errorf("context item %+v", got)
	}
	want := "a.txt:9 (the lines changed after this comment)\n\nstale one\n\n" +
		"a.txt:9 (at abc)\n\nother ref\n\n" +
		"a.txt:20-21\n\noutside\n\n" +
		"z.txt:3\n\nno diff for this file"
	if p.MainText != want {
		t.Errorf("main text:\n%s\nwant:\n%s", p.MainText, want)
	}
	if len(p.Outside) != 4 {
		t.Errorf("outside %d", len(p.Outside))
	}
	if len(p.Sent) != 8 || p.Sent["a"].Body != "range" {
		t.Errorf("sent marks %v", p.Sent)
	}
	if len(p.IDs) != 8 {
		t.Errorf("ids %v", p.IDs)
	}
}

func TestBuildPlanEmpty(t *testing.T) {
	p := BuildPlan(nil, nil, Sides{}, nil, diff.DefaultTemplates())
	if p.MainText != "" || len(p.Inline) != 0 || len(p.Outside) != 0 || len(p.IDs) != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestJoinMainText(t *testing.T) {
	for _, tt := range []struct{ user, add, want string }{
		{"", "", ""}, {"hi\n", "", "hi"}, {"", "x", "x"}, {"hi\n\n", "x", "hi\n\nx"},
	} {
		if got := JoinMainText(tt.user, tt.add); got != tt.want {
			t.Errorf("%q + %q: got %q", tt.user, tt.add, got)
		}
	}
}

func TestBuildPlanSides(t *testing.T) {
	files := map[string]diff.File{"a.txt": twoHunks(t, "-U3")}
	mkc := func(id string, line int, src Source) Comment {
		c := mk(id, "a.txt", line, line, Draft)
		c.Source = src
		return c
	}
	cs := []Comment{
		mkc("headnew", 10, Source{Kind: SourceCommit, Hash: "head", Ref: RefPRHead}),
		mkc("oldhead", 10, Source{Kind: SourceCommit, Hash: "earlier", Ref: RefPRHead}),
		mkc("staleold", 10, Source{Kind: SourceCommit, Hash: "earlier", Ref: RefPRHead}),
		mkc("base", 25, Source{Kind: SourceCommit, Hash: "abc"}),
		mkc("addedline", 10, Source{Kind: SourceCommit, Hash: "head"}),
		mkc("movedbase", 25, Source{Kind: SourceCommit, Hash: "other"}),
		mkc("wt", 10, Source{Kind: SourceWorktree}),
		mkc("idx", 10, Source{Kind: SourceIndex}),
	}
	p := BuildPlan(cs, files, testSides, map[string]bool{"staleold": true}, diff.DefaultTemplates())
	got := map[string]LineSide{}
	for _, it := range p.Inline {
		got[it.Comment.ID] = it.Side
	}
	want := map[string]LineSide{"headnew": SideNew, "oldhead": SideNew, "base": SideOld}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inline %v, want %v", got, want)
	}
	for _, note := range []string{"a.txt:10 (at head)\n\n", "a.txt:25 (at other)\n\n", "a.txt:10 (staged content)\n\n"} {
		if !strings.Contains(p.MainText, note) {
			t.Errorf("main text lacks %q:\n%s", note, p.MainText)
		}
	}
}

func TestBuildPlanLocalCommentsNeverInline(t *testing.T) {
	files := map[string]diff.File{"a.txt": twoHunks(t, "-U3")}
	var cs []Comment
	for i, src := range []Source{{Kind: SourceWorktree}, {Kind: SourceIndex}, {Kind: SourceWorktree, Ref: RefPRHead}, {Kind: SourceIndex, Hash: "abc"}} {
		c := mk(string(rune('a'+i)), "a.txt", 10, 10, Draft)
		c.Source = src
		cs = append(cs, c)
	}
	p := BuildPlan(cs, files, testSides, nil, diff.DefaultTemplates())
	if len(p.Inline) != 0 || len(p.Outside) != len(cs) {
		t.Fatalf("%+v", p)
	}
}

func TestBuildPlanOldPath(t *testing.T) {
	files := map[string]diff.File{"new.txt": {Path: "new.txt", OldPath: "old.txt", Status: 'R', Lines: []diff.Line{{Kind: diff.Removed, Old: 1, Text: "x"}}, Hunks: []diff.Hunk{{Start: 0, End: 1}}}}
	c := mk("r", "new.txt", 1, 1, Draft)
	c.Source = Source{Kind: SourceCommit, Hash: "abc"}
	p := BuildPlan([]Comment{c}, files, testSides, nil, diff.DefaultTemplates())
	if len(p.Inline) != 1 || p.Inline[0].OldPath != "old.txt" {
		t.Fatalf("%+v", p)
	}
}
