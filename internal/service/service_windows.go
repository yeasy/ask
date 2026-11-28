//go:build windows

package service

import (
	"encoding/csv"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259
)

// IsRunning checks if the process with the given PID is running
func (m *Manager) IsRunning(pid int) bool {
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(handle) }()

	var exitCode uint32
	err = syscall.GetExitCodeProcess(handle, &exitCode)
	if err != nil {
		return false
	}
	return exitCode == stillActive
}

// isServeProcess checks that pid runs the same executable image as this
// program. Windows offers no simple command-line query without WMI, so the
// image name is the best available signal.
func isServeProcess(pid int) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH").Output()
	if err != nil {
		return false
	}
	records, err := csv.NewReader(strings.NewReader(string(out))).ReadAll()
	if err != nil || len(records) == 0 || len(records[0]) < 2 {
		return false
	}
	return strings.EqualFold(records[0][0], filepath.Base(exe)) && records[0][1] == strconv.Itoa(pid)
}
