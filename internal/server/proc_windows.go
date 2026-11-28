//go:build windows

package server

import "os"

// interruptProcess terminates a subprocess. Windows has no SIGTERM equivalent
// for console processes started without a console group, so it is killed.
func interruptProcess(p *os.Process) error {
	if p == nil {
		return os.ErrProcessDone
	}
	return p.Kill()
}
