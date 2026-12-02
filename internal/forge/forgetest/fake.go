package forgetest

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zeylos/g9t/internal/forge"
)

// Matcher tells if a rule applies to a request.
type Matcher func(forge.Request) bool

// Reply is the answer of a rule.
type Reply struct {
	Stdout, Stderr string
	// Exit is the exit code. A non-zero code gives *forge.ExitError.
	Exit int
	// Err is returned as is and wins over Exit.
	Err error
}

// Out is a successful reply with a stdout.
func Out(stdout string) Reply { return Reply{Stdout: stdout} }

// JSON is a successful reply with the JSON form of v on stdout.
func JSON(v any) Reply {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return Reply{Stdout: string(b)}
}

// Fail is a reply with a non-zero exit code and a stderr.
func Fail(exit int, stderr string) Reply { return Reply{Exit: exit, Stderr: stderr} }

// FailWith is a failing reply with a stdout and a stderr, as "gh api" and "glab api" give for an HTTP error.
func FailWith(exit int, stdout, stderr string) Reply {
	return Reply{Exit: exit, Stdout: stdout, Stderr: stderr}
}

// NoTool is the reply of a tool that is not installed.
func NoTool(tool string) Reply { return Reply{Err: &forge.NoToolError{Tool: tool}} }

// Cmd matches the tool and an exact run of arguments that appears in the request in this order.
func Cmd(tool string, args ...string) Matcher {
	return func(req forge.Request) bool {
		return req.Tool == tool && containsRun(req.Args, args)
	}
}

// Contains matches the tool and requires each fragment to be in the arguments joined with spaces.
func Contains(tool string, fragments ...string) Matcher {
	return func(req forge.Request) bool {
		if req.Tool != tool {
			return false
		}
		joined := strings.Join(req.Args, " ")
		for _, f := range fragments {
			if !strings.Contains(joined, f) {
				return false
			}
		}
		return true
	}
}

// Any matches each request.
func Any() Matcher { return func(forge.Request) bool { return true } }

func containsRun(args, run []string) bool {
	if len(run) == 0 {
		return true
	}
	for i := 0; i+len(run) <= len(args); i++ {
		if slices.Equal(args[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

type rule struct {
	match Matcher
	reply func(forge.Request) Reply
}

// FakeRunner is a forge.Runner that answers from rules and records each request.
// The first rule that matches answers. It is safe for concurrent use.
type FakeRunner struct {
	t     testing.TB
	mu    sync.Mutex
	rules []rule
	calls []forge.Request
}

var _ forge.Runner = (*FakeRunner)(nil)

// NewFakeRunner returns a runner that fails the test for a request that no rule matches.
func NewFakeRunner(t testing.TB) *FakeRunner {
	t.Helper()
	return &FakeRunner{t: t}
}

// On adds a rule with a fixed reply.
func (f *FakeRunner) On(m Matcher, reply Reply) *FakeRunner {
	return f.OnFunc(m, func(forge.Request) Reply { return reply })
}

// OnFunc adds a rule whose reply depends on the request.
func (f *FakeRunner) OnFunc(m Matcher, fn func(forge.Request) Reply) *FakeRunner {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = append(f.rules, rule{match: m, reply: fn})
	return f
}

// Run implements forge.Runner.
func (f *FakeRunner) Run(ctx context.Context, req forge.Request) ([]byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		if req.Write {
			return nil, nil, &forge.NotSentError{Err: err}
		}
		return nil, nil, err
	}
	req.Args = slices.Clone(req.Args)
	req.Stdin = slices.Clone(req.Stdin)
	req.Env = slices.Clone(req.Env)

	f.mu.Lock()
	f.calls = append(f.calls, req)
	var matched func(forge.Request) Reply
	for _, r := range f.rules {
		if r.match(req) {
			matched = r.reply
			break
		}
	}
	f.mu.Unlock()

	if matched == nil {
		f.t.Errorf("forgetest: no rule for request: %s %s (stdin %d bytes, env %v)",
			req.Tool, strings.Join(req.Args, " "), len(req.Stdin), req.Env)
		return nil, nil, fmt.Errorf("forgetest: no rule for %s %s", req.Tool, strings.Join(req.Args, " "))
	}
	reply := matched(req)
	if reply.Err != nil {
		return nil, nil, reply.Err
	}
	stdout, stderr := []byte(reply.Stdout), []byte(reply.Stderr)
	if req.DiscardStdout {
		stdout = nil
	}
	if reply.Exit != 0 {
		return stdout, stderr, &forge.ExitError{Tool: req.Tool, Args: req.Args, Code: reply.Exit, Stdout: stdout, Stderr: stderr}
	}
	return stdout, stderr, nil
}

// Calls returns a copy of all requests in the order of arrival.
func (f *FakeRunner) Calls() []forge.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// CallsMatching returns the requests that the matcher accepts.
func (f *FakeRunner) CallsMatching(m Matcher) []forge.Request {
	var out []forge.Request
	for _, c := range f.Calls() {
		if m(c) {
			out = append(out, c)
		}
	}
	return out
}
