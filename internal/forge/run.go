package forge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// MaxStdout is the largest stdout that the real runner accepts.
const MaxStdout = 64 << 20

const maxStderr = 1 << 20

var killDelay = 2 * time.Second

// Request is one run of a tool.
type Request struct {
	Tool string
	Args []string
	// Stdin is the standard input. Nil means an empty input.
	Stdin []byte
	// Env holds NAME=value entries that the runner adds to the environment.
	Env []string
	// Unset lists variable names that the runner removes from the environment, also when Env sets them.
	Unset []string
	// Dir is the working directory. Empty means the directory of g9t.
	Dir string
	// Write marks a request that changes data on the forge. A cancel or a time-out then gives *UnknownResultError.
	Write bool
	// DiscardStdout sends stdout to the null device. The runner returns no stdout then.
	DiscardStdout bool
}

// Runner runs a tool.
type Runner interface {
	// Run executes the tool with no terminal and returns stdout and stderr apart.
	// A non-zero exit gives *ExitError. A missing tool gives *NoToolError. A tool that does not start gives *StartError.
	Run(ctx context.Context, req Request) (stdout, stderr []byte, err error)
}

type dirRunner struct {
	Runner
	dir string
}

func (d dirRunner) Run(ctx context.Context, req Request) ([]byte, []byte, error) {
	if req.Dir == "" {
		req.Dir = d.dir
	}
	return d.Runner.Run(ctx, req)
}

// InDir returns a Runner that runs each request without a Dir in dir. A nil runner means ExecRunner.
func InDir(r Runner, dir string) Runner {
	if r == nil {
		r = ExecRunner{}
	}
	return dirRunner{Runner: r, dir: dir}
}

// ExecRunner is the Runner that starts real programs.
type ExecRunner struct{}

var _ Runner = ExecRunner{}

// fixedEnv stops prompts, pagers, colours and update checks of gh and glab, and the telemetry of glab.
var fixedEnv = []string{
	"GH_PROMPT_DISABLED=1",
	"GH_NO_UPDATE_NOTIFIER=1",
	"GH_NO_EXTENSION_UPDATE_NOTIFIER=1",
	"GH_SPINNER_DISABLED=1",
	"GH_PAGER=cat",
	"NO_PROMPT=1",
	"GLAB_CHECK_UPDATE=false",
	"GLAB_SHOW_WHATS_NEW=false",
	"GLAB_NOTIFY_SKILL_UPDATES=false",
	"GLAB_PAGER=cat",
	"GLAB_SEND_TELEMETRY=false",
	"NO_COLOR=1",
	"CLICOLOR=0",
	"PAGER=cat",
}

// droppedEnv holds variables of the user that change the result or print a token.
var droppedEnv = map[string]bool{
	"GH_HOST":         true,
	"GH_REPO":         true,
	"GH_FORCE_TTY":    true,
	"GH_DEBUG":        true,
	"DEBUG":           true,
	"GITLAB_REPO":     true,
	"GLAB_DEBUG_HTTP": true,
	"GLAB_DEBUG":      true,
}

func envName(entry string) string {
	name, _, _ := strings.Cut(entry, "=")
	return name
}

func buildEnv(extra, unset []string) []string {
	over := make(map[string]string, len(fixedEnv)+len(extra))
	order := make([]string, 0, len(fixedEnv)+len(extra))
	for _, group := range [][]string{fixedEnv, extra} {
		for _, entry := range group {
			name := envName(entry)
			if _, seen := over[name]; !seen {
				order = append(order, name)
			}
			over[name] = entry
		}
	}
	removed := make(map[string]bool, len(unset))
	for _, name := range unset {
		removed[name] = true
	}
	base := os.Environ()
	env := make([]string, 0, len(base)+len(order))
	for _, entry := range base {
		name := envName(entry)
		if _, replaced := over[name]; replaced || droppedEnv[name] || removed[name] {
			continue
		}
		env = append(env, entry)
	}
	for _, name := range order {
		if !removed[name] {
			env = append(env, over[name])
		}
	}
	return env
}

type capWriter struct {
	buf    bytes.Buffer
	max    int
	full   bool
	onFull func()
}

func (w *capWriter) Write(p []byte) (int, error) {
	room := w.max - w.buf.Len()
	if len(p) > room {
		w.buf.Write(p[:room])
		if !w.full {
			w.full = true
			if w.onFull != nil {
				w.onFull()
			}
		}
		return len(p), nil
	}
	w.buf.Write(p)
	return len(p), nil
}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, req Request) ([]byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		if req.Write {
			return nil, nil, &NotSentError{Err: err}
		}
		return nil, nil, err
	}
	path, err := exec.LookPath(req.Tool)
	if err != nil {
		return nil, nil, &NoToolError{Tool: req.Tool}
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.Command(path, req.Args...)
	cmd.Dir = req.Dir
	cmd.Env = buildEnv(req.Env, req.Unset)
	if len(req.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(req.Stdin)
	}
	out := &capWriter{max: MaxStdout, onFull: cancel}
	errw := &capWriter{max: maxStderr}
	cmd.Stderr = errw
	if !req.DiscardStdout {
		cmd.Stdout = out
	}
	cmd.WaitDelay = killDelay + time.Second
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, nil, &StartError{Tool: req.Tool, Err: err}
	}

	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-done:
			return
		case <-runCtx.Done():
		}
		terminateGroup(cmd)
		select {
		case <-done:
		case <-time.After(killDelay):
		}
		killGroup(cmd)
	}()
	waitErr := cmd.Wait()
	close(done)
	<-stopped

	stdout, stderr := out.buf.Bytes(), errw.buf.Bytes()
	if out.full {
		return stdout, stderr, fmt.Errorf("%s: stdout is over %d bytes: %w", req.Tool, MaxStdout, ErrOutputTooLarge)
	}
	if waitErr == nil {
		return stdout, stderr, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		if req.Write {
			return stdout, stderr, &UnknownResultError{Err: ctxErr}
		}
		return stdout, stderr, ctxErr
	}
	var exitErr *exec.ExitError
	switch {
	case errors.As(waitErr, &exitErr):
		return stdout, stderr, &ExitError{Tool: req.Tool, Args: req.Args, Code: exitErr.ExitCode(), Stdout: stdout, Stderr: stderr}
	}
	return stdout, stderr, fmt.Errorf("run %s: %w", req.Tool, waitErr)
}
