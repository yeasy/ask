package ui

import (
	"os"

	"golang.org/x/term"
)

// StdoutWidth returns the width of the terminal on stdout in columns, or 0
// when stdout is redirected or its size is unknown.
func StdoutWidth() int {
	width, _, err := term.GetSize(int(os.Stdout.Fd())) // #nosec G115 -- file descriptors are small
	if err != nil {
		return 0
	}
	return width
}
