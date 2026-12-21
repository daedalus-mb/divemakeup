package main

import (
	"fmt"
	"io"
)

// handleRestoreSystemCursorsArgs dispatches the standalone --restore-system-cursors CLI mode.
// Returns (true, exitCode) when the launcher should exit immediately after handling the flag.
func handleRestoreSystemCursorsArgs(restore bool, stderr io.Writer) (bool, int) {
	if !restore {
		return false, 0
	}
	if err := restoreSystemCursors(); err != nil {
		if stderr != nil {
			fmt.Fprintf(stderr, "dive-launcher: restore system cursors failed: %v\n", err)
		}
		return true, 1
	}
	return true, 0
}
