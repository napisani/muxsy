package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
)

// GitHub copies the repository at root to an offline GitHub as name, such as
// friend/app, and makes that root's origin unless it has one. Git reaches any
// repository there over a stand-in for ssh. It returns the copy's path.
func (s *Sandbox) GitHub(root, name string) string {
	s.t.Helper()
	server := filepath.Join(s.Root, "github")
	hosted := filepath.Join(server, name+".git")
	run := func(args ...string) {
		if output, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			s.t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	run("clone", "-q", "--bare", root, hosted)
	ssh := filepath.Join(s.Bin, "github-ssh")
	// Git's last argument is the command the server would run, with the
	// repository's path relative to the login's directory.
	script := fmt.Sprintf("#!/bin/sh\nfor command; do :; done\ncd %q && exec sh -c \"$command\"\n", server)
	if err := os.WriteFile(ssh, []byte(script), 0o755); err != nil {
		s.t.Fatal(err)
	}
	run("config", "core.sshCommand", ssh)
	run("config", "ssh.variant", "simple")
	if s.Command("git", "-C", root, "remote", "get-url", "origin").Run() != nil {
		run("remote", "add", "origin", "git@github.com:"+name+".git")
	}
	return hosted
}

// ForkReview serves an offline pull request from a fork, with the ref GitHub publishes.
func (s *Sandbox) ForkReview(root string) {
	s.t.Helper()
	s.GitHub(root, "example/app")
	if output, err := s.Command("git", "-C", root, "push", "-q", "origin", "HEAD:refs/pull/9/head").CombinedOutput(); err != nil {
		s.t.Fatalf("publish the pull request: %v\n%s", err, output)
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
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(s.Bin, "gh"), []byte(gh), 0o755); err != nil {
		s.t.Fatal(err)
	}
	s.Tmux("new-session", "-d", "-s", "review", "-c", root)
}

// ElsewhereRemote is a repository on the sandbox's second forge, which is not
// GitHub and calls its reviews merge requests.
const ElsewhereRemote = "https://forge.example/team/app.git"

// SetReview makes review, as JSON, what the second forge answers for every
// line of ElsewhereRemote.
func (s *Sandbox) SetReview(review string) {
	s.t.Helper()
	if err := os.WriteFile(s.forgeFile(), []byte(review), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *Sandbox) forgeFile() string { return filepath.Join(s.Root, "forge.json") }

// OpenedPage is the address the browser was last given, or "" for none.
func (s *Sandbox) OpenedPage() string {
	page, _ := os.ReadFile(s.openedPage())
	return string(page)
}

func (s *Sandbox) openedPage() string { return filepath.Join(s.Root, "opened") }
