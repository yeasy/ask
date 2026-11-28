package skill

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatchAndCheck_DetectsChanges(t *testing.T) {
	// Create a temporary skill directory
	dir := t.TempDir()

	// Create a minimal SKILL.md
	skillMD := `---
name: watch-test
version: 0.1.0
description: Test skill for watch mode
---
# watch-test
A test skill.
`
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skillMD), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a clean prompt file
	promptDir := filepath.Join(dir, "prompts")
	if err := os.MkdirAll(promptDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(promptDir, "main.md"), []byte("Hello world"), 0644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var events []string

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start watching in a goroutine
	errCh := make(chan error, 1)
	go func() {
		errCh <- WatchAndCheck(ctx, dir, func(event string, _ *CheckResult, _ error) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, event)
		})
	}()

	// Give the watcher time to initialize
	time.Sleep(500 * time.Millisecond)

	// Modify a file to trigger the watch
	if err := os.WriteFile(filepath.Join(promptDir, "main.md"), []byte("Modified content"), 0644); err != nil {
		t.Fatal(err)
	}

	// Wait for debounce + processing
	time.Sleep(1 * time.Second)

	mu.Lock()
	eventCount := len(events)
	mu.Unlock()

	if eventCount == 0 {
		t.Error("expected at least one callback event after file modification")
	}

	// Cancel context to stop watcher goroutine
	cancel()
	if err := <-errCh; err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("WatchAndCheck returned %v", err)
	}
}

func TestWatchAndCheck_IgnoresGitDir(t *testing.T) {
	dir := t.TempDir()

	skillMD := `---
name: watch-git-test
version: 0.1.0
description: Test skill
---
# watch-git-test
A test skill.
`
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skillMD), 0644); err != nil {
		t.Fatal(err)
	}

	// Create .git directory
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var events []string

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- WatchAndCheck(ctx, dir, func(event string, _ *CheckResult, _ error) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, event)
		})
	}()

	time.Sleep(500 * time.Millisecond)

	// Write to .git directory — should be ignored
	if err := os.WriteFile(filepath.Join(gitDir, "index"), []byte("git data"), 0644); err != nil {
		t.Fatal(err)
	}

	time.Sleep(800 * time.Millisecond)

	mu.Lock()
	eventCount := len(events)
	mu.Unlock()

	if eventCount > 0 {
		t.Errorf("expected no events for .git changes, got %d", eventCount)
	}

	cancel()
	if err := <-errCh; err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("WatchAndCheck returned %v", err)
	}
}

func TestWatchAndCheck_DetectsNewFiles(t *testing.T) {
	dir := t.TempDir()

	skillMD := `---
name: watch-new-file-test
version: 0.1.0
description: Test skill
---
# watch-new-file-test
A test skill.
`
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skillMD), 0644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var events []string

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- WatchAndCheck(ctx, dir, func(event string, _ *CheckResult, _ error) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, event)
		})
	}()

	time.Sleep(500 * time.Millisecond)

	// Create a new file
	if err := os.WriteFile(filepath.Join(dir, "new-prompt.md"), []byte("new content"), 0644); err != nil {
		t.Fatal(err)
	}

	time.Sleep(1 * time.Second)

	mu.Lock()
	eventCount := len(events)
	mu.Unlock()

	if eventCount == 0 {
		t.Error("expected at least one callback event for new file creation")
	}

	cancel()
	if err := <-errCh; err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("WatchAndCheck returned %v", err)
	}
}

func TestWatchAndCheck_ContextCancellation(t *testing.T) {
	dir := t.TempDir()

	skillMD := `---
name: cancel-test
version: 0.1.0
description: Test skill
---
# cancel-test
A test skill.
`
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skillMD), 0644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		errCh <- WatchAndCheck(ctx, dir, func(_ string, _ *CheckResult, _ error) {})
	}()

	time.Sleep(300 * time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WatchAndCheck did not return after context cancellation")
	}
}

// Checks must never overlap, and the last reported result must reflect the
// latest state, even when the check is slower than the event rate.
func TestWatchAndCheck_NoOverlappingChecks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: w\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var running, maxRunning, calls int32
	var mu sync.Mutex
	var order []int32
	slowCheck := func(string) (*CheckResult, error) {
		n := atomic.AddInt32(&running, 1)
		for {
			m := atomic.LoadInt32(&maxRunning)
			if n <= m || atomic.CompareAndSwapInt32(&maxRunning, m, n) {
				break
			}
		}
		seq := atomic.AddInt32(&calls, 1)
		time.Sleep(150 * time.Millisecond)
		atomic.AddInt32(&running, -1)
		return &CheckResult{SkillName: fmt.Sprint(seq)}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- watchAndCheck(ctx, dir, 20*time.Millisecond, slowCheck, func(_ string, r *CheckResult, _ error) {
			mu.Lock()
			defer mu.Unlock()
			var seq int32
			_, _ = fmt.Sscan(r.SkillName, &seq)
			order = append(order, seq)
		})
	}()
	time.Sleep(200 * time.Millisecond)

	// Fire many events while checks are running.
	for i := 0; i < 30; i++ {
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(fmt.Sprint(i)), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(15 * time.Millisecond)
	}
	time.Sleep(800 * time.Millisecond)
	cancel()
	if err := <-errCh; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("watch returned %v", err)
	}

	if m := atomic.LoadInt32(&maxRunning); m != 1 {
		t.Errorf("checks overlapped: max concurrent = %d", m)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) == 0 {
		t.Fatal("no checks ran")
	}
	for i := 1; i < len(order); i++ {
		if order[i] <= order[i-1] {
			t.Errorf("results delivered out of order: %v", order)
		}
	}
	if c := atomic.LoadInt32(&calls); c >= 30 {
		t.Errorf("events were not coalesced: %d checks for 30 events", c)
	}
	if atomic.LoadInt32(&running) != 0 {
		t.Error("a check was still running after WatchAndCheck returned")
	}
}
