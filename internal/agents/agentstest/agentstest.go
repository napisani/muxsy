// Package agentstest helps test an agent program: replaying its reports,
// and reading screens captured from it.
package agentstest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

// At is the time reports are applied at.
var At = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

// Replay applies events, written "Event turn tool detail subagent" with "-"
// for an empty field, and returns the agent and its state after each.
func Replay(reporter agents.Reporter, events ...string) (*agents.Agent, []string) {
	agent := &agents.Agent{}
	var states []string
	for _, line := range events {
		var name, turn, tool, detail, subagent string
		_, _ = fmt.Sscan(line, &name, &turn, &tool, &detail, &subagent)
		clean := func(value string) string {
			if value == "-" {
				return ""
			}
			return value
		}
		agent.Apply(reporter, agents.Event{Event: name, Turn: clean(turn), Tool: clean(tool), Detail: clean(detail), Subagent: clean(subagent)}, At)
		state := string(agent.State)
		if agent.Outcome != "" {
			state += "/" + string(agent.Outcome)
		}
		states = append(states, state)
	}
	return agent, states
}

// Expect fails t unless got is want.
func Expect(t *testing.T, got []string, want ...string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("states=%v\n  want=%v", got, want)
	}
}

// Captured reads testdata/name.txt, a screen captured with its escapes, and
// testdata/name.cursor, its cursor.
func Captured(t *testing.T, name string) mux.View {
	t.Helper()
	screen, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := os.ReadFile(filepath.Join("testdata", name+".cursor"))
	if err != nil {
		t.Fatal(err)
	}
	var x, y int
	if _, err := fmt.Sscan(string(cursor), &x, &y); err != nil {
		t.Fatal(err)
	}
	return mux.ParseView(string(screen), x, y)
}

// Transcript writes a session file of lines.
func Transcript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
