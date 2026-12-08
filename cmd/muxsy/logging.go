package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
)

// newLogger appends debug-level records to path, or discards them when path is
// empty. A log file that cannot be opened is reported on stderr and discarded.
func newLogger(path string, stderr io.Writer) (*slog.Logger, func() error) {
	discard := slog.New(slog.DiscardHandler)
	if path == "" {
		return discard, func() error { return nil }
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "muxsy: logging disabled: %v\n", err)
		return discard, func() error { return nil }
	}
	return slog.New(slog.NewTextHandler(file, &slog.HandlerOptions{Level: slog.LevelDebug})), file.Close
}
