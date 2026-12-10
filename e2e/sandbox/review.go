package sandbox

import (
	"os"
	"path/filepath"
)

// ReviewSession gives the two clients the same checkout and an offline gh.
func (s *Sandbox) ReviewSession(root string) {
	s.t.Helper()
	if out, err := s.Command("git", "-C", root, "remote", "add", "origin", "https://github.com/example/app.git").CombinedOutput(); err != nil {
		s.t.Fatalf("configure origin: %v: %s", err, out)
	}
	const gh = `#!/bin/sh
case "$1 $2" in
"pr list") echo '[{"number":17,"state":"CLOSED","url":"https://github.com/example/app/pull/17","title":"Review checkout"}]' ;;
"pr view") test "$3" = 'https://github.com/example/app/pull/17' && test "$4" = '--web' ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(s.Bin, "gh"), []byte(gh), 0o755); err != nil {
		s.t.Fatal(err)
	}
	s.Tmux("new-session", "-d", "-s", "review", "-c", root)
}
