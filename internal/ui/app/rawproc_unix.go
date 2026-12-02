//go:build unix

package app

import (
	"os/exec"
	"syscall"
)

// A new session gives the command no controlling terminal, so git, ssh and gpg cannot open /dev/tty.
func detachFromTerminal(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// signalGroup sends sig to the process group that has the id pgid. With Setsid, the group id is the process id.
func signalGroup(pgid int, sig syscall.Signal) error {
	return syscall.Kill(-pgid, sig)
}
