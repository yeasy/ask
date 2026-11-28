//go:build windows

package cmd

import (
	"os"
	"syscall"
)

// detachedProcess is the Win32 DETACHED_PROCESS creation flag (not exported
// by package syscall): the child gets no console at all.
const detachedProcess = 0x00000008

// sysProcAttr detaches the background server from the console `ask service
// start` runs in, so closing that console window (or pressing Ctrl+C in it)
// does not terminate the service. Its output already goes to the log file.
func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
		HideWindow:    true,
	}
}

// signalTerm kills the process on Windows (no SIGTERM equivalent)
func signalTerm(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
