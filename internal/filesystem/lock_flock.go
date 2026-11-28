//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package filesystem

import (
	"errors"
	"os"
	"syscall"
)

// LockFileRemovedOnUnlock reports whether releasing a lock deletes its file:
// flock locks keep the file so a waiter never locks an unlinked inode.
const LockFileRemovedOnUnlock = false

func tryLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errLocked
		}
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
