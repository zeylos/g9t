package cmd

import (
	"sync/atomic"
	"testing"
	"time"
)

type fakeProgram struct{ quits, kills atomic.Int32 }

func (f *fakeProgram) Quit() { f.quits.Add(1) }
func (f *fakeProgram) Kill() { f.kills.Add(1) }

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("the condition does not come true")
}

func TestHangupQuitsTheProgram(t *testing.T) {
	p := &fakeProgram{}
	sigs := make(chan struct{}, 1)
	stop := onHangup(p, sigs, time.Hour)
	sigs <- struct{}{}
	waitFor(t, func() bool { return p.quits.Load() == 1 })
	stop()
	if p.kills.Load() != 0 {
		t.Error("the program is killed before the grace time")
	}
}

func TestHangupKillsAfterTheGraceTime(t *testing.T) {
	p := &fakeProgram{}
	sigs := make(chan struct{}, 1)
	stop := onHangup(p, sigs, 10*time.Millisecond)
	defer stop()
	sigs <- struct{}{}
	waitFor(t, func() bool { return p.kills.Load() == 1 })
}

func TestHangupStopWithoutSignal(t *testing.T) {
	p := &fakeProgram{}
	stop := onHangup(p, make(chan struct{}), time.Hour)
	stop()
	time.Sleep(20 * time.Millisecond)
	if p.quits.Load() != 0 || p.kills.Load() != 0 {
		t.Error("the handler acts without a signal")
	}
}
