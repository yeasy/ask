//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package filesystem

import (
	"fmt"
	"os"
	"time"
)

// staleLockAge is the age after which an exclusively-created lock file is
// considered abandoned by a crashed process. ASK holds locks only for short
// critical sections (and at most one repository sync), well below this.
const staleLockAge = 15 * time.Minute

// LockFileRemovedOnUnlock reports whether releasing a lock deletes its file:
// the lock is an exclusively created file, removed on unlock.
const LockFileRemovedOnUnlock = true

func tryLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > staleLockAge {
				_ = os.Remove(path)
				return tryLock(path)
			}
			return nil, errLocked
		}
		return nil, err
	}
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	_ = f.Close()
	return func() { _ = os.Remove(path) }, nil
}
