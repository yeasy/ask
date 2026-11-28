// Package service manages the background process for the ASK web server.
package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yeasy/ask/internal/filesystem"
)

const (
	pidFileName = "ask.pid"
	logFileName = "ask.log"
	// urlFileName holds the web UI login URL (with its per-launch token) of
	// the running service. It is written by the service itself with mode
	// 0600, so only the owner can read the token.
	urlFileName = "ask.url"

	// maxURLFileSize bounds what ReadLoginURL accepts.
	maxURLFileSize = 4096
)

// ServeArgs are the arguments `ask service start` passes to the background
// `ask serve` process. They are also used to recognize that process again.
var ServeArgs = []string{"serve", "--no-open"}

// Manager handles service process management
type Manager struct {
	homeDir string
	// isServe reports whether a live PID belongs to the ASK service. It is
	// a field so tests can substitute it.
	isServe func(pid int) bool
}

// NewManager creates a new service manager
func NewManager(homeDir string) *Manager {
	return &Manager{
		homeDir: homeDir,
		isServe: isServeProcess,
	}
}

// IsServeCommandLine reports whether a process command line is the ASK
// background service, i.e. "<ask executable> serve --no-open [flags]".
func IsServeCommandLine(cmdline string) bool {
	return strings.Contains(cmdline, " "+strings.Join(ServeArgs, " "))
}

// IsService reports whether pid is a running ASK background service. A PID
// file can outlive its process and the PID can be reused by an unrelated
// program, so both liveness and the command line are checked before the PID
// is trusted (e.g. before sending it a signal).
func (m *Manager) IsService(pid int) bool {
	if !m.IsRunning(pid) {
		return false
	}
	check := m.isServe
	if check == nil {
		check = isServeProcess
	}
	return check(pid)
}

// GetPIDFilePath returns the path to the PID file
func (m *Manager) GetPIDFilePath() string {
	return filepath.Join(m.homeDir, pidFileName)
}

// GetLogFilePath returns the path to the log file
func (m *Manager) GetLogFilePath() string {
	return filepath.Join(m.homeDir, logFileName)
}

// GetURLFilePath returns the path of the file holding the service's web UI
// login URL. The service writes it (see `ask serve --login-url-file`).
func (m *Manager) GetURLFilePath() string {
	return filepath.Join(m.homeDir, urlFileName)
}

// ReadLoginURL returns the login URL recorded by the running service.
func (m *Manager) ReadLoginURL() (string, error) {
	path := m.GetURLFilePath()
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("URL file is not a regular file: %s", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxURLFileSize))
	if err != nil {
		return "", err
	}
	u := strings.TrimSpace(string(data))
	if !strings.HasPrefix(u, "http://127.0.0.1:") {
		return "", fmt.Errorf("URL file %s does not contain a web UI address", path)
	}
	return u, nil
}

// ClearLoginURL removes the login URL file.
func (m *Manager) ClearLoginURL() error {
	return os.Remove(m.GetURLFilePath())
}

// WritePID writes the current process ID to the PID file
func (m *Manager) WritePID(pid int) error {
	pidFile := m.GetPIDFilePath()
	return filesystem.AtomicWriteFile(pidFile, []byte(strconv.Itoa(pid)), 0600)
}

// ReadPID reads the PID from the PID file
func (m *Manager) ReadPID() (int, error) {
	pidFile := m.GetPIDFilePath()
	f, err := os.Open(pidFile)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("PID file is not a regular file: %s", pidFile)
	}
	data, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, err
	}
	if pid <= 0 {
		return 0, fmt.Errorf("invalid PID: %d", pid)
	}
	return pid, nil
}

// ClearPID removes the PID file
func (m *Manager) ClearPID() error {
	return os.Remove(m.GetPIDFilePath())
}

// GetStatus returns the status of the service (pid, running, error). A PID
// file whose process has exited, or whose PID now belongs to a different
// program, is treated as stale and removed.
func (m *Manager) GetStatus() (int, bool, error) {
	pid, err := m.ReadPID()
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}

	if !m.IsService(pid) {
		// Stale PID file
		_ = m.ClearPID()
		return 0, false, nil
	}

	return pid, true, nil
}
