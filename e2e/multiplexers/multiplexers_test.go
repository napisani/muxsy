// Package multiplexers_test runs what muxsy promises on every multiplexer it
// can watch: each test once per multiplexer, in a sandbox whose daemon
// watches it. `make e2e-multiplexers` runs them in a container that has them
// all.
package multiplexers_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// muxsy runs a muxsy command that must succeed and returns its output.
func muxsy(t *testing.T, s *sandbox.Sandbox, args ...string) string {
	t.Helper()
	result := s.Muxsy(args...)
	if result.Code != 0 {
		t.Fatalf("muxsy %s: exit %d\n%s%s", strings.Join(args, " "), result.Code, result.Stdout, result.Stderr)
	}
	return strings.TrimSpace(result.Stdout)
}

func names(list api.SessionList) []string {
	var all []string
	for _, session := range list.All {
		all = append(all, session.Name)
	}
	slices.Sort(all)
	return all
}

// listed waits until the daemon lists exactly the sessions called want. A
// multiplexer with no change events is read on the daemon's poll.
func listed(t *testing.T, s *sandbox.Sandbox, client *apiclient.Client, want ...string) api.SessionList {
	t.Helper()
	slices.Sort(want)
	var list api.SessionList
	s.Eventually(15*time.Second, func() (bool, string) {
		var err error
		list, err = client.ListSessions(context.Background())
		return err == nil && slices.Equal(names(list), want), strings.Join(names(list), ",")
	})
	return list
}

func named(list api.SessionList, name string) api.Session {
	for _, session := range list.All {
		if session.Name == name {
			return session
		}
	}
	return api.Session{}
}

func TestTheDaemonWatchesTheMultiplexerInitLuaNames(t *testing.T) {
	t.Parallel()
	sandbox.EachMultiplexer(t, func(t *testing.T, s *sandbox.Sandbox) {
		s.Client()
		hello, err := apiclient.FetchHello(context.Background(), s.Paths().Socket())
		if err != nil {
			t.Fatal(err)
		}
		if hello.Multiplexer != s.Multiplexer.Name() {
			t.Fatalf("hello names %q", hello.Multiplexer)
		}
	})
}

// Sessions a person makes and removes with the multiplexer's own commands
// come and go from the list, each with its windows and panes.
func TestTheListFollowsTheMultiplexer(t *testing.T) {
	t.Parallel()
	sandbox.EachMultiplexer(t, func(t *testing.T, s *sandbox.Sandbox) {
		s.NewSession("alpha")
		s.NewSession("beta")
		client := s.Client()
		list := listed(t, s, client, "alpha", "beta")
		alpha := named(list, "alpha")
		if alpha.ShortID == "" || alpha.Host != api.LocalHost || alpha.Instance == "" || len(alpha.Windows) != 1 || len(alpha.Windows[0].Panes) != 1 {
			t.Fatalf("alpha=%+v", alpha)
		}
		if pane := alpha.Windows[0].Panes[0]; pane.ID == "" || pane.Dir == "" {
			t.Fatalf("alpha's pane=%+v", pane)
		}
		s.NewSession("gamma")
		s.KillSession("beta")
		after := listed(t, s, client, "alpha", "gamma")
		if named(after, "alpha").ShortID != alpha.ShortID {
			t.Fatalf("alpha's short id changed: %s, then %s", alpha.ShortID, named(after, "alpha").ShortID)
		}
	})
}

func TestASessionIsRemovedThroughMuxsy(t *testing.T) {
	t.Parallel()
	sandbox.EachMultiplexer(t, func(t *testing.T, s *sandbox.Sandbox) {
		s.NewSession("keep")
		s.NewSession("scratch")
		client := s.Client()
		listed(t, s, client, "keep", "scratch")
		muxsy(t, s, "session", "kill", "scratch")
		listed(t, s, client, "keep")
	})
}

func TestAPreviewShowsTheSessionsScreen(t *testing.T) {
	t.Parallel()
	sandbox.EachMultiplexer(t, func(t *testing.T, s *sandbox.Sandbox) {
		fake := fakes.All()[0]
		id, send := spawn(t, s, fake, "hello there")
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("waiting on the first prompt: %q", got)
		}
		pane := agent(t, s, id).Pane
		session := named(listed(t, s, s.Client(), "w-"+fake.Program().Name), "w-"+fake.Program().Name)
		preview, err := s.Client().PreviewSession(context.Background(), api.SessionPreviewParams{Session: session.ID})
		if err != nil || preview.Pane != pane || !strings.Contains(preview.Screen, "hello there") {
			t.Fatalf("preview=%+v err=%v", preview, err)
		}
	})
}

// spawn starts fake with prompt as its first message, in a session of its
// own unless where says otherwise, and returns the agent's id and the
// prompt's send.
func spawn(t *testing.T, s *sandbox.Sandbox, fake agents.Agent, prompt string, where ...string) (agent, send string) {
	t.Helper()
	program := fake.Program().Name
	if len(where) == 0 {
		where = []string{"--name", "w-" + program}
	}
	var started api.Spawned
	args := append(append([]string{"agent", "spawn", "--json"}, where...), program, prompt)
	if err := json.Unmarshal([]byte(muxsy(t, s, args...)), &started); err != nil {
		t.Fatal(err)
	}
	if started.Agent == "" || started.Send == "" {
		t.Fatalf("spawned=%+v", started)
	}
	return started.Agent, started.Send
}

// wait waits for a send's turn and returns its outcome.
func wait(t *testing.T, s *sandbox.Sandbox, send string) string {
	t.Helper()
	return strings.TrimSpace(s.Muxsy("agent", "wait", "--timeout", "30s", send).Stdout)
}

// agent is the daemon's view of the agent with id.
func agent(t *testing.T, s *sandbox.Sandbox, id string) api.Agent {
	t.Helper()
	list, err := s.Client().ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, found := range list.Agents {
		if found.ID == id {
			return found
		}
	}
	return api.Agent{}
}

// settles waits until the agent is settled with outcome: its reports reach
// the daemon, which believes them only from a process in the agent's pane.
func settles(t *testing.T, s *sandbox.Sandbox, id string, outcome api.AgentOutcome) {
	t.Helper()
	s.Eventually(20*time.Second, func() (bool, string) {
		found := agent(t, s, id)
		return found.State == api.AgentSettled && found.Outcome == outcome, "agent " + id + " is " + string(found.State) + "/" + string(found.Outcome)
	})
}

// eachAgent runs test once per multiplexer and agent program, each pair in
// a sandbox of its own.
func eachAgent(t *testing.T, test func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent)) {
	sandbox.ForEachMultiplexer(t, func(t *testing.T, m sandbox.Multiplexer) {
		for _, fake := range fakes.All() {
			t.Run(fake.Program().Name, func(t *testing.T) {
				t.Parallel()
				test(t, sandbox.New(t, sandbox.On(m)), fake)
			})
		}
	})
}

// An agent spawned in a session of its own reports its turns from its pane,
// takes messages pasted between turns and answers each.
func TestAnAgentIsSpawnedTakesMessagesAndAnswers(t *testing.T) {
	t.Parallel()
	eachAgent(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, first := spawn(t, s, fake, "hello there")
		if got := wait(t, s, first); got != "reached" {
			t.Fatalf("waiting on the first prompt: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: hello there" {
			t.Fatalf("last reply %q", reply)
		}
		settles(t, s, id, api.OutcomeOK)
		second := strings.Fields(muxsy(t, s, "agent", "send", id, "and again [slow 1s]"))[0]
		if got := wait(t, s, second); got != "reached" {
			t.Fatalf("waiting on the second message: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: and again" {
			t.Fatalf("last reply %q", reply)
		}
	})
}

// A message longer than one command line's argument arrives whole, in one
// turn.
func TestALongMessageArrivesInOneTurn(t *testing.T) {
	t.Parallel()
	eachAgent(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, first := spawn(t, s, fake, "ready")
		if got := wait(t, s, first); got != "reached" {
			t.Fatalf("initial turn: %q", got)
		}
		message := "start\n" + strings.Repeat("Review this change → then report.\n", 5000) + "[shell printf end]"
		cmd := s.Command("muxsy", "agent", "send", id, "-")
		cmd.Stdin = strings.NewReader(message)
		output, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		send, _, _ := strings.Cut(string(output), " ")
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("long message: %q", got)
		}
		if got := muxsy(t, s, "agent", "read", "--last-reply", id); got != "ok: start (shell: end)" {
			t.Fatalf("expected both ends in one turn, got %.100q", got)
		}
	})
}

// A person answers an agent's question key by key, each on the screen the
// one before it left.
func TestAQuestionIsAnsweredKeyByKey(t *testing.T) {
	t.Parallel()
	eachAgent(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, send := spawn(t, s, fake, "pick a file [question]")
		if got := wait(t, s, send); got != "needs_input" {
			t.Fatalf("waiting on a turn that asks: %q", got)
		}
		// An agent can report its question before the dialog is drawn.
		var asked api.ReadResult
		s.Eventually(10*time.Second, func() (bool, string) {
			err := json.Unmarshal([]byte(muxsy(t, s, "agent", "read", "--json", id)), &asked)
			return err == nil && strings.Contains(asked.Screen, "other.txt"), asked.Screen
		})
		moved, hash := input(t, s, id, asked.ScreenHash, "Down")
		if !strings.Contains(moved, "2. other.txt") {
			t.Fatalf("after Down:\n%s", moved)
		}
		input(t, s, id, hash, "Enter")
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("after the answer: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: pick a file (chose other.txt)" {
			t.Fatalf("last reply %q", reply)
		}
	})
}

// An agent opens in a new window of a session a person made and shows.
func TestAnAgentOpensInASessionAPersonShows(t *testing.T) {
	t.Parallel()
	sandbox.EachMultiplexer(t, func(t *testing.T, s *sandbox.Sandbox) {
		s.NewSession("work")
		s.Show("work")
		listed(t, s, s.Client(), "work")
		fake := fakes.All()[0]
		id, send := spawn(t, s, fake, "hello there", "--in", "work")
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("waiting on the first prompt: %q", got)
		}
		pane := agent(t, s, id).Pane
		var work api.Session
		s.Eventually(15*time.Second, func() (bool, string) {
			work = named(listed(t, s, s.Client(), "work"), "work")
			return len(work.Windows) == 2, "work's windows are not its own and the agent's"
		})
		if !slices.ContainsFunc(work.Windows[1].Panes, func(p api.Pane) bool { return p.ID == pane }) {
			t.Fatalf("the agent's pane %s is not work's new window: %+v", pane, work.Windows)
		}
	})
}

// screenHash is the hash `muxsy agent read` gives of the agent's screen.
func screenHash(t *testing.T, s *sandbox.Sandbox, id string) string {
	t.Helper()
	var read api.ReadResult
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "read", "--json", id)), &read); err != nil || read.ScreenHash == "" {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	return read.ScreenHash
}

// input runs `muxsy agent input` on the screen hashed screen, which must
// succeed, and returns the screen it left and that screen's hash.
func input(t *testing.T, s *sandbox.Sandbox, id, screen string, keys ...string) (after, hash string) {
	t.Helper()
	result := s.Muxsy(append([]string{"agent", "input", "--screen", screen, id}, keys...)...)
	if result.Code != 0 {
		t.Fatalf("agent input %s: exit %d\n%s%s", strings.Join(keys, " "), result.Code, result.Stdout, result.Stderr)
	}
	for line := range strings.Lines(result.Stderr) {
		if found, ok := strings.CutPrefix(strings.TrimSpace(line), "screen "); ok {
			return result.Stdout, found
		}
	}
	t.Fatalf("agent input printed no hash:\n%s", result.Stderr)
	return "", ""
}
