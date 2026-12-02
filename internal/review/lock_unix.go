//go:build unix

package review

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	lockWait     = 2 * time.Second
	tempMaxAge   = time.Minute
	tempNamePart = ".review-*.tmp"
)

func (s *Store) lock() (func(), error) {
	lockPath := s.path + ".lock"
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("lock %s: wait time over", lockPath)
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(4))
		time.Sleep(time.Millisecond * time.Duration(1+n.Int64()))
	}
}

func (s *Store) removeOldTemps() {
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(s.path), tempNamePart))
	for _, p := range old {
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > tempMaxAge {
			os.Remove(p)
		}
	}
}
