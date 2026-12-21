//go:build !race && !windows

package skill

import (
	"syscall"
	"testing"
	"time"
)

// cpuTime returns the CPU time used by this process. Unlike wall-clock time,
// it does not grow when other programs keep the machine busy.
func cpuTime(t *testing.T) time.Duration {
	t.Helper()
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		t.Fatal(err)
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}
