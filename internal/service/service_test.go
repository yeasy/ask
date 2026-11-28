package service

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestManager_Paths(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	expectedPID := filepath.Join(tmpDir, pidFileName)
	if m.GetPIDFilePath() != expectedPID {
		t.Errorf("GetPIDFilePath = %v, want %v", m.GetPIDFilePath(), expectedPID)
	}

	expectedLog := filepath.Join(tmpDir, logFileName)
	if m.GetLogFilePath() != expectedLog {
		t.Errorf("GetLogFilePath = %v, want %v", m.GetLogFilePath(), expectedLog)
	}
}

func TestManager_PIDOperations(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	// Test WritePID
	pid := 12345
	if err := m.WritePID(pid); err != nil {
		t.Fatalf("WritePID failed: %v", err)
	}

	// Verify file exists
	if _, err := os.Stat(m.GetPIDFilePath()); os.IsNotExist(err) {
		t.Error("PID file not created")
	}

	// Test ReadPID
	readPID, err := m.ReadPID()
	if err != nil {
		t.Fatalf("ReadPID failed: %v", err)
	}
	if readPID != pid {
		t.Errorf("ReadPID = %v, want %v", readPID, pid)
	}

	// Test ClearPID
	if err := m.ClearPID(); err != nil {
		t.Fatalf("ClearPID failed: %v", err)
	}

	// Verify file gone
	if _, err := os.Stat(m.GetPIDFilePath()); !os.IsNotExist(err) {
		t.Error("PID file not removed")
	}

	// Test ReadPID non-existent
	if _, err := m.ReadPID(); err == nil {
		t.Error("ReadPID should fail for non-existent file")
	}
}

func TestManager_GetStatus(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	// Case 1: No PID file
	pid, running, err := m.GetStatus()
	if err != nil {
		t.Errorf("GetStatus failed with no file: %v", err)
	}
	if pid != 0 || running {
		t.Errorf("GetStatus (no file) = %v, %v; want 0, false", pid, running)
	}

	// Case 2: Running process recognized as the service
	m.isServe = func(int) bool { return true }
	myPID := os.Getpid()
	if err := m.WritePID(myPID); err != nil {
		t.Fatalf("WritePID failed: %v", err)
	}

	pid, running, err = m.GetStatus()
	if err != nil {
		t.Errorf("GetStatus failed with valid pid: %v", err)
	}
	if pid != myPID || !running {
		t.Errorf("GetStatus (running) = %v, %v; want %v, true", pid, running, myPID)
	}
}

func TestManager_IsRunning(t *testing.T) {
	tmpDir := t.TempDir()
	m := NewManager(tmpDir)

	// Current process should be running
	if !m.IsRunning(os.Getpid()) {
		t.Error("IsRunning(self) returned false")
	}

	// We can't reliably test false case cross-platform without finding a free PID,
	// but we can trust os.FindProcess or Signal to fail for some PIDs.
	// For now, testing positive case is sufficient to cover the main logic path.
}

func TestIsRunning_Signal(t *testing.T) {
	// Verify signal 0 works as expected on this platform
	proc, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Skip("FindProcess failed")
	}
	err = proc.Signal(syscall.Signal(0))
	if err != nil {
		t.Logf("Signal(0) failed (expected on some platforms if not implemented?): %v", err)
		// Don't fail the test, just log, as this depends on OS behavior being correct for logic
	}
}

func TestManager_GetStatus_ReusedPID(t *testing.T) {
	m := NewManager(t.TempDir())
	if runtime.GOOS == "windows" {
		// Windows recognizes the service by executable image only, and the
		// test binary is that image; stub the check to a foreign process.
		m.isServe = func(int) bool { return false }
	}
	// The current process is alive but is not `ask serve`: a PID file
	// pointing at it must be treated as stale, never as the service.
	if err := m.WritePID(os.Getpid()); err != nil {
		t.Fatalf("WritePID failed: %v", err)
	}
	pid, running, err := m.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if running || pid != 0 {
		t.Errorf("GetStatus = %d, %v; want 0, false for a foreign process", pid, running)
	}
	if _, err := os.Stat(m.GetPIDFilePath()); !os.IsNotExist(err) {
		t.Error("stale PID file should have been removed")
	}
}

func TestIsServeCommandLine(t *testing.T) {
	tests := []struct {
		cmdline string
		want    bool
	}{
		{"/usr/local/bin/ask serve --no-open", true},
		{"/opt/homebrew/bin/ask serve --no-open --port 9000", true},
		{"/Users/me/My Tools/ask serve --no-open", true},
		{"/usr/local/bin/ask serve", false},
		{"/usr/bin/python3 -m http.server", false},
		{"vim serve.go", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsServeCommandLine(tt.cmdline); got != tt.want {
			t.Errorf("IsServeCommandLine(%q) = %v, want %v", tt.cmdline, got, tt.want)
		}
	}
}

func TestManager_IsService_DefaultCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows identifies the service by executable image, which the test binary shares with itself")
	}
	m := NewManager(t.TempDir())
	// The test binary is running but is not the ASK service.
	if m.IsService(os.Getpid()) {
		t.Error("IsService(test process) = true; want false")
	}
}

func TestManager_LoginURL(t *testing.T) {
	m := NewManager(t.TempDir())
	if _, err := m.ReadLoginURL(); !os.IsNotExist(err) {
		t.Errorf("ReadLoginURL without file: err = %v, want not-exist", err)
	}
	want := "http://127.0.0.1:8125/?token=abc"
	if err := os.WriteFile(m.GetURLFilePath(), []byte(want+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := m.ReadLoginURL()
	if err != nil || got != want {
		t.Errorf("ReadLoginURL = %q, %v; want %q", got, err, want)
	}
	if err := os.WriteFile(m.GetURLFilePath(), []byte("https://evil.example/"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReadLoginURL(); err == nil {
		t.Error("ReadLoginURL accepted a foreign URL")
	}
	if err := m.ClearLoginURL(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.GetURLFilePath()); !os.IsNotExist(err) {
		t.Error("ClearLoginURL left the file behind")
	}
}
