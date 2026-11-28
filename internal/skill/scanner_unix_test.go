//go:build !windows

package skill

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestFIFOIsNotOpened(t *testing.T) {
	dir := setupTestSkillDir(t)
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Skip("mkfifo unsupported:", err)
	}
	r := mustCheck(t, dir, ScanOptions{}) // must not block
	if findRule(r.Findings, "FILE-SPECIAL") == nil {
		t.Error("FIFO should be reported")
	}
}
