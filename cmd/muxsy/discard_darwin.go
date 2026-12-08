package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// discardInput drops what was typed into terminal and not yet read.
func discardInput(terminal *os.File) {
	// FREAD, from sys/fcntl.h, which x/sys/unix does not define for darwin.
	const flushInput = 0x1
	_ = unix.IoctlSetPointerInt(int(terminal.Fd()), unix.TIOCFLUSH, flushInput)
}
