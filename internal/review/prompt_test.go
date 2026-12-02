package review

import (
	"testing"

	"github.com/zeylos/g9t/internal/diff"
)

func body(id, path string, start, end int, text string) Comment {
	c := mk(id, path, start, end, Draft)
	c.Body = text
	return c
}

func TestPromptSpecExample(t *testing.T) {
	cs := []Comment{
		body("2", "internal/ui/table.go", 80, 80, "This loop runs for each frame. Move it to the load step."),
		body("1", "internal/git/log.go", 12, 14, "Return the error. Do not log it here."),
	}
	want := "Review of the working tree on branch `feat/log`. 2 comments.\n" +
		"Verify each comment against the current code before you change the code.\n" +
		"\n" +
		"internal/git/log.go:12-14\n" +
		"Return the error. Do not log it here.\n" +
		"\n" +
		"internal/ui/table.go:80\n" +
		"This loop runs for each frame. Move it to the load step.\n"
	got := Prompt(Header{Branch: "feat/log"}, cs, nil, diff.DefaultTemplates())
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestPromptHeaders(t *testing.T) {
	one := []Comment{body("1", "a.go", 1, 1, "x")}
	tpl := diff.DefaultTemplates()
	second := "Verify each comment against the current code before you change the code.\n\na.go:1\nx\n"
	tests := []struct {
		name string
		h    Header
		want string
	}{
		{"detached", Header{ShortHash: "abc1234"}, "Review of the working tree at `abc1234`. 1 comment.\n"},
		{"pull request", Header{PullRequest: true, Number: 12, HeadBranch: "feat/x", TargetBranch: "main"},
			"Review of pull request #12 (`feat/x` into `main`). 1 comment.\n"},
		{"merge request", Header{PullRequest: true, MergeRequest: true, Number: 3, HeadBranch: "feat/x", TargetBranch: "main"},
			"Review of merge request !3 (`feat/x` into `main`). 1 comment.\n"},
		{"pull request from a target", Target{Kind: TargetPullRequest, Number: 5, Forge: ForgeGitHub, HeadBranch: "h", BaseBranch: "b"}.Header(),
			"Review of pull request #5 (`h` into `b`). 1 comment.\n"},
		{"merge request from a target", Target{Kind: TargetPullRequest, Number: 5, Forge: ForgeGitLab, HeadBranch: "h", BaseBranch: "b"}.Header(),
			"Review of merge request !5 (`h` into `b`). 1 comment.\n"},
		{"branch", Header{Branch: "main"}, "Review of the working tree on branch `main`. 1 comment.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Prompt(tt.h, one, nil, tpl); got != tt.want+second {
				t.Fatalf("got:\n%s", got)
			}
		})
	}
}

func TestPromptSuffixes(t *testing.T) {
	idx := body("1", "a.go", 1, 1, "one")
	idx.Source = Source{Kind: SourceIndex}
	com := body("2", "b.go", 2, 2, "two")
	com.Source = Source{Kind: SourceCommit, Hash: "0123456789abcdef"}
	st := body("3", "c.go", 3, 3, "three")
	both := body("4", "d.go", 4, 4, "four")
	both.Source = Source{Kind: SourceCommit, Hash: "fedcba9876543210", Ref: "refs/heads/x"}
	got := Prompt(Header{Branch: "m"}, []Comment{idx, com, st, both}, map[string]bool{"3": true, "4": true}, diff.DefaultTemplates())
	want := "Review of the working tree on branch `m`. 4 comments.\n" +
		"Verify each comment against the current code before you change the code.\n" +
		"\na.go:1 (staged content)\none\n" +
		"\nb.go:2 (at 0123456)\ntwo\n" +
		"\nc.go:3 (the lines changed after this comment)\nthree\n" +
		"\nd.go:4 (at fedcba9) (the lines changed after this comment)\nfour\n"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestPromptOrder(t *testing.T) {
	cs := []Comment{
		body("1", "b.go", 1, 1, "b1"),
		body("2", "a.go", 20, 20, "a20"),
		body("3", "a.go", 3, 3, "a3"),
	}
	got := Prompt(Header{Branch: "m"}, cs, nil, diff.DefaultTemplates())
	want := "Review of the working tree on branch `m`. 3 comments.\n" +
		"Verify each comment against the current code before you change the code.\n" +
		"\na.go:3\na3\n\na.go:20\na20\n\nb.go:1\nb1\n"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
	if cs[0].ID != "1" {
		t.Fatal("input order changed")
	}
}

func TestPromptMultilineBody(t *testing.T) {
	cs := []Comment{body("1", "a.go", 1, 2, "line one\n\nline three  \n\n")}
	got := Prompt(Header{Branch: "m"}, cs, nil, diff.DefaultTemplates())
	want := "Review of the working tree on branch `m`. 1 comment.\n" +
		"Verify each comment against the current code before you change the code.\n" +
		"\na.go:1-2\nline one\n\nline three\n"
	if got != want {
		t.Fatalf("got:\n%q", got)
	}
}

func TestPromptCustomTemplates(t *testing.T) {
	tpl := diff.Templates{File: "@{path}", Line: "@{path}#L{line}", Range: "@{path}#L{start}-{end}"}
	cs := []Comment{body("1", "a.go", 4, 6, "r"), body("2", "b.go", 9, 9, "l")}
	got := Prompt(Header{Branch: "m"}, cs, nil, tpl)
	want := "Review of the working tree on branch `m`. 2 comments.\n" +
		"Verify each comment against the current code before you change the code.\n" +
		"\n@a.go#L4-6\nr\n\n@b.go#L9\nl\n"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestReference(t *testing.T) {
	tpl := diff.DefaultTemplates()
	if got := Reference(tpl, body("1", "a.go", 5, 5, "")); got != "a.go:5" {
		t.Fatal(got)
	}
	if got := Reference(tpl, body("1", "a.go", 5, 7, "")); got != "a.go:5-7" {
		t.Fatal(got)
	}
}
