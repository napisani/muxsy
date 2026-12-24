package worktrees_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
	agentsapi "github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	_ "modernc.org/sqlite"
)

// A fork gets a new worktree branched from the line its agent has checked
// out, and starts the agent's program there on a copy of the conversation the
// agent reported, as the program's own Forker says to.
func TestAForkGetsAWorktreeOnTheAgentsLineAndACopyOfItsConversation(t *testing.T) {
	t.Parallel()
	for _, fake := range fakes.All() {
		program := fake.Program().Name
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			if _, ok := fakes.Program(fake).(agentsapi.Forker); !ok {
				t.Skip(program + " cannot be forked")
			}
			s := sandbox.New(t)
			root := newRepo(t, s, "")
			git(t, s, root, "checkout", "-q", "-b", "feature")
			git(t, s, root, "commit", "-q", "--allow-empty", "-m", "feature work")
			feature := git(t, s, root, "rev-parse", "HEAD")

			var source api.Spawned
			if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "work", "--dir", root, program, "hello")), &source); err != nil {
				t.Fatal(err)
			}
			if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", source.Send); got != "reached" {
				t.Fatalf("the source's first turn: %q", got)
			}
			conversation := reported(t, s, source.Agent)
			before := runFiles(t, s, program)

			var forked api.Spawned
			if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "fork", "--json", "--name", "other-way", source.Agent)), &forked); err != nil {
				t.Fatal(err)
			}
			if forked.Agent == "" || forked.Agent == source.Agent || forked.Worktree != root+"__worktrees/other-way" {
				t.Fatalf("forked=%+v", forked)
			}
			if got := git(t, s, root, "rev-parse", "other-way"); got != feature {
				t.Fatalf("the fork's line starts at %s, want feature's %s", got, feature)
			}
			if line := git(t, s, forked.Worktree, "branch", "--show-current"); line != "other-way" {
				t.Fatalf("the worktree has %q checked out", line)
			}
			var args []string
			s.Eventually(20*time.Second, func() (bool, string) {
				for file, run := range runFiles(t, s, program) {
					if _, old := before[file]; !old {
						args = run
						return true, ""
					}
				}
				return false, "waiting for the forked agent to start"
			})
			forker, ok := kinds.All()[agentsapi.Kind(program)].(agentsapi.Forker)
			if !ok {
				t.Fatalf("%s cannot fork", program)
			}
			want, err := forker.Fork([]string{program}, conversation, forked.Worktree)
			if err != nil || len(args) < len(want)-1 || !slices.Equal(args[:len(want)-1], want[1:]) {
				t.Fatalf("the fork started with %v, want it to begin with %v (err %v)", args, want[1:], err)
			}
		})
	}
}

// reported is the conversation the agent with id last reported, as the
// daemon saved it, once it has saved one.
func reported(t *testing.T, s *sandbox.Sandbox, id string) agentsapi.Conversation {
	t.Helper()
	var conversation agentsapi.Conversation
	s.Eventually(20*time.Second, func() (bool, string) {
		db, err := sql.Open("sqlite", "file:"+filepath.Join(s.State, "muxsy.db")+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		var body string
		err = db.QueryRow("SELECT body FROM agents WHERE id = ?", id).Scan(&body)
		if errors.Is(err, sql.ErrNoRows) {
			return false, "waiting for the agent to be saved"
		}
		if err != nil {
			t.Fatal(err)
		}
		var agent agentsapi.Agent
		if err := json.Unmarshal([]byte(body), &agent); err != nil {
			t.Fatal(err)
		}
		conversation = agentsapi.Conversation{ID: agent.Session, Transcript: agent.Transcript}
		return agent.Session != "" && agent.Transcript != "", "waiting for the agent's conversation to be saved"
	})
	return conversation
}

// runFiles are the arguments of every run of program the sandbox recorded,
// by the file each was recorded in.
func runFiles(t *testing.T, s *sandbox.Sandbox, program string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(s.Agents(), program+".*.json"))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string][]string{}
	for _, file := range files {
		if strings.HasSuffix(file, ".hooks.jsonl") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var args []string
		if json.Unmarshal(data, &args) == nil {
			all[file] = args
		}
	}
	return all
}
