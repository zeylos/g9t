//go:build unix

package cmd

import (
	"os"
	"os/signal"
	"syscall"
)

func quitOnHangup(p program) (stop func()) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP)
	ch := make(chan struct{}, 1)
	go func() {
		for range sigs {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}()
	stopWatch := onHangup(p, ch, hangupGrace)
	return func() {
		signal.Stop(sigs)
		close(sigs)
		stopWatch()
	}
}
