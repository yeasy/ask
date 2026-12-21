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

const watchProbe = "ready.md"

// WatchAndCheck has no startup signal. Wait for a real scan before making
// the one change under test, so a missed creation cannot pass as a later write.
func startTestWatch(t *testing.T, dir string) <-chan string {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	events := make(chan string)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := WatchAndCheck(ctx, dir, func(event string, _ *CheckResult, err error) {
			if err != nil {
				t.Errorf("watch callback for %q: %v", event, err)
			}
			select {
			case events <- event:
			case <-ctx.Done():
			}
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("watch stopped: %v", err)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	retry := time.NewTicker(3 * watchDebounce)
	defer retry.Stop()
	timeout := time.After(10 * time.Second)
	for {
		if err := os.WriteFile(filepath.Join(dir, watchProbe), []byte("ready"), 0o644); err != nil {
			t.Fatal(err)
		}
		select {
		case event := <-events:
			// Windows may first report metadata changes on a fixture directory.
			// Only the probe confirms that the root watch is active.
			if event == watchProbe {
				return events
			}
		case <-retry.C:
		case <-done:
			t.Fatal("watch stopped before startup")
		case <-timeout:
			t.Fatal("watch did not report the startup probe")
		}
	}
}

func waitForWatchEvent(t *testing.T, events <-chan string, want string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case event := <-events:
			if event == want {
				return
			}
		case <-timeout:
			t.Fatalf("watch did not report %q", want)
		}
	}
}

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

	events := startTestWatch(t, dir)

	// Modify a file to trigger the watch
	if err := os.WriteFile(filepath.Join(promptDir, "main.md"), []byte("Modified content"), 0644); err != nil {
		t.Fatal(err)
	}
	waitForWatchEvent(t, events, "prompts/main.md")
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

	events := startTestWatch(t, dir)

	// Write to .git directory — should be ignored
	if err := os.WriteFile(filepath.Join(gitDir, "index"), []byte("git data"), 0644); err != nil {
		t.Fatal(err)
	}

	timeout := time.After(3 * watchDebounce)
	for {
		select {
		case event := <-events:
			if event != watchProbe {
				t.Fatalf("unexpected event for .git change: %q", event)
			}
		case <-timeout:
			return
		}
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

	events := startTestWatch(t, dir)

	// Create a new file
	if err := os.WriteFile(filepath.Join(dir, "new-prompt.md"), []byte("new content"), 0644); err != nil {
		t.Fatal(err)
	}
	waitForWatchEvent(t, events, "new-prompt.md")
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
