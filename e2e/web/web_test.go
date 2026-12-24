// Package web_test drives muxsy's web page in a real browser against a real
// daemon, tmux server and fake agents, covering what the picker's tests cover
// where the page does it too, and what only the page does.
package web_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// world is a sandbox with sessions alpha, beta and gamma whose daemon serves
// its page, with config after the line that serves it.
func world(t *testing.T, config string) *sandbox.Sandbox {
	t.Helper()
	s := sandbox.New(t)
	if os.Getenv("MUXSY_E2E_UNBUNDLED") == "1" && !strings.Contains(config, "plugin_source") {
		src := filepath.Join(s.Home, "plugins")
		installPlugin(t, src, "plugins/files", "muxsy.files")
		installPlugin(t, src, "plugins/changes", "muxsy.changes")
		config += "\nweb.plugin_source = \"~/plugins\"\n"
	}
	s.WriteConfig(browser.Listen + config)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		s.NewSession(name)
	}
	return s
}

// repoWorld is world with a repo app under ~/code, trusted, which init.lua's
// repos offers.
func repoWorld(t *testing.T, config string) (*sandbox.Sandbox, string) {
	t.Helper()
	s := world(t, `repos = { roots = { "~/code" } }`+"\n"+config)
	home, err := filepath.EvalSymlinks(s.Home)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "code", "app")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", root},
		{"-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "first"},
	} {
		if output, err := s.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".muxsy.lua"), []byte("return {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := s.Muxsy("repo", "trust", "--yes", root); result.Code != 0 {
		t.Fatalf("trust: %s", result.Stderr)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		listed := s.Muxsy("repo", "list")
		return strings.Contains(listed.Stdout, root), "repo list: " + listed.Stdout + listed.Stderr
	})
	return s, root
}

func list(t *testing.T, s *sandbox.Sandbox) api.SessionList {
	t.Helper()
	listed, err := s.Client().ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return listed
}

// session is the session called name, or the zero Session.
func session(t *testing.T, s *sandbox.Sandbox, name string) api.Session {
	t.Helper()
	for _, row := range list(t, s).All {
		if row.Name == name {
			return row
		}
	}
	return api.Session{}
}

// sessionRoute is the page's address of the session called name.
func sessionRoute(t *testing.T, s *sandbox.Sandbox, name string) string {
	t.Helper()
	var row api.Session
	s.Eventually(10*time.Second, func() (bool, string) {
		row = session(t, s, name)
		return row.ShortID != "", name + " is not listed yet"
	})
	return "#/sessions/" + url.PathEscape(row.Host+"/"+row.ShortID)
}

// agentOf is the agent in the session called name, or the zero Agent.
func agentOf(t *testing.T, s *sandbox.Sandbox, name string) api.Agent {
	t.Helper()
	listed := list(t, s)
	for _, row := range listed.All {
		if row.Name != name {
			continue
		}
		for _, agent := range listed.Agents {
			for _, window := range row.Windows {
				for _, pane := range window.Panes {
					if agent.Pane == pane.ID {
						return agent
					}
				}
			}
		}
	}
	return api.Agent{}
}

// spawn starts claude in a new session called name on prompt, and returns
// the agent's id.
func spawn(t *testing.T, s *sandbox.Sandbox, name, prompt string) string {
	t.Helper()
	if result := s.Muxsy("agent", "spawn", "--name", name, "claude", prompt); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	var id string
	s.Eventually(20*time.Second, func() (bool, string) {
		id = agentOf(t, s, name).ID
		return id != "", "no agent in " + name + " yet"
	})
	return id
}

// spawnWaiting is spawn, waiting until the agent waits on someone in state.
func spawnWaiting(t *testing.T, s *sandbox.Sandbox, name, prompt string, state api.AgentState) string {
	t.Helper()
	id := spawn(t, s, name, prompt)
	s.Eventually(40*time.Second, func() (bool, string) {
		agent := agentOf(t, s, name)
		return agent.State == state, fmt.Sprintf("the agent is %s", agent.State)
	})
	return id
}

// lastReply waits until the agent in session name last replied want.
func lastReply(t *testing.T, s *sandbox.Sandbox, name, want string) {
	t.Helper()
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", name)
		return strings.TrimSpace(reply.Stdout) == want, "last reply: " + reply.Stdout + reply.Stderr
	})
}

// status is the inbox status of the agent in session name.
func status(t *testing.T, s *sandbox.Sandbox, name string) api.AttentionStatus {
	t.Helper()
	if attention := agentOf(t, s, name).Attention; attention != nil {
		return attention.Status
	}
	return ""
}

// paneDir is the directory of the pane the session called name shows.
func paneDir(s *sandbox.Sandbox, name string) string {
	return s.Tmux("display-message", "-p", "-t", "="+name+":", "#{pane_current_path}")
}
