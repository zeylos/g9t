package forgetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
)

func TestFakeRunnerMatchAndRecord(t *testing.T) {
	fr := NewFakeRunner(t)
	fr.On(Cmd("gh", "pr", "list"), Out(`[1]`))
	fr.On(Contains("gh", "reviews"), FailWith(1, `{"message":"Not Found"}`, "gh: Not Found (HTTP 404)"))
	fr.OnFunc(Cmd("glab", "api"), func(req forge.Request) Reply { return Out(string(req.Stdin)) })
	fr.On(Cmd("gh", "missing"), NoTool("gh"))

	out, _, err := fr.Run(context.Background(), forge.Request{Tool: "gh", Args: []string{"-R", "h/a/b", "pr", "list", "-L", "100"}})
	if err != nil || string(out) != "[1]" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	_, _, err = fr.Run(context.Background(), forge.Request{Tool: "gh", Args: []string{"api", "repos/a/b/pulls/1/reviews"}})
	var api *forge.APIError
	if !errors.As(forge.Classify("h", err), &api) || api.Status != 404 {
		t.Fatalf("err = %v", err)
	}
	stdin := []byte("body")
	out, _, err = fr.Run(context.Background(), forge.Request{Tool: "glab", Args: []string{"api", "x"}, Stdin: stdin, Env: []string{"GITLAB_HOST=h"}})
	if err != nil || string(out) != "body" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	stdin[0] = 'X'
	if _, _, err = fr.Run(context.Background(), forge.Request{Tool: "gh", Args: []string{"missing"}}); !errors.Is(err, forge.ErrNoTool) {
		t.Fatalf("err = %v", err)
	}

	calls := fr.Calls()
	if len(calls) != 4 || string(calls[2].Stdin) != "body" || calls[2].Env[0] != "GITLAB_HOST=h" || calls[0].Args[3] != "list" {
		t.Fatalf("calls = %+v", calls)
	}
	if got := fr.CallsMatching(Cmd("gh", "api")); len(got) != 1 {
		t.Errorf("CallsMatching = %d", len(got))
	}
}

type recordingTB struct {
	testing.TB
	errs []string
}

func (r *recordingTB) Helper() {}
func (r *recordingTB) Errorf(format string, args ...any) {
	r.errs = append(r.errs, strings.TrimSpace(strings.Join([]string{format}, "")))
}

func TestFakeRunnerNoMatch(t *testing.T) {
	rec := &recordingTB{TB: t}
	fr := NewFakeRunner(rec)
	fr.On(Cmd("gh", "pr"), Out("x"))
	_, _, err := fr.Run(context.Background(), forge.Request{Tool: "glab", Args: []string{"api", "user"}})
	if err == nil || len(rec.errs) != 1 || !strings.Contains(rec.errs[0], "no rule for request") {
		t.Fatalf("err = %v, errs = %v", err, rec.errs)
	}
	if len(fr.Calls()) != 1 {
		t.Error("an unmatched request must be recorded")
	}
}

func TestMatchers(t *testing.T) {
	req := forge.Request{Tool: "gh", Args: []string{"api", "--hostname", "h", "-X", "POST", "repos/a/b"}}
	if !Cmd("gh", "--hostname", "h")(req) || Cmd("gh", "h", "--hostname")(req) || Cmd("glab", "api")(req) {
		t.Error("Cmd")
	}
	if !Contains("gh", "POST repos", "api --host")(req) || Contains("gh", "nope")(req) {
		t.Error("Contains")
	}
	if !Any()(req) {
		t.Error("Any")
	}
}

func TestFakeToolWithRealRunner(t *testing.T) {
	ft := NewFakeTool(t, "gh").UsePATH()
	ft.Reply("*pr list*", `[{"number":1}]`)
	ft.ReplyExit("api*reviews*", 1, `{"message":"Not Found"}`, "gh: Not Found (HTTP 404)\n")

	r := forge.ExecRunner{}
	out, _, err := r.Run(context.Background(), forge.Request{Tool: "gh", Args: []string{"-R", "h/a/b", "pr", "list"}})
	if err != nil || string(out) != `[{"number":1}]` {
		t.Fatalf("out=%q err=%v", out, err)
	}
	body := []byte("{\"a\":\"line1\nline2\"}")
	out, errb, err := r.Run(context.Background(), forge.Request{Tool: "gh", Args: []string{"api", "-X", "POST", "a b", "x/reviews"}, Stdin: body})
	var api *forge.APIError
	if !errors.As(forge.Classify("h", err), &api) || api.Status != 404 || string(out) != `{"message":"Not Found"}` || !strings.Contains(string(errb), "HTTP 404") {
		t.Fatalf("out=%q err=%q error=%v", out, errb, err)
	}
	_, errb, err = r.Run(context.Background(), forge.Request{Tool: "gh", Args: []string{"other"}})
	var ee *forge.ExitError
	if !errors.As(err, &ee) || ee.Code != 97 || !strings.Contains(string(errb), "no rule for: other") {
		t.Fatalf("err = %v stderr = %q", err, errb)
	}

	calls := ft.Calls()
	if len(calls) != 3 {
		t.Fatalf("calls = %d", len(calls))
	}
	if strings.Join(calls[0].Args, "|") != "-R|h/a/b|pr|list" {
		t.Errorf("args = %q", calls[0].Args)
	}
	if calls[1].Args[3] != "a b" || string(calls[1].Stdin) != string(body) {
		t.Errorf("call 1 = %+v", calls[1])
	}
	env := strings.Join(calls[0].Env, "\n")
	if !strings.Contains(env, "GH_PROMPT_DISABLED=1") || strings.Contains(strings.ToLower(env), "token") {
		t.Errorf("env = %q", env)
	}
}
