package host

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Path is dir as this host reads it: its home directory for none, a leading
// "~" as that home, which only this host knows, and an absolute path as it
// is.
func Path(dir string) (string, error) {
	if dir != "" && dir != "~" && !strings.HasPrefix(dir, "~/") {
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("the directory %q is not absolute", dir)
		}
		return filepath.Clean(dir), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(dir, "~"), "/")), nil
}
