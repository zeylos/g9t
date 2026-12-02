//go:build unix

package app

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/testutil"
)

func collect(t *testing.T, p rawProc) (string, error) {
	t.Helper()
	var out strings.Builder
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		s, done, err := p.read()
		out.WriteString(s)
		if done {
			return out.String(), err
		}
	}
	t.Fatal("the command does not end")
	return "", nil
}

func startIn(t *testing.T, r *testutil.Repo, program, text string, vars map[string]string) (rawProc, *exec.Cmd) {
	t.Helper()
	c := rawBackgroundCommand("/bin/sh", program, r.Dir, text, rawEnv(r), vars)
	p, err := startRawProc(c)
	if err != nil {
		t.Fatal(err)
	}
	return p, c
}

func TestRawProcRunsGit(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	p, _ := startIn(t, r, "git", "status", nil)
	out, err := collect(t, p)
	if err != nil || !strings.Contains(out, "a.txt") {
		t.Errorf("err %v, output %q", err, out)
	}
}

func TestRawProcExitCode(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, _ := startIn(t, r, "git", "rev-parse --verify nothing-here", nil)
	out, err := collect(t, p)
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() == 0 {
		t.Errorf("err %v", err)
	}
	if !strings.Contains(out, "revision") {
		t.Errorf("output %q", out)
	}
}

func TestRawProcEditorFailsAtOnce(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	r.Write("a.txt", "a\n")
	r.Git("add", "a.txt")
	p, _ := startIn(t, r, "git", "commit", nil)
	out, err := collect(t, p)
	if err == nil || !strings.Contains(out, "editor") {
		t.Errorf("err %v, output %q", err, out)
	}
}

func TestRawProcEnvironment(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, _ := startIn(t, r, "env", "", map[string]string{"HASH": "abc123"})
	out, err := collect(t, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"HASH=abc123", "GIT_TERMINAL_PROMPT=0", "TERM=dumb", "GIT_EDITOR=false"} {
		if !strings.Contains("\n"+out, "\n"+want+"\n") {
			t.Errorf("no %s in\n%s", want, out)
		}
	}
}

func TestRawProcMergesStderrInOrder(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, _ := startIn(t, r, "sh", `-c 'echo one; echo two >&2; echo three; echo four >&2'`, nil)
	out, err := collect(t, p)
	if err != nil || out != "one\ntwo\nthree\nfour\n" {
		t.Errorf("err %v, output %q", err, out)
	}
}

func TestRawProcHasNoTerminalAndNoStdin(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	c := rawBackgroundCommand("/bin/sh", "git", r.Dir, "status", rawEnv(r), nil)
	p, err := startRawProc(c)
	if err != nil {
		t.Fatal(err)
	}
	collect(t, p)
	if c.SysProcAttr == nil || !c.SysProcAttr.Setsid {
		t.Error("the command has no session of its own")
	}
	p, _ = startIn(t, r, "sh", `-c 'echo x > /dev/tty' 2>/dev/null || echo no-tty; cat`, nil)
	out, _ := collect(t, p)
	if out != "no-tty\n" {
		t.Errorf("probe output %q", out)
	}
}

func TestRawProcStopLeavesNoProcess(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, c := startIn(t, r, "sh", `-c 'sleep 30 & sleep 30; wait'`, nil)
	pgid := c.Process.Pid
	time.Sleep(200 * time.Millisecond)
	if err := syscall.Kill(-pgid, 0); err != nil {
		t.Fatalf("the group is not there: %v", err)
	}
	p.stop()
	_, err := collect(t, p)
	if err == nil {
		t.Error("a stopped command ends with no error")
	}
	if err := syscall.Kill(-pgid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the group still has a process: %v", err)
	}
}

func TestRawProcStopKillsAfterTheDelay(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, c := startIn(t, r, "sh", `-c 'trap "" TERM; echo ready; while :; do sleep 1; done'`, nil)
	pgid := c.Process.Pid
	var seen strings.Builder
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(seen.String(), "ready") {
		if time.Now().After(deadline) {
			t.Fatalf("the shell is not ready: %q", seen.String())
		}
		s, done, _ := p.read()
		seen.WriteString(s)
		if done {
			t.Fatalf("the command ended early: %q", seen.String())
		}
	}
	p.stop()
	start := time.Now()
	collect(t, p)
	if d := time.Since(start); d < rawKillAfter-300*time.Millisecond || d > rawKillAfter+10*time.Second {
		t.Errorf("the command ended after %v", d)
	}
	var err error
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if err = syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
	}
	t.Errorf("the group still has a process: %v", err)
}

func TestRawProcBackgroundHolderDoesNotBlockTheEnd(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, c := startIn(t, r, "sh", `-c 'echo done; sleep 30 &'`, nil)
	start := time.Now()
	out, err := collect(t, p)
	if err != nil || out != "done\n" || time.Since(start) > 5*time.Second {
		t.Errorf("err %v, output %q, after %v", err, out, time.Since(start))
	}
	_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
}

func TestRawProcBatchesLargeOutput(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, _ := startIn(t, r, "sh", `-c 'i=0; while [ $i -lt 20000 ]; do echo line-$i; i=$((i+1)); done'`, nil)
	var total, batches int
	for {
		s, done, err := p.read()
		if err != nil {
			t.Fatal(err)
		}
		total += len(s)
		if s != "" {
			batches++
		}
		if done {
			break
		}
	}
	if total < 20000*7 || batches > total/1000 {
		t.Errorf("total %d bytes in %d batches", total, batches)
	}
}

func TestRawProcShutdown(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, c := startIn(t, r, "sleep", "30", nil)
	time.Sleep(100 * time.Millisecond)
	p.shutdown()
	if err := syscall.Kill(-c.Process.Pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the group still has a process: %v", err)
	}
}

func TestRawProcEndsWhileABackgroundChildKeepsWriting(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, c := startIn(t, r, "sh", `-c 'echo first; (i=0; while [ $i -lt 60 ]; do echo tick; sleep 0.05; i=$((i+1)); done) &'`, nil)
	start := time.Now()
	out, err := collect(t, p)
	if err != nil || !strings.HasPrefix(out, "first\n") || time.Since(start) > 1500*time.Millisecond {
		t.Errorf("err %v, output %q, after %v", err, out, time.Since(start))
	}
	_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
}

func TestRawProcStopReportsAnEndedCommand(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, _ := startIn(t, r, "sh", `-c 'echo done'`, nil)
	collect(t, p)
	if p.stop() {
		t.Error("stop signals an ended command")
	}
}

func TestRawProcEndCancelsTheKill(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, _ := startIn(t, r, "sleep", "30", nil)
	time.Sleep(100 * time.Millisecond)
	if !p.stop() {
		t.Fatal("stop does not signal a live command")
	}
	collect(t, p)
	rp := p.(*realProc)
	rp.killMu.Lock()
	defer rp.killMu.Unlock()
	if rp.killer == nil || rp.killer.Stop() {
		t.Error("the kill timer still runs after the end")
	}
}

func TestRawProcShutdownTwice(t *testing.T) {
	t.Parallel()
	r := testutil.NewRepo(t)
	p, c := startIn(t, r, "sleep", "30", nil)
	time.Sleep(100 * time.Millisecond)
	p.shutdown()
	p.shutdown()
	if err := syscall.Kill(-c.Process.Pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the group still has a process: %v", err)
	}
}
