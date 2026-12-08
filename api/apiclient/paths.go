package apiclient

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/napisani/muxsy/internal/private"
)

// MaxSocketPath is the longest unix socket path macOS accepts; Linux allows
// 107.
const MaxSocketPath = 103

// PathTooLongError is a unix socket path longer than the OS allows, which a
// shorter MUXSY_RUNTIME_DIR fixes.
type PathTooLongError struct{ Path string }

func (e *PathTooLongError) Error() string {
	return fmt.Sprintf("socket path %s is %d bytes, over the %d the OS allows; set MUXSY_RUNTIME_DIR to a shorter directory", e.Path, len(e.Path), MaxSocketPath)
}

// Paths are the daemon's files, all in one private directory.
type Paths struct {
	Dir string
}

// DefaultPaths uses MUXSY_RUNTIME_DIR, else a directory derived from HOME
// alone: XDG variables differ between a login service and a shell, and a
// shell, a popup and the service must all find the same daemon.
func DefaultPaths() (Paths, error) {
	if dir := os.Getenv("MUXSY_RUNTIME_DIR"); dir != "" {
		// A detached daemon runs in /, so a relative directory would differ.
		absolute, err := filepath.Abs(dir)
		if err != nil {
			return Paths{}, fmt.Errorf("MUXSY_RUNTIME_DIR: %w", err)
		}
		return Paths{Dir: absolute}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, fmt.Errorf("no directory for the daemon's socket: %w", err)
	}
	if runtime.GOOS == "darwin" {
		return Paths{Dir: filepath.Join(home, "Library", "Caches", "muxsy")}, nil
	}
	return Paths{Dir: filepath.Join(home, ".cache", "muxsy")}, nil
}

func (p Paths) Socket() string { return filepath.Join(p.Dir, "daemon.sock") }

// DaemonLock is held by the running daemon for its whole life.
func (p Paths) DaemonLock() string { return filepath.Join(p.Dir, "daemon.lock") }

// StartLock serializes clients that start a daemon on demand.
func (p Paths) StartLock() string { return filepath.Join(p.Dir, "start.lock") }

func (p Paths) Log() string { return filepath.Join(p.Dir, "daemon.log") }

// Prepare creates the directory, or checks an existing one, so that only this
// user can reach the socket inside it.
func (p Paths) Prepare() error {
	if len(p.Socket()) > MaxSocketPath {
		return &PathTooLongError{Path: p.Socket()}
	}
	return private.Dir(p.Dir)
}

// ErrLocked reports a lock another process holds.
var ErrLocked = errors.New("locked by another process")

// Lock is an advisory lock on a file; closing it releases the lock, as does
// the holder's exit.
type Lock struct{ file *os.File }

func (l *Lock) Close() error { return l.file.Close() }

// TryLock takes the lock at path, or returns ErrLocked at once.
func TryLock(path string) (*Lock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return &Lock{file: file}, nil
}

// lockBefore takes the lock at path, retrying until deadline.
func lockBefore(path string, deadline time.Time) (*Lock, error) {
	for {
		lock, err := TryLock(path)
		if !errors.Is(err, ErrLocked) || time.Now().After(deadline) {
			return lock, err
		}
		time.Sleep(5 * time.Millisecond)
	}
}
