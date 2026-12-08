package worktrees_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestMain(m *testing.M) { sandbox.Main(m) }

// muxsy runs a muxsy command that must succeed and returns its output.
func muxsy(t *testing.T, s *sandbox.Sandbox, args ...string) string {
	t.Helper()
	result := s.Muxsy(args...)
	if result.Code != 0 {
		t.Fatalf("muxsy %s: exit %d\n%s%s", strings.Join(args, " "), result.Code, result.Stdout, result.Stderr)
	}
	return strings.TrimSpace(result.Stdout)
}

// fails runs a muxsy command that must fail, and returns its standard
// error.
func fails(t *testing.T, s *sandbox.Sandbox, args ...string) string {
	t.Helper()
	result := s.Muxsy(args...)
	if result.Code == 0 {
		t.Fatalf("muxsy %s succeeded:\n%s", strings.Join(args, " "), result.Stdout)
	}
	return result.Stderr
}

// git runs git in dir as the sandbox would, and returns its output.
func git(t *testing.T, s *sandbox.Sandbox, dir string, args ...string) string {
	t.Helper()
	cmd := s.Command("git", append([]string{"-C", dir}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// newRepo is a repo named app on line main with one commit, an ignored
// .env in its main checkout, and lua as its trusted .muxsy.lua when lua is
// not empty. Its worktrees go beside it, under app__worktrees.
func newRepo(t *testing.T, s *sandbox.Sandbox, lua string) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(s.Home)
	if err != nil {
		t.Fatal(err)
	}
	// git reports real paths, so the repo's is one.
	root := filepath.Join(home, "app")
	git(t, s, s.Home, "init", "-q", "-b", "main", root)
	git(t, s, root, "config", "user.name", "Test")
	git(t, s, root, "config", "user.email", "test@example.com")
	write(t, filepath.Join(root, ".gitignore"), ".env\n.muxsy.lua\nsetup.log\n")
	write(t, filepath.Join(root, "README"), "app\n")
	git(t, s, root, "add", ".")
	git(t, s, root, "commit", "-q", "-m", "first")
	write(t, filepath.Join(root, ".env"), "SECRET=1\n")
	if lua != "" {
		write(t, filepath.Join(root, ".muxsy.lua"), lua)
		muxsy(t, s, "repo", "trust", "--yes", root)
	}
	return root
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// create runs `worktree create` in dir and returns what it made.
func create(t *testing.T, s *sandbox.Sandbox, dir string, args ...string) api.WorktreeCreated {
	t.Helper()
	var created api.WorktreeCreated
	output := muxsy(t, s, append([]string{"worktree", "create", "--json", "--dir", dir}, args...)...)
	if err := json.Unmarshal([]byte(output), &created); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	return created
}

// worktree is the daemon's record of the worktree at path, and whether it
// has one.
func worktree(t *testing.T, s *sandbox.Sandbox, path string) (api.Worktree, bool) {
	t.Helper()
	var listed []api.Worktree
	if err := json.Unmarshal([]byte(muxsy(t, s, "worktree", "list", "--json")), &listed); err != nil {
		t.Fatal(err)
	}
	for _, worktree := range listed {
		if worktree.Path == path {
			return worktree, true
		}
	}
	return api.Worktree{}, false
}

// inState waits until the worktree at path is in state.
func inState(t *testing.T, s *sandbox.Sandbox, path, state string) api.Worktree {
	t.Helper()
	var found api.Worktree
	s.Eventually(20*time.Second, func() (bool, string) {
		found, _ = worktree(t, s, path)
		return found.State == state, path + " is " + found.State + " " + found.Reason
	})
	return found
}

// gone waits until muxsy no longer records the worktree at path.
func gone(t *testing.T, s *sandbox.Sandbox, path string) {
	t.Helper()
	s.Eventually(20*time.Second, func() (bool, string) {
		found, ok := worktree(t, s, path)
		return !ok, path + " is still " + found.State + " " + found.Reason
	})
}

// panes are a session's panes as "window flags path command", in order,
// where flags are pane active, window active and window zoomed.
func panes(t *testing.T, s *sandbox.Sandbox, session string) []string {
	t.Helper()
	output := s.Tmux("list-panes", "-s", "-t", session, "-F", "#{window_name} #{pane_active}#{window_active}#{window_zoomed_flag} #{pane_current_path} #{pane_start_command}")
	return strings.Split(output, "\n")
}

// sessionExists reports whether tmux runs a session with id or name.
func sessionExists(s *sandbox.Sandbox, session string) bool {
	return s.Command("tmux", "has-session", "-t", session).Run() == nil
}

// fakeGH puts a gh first on PATH that answers `gh pr view` with answer.
func fakeGH(t *testing.T, s *sandbox.Sandbox, answer string) {
	t.Helper()
	script := "#!/bin/sh\ncat <<'EOF'\n" + answer + "\nEOF\n"
	if err := os.WriteFile(filepath.Join(s.Bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// screen is a pane's text.
func screen(s *sandbox.Sandbox, target string) string {
	output, _ := s.Command("tmux", "capture-pane", "-p", "-t", target).Output()
	return string(output)
}
