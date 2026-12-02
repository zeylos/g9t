//go:build unix

package cmd

import (
	"syscall"
	"testing"
	"time"
)

func TestSIGHUPQuitsTheProgram(t *testing.T) {
	p := &fakeProgram{}
	stop := quitOnHangup(p)
	defer stop()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return p.quits.Load() == 1 })
	time.Sleep(10 * time.Millisecond)
}
