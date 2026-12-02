//go:build linux

package forge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunNoControllingTerminal(t *testing.T) {
	out, _, err := ExecRunner{}.Run(context.Background(), Request{
		Tool: "sh",
		Args: []string{"-c", `if (exec 3</dev/tty) 2>/dev/null; then echo tty; else echo notty; fi; cut -d' ' -f1,6 /proc/$$/stat`},
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(out))
	if len(lines) != 3 || lines[0] != "notty" || lines[1] != lines[2] {
		t.Fatalf("out = %q; want notty and a session id equal to the pid", out)
	}
}

func processGone(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}
	rest := string(data[strings.LastIndexByte(string(data), ')')+2:])
	return strings.HasPrefix(rest, "Z")
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if processGone(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("process %d is still alive", pid)
}

type runResult struct {
	out []byte
	err error
}

// runUntilPidFile starts the script, waits until it writes a pid to the file named by $1, then cancels.
func runUntilPidFile(t *testing.T, shell string, write bool) (int, runResult) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan runResult, 1)
	go func() {
		out, _, err := ExecRunner{}.Run(ctx, Request{Tool: "sh", Args: []string{"-c", shell, "sh", file}, Write: write})
		done <- runResult{out, err}
	}()
	pid := 0
	deadline := time.Now().Add(30 * time.Second)
	for pid == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the script did not write its pid")
		}
		if data, err := os.ReadFile(file); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		}
		if pid == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	start := time.Now()
	cancel()
	select {
	case res := <-done:
		if time.Since(start) > 10*time.Second {
			t.Errorf("cancel took %v", time.Since(start))
		}
		return pid, res
	case <-time.After(30 * time.Second):
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatal("Run did not return after the cancel")
	}
	return 0, runResult{}
}

func cancelTest(t *testing.T, shell string) {
	t.Helper()
	pid, res := runUntilPidFile(t, shell, false)
	if !errors.Is(res.err, context.Canceled) {
		t.Fatalf("err = %v", res.err)
	}
	waitGone(t, pid)
}

func TestRunCancelStopsGroup(t *testing.T) {
	cancelTest(t, `sleep 60 & echo $! > "$1"; wait`)
}

func TestRunCancelKillsStubbornGroup(t *testing.T) {
	old := killDelay
	killDelay = 200 * time.Millisecond
	t.Cleanup(func() { killDelay = old })
	cancelTest(t, `trap '' TERM; (trap '' TERM; exec sleep 60) & echo $! > "$1"; while :; do sleep 1; done`)
}

func TestRunSuccessWinsOverCancel(t *testing.T) {
	_, res := runUntilPidFile(t, `trap 'echo stored; exit 0' TERM; echo $$ > "$1"; while :; do sleep 1; done`, true)
	if res.err != nil || strings.TrimSpace(string(res.out)) != "stored" {
		t.Fatalf("out = %q, err = %v; want success", res.out, res.err)
	}
}

func TestRunWriteCancelIsUnknown(t *testing.T) {
	pid, res := runUntilPidFile(t, `sleep 60 & echo $! > "$1"; wait`, true)
	var unknown *UnknownResultError
	if !errors.As(res.err, &unknown) || !errors.Is(res.err, ErrUnknownResult) || !errors.Is(res.err, context.Canceled) {
		t.Fatalf("err = %#v", res.err)
	}
	waitGone(t, pid)
}

func TestRunWriteTimeoutIsUnknown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _, err := ExecRunner{}.Run(ctx, Request{Tool: "sleep", Args: []string{"60"}, Write: true})
	var unknown *UnknownResultError
	if !errors.As(err, &unknown) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %#v", err)
	}
	_, _, err = ExecRunner{}.Run(ctx, Request{Tool: "sleep", Args: []string{"60"}})
	if errors.As(err, &unknown) {
		t.Fatalf("a read request must not give UnknownResultError: %#v", err)
	}
}
