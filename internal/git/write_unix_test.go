//go:build unix

package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// groupAlive reports whether a process of the group still runs. A zombie does not count.
func groupAlive(pgid int) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return syscall.Kill(-pgid, 0) == nil
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		rest := string(b[strings.LastIndexByte(string(b), ')')+2:])
		fields := strings.Fields(rest)
		if len(fields) > 2 && fields[0] != "Z" && fields[2] == strconv.Itoa(pgid) {
			return true
		}
	}
	return false
}

func TestWriteCancel(t *testing.T) {
	if testing.Short() {
		t.Skip("slow test")
	}
	tr, r := newWriteRepo(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	tr.Write("a.txt", "a\n")
	tr.Git("add", "a.txt")
	hook(t, tr, "pre-commit", "echo $$ > '"+pidFile+"'\nsleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := r.Commit(ctx, "msg")
		done <- result{out, err}
	}()
	var pgid int
	deadline := time.Now().Add(10 * time.Second)
	for pgid == 0 && time.Now().Before(deadline) {
		if b, err := os.ReadFile(pidFile); err == nil && strings.HasSuffix(string(b), "\n") {
			pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			pgid, _ = syscall.Getpgid(pid)
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if pgid == 0 {
		t.Fatal("the hook did not start")
	}
	start := time.Now()
	cancel()
	select {
	case res := <-done:
		if res.err == nil {
			t.Error("want an error after cancel")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no return within 3 s")
	}
	t.Logf("returned after %v", time.Since(start))
	for end := time.Now().Add(time.Second); groupAlive(pgid) && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if groupAlive(pgid) {
		t.Errorf("process group %d is not gone", pgid)
	}
}

func TestSignalGroupSkipsEndedGroup(t *testing.T) {
	ended := exec.Command("sh", "-c", "exit 0")
	setProcAttr(ended)
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(-ended.Process.Pid, 0); err == nil {
		t.Fatal("the group still exists")
	}
	// A group that does not exist gets no signal: the call returns with no effect.
	killGroup(ended)
	terminateGroup(ended)

	alive := exec.Command("sleep", "30")
	setProcAttr(alive)
	if err := alive.Start(); err != nil {
		t.Fatal(err)
	}
	terminateGroup(alive)
	if err := alive.Wait(); err == nil {
		t.Error("the process was not signalled")
	}
}
