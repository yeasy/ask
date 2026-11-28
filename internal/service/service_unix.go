//go:build !windows

package service

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// IsRunning checks if the process with the given PID is running
func (m *Manager) IsRunning(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On Unix systems, FindProcess always succeeds, so we send signal 0 to check existence
	err = process.Signal(syscall.Signal(0))
	return err == nil
}

// processCommandLine returns the command line of pid, space separated.
func processCommandLine(pid int) (string, error) {
	// Linux: /proc is exact (NUL-separated argv).
	if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline"); err == nil {
		return strings.TrimSpace(string(bytes.ReplaceAll(data, []byte{0}, []byte{' '}))), nil
	}
	// macOS / BSD.
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func isServeProcess(pid int) bool {
	cmdline, err := processCommandLine(pid)
	if err != nil {
		return false
	}
	return IsServeCommandLine(cmdline)
}
