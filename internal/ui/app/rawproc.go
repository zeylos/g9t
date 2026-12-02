package app

import (
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	rawBatchTime  = 50 * time.Millisecond
	rawBatchBytes = 32 << 10
	rawKillAfter  = 2 * time.Second
	rawDrainTime  = 250 * time.Millisecond
)

// rawProc is a running command. A fake one stands in for it in the tests.
type rawProc interface {
	// read blocks until output, or the end, comes. After the end, done is true and err is the result of the command.
	read() (out string, done bool, err error)
	// stop sends SIGTERM to the process group, and SIGKILL after rawKillAfter. It returns false when the command already ended.
	stop() bool
	// shutdown stops the command and waits until it ends.
	shutdown()
}

type realProc struct {
	cmd      *exec.Cmd
	chunks   chan []byte
	exited   chan struct{}
	waitErr  error
	drained  bool
	stopOnce sync.Once
	killMu   sync.Mutex
	killer   *time.Timer
	gone     atomic.Bool
	stopped  atomic.Bool
}

// startRawProc starts c with no stdin and one pipe for stdout and stderr, so that their order stays.
func startRawProc(c *exec.Cmd) (rawProc, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c.Stdin, c.Stdout, c.Stderr = nil, pw, pw
	detachFromTerminal(c)
	if err := c.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, err
	}
	pw.Close()
	p := &realProc{cmd: c, chunks: make(chan []byte, 16), exited: make(chan struct{})}
	go p.pump(pr)
	go p.wait(pr)
	return p, nil
}

func (p *realProc) pump(pr *os.File) {
	defer close(p.chunks)
	defer pr.Close()
	buf := make([]byte, rawBatchBytes)
	for {
		n, err := pr.Read(buf)
		if n > 0 {
			p.chunks <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			return
		}
	}
}

func (p *realProc) wait(pr *os.File) {
	p.waitErr = p.cmd.Wait()
	p.gone.Store(true)
	// A background process can keep the pipe open after the command ends. One deadline stops the wait for it.
	_ = pr.SetReadDeadline(time.Now().Add(rawDrainTime))
	close(p.exited)
}

func (p *realProc) end() (string, bool, error) {
	p.drained = true
	<-p.exited
	if p.stopped.Load() {
		p.awaitGroup()
	}
	p.cancelKill()
	return "", true, p.waitErr
}

// awaitGroup waits until the group is empty. A child can ignore SIGTERM and outlive the shell until the SIGKILL.
func (p *realProc) awaitGroup() {
	for deadline := time.Now().Add(rawKillAfter + time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if signalGroup(p.cmd.Process.Pid, 0) != nil {
			return
		}
	}
}

func (p *realProc) read() (string, bool, error) {
	if p.drained {
		return p.end()
	}
	c, ok := <-p.chunks
	if !ok {
		return p.end()
	}
	buf := c
	timer := time.NewTimer(rawBatchTime)
	defer timer.Stop()
	for len(buf) < rawBatchBytes {
		select {
		case c, ok := <-p.chunks:
			if !ok {
				p.drained = true
				return string(buf), false, nil
			}
			buf = append(buf, c...)
		case <-timer.C:
			return string(buf), false, nil
		}
	}
	return string(buf), false, nil
}

func (p *realProc) stop() bool {
	if p.gone.Load() {
		return false
	}
	p.stopOnce.Do(func() {
		p.stopped.Store(true)
		pgid := p.cmd.Process.Pid
		_ = signalGroup(pgid, syscall.SIGTERM)
		p.killMu.Lock()
		defer p.killMu.Unlock()
		p.killer = time.AfterFunc(rawKillAfter, func() {
			if signalGroup(pgid, 0) == nil {
				_ = signalGroup(pgid, syscall.SIGKILL)
			}
		})
	})
	return true
}

// cancelKill cancels the SIGKILL timer when the group is empty, so that a reused group id gets no signal.
func (p *realProc) cancelKill() {
	if signalGroup(p.cmd.Process.Pid, 0) == nil {
		return
	}
	p.killMu.Lock()
	defer p.killMu.Unlock()
	if p.killer != nil {
		p.killer.Stop()
	}
}

func (p *realProc) shutdown() {
	p.stop()
	select {
	case <-p.exited:
	case <-time.After(rawKillAfter + time.Second):
	}
	p.awaitGroup()
	p.cancelKill()
}
