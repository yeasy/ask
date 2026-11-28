//go:build !windows

package server

import (
	"os"
	"syscall"
)

// interruptProcess asks a subprocess to terminate gracefully.
func interruptProcess(p *os.Process) error {
	if p == nil {
		return os.ErrProcessDone
	}
	return p.Signal(syscall.SIGTERM)
}
