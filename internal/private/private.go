// Package private keeps the daemon's files where only this user can reach
// them.
package private

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// Dir creates dir, or checks an existing one, as a real directory owned by
// this user that only this user can enter.
func Dir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || !ownedByMe(info) {
		return fmt.Errorf("%s must be a directory owned by this user", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("make %s private: %w", dir, err)
		}
	}
	return nil
}

// ErrNotPrivate is a path that must be a regular file owned by this user,
// after the path.
var ErrNotPrivate = errors.New("must be a regular file owned by this user")

// File checks that an existing path is a regular file owned by this user
// that only this user can read, tightening its mode if needed. A missing file
// passes.
func File(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !ownedByMe(info) {
		return fmt.Errorf("%s %w", path, ErrNotPrivate)
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(path, 0o600); err != nil {
			return fmt.Errorf("make %s private: %w", path, err)
		}
	}
	return nil
}

func ownedByMe(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid()
}
