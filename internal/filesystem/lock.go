package filesystem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// errLocked is returned by tryLock when another process holds the lock.
var errLocked = errors.New("lock is held by another process")

// lockPollInterval is how often a blocked Lock call retries.
const lockPollInterval = 100 * time.Millisecond

// lockWaitNotice is how long Lock waits before telling the user it is blocked.
const lockWaitNotice = time.Second

// Lock acquires an exclusive inter-process advisory lock on path, creating
// the file (and its directory) if needed. It blocks until the lock is free or
// ctx is done. The returned function releases the lock; it is safe to call
// more than once.
//
// On Unix the lock is a flock(2) on the file, released automatically if the
// process dies. Elsewhere it is an exclusively-created lock file with stale
// lock detection.
func Lock(ctx context.Context, path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create lock directory: %w", err)
	}
	start := time.Now()
	noticed := false
	for {
		release, err := tryLock(path)
		if err == nil {
			return onceFunc(release), nil
		}
		if !errors.Is(err, errLocked) {
			return nil, fmt.Errorf("acquire lock %s: %w", path, err)
		}
		if !noticed && time.Since(start) >= lockWaitNotice {
			noticed = true
			fmt.Fprintf(os.Stderr, "Waiting for another ask process to finish (lock: %s)...\n", path)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out waiting for lock %s: another ask process is still running (if none is, delete the lock file): %w", path, ctx.Err())
		case <-time.After(lockPollInterval):
		}
	}
}

// TryLock attempts to acquire the lock without waiting. ok is false if
// another process holds it.
func TryLock(path string) (unlock func(), ok bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, fmt.Errorf("create lock directory: %w", err)
	}
	release, err := tryLock(path)
	if errors.Is(err, errLocked) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return onceFunc(release), true, nil
}

func onceFunc(f func()) func() {
	done := false
	return func() {
		if !done {
			done = true
			f()
		}
	}
}
