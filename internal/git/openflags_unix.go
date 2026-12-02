//go:build unix

package git

import "syscall"

// O_NONBLOCK keeps the open of a FIFO from blocking. O_NOFOLLOW refuses a symlink at the last path element.
const safeOpenFlags = syscall.O_NONBLOCK | syscall.O_NOFOLLOW
