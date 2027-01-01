package program_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/config"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
)

// fakeFunctions records prompts and answers commands with "FAILURE".
type fakeFunctions struct {
	mu      sync.Mutex
	prompts []string
	alerts  []string
	refuse  error
}

func (f *fakeFunctions) Prompt(_ context.Context, session, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return "", f.refuse
	}
	f.prompts = append(f.prompts, session+": "+text)
	return "m" + string(rune('0'+len(f.prompts))), nil
}

func (f *fakeFunctions) Spawn(_ context.Context, on host.Name, recipe automations.Recipe, name, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, string(on)+"+"+name+"@"+recipe.Dir+": "+text)
	return "m9", nil
}

func (f *fakeFunctions) Runner(on host.Name) (command.Runner, error) {
	if on != "box" {
		return nil, errors.New("unknown host")
	}
	return checks{}, nil
}

func (f *fakeFunctions) Alert(_ context.Context, session, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alerts = append(f.alerts, session+": "+text)
	return nil
}

func (f *fakeFunctions) Sessions(context.Context, host.Name) ([]hook.Value, error) {
	return []hook.Value{hook.Table{"name": "impl"}, hook.Table{"name": "review"}}, nil
}

func (f *fakeFunctions) Agents(context.Context, host.Name) ([]hook.Value, error) {
	return []hook.Value{hook.Table{"id": "a1", "session": "impl", "state": "settled"}}, nil
}

func (f *fakeFunctions) Plugin(_ context.Context, _, _ string, params json.RawMessage) (json.RawMessage, error) {
	return params, nil
}

func (f *fakeFunctions) LastReply(_ context.Context, agent string) (string, error) {
	return "reply of " + agent, nil
}

type checks struct{}

func (checks) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte(`[{"state":"FAILURE"}]`), nil
}

var occurrence = automations.Occurrence{RunID: "u47", Automation: "fix-ci", Host: "box", Trigger: automations.BySchedule, Due: time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)}

func runtime(source string) automations.Automation {
	return automations.Automation{Name: "fix-ci", Host: "box", Source: automations.Runtime, Program: automations.Program{Source: source}}
}

func run(t *testing.T, automation automations.Automation, fns *fakeFunctions, cfg program.Config) program.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return program.Run(ctx, automation, occurrence, fns, cfg, func() bool { return false })
}

func TestAProgramPromptsWhenItsCheckFails(t *testing.T) {
	fns := &fakeFunctions{}
	result := run(t, runtime(`
		local r = muxsy.run_command(occ.host, { "gh", "pr", "checks" })
		if not r.stdout:find("FAILURE") then return muxsy.skip("checks pass") end
		muxsy.prompt("impl", "CI failed at " .. occ.due .. " " .. occ.run_id)
	`), fns, nil)
	if result.Outcome != automations.Done || len(fns.prompts) != 1 || fns.prompts[0] != "impl: CI failed at 2026-11-24T09:00:00Z u47" {
		t.Fatalf("result=%+v prompts=%v", result, fns.prompts)
	}
	if len(result.Calls) != 2 || result.Calls[0].Fn != "run_command" || *result.Calls[0].Exit != 0 || result.Calls[0].Target != "box: gh" || result.Calls[1].Send != "m1" {
		t.Fatalf("calls=%+v", result.Calls)
	}
}

func TestSkipEndsTheRunAsSkippedEvenWhenCaught(t *testing.T) {
	fns := &fakeFunctions{}
	result := run(t, runtime(`pcall(muxsy.skip, "nothing to do"); muxsy.prompt("impl", "never")`), fns, nil)
	if len(fns.prompts) != 0 {
		t.Fatalf("a skipped program delivered %+v", fns.prompts)
	}
	if result.Outcome != automations.Skipped || result.Reason != "nothing to do" {
		t.Fatalf("result=%+v", result)
	}
}

func TestARuntimeProgramReachesNothingButTheMuxsyFunctions(t *testing.T) {
	for _, name := range []string{"os", "io", "require", "load", "loadstring", "dofile", "on", "run_command", "print", "_printregs", "newproxy"} {
		result := run(t, runtime(`if `+name+` ~= nil then error("has `+name+`") end`), &fakeFunctions{}, nil)
		if result.Outcome != automations.Done {
			t.Errorf("%s: %+v", name, result)
		}
	}
	result := run(t, runtime(`muxsy.send("impl", "hi")`), &fakeFunctions{}, nil)
	if result.Outcome != automations.Failed {
		t.Fatalf("a function outside the list ran: %+v", result)
	}
}

func TestEachRuntimeRunStartsAfresh(t *testing.T) {
	program := runtime(`if seen then error("a global survived") end; seen = true`)
	for range 2 {
		if result := run(t, program, &fakeFunctions{}, nil); result.Outcome != automations.Done {
			t.Fatalf("result=%+v", result)
		}
	}
}

func TestATimedOutProgramFailsAndItsEarlierPromptStands(t *testing.T) {
	fns := &fakeFunctions{}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	result := program.Run(ctx, runtime(`muxsy.prompt("impl", "first"); while true do end`), occurrence, fns, nil, nil)
	if result.Outcome != automations.Failed || result.Reason != "timed out" || len(result.Calls) != 1 || len(fns.prompts) != 1 {
		t.Fatalf("result=%+v", result)
	}
}

func TestARefusedCallFailsTheRunAndIsRecorded(t *testing.T) {
	fns := &fakeFunctions{refuse: errors.New("session impl has no agent")}
	result := run(t, runtime(`muxsy.alert("impl", "look"); muxsy.prompt("impl", "go")`), fns, nil)
	if result.Outcome != automations.Failed || !strings.Contains(result.Reason, "session impl has no agent") {
		t.Fatalf("result=%+v", result)
	}
	if len(result.Calls) != 2 || result.Calls[0].Fn != "alert" || result.Calls[1].Error != "session impl has no agent" || len(fns.alerts) != 1 {
		t.Fatalf("calls=%+v", result.Calls)
	}
}

func TestAPausedAutomationStopsAtItsNextCall(t *testing.T) {
	fns := &fakeFunctions{}
	pausedAfterFirst := func() bool {
		fns.mu.Lock()
		defer fns.mu.Unlock()
		return len(fns.prompts) > 0
	}
	result := program.Run(context.Background(), runtime(`muxsy.prompt("impl", "one"); muxsy.prompt("impl", "two")`), occurrence, fns, nil, pausedAfterFirst)
	if result.Outcome != automations.Failed || !strings.Contains(result.Reason, "paused") || len(fns.prompts) != 1 || len(result.Calls) != 1 {
		t.Fatalf("result=%+v prompts=%v", result, fns.prompts)
	}
}

func TestReadsReturnPlainTables(t *testing.T) {
	fns := &fakeFunctions{}
	result := run(t, runtime(`
		local sessions, agents = muxsy.sessions(), muxsy.agents()
		muxsy.prompt(sessions[2].name, agents[1].state .. " / " .. muxsy.last_reply(agents[1].id))
	`), fns, nil)
	if result.Outcome != automations.Done || fns.prompts[0] != "review: settled / reply of a1" {
		t.Fatalf("result=%+v prompts=%v", result, fns.prompts)
	}
}

func TestAConfigProgramUsesInitLuaHelpers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "init.lua")
	source := `
		local function greeting(session) return "hello " .. session end
		automations = {
			["fix-ci"] = {
				host = "box", schedule = { every = "1h" },
				run = function(occ, muxsy) muxsy.prompt("impl", greeting("impl") .. " from " .. occ.automation .. " " .. occ.run_id) end,
			},
		}
	`
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	engine, err := config.Load(path, config.Deps{
		Runner:   func(host.Name) (command.Runner, error) { return checks{}, nil },
		Logger:   slog.New(slog.DiscardHandler),
		Settings: []hook.Decoder{automations.Setting},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close(time.Second)
	fns := &fakeFunctions{}
	automation := automations.Automation{Name: "fix-ci", Host: "box", Program: automations.Program{Function: true}}
	if result := run(t, automation, fns, engine); result.Outcome != automations.Done || fns.prompts[0] != "impl: hello impl from fix-ci u47" {
		t.Fatalf("result=%+v prompts=%v", result, fns.prompts)
	}
	automation.Name = "gone"
	if result := run(t, automation, fns, engine); result.Outcome != automations.Failed || !strings.Contains(result.Reason, "init.lua has no function there") {
		t.Fatalf("result=%+v", result)
	}
}

func TestCheckReportsASyntaxErrorWithItsLine(t *testing.T) {
	if err := program.Check("x", "muxsy.prompt(\"impl\", \"ok\")"); err != nil {
		t.Fatal(err)
	}
	if err := program.Check("x", "muxsy.prompt(\n  \"impl\" \"ok\")"); err == nil {
		t.Fatal("a syntax error compiled")
	}
}

func TestTheDocumentedAutomationsLoad(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	var block string
	for _, part := range strings.Split(string(raw), "```lua\n")[1:] {
		if body, _, _ := strings.Cut(part, "```"); strings.HasPrefix(body, "automations = {") {
			block = body
		}
	}
	path := filepath.Join(t.TempDir(), "init.lua")
	if err := os.WriteFile(path, []byte(block), 0o644); err != nil {
		t.Fatal(err)
	}
	engine, err := config.Load(path, config.Deps{
		Runner:   func(host.Name) (command.Runner, error) { return checks{}, nil },
		Logger:   slog.New(slog.DiscardHandler),
		Settings: []hook.Decoder{automations.Setting},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close(time.Second)
	listed, ok := automations.Setting.Get(engine)
	if !ok || len(listed) != 3 || listed[0].Name != "deps-report" || listed[1].Name != "review-dirty" || !listed[1].Program.Function || listed[2].Event.Session != "impl" {
		t.Fatalf("listed=%+v", listed)
	}
	fns := &fakeFunctions{}
	occurrence := automations.Occurrence{Automation: "review-dirty", Host: "box"}
	result := program.Run(context.Background(), listed[1], occurrence, fns, engine, nil)
	if result.Outcome != automations.Done || len(fns.prompts) != 1 || !strings.HasPrefix(fns.prompts[0], "review: Review the changes") {
		t.Fatalf("result=%+v prompts=%v", result, fns.prompts)
	}
}
