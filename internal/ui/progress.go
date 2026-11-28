package ui

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/schollz/progressbar/v3"
)

const progressThrottle = 65 * time.Millisecond

// progressEnabled reports whether animated progress (spinners, bars) may be
// drawn: only when stderr is an interactive terminal, outside CI, and not
// disabled by TERM=dumb, NO_COLOR or ASK_NO_PROGRESS. Redirected output and
// logs never receive carriage-return animations.
func progressEnabled() bool {
	for _, env := range []string{"CI", "NO_COLOR", "ASK_NO_PROGRESS"} {
		if v, ok := os.LookupEnv(env); ok && (env != "CI" || (v != "" && v != "false" && v != "0")) {
			return false
		}
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	fi, err := os.Stderr.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// progressOptions returns the writer options for a progress display: the
// terminal when animations are enabled, else a silent sink.
func progressOptions() []progressbar.Option {
	if !progressEnabled() {
		return []progressbar.Option{progressbar.OptionSetWriter(io.Discard), progressbar.OptionSetVisibility(false)}
	}
	return []progressbar.Option{
		progressbar.OptionSetWriter(os.Stderr),
		progressbar.OptionOnCompletion(func() {
			fmt.Fprintln(os.Stderr)
		}),
	}
}

// NewSpinner creates a spinner for operations without known size
func NewSpinner(description string) *progressbar.ProgressBar {
	return progressbar.NewOptions(-1, append([]progressbar.Option{
		progressbar.OptionSetDescription(description),
		progressbar.OptionShowBytes(false),
		progressbar.OptionSetWidth(15),
		progressbar.OptionThrottle(progressThrottle),
		progressbar.OptionShowCount(),
		progressbar.OptionSpinnerType(14),
	}, progressOptions()...)...)
}

// NewProgressBar creates a progress bar with known total
func NewProgressBar(total int, description string) *progressbar.ProgressBar {
	return progressbar.NewOptions(total, append([]progressbar.Option{
		progressbar.OptionSetDescription(description),
		progressbar.OptionShowBytes(false),
		progressbar.OptionSetWidth(40),
		progressbar.OptionThrottle(progressThrottle),
		progressbar.OptionShowCount(),
		progressbar.OptionSetPredictTime(true),
		progressbar.OptionFullWidth(),
		progressbar.OptionSetRenderBlankState(true),
	}, progressOptions()...)...)
}

// UpdateDescription updates the progress bar's description
func UpdateDescription(bar *progressbar.ProgressBar, description string) {
	bar.Describe(description)
}
