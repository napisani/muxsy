package sandbox

import (
	"os"
	"path/filepath"
)

// ForkPullRequest serves an offline fork PR with a real Git pull ref.
func (s *Sandbox) ForkPullRequest(root string) {
	s.t.Helper()
	origin := filepath.Join(s.Root, "origin.git")
	for _, args := range [][]string{
		{"clone", "-q", "--bare", root, origin},
		{"remote", "add", "origin", origin},
		{"push", "-q", "origin", "HEAD:refs/pull/9/head"},
	} {
		if output, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			s.t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	gh := `#!/bin/sh
printf '%s\n' '{"number":9,"headRefName":"patch","baseRefName":"main","isCrossRepository":true,"headRepositoryOwner":{"login":"friend"},"headRepository":{"name":"app"}}'
`
	if err := os.WriteFile(filepath.Join(s.Bin, "gh"), []byte(gh), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

// ReviewSession gives the two clients the same checkout and an offline gh.
func (s *Sandbox) ReviewSession(root string) {
	s.t.Helper()
	if out, err := s.Command("git", "-C", root, "remote", "add", "origin", "https://github.com/example/app.git").CombinedOutput(); err != nil {
		s.t.Fatalf("configure origin: %v: %s", err, out)
	}
	// The default branch is no pull request's.
	if out, err := s.Command("git", "-C", root, "checkout", "-q", "-B", "review").CombinedOutput(); err != nil {
		s.t.Fatalf("check out a branch: %v: %s", err, out)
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
