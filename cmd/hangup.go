package cmd

import "time"

const hangupGrace = 3 * time.Second

// program is the part of tea.Program that the hangup handler uses.
type program interface {
	Quit()
	Kill()
}

// onHangup quits the program for each value on sigs. The program does not handle SIGHUP, so a closed terminal would skip the shutdown of the windowed command. It returns a function that stops the watch.
func onHangup(p program, sigs <-chan struct{}, grace time.Duration) (stop func()) {
	done := make(chan struct{})
	go func() {
		select {
		case <-sigs:
		case <-done:
			return
		}
		p.Quit()
		select {
		case <-done:
		case <-time.After(grace):
			p.Kill()
		}
	}()
	return func() { close(done) }
}
