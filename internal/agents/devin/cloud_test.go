package devin_test

import (
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/devin"
)

var cloud = devin.Cloud{}

func TestACloudSessionsScreenSaysWhereItsLatestTurnStands(t *testing.T) {
	for name, want := range map[string]agents.Screen{
		"cloud/idle":  {},
		"cloud/draft": {},
		"cloud/working": {
			Busy: true,
			Turn: "┃ Write a 400 word poem about clouds. No tools.                                                                   20:14",
		},
		"cloud/replied": {
			Ended: true,
			Turn:  "┃ Reply with exactly: pong. Do not run any tools or clone anything.                                               20:12",
			Reply: "pong",
		},
		"cloud/interrupted": {
			Ended:   true,
			Notices: 1,
			Turn:    "┃ Write a 400 word poem about clouds. No tools.                                                                   20:14",
		},
	} {
		if got := cloud.ReadScreen(agentstest.Captured(t, name).Screen); got != want {
			t.Errorf("%s: %+v\n want %+v", name, got, want)
		}
	}
}

func TestACloudSessionsComposerIsDevins(t *testing.T) {
	for name, want := range map[string]agents.Composer{
		"cloud/idle":    {Found: true},
		"cloud/replied": {Found: true},
		"cloud/working": {Found: true},
		"cloud/draft":   {Found: true, Draft: true},
	} {
		if got := cloud.Composer(agentstest.Captured(t, name)); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

// screens applies each screen in turn to a cloud agent muxsy just started,
// and returns its state after each.
func screens(agent *agents.Agent, read ...agents.Screen) []string {
	var states []string
	for _, screen := range read {
		cloud.ApplyScreen(agent, screen, agentstest.At)
		state := string(agent.State)
		if agent.Outcome != "" {
			state += "/" + string(agent.Outcome)
		}
		states = append(states, state)
	}
	return states
}

func TestACloudAgentsTurnsAreFollowedFromItsScreen(t *testing.T) {
	agent := &agents.Agent{State: agents.Unknown}
	states := screens(agent,
		agents.Screen{},
		agents.Screen{Busy: true, Turn: "┃ one"},
		agents.Screen{Busy: true, Turn: "┃ one"},
		agents.Screen{Ended: true, Turn: "┃ one", Reply: "pong"},
		agents.Screen{Ended: true, Turn: "┃ one", Reply: "pong"},
		agents.Screen{Busy: true, Turn: "┃ two"},
		agents.Screen{Ended: true, Notices: 1, Turn: "┃ two"},
	)
	agentstest.Expect(t, states, "unknown", "working", "working", "settled/ok", "settled/ok", "working", "settled/aborted")
	if agent.Starts != 2 || agent.TurnsEnded != 2 || agent.Source != agents.ScreenSource {
		t.Fatalf("agent=%+v", agent)
	}
}

// A turn can begin and end between two reads, which the poll leaves seconds
// apart: its prompt is new on the screen, so it still counts, and its answer
// is kept.
func TestACloudTurnBegunAndEndedBetweenTwoReadsStillCounts(t *testing.T) {
	agent := &agents.Agent{State: agents.Unknown}
	states := screens(agent,
		agents.Screen{},
		agents.Screen{Ended: true, Turn: "┃ one", Reply: "pong"},
		agents.Screen{Ended: true, Turn: "┃ one", Reply: "pong"},
		agents.Screen{Ended: true, Turn: "┃ two", Reply: "pong2"},
	)
	agentstest.Expect(t, states, "unknown", "settled/ok", "settled/ok", "settled/ok")
	if agent.Starts != 2 || agent.TurnsEnded != 2 || agent.Reply != "pong2" {
		t.Fatalf("agent=%+v", agent)
	}
}

func TestACloudPromptScrolledAwayIsNoNewTurn(t *testing.T) {
	agent := &agents.Agent{State: agents.Unknown}
	screens(agent, agents.Screen{Busy: true, Turn: "┃ one"}, agents.Screen{Ended: true, Turn: "┃ one"})
	if cloud.ApplyScreen(agent, agents.Screen{Ended: true}, agentstest.At) || agent.Starts != 1 {
		t.Fatalf("a screen with no prompt in view counted a turn: %+v", agent)
	}
}

// After a restart the agent keeps no prompt, so the screen it shows then is
// no turn of its own.
func TestARestoredCloudAgentTakesItsScreenAsNoNews(t *testing.T) {
	agent := &agents.Agent{State: agents.Settled, Restored: true, Starts: 3, TurnsEnded: 3}
	if !cloud.ApplyScreen(agent, agents.Screen{Ended: true, Turn: "┃ three"}, agentstest.At) || agent.Restored || agent.Starts != 3 {
		t.Fatalf("restored: %+v", agent)
	}
	if cloud.ApplyScreen(agent, agents.Screen{Ended: true, Turn: "┃ three"}, agentstest.At) || agent.Starts != 3 {
		t.Fatalf("the same screen again: %+v", agent)
	}
}

func TestACloudSessionHasNoSessionFile(t *testing.T) {
	if _, err := cloud.LastReply("/anything"); err != agents.ErrNoTranscript {
		t.Fatalf("err=%v", err)
	}
	if _, ok := agents.Program(cloud).(agents.Resumer); ok {
		t.Error("a cloud session muxsy cannot name claims to resume")
	}
	if _, ok := agents.Program(cloud).(agents.Hooks); ok {
		t.Error("a cloud session's hooks never run here")
	}
}
