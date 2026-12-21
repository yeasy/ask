//go:build !race

package skill

import (
	"testing"
	"time"
)

var processStart = time.Now()

// cpuTime falls back to wall-clock time on Windows.
func cpuTime(_ *testing.T) time.Duration { return time.Since(processStart) }
