package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// discardInput drops what was typed into terminal and not yet read.
func discardInput(terminal *os.File) {
	_ = unix.IoctlSetInt(int(terminal.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}
