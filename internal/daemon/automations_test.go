package daemon_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/store/sqlite"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

func dueSoon(name string, target automations.Target) automations.Automation {
	return automations.Automation{
		Name: name, Host: "testhost", Source: automations.Config,
		Schedule: &automations.Schedule{At: time.Now().Add(200 * time.Millisecond)},
		Prompt:   "check the {name} dependencies", Target: target,
		Missed: automations.SkipMissed, Cap: automations.DefaultCap, Timeout: automations.DefaultTimeout,
	}
}

// savedState is what the daemon has saved of the automations and the sends.
type savedState struct {
	Automations automations.Saved
	Deliveries  delivery.Ledger
}

func readSaved(t *testing.T, db *sqlite.DB) savedState {
	t.Helper()
	ctx := context.Background()
	saved, err := db.Automations().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := db.Deliveries().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return savedState{Automations: saved, Deliveries: ledger}
}

// eventually polls the daemon's database until found holds.
func eventually(t *testing.T, db *sqlite.DB, found func(savedState) bool) savedState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if state := readSaved(t, db); found(state) {
			return state
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("never: %+v", readSaved(t, db).Automations)
	return savedState{}
}

func TestAScheduledShorthandAutomationPromptsTheSessionsAgent(t *testing.T) {
	t.Parallel()
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	other := dueSoon("elsewhere", automations.Target{Session: "beta"})
	other.Host = "otherhost"
	deps.AutomationConfig = func() []automations.Automation {
		return []automations.Automation{dueSoon("deps", automations.Target{Session: "alpha"}), other}
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$2", "SessionStart", `,"detail":"startup"`))
	state := eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["config/deps"].Runs
		return len(runs) == 1 && runs[0].Outcome == automations.Done
	})
	run := state.Automations.States["config/deps"].Runs[0]
	if len(run.Calls) != 1 || run.Calls[0].Fn != "prompt" || run.Calls[0].Send == "" {
		t.Fatalf("run=%+v", run)
	}
	sent := state.Deliveries.Sends[run.Calls[0].Send]
	if sent.Cause != "deps" || sent.Text != "check the deps dependencies" || sent.Pane != "%$1" {
		t.Fatalf("sent=%+v", sent)
	}
	if _, ran := state.Automations.States["config/elsewhere"]; ran {
		t.Fatal("another host's automation was scheduled here")
	}
	if len(state.Deliveries.Sends) != 1 {
		t.Fatalf("sends=%v", state.Deliveries.Sends)
	}
}

func TestAShorthandAutomationFailsWithoutAnAgentOrARecipe(t *testing.T) {
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	deps.AutomationConfig = func() []automations.Automation {
		return []automations.Automation{dueSoon("deps", automations.Target{Session: "alpha"})}
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	state := eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["config/deps"].Runs
		return len(runs) == 1 && runs[0].Outcome != ""
	})
	run := state.Automations.States["config/deps"].Runs[0]
	if run.Outcome != automations.Failed || run.Reason != "session alpha has no agent" || state.Automations.States["config/deps"].Failures != 1 {
		t.Fatalf("run=%+v", run)
	}
}

func TestAShorthandAutomationStartsItsSessionFromTheRecipe(t *testing.T) {
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	recipe := automations.Recipe{Dir: t.TempDir(), Kind: "claude", Tuning: agents.Tuning{Model: "sonnet", Effort: "low"}}
	deps.AutomationConfig = func() []automations.Automation {
		return []automations.Automation{
			dueSoon("deps", automations.Target{Session: "deps", Recipe: recipe}),
			dueSoon("lint", automations.Target{Session: "alpha", Recipe: recipe}),
		}
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	state := eventually(t, db, func(state savedState) bool {
		deps, lint := state.Automations.States["config/deps"].Runs, state.Automations.States["config/lint"].Runs
		return len(deps) == 1 && deps[0].Outcome != "" && len(lint) == 1 && lint[0].Outcome != ""
	})
	for _, name := range []string{"deps", "lint"} {
		run := state.Automations.States["config/"+name].Runs[0]
		if run.Outcome != automations.Done || len(run.Calls) != 1 || run.Calls[0].Send == "" {
			t.Fatalf("%s: run=%+v", name, run)
		}
		if sent := state.Deliveries.Sends[run.Calls[0].Send]; sent.Cause != name {
			t.Fatalf("%s: sent=%+v", name, sent)
		}
	}
	snapshot, _ := backend.Snapshot(context.Background())
	created := 0
	for _, spec := range backend.Created {
		if spec.Name == "deps" {
			created++
		}
	}
	joined := 0
	for _, spec := range backend.Spawned {
		if spec.Session == "$1" {
			joined++
		}
		if !slices.Contains(spec.Command, "sonnet") || !slices.Contains(spec.Command, "low") {
			t.Fatalf("the recipe's model and effort did not reach %v", spec.Command)
		}
	}
	if created != 1 || joined != 1 {
		t.Fatalf("created=%+v spawned=%+v sessions=%d", backend.Created, backend.Spawned, len(snapshot.Sessions))
	}
}

func TestAProgramReadsTheHostAndActsOnWhatItFinds(t *testing.T) {
	t.Parallel()
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	checker := dueSoon("checker", automations.Target{})
	checker.Prompt, checker.Program = "", automations.Program{Source: `
		local busy = {}
		for _, agent in ipairs(muxsy.agents()) do busy[agent.session] = agent.state end
		if busy["alpha"] ~= "settled" then return muxsy.skip("alpha is " .. tostring(busy["alpha"])) end
		muxsy.prompt("alpha", "you are free, from " .. occ.automation .. " on " .. occ.host)
		muxsy.alert("beta", "checked")
	`}
	deps.AutomationConfig = func() []automations.Automation { return []automations.Automation{checker} }
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	state := eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["config/checker"].Runs
		return len(runs) == 1 && runs[0].Outcome != ""
	})
	run := state.Automations.States["config/checker"].Runs[0]
	if run.Outcome != automations.Done || len(run.Calls) != 2 || run.Calls[0].Fn != "prompt" || run.Calls[1].Fn != "alert" {
		t.Fatalf("run=%+v", run)
	}
	if sent := state.Deliveries.Sends[run.Calls[0].Send]; sent.Text != "you are free, from checker on testhost" || sent.Cause != "checker" {
		t.Fatalf("sent=%+v", sent)
	}
	list, err := dial(t, paths).ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range list.All {
		if session.Name == "beta" && session.Alert != "checked" {
			t.Fatalf("beta=%+v", session)
		}
	}
}

func TestTheAutomationAPI(t *testing.T) {
	t.Parallel()
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	config := dueSoon("from-config", automations.Target{Session: "alpha"})
	config.Schedule = &automations.Schedule{Every: time.Hour}
	deps.AutomationConfig = func() []automations.Automation { return []automations.Automation{config} }
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	ctx := context.Background()

	spec := api.AutomationSpec{
		Name: "nudge", Schedule: &api.ScheduleSpec{Every: "2h"},
		Run: `muxsy.prompt("alpha", "nudge from " .. occ.trigger)`,
	}
	added, err := client.AutomationAdd(ctx, api.AutomationAddParams{Automation: spec})
	if err != nil || added.Address != "testhost/nudge" || added.Source != api.SourceRuntime || added.Creator.Kind != "person" || added.NextDue.IsZero() {
		t.Fatalf("added=%+v err=%v", added, err)
	}
	if _, err := client.AutomationAdd(ctx, api.AutomationAddParams{Automation: spec}); !errors.Is(err, api.ErrNameTaken) {
		t.Fatalf("a second nudge: %v", err)
	}
	spec.Name = "from-config"
	if _, err := client.AutomationAdd(ctx, api.AutomationAddParams{Automation: spec}); !errors.Is(err, api.ErrNameTaken) {
		t.Fatalf("a config name: %v", err)
	}
	spec.Name, spec.Run = "broken", "muxsy.prompt("
	var rpcErr *api.Error
	if _, err := client.AutomationAdd(ctx, api.AutomationAddParams{Automation: spec}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("a syntax error: %v", err)
	}

	list, err := client.AutomationList(ctx, api.AutomationListParams{})
	if err != nil || len(list.Automations) != 2 || list.Automations[0].Name != "from-config" || list.Automations[0].Run != "" || list.Automations[1].Run == "" {
		t.Fatalf("list=%+v err=%v", list, err)
	}

	run, err := client.AutomationRun(ctx, api.AutomationParams{Automation: "testhost/nudge"})
	if err != nil || run.Trigger != "manual" || run.Outcome != "" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	state := eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["runtime/nudge"].Runs
		return len(runs) == 1 && runs[0].Outcome == automations.Done
	})
	sent := state.Deliveries.Sends[state.Automations.States["runtime/nudge"].Runs[0].Calls[0].Send]
	if sent.Text != "nudge from manual" || sent.Cause != "nudge" {
		t.Fatalf("sent=%+v", sent)
	}
	runs, err := client.AutomationRuns(ctx, api.AutomationRunsParams{Automation: "nudge"})
	if err != nil || len(runs.Runs) != 1 || runs.Runs[0].Outcome != "done" || len(runs.Runs[0].Calls) != 1 {
		t.Fatalf("runs=%+v err=%v", runs, err)
	}

	paused, err := client.AutomationSet(ctx, api.AutomationSetParams{Automation: "nudge", Paused: true})
	if err != nil || paused.Pause != "user" {
		t.Fatalf("paused=%+v err=%v", paused, err)
	}
	skipped, err := client.AutomationRun(ctx, api.AutomationParams{Automation: "nudge"})
	if err != nil || skipped.Outcome != "skipped" || skipped.Reason != "paused: user" {
		t.Fatalf("skipped=%+v err=%v", skipped, err)
	}
	if resumed, err := client.AutomationSet(ctx, api.AutomationSetParams{Automation: "nudge"}); err != nil || resumed.Pause != "" {
		t.Fatalf("resumed=%+v err=%v", resumed, err)
	}

	if err := client.AutomationRemove(ctx, api.AutomationParams{Automation: "from-config"}); !errors.Is(err, api.ErrConfigAutomation) {
		t.Fatalf("removing a config automation: %v", err)
	}
	if err := client.AutomationRemove(ctx, api.AutomationParams{Automation: "nudge"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.AutomationRuns(ctx, api.AutomationRunsParams{Automation: "nudge"}); !errors.Is(err, api.ErrNoAutomation) {
		t.Fatalf("a removed automation: %v", err)
	}
	if _, err := client.AutomationRun(ctx, api.AutomationParams{Automation: "nudge"}); !errors.Is(err, api.ErrNoAutomation) {
		t.Fatalf("running a removed automation: %v", err)
	}
}

func TestAnEventTriggerIgnoresTheTurnItsOwnPromptStarted(t *testing.T) {
	heard := make(heardHooks, 16)
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	deps.Hooks = heard
	ping := dueSoon("ping", automations.Target{Session: "alpha"})
	ping.Schedule, ping.Event, ping.Prompt = nil, &automations.EventFilter{On: "agent.settled", Session: "alpha", Outcome: "ok"}, "again"
	deps.AutomationConfig = func() []automations.Automation { return []automations.Automation{ping} }
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`),
		claudeLine("%$1", "UserPromptSubmit", `,"turn":"h1"`), claudeLine("%$1", "Stop", `,"turn":"h1"`))
	if first := nextHeard(t, heard); first["event"] != "agent.settled" || first["cause"] != "" {
		t.Fatalf("first=%v", first)
	}
	state := eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["config/ping"].Runs
		return len(runs) == 1 && runs[0].Outcome == automations.Done
	})
	send := state.Automations.States["config/ping"].Runs[0].Calls[0].Send
	status(t, dial(t, paths), send, delivery.Submitted)
	report(t, paths, claudeLine("%$1", "Stop", `,"turn":"p1"`))
	if second := nextHeard(t, heard); second["event"] != "agent.settled" || second["cause"] != "ping" {
		t.Fatalf("second=%v", second)
	}
	time.Sleep(300 * time.Millisecond)
	if runs := readSaved(t, db).Automations.States["config/ping"].Runs; len(runs) != 1 {
		t.Fatalf("ping triggered itself: %+v", runs)
	}
}

func TestAHeldPromptHoldsBackTheNextRun(t *testing.T) {
	backend := agentBackend()
	backend.SetScreen("%$1", "────\n❯ half typed\n────\n", 12, 1)
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	ctx := context.Background()
	spec := api.AutomationSpec{Name: "nudge", Schedule: &api.ScheduleSpec{Every: "1h"}, Prompt: "status?", Target: &api.AutomationTarget{Session: "alpha"}}
	if _, err := client.AutomationAdd(ctx, api.AutomationAddParams{Automation: spec}); err != nil {
		t.Fatal(err)
	}
	if first, err := client.AutomationRun(ctx, api.AutomationParams{Automation: "nudge"}); err != nil || first.Outcome != "" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	state := eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["runtime/nudge"].Runs
		return len(runs) == 1 && runs[0].Outcome == automations.Done
	})
	status(t, client, state.Automations.States["runtime/nudge"].Runs[0].Calls[0].Send, delivery.Held)
	second, err := client.AutomationRun(ctx, api.AutomationParams{Automation: "nudge"})
	if err != nil || second.Outcome != "skipped" || second.Reason != "the previous occurrence's prompt is still waiting to be delivered" {
		t.Fatalf("second=%+v err=%v", second, err)
	}
}

func TestAProgramPassesOneAgentsReplyToAnother(t *testing.T) {
	t.Parallel()
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	relay := dueSoon("relay", automations.Target{})
	relay.Prompt, relay.Program = "", automations.Program{Source: `muxsy.prompt("beta", "alpha said: " .. muxsy.last_reply("alpha"))`}
	relay.Schedule.At = time.Now().Add(time.Second)
	deps.AutomationConfig = func() []automations.Automation { return []automations.Automation{relay} }
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$2", "SessionStart", `,"detail":"startup"`),
		claudeLine("%$1", "UserPromptSubmit", `,"turn":"h1"`), claudeLine("%$1", "Stop", `,"turn":"h1","reply":"all green"`))
	state := eventually(t, db, func(state savedState) bool {
		runs := state.Automations.States["config/relay"].Runs
		return len(runs) == 1 && runs[0].Outcome != ""
	})
	run := state.Automations.States["config/relay"].Runs[0]
	if run.Outcome != automations.Done {
		t.Fatalf("run=%+v", run)
	}
	if sent := state.Deliveries.Sends[run.Calls[0].Send]; sent.Text != "alpha said: all green" || sent.Pane != "%$2" {
		t.Fatalf("sent=%+v", sent)
	}
}

func TestAnAgentsAutomationPromptsOthersInItsEnvelope(t *testing.T) {
	t.Parallel()
	backend := agentBackend()
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	creator := automations.Creator{Kind: "agent", Agent: "a1", Host: "testhost", AgentKind: "claude", Session: "alpha"}
	toOther, toItself := dueSoon("to-other", automations.Target{Session: "beta"}), dueSoon("to-itself", automations.Target{Session: "alpha"})
	toOther.Creator, toItself.Creator = creator, creator
	deps.AutomationConfig = func() []automations.Automation { return []automations.Automation{toOther, toItself} }
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$2", "SessionStart", `,"detail":"startup"`))
	state := eventually(t, db, func(state savedState) bool {
		other, itself := state.Automations.States["config/to-other"].Runs, state.Automations.States["config/to-itself"].Runs
		return len(other) == 1 && other[0].Outcome != "" && len(itself) == 1 && itself[0].Outcome != ""
	})
	other := state.Deliveries.Sends[state.Automations.States["config/to-other"].Runs[0].Calls[0].Send]
	if !strings.HasPrefix(other.Text, "[muxsy] Message from agent a1 (claude in session \"alpha\" on testhost)") || !strings.Contains(other.Text, "check the to-other dependencies") {
		t.Fatalf("to another agent: %q", other.Text)
	}
	if itself := state.Deliveries.Sends[state.Automations.States["config/to-itself"].Runs[0].Calls[0].Send]; itself.Text != "check the to-itself dependencies" {
		t.Fatalf("to the agent that added it: %q", itself.Text)
	}
}

// A subscriber hears that this host's automations changed, to list them
// again.
func TestAChangedAutomationIsAnnouncedToSubscribers(t *testing.T) {
	deps := daemontest.Deps(t, agentBackend(), nil)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, subscription, err := client.Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	spec := api.AutomationSpec{Name: "nudge", Schedule: &api.ScheduleSpec{Every: "2h"}, Run: `muxsy.skip("quiet")`}
	if _, err := client.AutomationAdd(ctx, api.AutomationAddParams{Automation: spec}); err != nil {
		t.Fatal(err)
	}
	for {
		event, err := subscription.Next(ctx)
		if err != nil {
			t.Fatalf("no automation.changed: %v", err)
		}
		if event.Type == api.EventAutomationChanged {
			if event.Host != "testhost" || event.Relayed {
				t.Fatalf("event=%+v", event)
			}
			return
		}
	}
}
