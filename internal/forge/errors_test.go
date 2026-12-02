package forge

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func exit(tool string, code int, stdout, stderr string) error {
	return &ExitError{Tool: tool, Code: code, Stdout: []byte(stdout), Stderr: []byte(stderr)}
}

func TestClassifyGitHub(t *testing.T) {
	err := Classify("github.com", exit("gh", 1,
		`{"message":"Unprocessable Entity","errors":["Pull request review thread line must be part of the diff"],"documentation_url":"x","status":"422"}`,
		"gh: Unprocessable Entity (HTTP 422)\n"))
	var api *APIError
	if !errors.As(err, &api) {
		t.Fatalf("err = %T %v", err, err)
	}
	if api.Status != 422 || api.Message != "Unprocessable Entity" || len(api.Details) != 1 ||
		api.Details[0] != "Pull request review thread line must be part of the diff" {
		t.Errorf("api = %+v", api)
	}
	line, full := Describe(err)
	if line != "gh: Unprocessable Entity (HTTP 422): Pull request review thread line must be part of the diff" {
		t.Errorf("line = %q", line)
	}
	if !strings.Contains(full, "\n- Pull request review thread") {
		t.Errorf("full = %q", full)
	}
}

func TestClassifyGitHubForms(t *testing.T) {
	notFound := Classify("h", exit("gh", 1, `{"message":"Not Found","status":"404"}`, "gh: Not Found (HTTP 404)"))
	var api *APIError
	if !errors.As(notFound, &api) || api.Status != 404 || api.Message != "Not Found" {
		t.Errorf("404: %v", notFound)
	}
	bad := Classify("h", exit("gh", 1, `{"message":"Bad credentials","status":"401"}`, "gh: Bad credentials (HTTP 401)"))
	if !errors.Is(bad, ErrNoLogin) {
		t.Errorf("401 must match ErrNoLogin: %v", bad)
	}
	gql := Classify("h", exit("gh", 1,
		`{"data":null,"errors":[{"type":"NOT_FOUND","path":["repository"],"message":"Could not resolve to a Repository with the name 'a/b'."}]}`,
		"gh: Could not resolve to a Repository with the name 'a/b'.\n"))
	if !errors.As(gql, &api) || api.Status != 0 || api.Message != "Could not resolve to a Repository with the name 'a/b'." {
		t.Errorf("graphql: %#v", gql)
	}
	only := Classify("h", exit("gh", 1, "<html>", "gh: HTTP 502"))
	if !errors.As(only, &api) || api.Status != 502 || api.Message != "Bad Gateway" {
		t.Errorf("html: %#v", only)
	}
}

func TestClassifyLogin(t *testing.T) {
	err := Classify("github.com", exit("gh", 4, "", "To get started with GitHub CLI, please run:  gh auth login\n"))
	var login *LoginError
	if !errors.Is(err, ErrNoLogin) || !errors.As(err, &login) || login.Host != "github.com" {
		t.Fatalf("err = %#v", err)
	}
	line, full := Describe(err)
	if line != "gh has no login for github.com. Run: gh auth login --hostname github.com" || !strings.Contains(full, "To get started") {
		t.Errorf("line = %q full = %q", line, full)
	}
	glabLogin := Classify("git.example.com", exit("glab", 1, "", "the token for \"git.example.com\" is missing; run `glab auth login --hostname git.example.com` to re-authenticate"))
	if !errors.Is(glabLogin, ErrNoLogin) {
		t.Errorf("glab login: %#v", glabLogin)
	}
}

func TestClassifyGitLab(t *testing.T) {
	var api *APIError
	e404 := Classify("h", exit("glab", 1, `{"message":"404 Project Not Found"}`, "glab: 404 Project Not Found (HTTP 404)\n"))
	if !errors.As(e404, &api) || api.Status != 404 || api.Message != "404 Project Not Found" || api.Tool != "glab" {
		t.Errorf("404: %#v", e404)
	}
	e401 := Classify("h", exit("glab", 1, `{"message":"401 Unauthorized"}`, "glab: 401 Unauthorized (HTTP 401)\n"))
	if !errors.Is(e401, ErrNoLogin) {
		t.Errorf("401: %#v", e401)
	}
	obj := Classify("h", exit("glab", 1,
		`{"message":{"base":["Cannot approve"],"note":["can't be blank","too short"]}}`,
		"glab: map[message:map[base:[Cannot approve]]]\n"))
	if !errors.As(obj, &api) || api.Message != "request failed" || api.Status != 0 {
		t.Errorf("object message: %#v", obj)
	}
	want := []string{"base: Cannot approve", "note: can't be blank, too short"}
	if len(api.Details) != 2 || api.Details[0] != want[0] || api.Details[1] != want[1] {
		t.Errorf("details = %v", api.Details)
	}
	html := Classify("h", exit("glab", 1, "<html>oops</html>", "glab: HTTP 502\n"))
	if !errors.As(html, &api) || api.Status != 502 {
		t.Errorf("html: %#v", html)
	}
}

func TestClassifyOther(t *testing.T) {
	other := exit("gh", 1, "", "failed to run git: fatal: not a git repository\n")
	if got := Classify("h", other); got != other {
		t.Errorf("must keep the error: %#v", got)
	}
	plain := errors.New("x")
	if Classify("h", plain) != plain || Classify("h", nil) != nil {
		t.Error("non-exit errors must pass unchanged")
	}
	line, full := Describe(other)
	if line != "gh: failed to run git: fatal: not a git repository" || !strings.Contains(full, "exited with code 1") {
		t.Errorf("line = %q full = %q", line, full)
	}
}

func TestDescribeOthers(t *testing.T) {
	if l, f := Describe(nil); l != "" || f != "" {
		t.Error("nil")
	}
	if l, _ := Describe(&NoToolError{Tool: "glab"}); l != "glab is not installed" {
		t.Errorf("no tool: %q", l)
	}
	if l, _ := Describe(context.Canceled); l != "Canceled." {
		t.Errorf("canceled: %q", l)
	}
	if l, _ := Describe(context.DeadlineExceeded); !strings.Contains(l, "in time") {
		t.Errorf("deadline: %q", l)
	}
	l, f := Describe(errors.New("one\ntwo"))
	if l != "one" || f != "one\ntwo" {
		t.Errorf("plain: %q %q", l, f)
	}
	if l, _ := Describe(&NoForgeError{Remote: "origin"}); l != "g9t cannot read a host and a repository from the URL of the remote origin." {
		t.Errorf("no forge: %q", l)
	}
}

func TestClassifyGitLabBodyForms(t *testing.T) {
	tests := []struct {
		name, stdout, stderr string
		message              string
		details              []string
	}{
		{"string", `{"message":"400 Bad request"}`, "glab: map[message:400 Bad request]\n", "400 Bad request", nil},
		{"array", `{"message":["Note can't be blank"]}`, "glab: map[message:[Note can't be blank]]\n", "Note can't be blank", nil},
		{"array of two", `{"message":["a","b"]}`, "glab: map[message:[a b]]\n", "a; b", nil},
		{"object", `{"message":{"field":["text"]}}`, "glab: map[message:map[field:[text]]]\n", "request failed", []string{"field: text"}},
		{"nested object", `{"message":{"base":{"x":["y","z"]}}}`, "glab: map[message:map[base:map[x:[y z]]]]\n", "request failed", []string{"base.x: y, z"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Classify("h", exit("glab", 1, tc.stdout, tc.stderr))
			var api *APIError
			if !errors.As(err, &api) {
				t.Fatalf("err = %#v", err)
			}
			if api.Message != tc.message || !reflect.DeepEqual(api.Details, tc.details) {
				t.Errorf("message %q details %v", api.Message, api.Details)
			}
			if line, full := Describe(err); strings.Contains(line, "map[") || strings.Contains(full, "map[") {
				t.Errorf("raw map text: %q %q", line, full)
			}
		})
	}
}

func TestClassifyGitHubBodyForms(t *testing.T) {
	err := Classify("h", exit("gh", 1, `{"message":"Validation Failed","errors":[{"resource":"x","message":"bad"}],"status":"422"}`, "gh: Validation Failed (HTTP 422)\n"))
	var api *APIError
	if !errors.As(err, &api) || api.Message != "Validation Failed" || !reflect.DeepEqual(api.Details, []string{"bad"}) {
		t.Errorf("err = %#v", err)
	}
}

func TestExitErrorKeepsOnePrefix(t *testing.T) {
	for _, tool := range []string{"gh", "glab"} {
		err := Classify("h", exit(tool, 1, "", tool+": something failed\n"))
		if line, _ := Describe(err); line != tool+": something failed" {
			t.Errorf("line = %q", line)
		}
		if got := exit(tool, 1, "", "plain text\n").Error(); got != tool+": plain text" {
			t.Errorf("got %q", got)
		}
	}
}

func TestDescribeUnknownResult(t *testing.T) {
	want := "The result is not known. Check the review on the forge before you submit again."
	for _, ctxErr := range []error{context.Canceled, context.DeadlineExceeded} {
		err := fmt.Errorf("wrapped: %w", &UnknownResultError{Err: ctxErr})
		line, full := Describe(err)
		if line != want || full != want {
			t.Errorf("%v: line %q full %q", ctxErr, line, full)
		}
		if !errors.Is(err, ctxErr) || !errors.Is(err, ErrUnknownResult) {
			t.Errorf("%v: Is fails", ctxErr)
		}
	}
}

func TestDescribeLoginAddsTheOtherToolHint(t *testing.T) {
	cases := []struct{ tool, first, hint string }{
		{"gh", "gh has no login for git.example.org. Run: gh auth login --hostname git.example.org", "If the remote is a GitLab, use :mr."},
		{"glab", "glab has no login for git.example.org. Run: glab auth login --hostname git.example.org", "If the remote is a GitHub, use :pr."},
	}
	for _, c := range cases {
		line, full := Describe(&LoginError{Tool: c.tool, Host: "git.example.org", Text: "tool says no\n"})
		if line != c.first {
			t.Errorf("%s: line %q", c.tool, line)
		}
		if want := c.first + "\n\ntool says no\n\n" + c.hint; full != want {
			t.Errorf("%s: full %q, want %q", c.tool, full, want)
		}
		if _, full := Describe(&LoginError{Tool: c.tool, Host: "h"}); !strings.HasSuffix(full, "\n\n"+c.hint) {
			t.Errorf("%s: no text: %q", c.tool, full)
		}
	}
}
