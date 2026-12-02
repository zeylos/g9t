package forge

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func script(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestRunStreamsApart(t *testing.T) {
	out, errb, err := ExecRunner{}.Run(context.Background(), Request{Tool: "sh", Args: []string{"-c", "echo out; echo err >&2"}})
	if err != nil || string(out) != "out\n" || string(errb) != "err\n" {
		t.Fatalf("out=%q err=%q error=%v", out, errb, err)
	}
}

func TestRunExitCode(t *testing.T) {
	out, errb, err := ExecRunner{}.Run(context.Background(), Request{Tool: "sh", Args: []string{"-c", "echo o; echo e >&2; exit 3"}})
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != 3 || string(ee.Stdout) != "o\n" || string(ee.Stderr) != "e\n" || ee.Tool != "sh" {
		t.Fatalf("err = %#v", err)
	}
	if string(out) != "o\n" || string(errb) != "e\n" {
		t.Errorf("out=%q err=%q", out, errb)
	}
}

func TestRunStdin(t *testing.T) {
	out, _, err := ExecRunner{}.Run(context.Background(), Request{Tool: "cat", Stdin: []byte(`{"a":1}`)})
	if err != nil || string(out) != `{"a":1}` {
		t.Fatalf("out=%q err=%v", out, err)
	}
	out, _, err = ExecRunner{}.Run(context.Background(), Request{Tool: "cat"})
	if err != nil || len(out) != 0 {
		t.Fatalf("empty stdin: out=%q err=%v", out, err)
	}
}

func TestRunEnv(t *testing.T) {
	t.Setenv("GH_REPO", "user/secret")
	t.Setenv("GH_DEBUG", "api")
	for _, name := range []string{"DEBUG", "GH_HOST", "GITLAB_URI", "GL_HOST", "GITLAB_URL", "GITLAB_REPO", "GLAB_DEBUG", "GLAB_DEBUG_HTTP", "GH_ENTERPRISE_TOKEN", "GH_TOKEN"} {
		t.Setenv(name, "user-value")
	}
	t.Setenv("PAGER", "less")
	t.Setenv("KEEP_ME", "yes")
	t.Setenv("GLAB_SEND_TELEMETRY", "true")
	out, _, err := ExecRunner{}.Run(context.Background(), Request{
		Tool:  "env",
		Env:   []string{"GITLAB_HOST=git.example.com", "NO_COLOR=0", "GITLAB_HOST=other.example.com", "SET_AND_UNSET=1"},
		Unset: []string{"GH_ENTERPRISE_TOKEN", "SET_AND_UNSET"},
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(out), "\n")
	count := func(entry string) int {
		n := 0
		for _, l := range lines {
			if l == entry {
				n++
			}
		}
		return n
	}
	for _, want := range []string{
		"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_PROMPT=1", "CLICOLOR=0", "PAGER=cat", "GH_PAGER=cat",
		"GLAB_PAGER=cat", "GLAB_CHECK_UPDATE=false", "GLAB_SEND_TELEMETRY=false", "KEEP_ME=yes", "GITLAB_HOST=other.example.com", "NO_COLOR=0", "GH_TOKEN=user-value", "GITLAB_URI=user-value", "GL_HOST=user-value", "GITLAB_URL=user-value",
	} {
		if count(want) != 1 {
			t.Errorf("%s appears %d times", want, count(want))
		}
	}
	for _, l := range lines {
		for _, bad := range []string{"GH_REPO=", "GH_DEBUG=", "NO_COLOR=1", "PAGER=less", "GITLAB_HOST=git.", "DEBUG=", "GH_HOST=",
			"GITLAB_REPO=", "GLAB_DEBUG=", "GLAB_DEBUG_HTTP=", "GH_ENTERPRISE_TOKEN=", "SET_AND_UNSET=", "GLAB_SEND_TELEMETRY=true"} {
			if strings.HasPrefix(l, bad) {
				t.Errorf("env must not hold %q", l)
			}
		}
	}
}

func TestRunDir(t *testing.T) {
	dir := t.TempDir()
	out, _, err := ExecRunner{}.Run(context.Background(), Request{Tool: "pwd", Dir: dir})
	real, _ := filepath.EvalSymlinks(dir)
	if got := strings.TrimSpace(string(out)); err != nil || (got != dir && got != real) {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestRunToolNotFound(t *testing.T) {
	_, _, err := ExecRunner{}.Run(context.Background(), Request{Tool: "g9t-no-such-tool"})
	var nt *NoToolError
	if !errors.Is(err, ErrNoTool) || !errors.As(err, &nt) || nt.Tool != "g9t-no-such-tool" {
		t.Fatalf("err = %#v", err)
	}
}

func TestRunRealScriptAsTool(t *testing.T) {
	script(t, "gh", `echo "args: $*"; echo "gh: Not Found (HTTP 404)" >&2; echo '{"message":"Not Found"}'; exit 1`)
	_, _, err := ExecRunner{}.Run(context.Background(), Request{Tool: "gh", Args: []string{"api", "x"}})
	var api *APIError
	if !errors.As(Classify("h", err), &api) || api.Status != 404 {
		t.Fatalf("err = %v", err)
	}
}

func TestRunContextAlreadyDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := (ExecRunner{}).Run(ctx, Request{Tool: "true"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestRunOutputLimit(t *testing.T) {
	_, _, err := ExecRunner{}.Run(context.Background(), Request{
		Tool: "sh",
		Args: []string{"-c", "head -c 70000000 /dev/zero; sleep 30"},
	})
	if !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestCapWriter(t *testing.T) {
	called := 0
	w := &capWriter{max: 4, onFull: func() { called++ }}
	n, err := w.Write([]byte("abcdef"))
	if n != 6 || err != nil || w.buf.String() != "abcd" || !w.full || called != 1 {
		t.Fatalf("n=%d err=%v buf=%q called=%d", n, err, w.buf.String(), called)
	}
	_, _ = w.Write([]byte("x"))
	if called != 1 || !bytes.Equal(w.buf.Bytes(), []byte("abcd")) {
		t.Error("a full writer must drop data and call once")
	}
}

func TestRunDiscardStdout(t *testing.T) {
	out, _, err := ExecRunner{}.Run(context.Background(), Request{Tool: "sh", Args: []string{"-c", "echo secret; echo err >&2"}, DiscardStdout: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("stdout = %q, want none", out)
	}
	out, _, err = ExecRunner{}.Run(context.Background(), Request{Tool: "sh", Args: []string{"-c", "echo secret"}})
	if err != nil || string(out) != "secret\n" {
		t.Errorf("stdout = %q, err = %v", out, err)
	}
}

type recordRunner struct{ got Request }

func (r *recordRunner) Run(_ context.Context, req Request) ([]byte, []byte, error) {
	r.got = req
	return nil, nil, nil
}

func TestInDirSetsDirOnlyWhenEmpty(t *testing.T) {
	rec := &recordRunner{}
	r := InDir(rec, "/repo")
	if _, _, err := r.Run(context.Background(), Request{Tool: "gh"}); err != nil || rec.got.Dir != "/repo" {
		t.Errorf("dir %q, err %v", rec.got.Dir, err)
	}
	if _, _, err := r.Run(context.Background(), Request{Tool: "gh", Dir: "/other"}); err != nil || rec.got.Dir != "/other" {
		t.Errorf("dir %q, err %v", rec.got.Dir, err)
	}
}
