package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/automations"
)

// withAutomations gives a bare Server an engine with nothing saved.
func withAutomations(s *Server) {
	s.deps.Logger = slog.New(slog.DiscardHandler)
	s.methods = routes
	s.automations = &automationRunner{engine: automations.New(s.deps.Self, automations.Saved{}, nil, time.Now()), wake: make(chan struct{}, 1)}
}

func TestAnAutomationIsAddedOnTheHostItNamesAndListedFromAnywhere(t *testing.T) {
	here, peer, _, sent := linked(api.Current)
	withAutomations(here)
	withAutomations(peer)
	params := api.AutomationAddParams{Host: "supermicro", Automation: api.AutomationSpec{
		Name: "deps", Schedule: &api.ScheduleSpec{Daily: "09:00", Weekdays: []string{"mon"}},
		Prompt: "list outdated dependencies", Target: &api.AutomationTarget{Session: "deps", Dir: "~/code/app"},
	}}
	answer, err := call(here, api.MethodAutomationAdd, params)
	added, _ := answer.(api.Automation)
	if err != nil || added.Address != "supermicro/deps" || added.Schedule.Daily != "09:00" || added.Schedule.Weekdays[0] != "mon" {
		t.Fatalf("added=%+v err=%v", added, err)
	}
	if list := here.automations.engine.List(); len(list) != 0 {
		t.Fatalf("it was added here too: %+v", list)
	}
	answer, err = call(here, api.MethodAutomationList, api.AutomationListParams{})
	list, _ := answer.(api.AutomationList)
	if err != nil || len(list.Automations) != 1 || list.Automations[0].Address != "supermicro/deps" {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if len(list.Warnings) != 1 || !strings.HasPrefix(list.Warnings[0], "down:") {
		t.Fatalf("an unreachable host is not reported: %v", list.Warnings)
	}
	if _, err := call(here, api.MethodAutomationSet, api.AutomationSetParams{Automation: "supermicro/deps", Paused: true}); err != nil {
		t.Fatal(err)
	}
	if !peer.automations.engine.Paused("deps") {
		t.Fatalf("not paused there: %v", *sent)
	}
}

func TestAutomationSetupNotesForBothSources(t *testing.T) {
	for _, source := range []api.AutomationSource{api.SourceConfig, api.SourceRuntime} {
		a := api.Automation{Source: source, Prompt: "review", Target: &api.AutomationTarget{Session: "review"}}
		notes := strings.Join(automationNotes(a), " ")
		if !strings.Contains(notes, "no launch recipe") || strings.Contains(notes, "automation_update") || !strings.Contains(notes, "No expected result") {
			t.Fatalf("%s: %s", source, notes)
		}
	}
	if notes := strings.Join(automationNotes(api.Automation{Run: "function"}), " "); strings.Contains(notes, "report") || strings.Contains(notes, "No expected") {
		t.Fatal(notes)
	}
}

func TestAutomationWorkBoundaries(t *testing.T) {
	run := wireRun(automations.Run{Calls: []automations.Call{{Send: "other/m1"}}})
	if w := run.Calls[0].Work; w == nil || w.Phase != "remote" {
		t.Fatalf("peer handoff: %+v", w)
	}
	var rpc *api.Error
	if !errors.As(automationError(automations.ErrSave), &rpc) || rpc.Code != api.CodeInternal {
		t.Fatalf("storage failure: %v", rpc)
	}
}

func TestPartialEditsKeepTextAttribution(t *testing.T) {
	here, _, _, _ := linked(api.Current)
	withAutomations(here)
	engine := here.automations.engine
	person := automations.Creator{Kind: "person"}
	agent := automations.Creator{Kind: "agent", Agent: "a3", Host: here.deps.Self, AgentKind: "pi"}
	job, err := engine.Add(automations.Automation{Name: "review", Host: here.deps.Self, Creator: person, Prompt: "original",
		Schedule: &automations.Schedule{Every: time.Hour}, Target: automations.Target{Session: "review"},
		Missed: automations.SkipMissed, Cap: automations.DefaultCap, Timeout: automations.DefaultTimeout,
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	edit := func(changes automations.Changes, author automations.Creator) string {
		t.Helper()
		job, err = engine.Update(job.Name, job.Revision, changes, author)
		if err != nil {
			t.Fatal(err)
		}
		return here.fromCreator(running{automation: job.Automation}, "", "a6", job.Prompt)
	}
	action, expect := "agent instruction", "person result"
	edit(automations.Changes{Prompt: &action}, agent)
	got := edit(automations.Changes{Expect: &expect, Prompt: &action}, person)
	if !strings.HasPrefix(got, "[muxsy] Message from agent a3") || !strings.Contains(got, "Expected result: person result") {
		t.Fatal(got)
	}
	expect = "agent result"
	edit(automations.Changes{Expect: &expect}, agent)
	action = "person instruction"
	got = edit(automations.Changes{Prompt: &action}, person)
	if !strings.HasPrefix(got, action+"\n\n[muxsy] Message from agent a3") || !strings.Contains(got, "Expected result: agent result") {
		t.Fatal(got)
	}
}

func TestOlderPeerCannotSilentlyIgnoreWorkOptions(t *testing.T) {
	here, _, _, sent := linked(api.Protocol{Major: 6, Minor: 1})
	withAutomations(here)
	for method, params := range map[string]any{
		api.MethodAutomationAdd:    api.AutomationAddParams{Host: "supermicro", Automation: api.AutomationSpec{Name: "test", Expect: "a receipt"}},
		api.MethodAutomationUpdate: api.AutomationUpdateParams{Automation: "supermicro/test"},
		api.MethodAutomationRuns:   api.AutomationRunsParams{Automation: "supermicro/test", View: "work"},
	} {
		var rpcErr *api.Error
		if _, err := call(here, method, params); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported {
			t.Errorf("%s: %v", method, err)
		}
	}
	if len(*sent) != 0 {
		t.Fatalf("forwarded %v", *sent)
	}
}

func TestAPeerTooOldForAutomationsRefusesThem(t *testing.T) {
	here, _, _, sent := linked(api.Protocol{Major: 3, Minor: 4})
	withAutomations(here)
	for method, params := range map[string]any{
		api.MethodAutomationAdd:    api.AutomationAddParams{Host: "supermicro", Automation: api.AutomationSpec{Name: "x"}},
		api.MethodAutomationRemove: api.AutomationParams{Automation: "supermicro/x"},
		api.MethodAutomationSet:    api.AutomationSetParams{Automation: "supermicro/x"},
		api.MethodAutomationRun:    api.AutomationParams{Automation: "supermicro/x"},
		api.MethodAutomationRuns:   api.AutomationRunsParams{Automation: "supermicro/x"},
	} {
		var rpcErr *api.Error
		if _, err := call(here, method, params); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported {
			t.Errorf("%s: err=%v", method, err)
		}
	}
	answer, err := call(here, api.MethodAutomationList, api.AutomationListParams{})
	if list, _ := answer.(api.AutomationList); err != nil || len(list.Warnings) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if len(*sent) != 0 {
		t.Fatalf("a refused call was sent: %v", *sent)
	}
}

func TestAnAutomationAnotherHostsAgentAddsNamesItAsTheCreator(t *testing.T) {
	_, peer, _, sent := linked(api.Current)
	withAutomations(peer)
	params := api.AutomationAddParams{
		Automation: api.AutomationSpec{Name: "nudge", Schedule: &api.ScheduleSpec{Every: "1h"}, Run: `muxsy.skip("nothing")`},
		From:       &api.Sender{ID: "mbp/a3", Kind: "claude", Host: "mbp", Session: "impl"},
	}
	var added api.Automation
	if err := (inProcess{server: peer, sent: sent}).Call(context.Background(), api.MethodAutomationAdd, params, &added); err != nil {
		t.Fatal(err)
	}
	if added.Creator != (api.AutomationCreator{Kind: "agent", Agent: "mbp/a3", Host: "mbp", AgentKind: "claude", Session: "impl"}) {
		t.Fatalf("creator=%+v", added.Creator)
	}
	network := context.WithValue(context.Background(), connectionKey{}, 1)
	paired := context.WithValue(context.WithValue(network, pairingKindKey{}, api.PairPeer), pairingKey{}, "mbp-pairing")
	params.Automation.Name = "paired"
	raw, _ := json.Marshal(params)
	answer, err := routes[api.MethodAutomationAdd].call(peer, paired, raw)
	if viaPairing, _ := answer.(api.Automation); err != nil || viaPairing.Creator.Pairing != "mbp-pairing" {
		t.Fatalf("over a pairing: %+v %v", viaPairing, err)
	}
	params.Automation.Name, params.From = "spoofed", &api.Sender{ID: "a1", Kind: "claude", Host: "supermicro"}
	raw, _ = json.Marshal(params)
	var rpcErr *api.Error
	if _, err := routes[api.MethodAutomationAdd].call(peer, paired, raw); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("a peer spoke for this host's own agent: %v", err)
	}
	answer, err = call(peer, api.MethodAutomationAdd, api.AutomationAddParams{Automation: api.AutomationSpec{
		Name: "by-hand", Schedule: &api.ScheduleSpec{Every: "1h"}, Run: `muxsy.skip("nothing")`,
	}, From: &api.Sender{ID: "a9", Host: "supermicro"}})
	if byHand, _ := answer.(api.Automation); err != nil || byHand.Creator.Kind != "person" {
		t.Fatalf("a caller that is no peer named an agent: %+v %v", byHand, err)
	}
}

func TestAnAuditEntryNamesTheAutomationAndWhatAnAddDefines(t *testing.T) {
	for raw, want := range map[string][2]string{
		`{"automation":"supermicro/nudge"}`:                                {"supermicro/nudge", ""},
		`{"automation":{"name":"nudge","prompt":"status?"}}`:               {"nudge", "status?"},
		`{"automation":{"name":"fix","run":"muxsy.prompt(\"a\", \"b\")"}}`: {"fix", `run: muxsy.prompt("a", "b")`},
	} {
		var fields auditFields
		if err := json.Unmarshal([]byte(raw), &fields); err != nil {
			t.Fatal(err)
		}
		if target, detail := fields.automationTarget(); target != want[0] || detail != want[1] {
			t.Errorf("%s: target=%q detail=%q", raw, target, detail)
		}
	}
}
