package skill

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// watchDebounce is how long the watcher waits for further events before re-checking.
const watchDebounce = 300 * time.Millisecond

// WatchAndCheck watches a skill directory for file changes and re-runs security checks.
// It blocks until the context is canceled or an unrecoverable error occurs.
// The callback is invoked after each check with the result (nil result on error).
//
// Checks never overlap: a single worker goroutine runs them, and events that
// arrive while a check is running are coalesced into one follow-up check, so
// results are always delivered in order and the last result reflects the
// latest state. The worker has exited when WatchAndCheck returns.
func WatchAndCheck(ctx context.Context, skillPath string, callback func(event string, result *CheckResult, err error)) error {
	return watchAndCheck(ctx, skillPath, watchDebounce, CheckSafety, callback)
}

// WatchAndCheckWithOptions is WatchAndCheck with explicit scan options.
func WatchAndCheckWithOptions(ctx context.Context, skillPath string, opts ScanOptions, callback func(event string, result *CheckResult, err error)) error {
	return watchAndCheck(ctx, skillPath, watchDebounce, func(p string) (*CheckResult, error) {
		return CheckSafetyWithOptions(p, opts)
	}, callback)
}

func watchAndCheck(ctx context.Context, skillPath string, debounce time.Duration,
	check func(string) (*CheckResult, error), callback func(string, *CheckResult, error)) error {
	absPath, err := filepath.Abs(skillPath)
	if err != nil {
		return fmt.Errorf("failed to resolve path: %w", err)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("failed to create watcher: %w", err)
	}
	defer func() { _ = watcher.Close() }()

	if err := addDirRecursive(watcher, absPath); err != nil {
		return fmt.Errorf("failed to watch directory: %w", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	// trigger holds at most one pending change; sends never block, so bursts
	// of events coalesce into a single follow-up check.
	trigger := make(chan string, 1)
	done := make(chan struct{})
	go checkWorker(ctx, absPath, debounce, trigger, done, check, callback)
	defer func() {
		cancel()
		<-done // no goroutine outlives WatchAndCheck
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-watcher.Events:
			if !ok {
				return nil // Watcher closed
			}
			if !event.Has(fsnotify.Write) && !event.Has(fsnotify.Create) &&
				!event.Has(fsnotify.Remove) && !event.Has(fsnotify.Rename) {
				continue
			}
			rel, relErr := filepath.Rel(absPath, event.Name)
			if relErr != nil {
				continue
			}
			if rel == ".git" || strings.HasPrefix(rel, ".git"+string(os.PathSeparator)) {
				continue
			}
			// Watch newly created directories too.
			if event.Has(fsnotify.Create) {
				if info, statErr := os.Lstat(event.Name); statErr == nil && info.IsDir() {
					if watchErr := addDirRecursive(watcher, event.Name); watchErr != nil {
						callback(rel, nil, fmt.Errorf("failed to watch new directory: %w", watchErr))
					}
				}
			}
			notifyLatest(trigger, filepath.ToSlash(rel))
		case watchErr, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			callback("", nil, watchErr)
		}
	}
}

// notifyLatest places name in the single-slot channel, replacing any stale value.
func notifyLatest(ch chan string, name string) {
	for {
		select {
		case ch <- name:
			return
		default:
			select {
			case <-ch:
			default:
			}
		}
	}
}

// checkWorker runs checks sequentially: wait for a trigger, debounce, check, report.
func checkWorker(ctx context.Context, path string, debounce time.Duration, trigger chan string,
	done chan<- struct{}, check func(string) (*CheckResult, error), callback func(string, *CheckResult, error)) {
	defer close(done)
	for {
		var name string
		select {
		case <-ctx.Done():
			return
		case name = <-trigger:
		}
		timer := time.NewTimer(debounce)
	quiet:
		for {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case name = <-trigger:
				timer.Reset(debounce)
			case <-timer.C:
				break quiet
			}
		}
		result, checkErr := check(path)
		if ctx.Err() != nil {
			return
		}
		callback(name, result, checkErr)
	}
}

// addDirRecursive adds a directory and all its subdirectories to the watcher.
// Like the scanner, only .git is excluded.
func addDirRecursive(watcher *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // Skip errors
		}
		// Do not follow symlinks out of the skill.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if path != root && d.Name() == ".git" {
				return filepath.SkipDir
			}
			return watcher.Add(path)
		}
		return nil
	})
}
