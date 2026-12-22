package daemon_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

// An automation that continues its conversation prompts the same agent each
// run, and resumes it once its session is gone rather than starting afresh.
func TestAContinuingAutomationResumesItsAgentAfterItStops(t *testing.T) {
	dir := t.TempDir()
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	triage := dueSoon("triage", automations.Target{Session: "alpha", ContinueConversation: true, Recipe: automations.Recipe{Dir: dir, Kind: "claude"}})
	deps.AutomationConfig = func() []automations.Automation { return []automations.Automation{triage} }
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","dir":%q`, dir)))

	state := eventually(t, db, func(state savedState) bool {
		kept := state.Automations.States["config/triage"]
		if len(kept.Runs) != 1 || kept.Runs[0].Outcome != automations.Done || kept.Agent == "" {
			return false
		}
		return state.Deliveries.Sends[kept.Runs[0].Calls[0].Send].State == delivery.Submitted
	})
	kept := state.Automations.States["config/triage"]
	if kept.AgentRun != "a1" || state.Deliveries.Sends[kept.Runs[0].Calls[0].Send].Pane != "%$1" {
		t.Fatalf("first run=%+v sends=%+v", kept, state.Deliveries.Sends)
	}
	identity := kept.Agent

	ctx := context.Background()
	client := dial(t, paths)
	if err := backend.KillSession(ctx, "$1"); err != nil {
		t.Fatal(err)
	}
	stoppedOnce(t, client, identity)
	if err := client.Call(ctx, api.MethodAutomationRun, api.AutomationParams{Automation: "triage"}, nil); err != nil {
		t.Fatal(err)
	}
	state = eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["config/triage"].Runs
		return len(runs) == 2 && runs[1].Outcome != ""
	})
	kept = state.Automations.States["config/triage"]
	second := kept.Runs[1]
	if second.Outcome != automations.Done || kept.Agent != identity || kept.AgentRun == "a1" {
		t.Fatalf("second run=%+v state=%+v", second, kept)
	}
	if sent := state.Deliveries.Sends[second.Calls[0].Send]; sent.Cause != "triage" || sent.Text != "check the triage dependencies" {
		t.Fatalf("sent=%+v", sent)
	}
	resumed := backend.Created[len(backend.Created)-1]
	if resumed.Name != "alpha" || resumed.Dir != dir || !slices.Equal(resumed.Command[:3], []string{"claude", "--resume", "s-%$1"}) {
		t.Fatalf("resumed=%+v", resumed)
	}
}
