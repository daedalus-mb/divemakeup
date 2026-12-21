//go:build windows && !msstore

package main

import (
	"fmt"

	"golang.org/x/sys/windows"
)

const winSPISetCursors = 0x0057 // SPI_SETCURSORS

var (
	modUser32Guardian = windows.NewLazySystemDLL("user32.dll")
	procSPIWGuardian  = modUser32Guardian.NewProc("SystemParametersInfoW")
)

func restoreSystemCursors() error {
	r, _, err := procSPIWGuardian.Call(winSPISetCursors, 0, 0, 0)
	if r == 0 {
		return fmt.Errorf("SystemParametersInfoW(SPI_SETCURSORS) failed: %w", err)
	}
	return nil
}
