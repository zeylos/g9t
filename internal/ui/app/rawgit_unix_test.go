//go:build unix

package app

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRawGitWrapperSurvivesQuitAndStopsTheCommand(t *testing.T) {
	c := rawGitCommand("/bin/sh", "sleep", t.TempDir(), "30", os.Environ(), nil)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Stdin = strings.NewReader("k")
	var out strings.Builder
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := syscall.Kill(-c.Process.Pid, syscall.SIGQUIT); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 131 {
			t.Errorf("err is %v\n%s", err, out.String())
		}
	case <-time.After(10 * time.Second):
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		t.Fatal("the wrapper does not end after SIGQUIT")
	}
	if !strings.Contains(out.String(), "g9t: exit code 131. Press a key to return.") {
		t.Errorf("output is %q", out.String())
	}
}

func TestGuardedCmdSurvivesSIGQUIT(t *testing.T) {
	c := guardedCmd{execCommand{exec.Command("sleep", "1")}}
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	time.Sleep(300 * time.Millisecond)
	if err := syscall.Kill(os.Getpid(), syscall.SIGQUIT); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("run: %v", err)
	}
}
