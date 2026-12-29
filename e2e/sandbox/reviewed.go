package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
)

// Reviewed is a review host as a test sees it: what it calls a review, and the
// address of the one WorkUnderReview opens.
type Reviewed struct {
	Host, Noun, Label, URL string
	remote                 string
	serve                  func(s *Sandbox)
}

// ReviewHosts are GitHub and one that is not. Anything that shows a review is
// tested on both.
func ReviewHosts() []Reviewed {
	return []Reviewed{
		{
			Host: "github", Noun: "pull request", Label: "#17", URL: "https://github.com/example/app/pull/17",
			remote: "https://github.com/example/app.git",
			serve: func(s *Sandbox) {
				s.t.Helper()
				const gh = `#!/bin/sh
case "$*" in
"pr list --repo github.com/example/app --head fix "*) echo '[{"number":17,"state":"OPEN","url":"https://github.com/example/app/pull/17","title":"Retry a failed payment","baseRefName":"main","headRefName":"fix","reviewDecision":"CHANGES_REQUESTED","statusCheckRollup":[{"name":"unit","conclusion":"FAILURE"},{"name":"lint","conclusion":"SUCCESS"}]}]' ;;
"pr list "*) echo '[]' ;;
*) exit 1 ;;
esac
`
				if err := os.WriteFile(filepath.Join(s.Bin, "gh"), []byte(gh), 0o755); err != nil {
					s.t.Fatal(err)
				}
			},
		},
		{
			Host: "elsewhere", Noun: "merge request", Label: "!88", URL: "https://forge.example/team/app/88",
			remote: ElsewhereRemote,
			serve: func(s *Sandbox) {
				s.t.Helper()
				s.SetReview(`{"id":"88","label":"!88","noun":"merge request","title":"Retry a failed payment","url":"https://forge.example/team/app/88",` +
					`"state":"open","base":"main","verdict":"changes-requested","checks":"failing","failing":["unit"]}`)
			},
		},
	}
}

// WorkUnderReview puts the repository at root on the line fix with a review
// on host, one commit nobody else has and one file that is not committed.
func (s *Sandbox) WorkUnderReview(root string, host Reviewed) {
	s.t.Helper()
	host.serve(s)
	for _, args := range [][]string{
		{"remote", "add", "origin", host.remote},
		// What a fetch would have left, since nothing answers there.
		{"update-ref", "refs/remotes/origin/main", "HEAD"},
		{"checkout", "-q", "-b", "fix"},
	} {
		if output, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			s.t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	s.Commit(root, "an attempt")
	if err := os.WriteFile(filepath.Join(root, "notes"), []byte("not committed\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
	if output, err := s.Command("git", "-C", root, "config", "core.excludesFile", filepath.Join(s.Root, "ignored")).CombinedOutput(); err != nil {
		s.t.Fatalf("ignore the test's own files: %v\n%s", err, output)
	}
	if err := os.WriteFile(filepath.Join(s.Root, "ignored"), []byte(".muxsy.lua\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// Commit records an empty change at root.
func (s *Sandbox) Commit(root, message string) {
	s.t.Helper()
	args := []string{"-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", message}
	if output, err := s.Command("git", args...).CombinedOutput(); err != nil {
		s.t.Fatalf("commit: %v\n%s", err, output)
	}
}

// FixRequest is the prompt that asks an agent to fix the review's checks.
func (r Reviewed) FixRequest() string {
	return fmt.Sprintf("Checks fail on %s %s (%s). Find out which and why, and fix them.", r.Noun, r.Label, r.URL)
}
