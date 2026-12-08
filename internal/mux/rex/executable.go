package rex

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/napisani/muxsy/internal/command"
)

// app is where Rex for Mac keeps the rex executable of its own server.
const app = "/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"

// Executable is the rex executable: $REX_BIN_DIR's, which Rex sets to the one
// matching its server; else Rex for Mac's; else rex on PATH, as the Linux and
// FreeBSD packages install it. A login service has no $REX_BIN_DIR.
func Executable() (string, error) {
	if dir := os.Getenv("REX_BIN_DIR"); dir != "" {
		if path := filepath.Join(dir, "rex"); executable(path) {
			return path, nil
		}
	}
	if runtime.GOOS == "darwin" && executable(app) {
		return app, nil
	}
	path, err := command.Find("rex")
	if err != nil {
		return "", fmt.Errorf("rex is not installed: %w", err)
	}
	return path, nil
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}
