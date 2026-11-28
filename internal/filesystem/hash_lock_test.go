package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHashDir(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{a, b} {
		writeFile(t, filepath.Join(d, "SKILL.md"), "skill")
		writeFile(t, filepath.Join(d, "scripts", "run.sh"), "echo hi")
	}
	ha, err := HashDir(a)
	if err != nil {
		t.Fatal(err)
	}
	hb, _ := HashDir(b)
	if ha != hb || !strings.HasPrefix(ha, HashPrefix) {
		t.Fatalf("identical trees must hash equally: %s vs %s", ha, hb)
	}

	// Excluded: .git, root .env, symlinks.
	writeFile(t, filepath.Join(b, ".git", "HEAD"), "ref")
	writeFile(t, filepath.Join(b, ".env"), "SECRET=1")
	_ = os.Symlink("/etc/passwd", filepath.Join(b, "link"))
	if hb2, _ := HashDir(b); hb2 != ha {
		t.Fatal(".git, root .env and symlinks must not affect the hash")
	}

	// Content and path changes are detected.
	writeFile(t, filepath.Join(b, "scripts", "run.sh"), "echo bye")
	if hb3, _ := HashDir(b); hb3 == ha {
		t.Fatal("content change not detected")
	}
	writeFile(t, filepath.Join(a, "nested", ".env"), "x") // only the root .env is excluded
	if ha2, _ := HashDir(a); ha2 == ha {
		t.Fatal("nested .env must be hashed")
	}
}

func TestReplaceDir(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "skill")
	src1 := filepath.Join(root, "s1")
	writeFile(t, filepath.Join(src1, "v"), "1")
	if err := ReplaceDir(src1, dst); err != nil {
		t.Fatal(err)
	}
	src2 := filepath.Join(root, "s2")
	writeFile(t, filepath.Join(src2, "v"), "2")
	if err := ReplaceDir(src2, dst); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dst, "v"))
	if string(data) != "2" {
		t.Fatalf("got %q", data)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatalf("leftovers after replace: %v", entries)
	}
	if err := ReplaceDir(filepath.Join(root, "missing"), dst); err == nil {
		t.Fatal("expected error for missing source")
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "v")); string(data) != "2" {
		t.Fatal("failed replace must restore the previous version")
	}
}

func TestCopyDir_SkipsGit(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "out")
	writeFile(t, filepath.Join(src, ".git", "config"), "x")
	writeFile(t, filepath.Join(src, "SKILL.md"), "x")
	if err := CopyDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); !os.IsNotExist(err) {
		t.Fatal(".git must not be copied")
	}
}

func TestLock_ExclusiveAndTimeout(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locks", "x.lock")
	unlock, err := Lock(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := TryLock(p); err != nil || ok {
		t.Fatalf("lock should be held (ok=%v err=%v)", ok, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := Lock(ctx, p); err == nil || !strings.Contains(err.Error(), "another ask process") {
		t.Fatalf("expected timeout waiting for lock, got %v", err)
	}
	unlock()
	unlock2, ok, err := TryLock(p)
	if err != nil || !ok {
		t.Fatalf("lock should be free after unlock (ok=%v err=%v)", ok, err)
	}
	unlock2()
}

func TestSwapDir_RollbackRestoresPrevious(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "skill")
	writeFile(t, filepath.Join(dst, "v"), "1")
	src := filepath.Join(root, "s2")
	writeFile(t, filepath.Join(src, "v"), "2")

	s, err := SwapDir(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Replaced() {
		t.Fatal("Replaced should report the previous version")
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "v")); string(data) != "2" {
		t.Fatalf("new version not in place: %q", data)
	}
	if err := s.Rollback(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "v")); string(data) != "1" {
		t.Fatalf("rollback did not restore the previous version: %q", data)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 {
		t.Fatalf("leftovers after rollback: %v", entries)
	}
	if err := s.Commit(); err != nil {
		t.Fatal("Commit after Rollback must be a no-op")
	}

	// Without a previous version, rollback removes the new directory.
	src3 := filepath.Join(root, "s3")
	writeFile(t, filepath.Join(src3, "v"), "3")
	fresh := filepath.Join(root, "fresh")
	s, err = SwapDir(src3, fresh)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(fresh); !os.IsNotExist(err) {
		t.Fatal("rollback of a fresh install must remove it")
	}
}

func TestReplaceDir_CleanupFailureOnlyWarns(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	root := t.TempDir()
	dst := filepath.Join(root, "skill")
	locked := filepath.Join(dst, "locked")
	writeFile(t, filepath.Join(locked, "f"), "1")
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Let t.TempDir clean up whatever was left behind.
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o755)
			}
			return nil
		})
	})
	src := filepath.Join(root, "s2")
	writeFile(t, filepath.Join(src, "v"), "2")

	var warn strings.Builder
	prev := WarningOutput
	WarningOutput = &warn
	defer func() { WarningOutput = prev }()

	if err := ReplaceDir(src, dst); err != nil {
		t.Fatalf("a leftover previous version must not fail the replace: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "v")); string(data) != "2" {
		t.Fatal("new version not in place")
	}
	if !strings.Contains(warn.String(), "could not be removed") || !strings.Contains(warn.String(), ".skill.old-") {
		t.Fatalf("expected a warning naming the leftover copy, got %q", warn.String())
	}
}
