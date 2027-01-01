// Package program runs an automation's Lua program: a function in init.lua,
// run beside init.lua's own code, or source added at runtime, run in a state
// of its own. Either reaches the daemon only through the muxsy functions in
// functions.go.
package program

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/luavm"
)

// Functions are what the muxsy functions do, which the daemon provides.
type Functions interface {
	// Prompt sends text to the agent of a session: "impl", or "mac/impl" on
	// another host. It returns the send's id.
	Prompt(ctx context.Context, session, text string) (string, error)
	// Spawn starts an agent from recipe in a new session named name, with
	// text as its first prompt, and returns that prompt's send id.
	Spawn(ctx context.Context, on host.Name, recipe automations.Recipe, name, text string) (string, error)
	// Runner runs commands on a host.
	Runner(on host.Name) (command.Runner, error)
	// Alert rings a session's bell in the picker with text; empty clears it.
	Alert(ctx context.Context, session, text string) error
	// Sessions and Agents are what a host has, as plain tables.
	Sessions(ctx context.Context, on host.Name) ([]hook.Value, error)
	Agents(ctx context.Context, on host.Name) ([]hook.Value, error)
	// LastReply is the latest answer of an agent, "a3" or "mac/a3".
	LastReply(ctx context.Context, agent string) (string, error)
	Plugin(ctx context.Context, id, operation string, params json.RawMessage) (json.RawMessage, error)
}

// Config calls the functions init.lua defines.
type Config interface {
	CallFunction(ctx context.Context, path []string, args func(*lua.LState) []lua.LValue) error
}

// Result is how a program's run ended and what it called.
type Result struct {
	Outcome automations.Outcome
	Reason  string
	Calls   []automations.Call
}

// Run runs the automation's program for occurrence within ctx. Calls already
// made stand when the program fails afterwards. paused is asked before each
// call, so a pause stops the run at its next one.
func Run(ctx context.Context, automation automations.Automation, occurrence automations.Occurrence, fns Functions, config Config, paused func() bool) Result {
	r := &run{ctx: ctx, fns: fns, paused: paused}
	var err error
	switch {
	case automation.Program.Source != "":
		err = r.source(automation.Name, automation.Program.Source, occurrence)
	case automation.Program.Function && config != nil:
		err = config.CallFunction(ctx, []string{"automations", automation.Name, "run"}, func(l *lua.LState) []lua.LValue {
			return []lua.LValue{occurrenceTable(l, occurrence), r.muxsy(l)}
		})
	default:
		err = errors.New("the automation has no program")
	}
	switch {
	case r.skipped:
		return Result{Outcome: automations.Skipped, Reason: r.reason, Calls: r.calls}
	case err == nil:
		return Result{Outcome: automations.Done, Calls: r.calls}
	case errors.Is(err, luavm.ErrTimedOut) || ctx.Err() != nil:
		return Result{Outcome: automations.Failed, Reason: "timed out", Calls: r.calls}
	}
	return Result{Outcome: automations.Failed, Reason: err.Error(), Calls: r.calls}
}

// Check reports whether source compiles as a program's body.
func Check(name, source string) error {
	l := luavm.Open()
	defer l.Close()
	_, err := l.Load(strings.NewReader(wrap(source)), chunkName(name))
	if err != nil {
		return luavm.Error(context.Background(), err)
	}
	return nil
}

// wrap makes a program's body the function(occ, muxsy) it is, keeping its
// line numbers.
func wrap(source string) string {
	return "return function(occ, muxsy) " + source + "\nend"
}

func chunkName(name string) string { return "automation " + name }

// source runs Lua text in a fresh state holding only Lua's safe libraries,
// the muxsy functions and the occurrence, so it cannot reach init.lua or a
// previous run.
func (r *run) source(name, source string, occurrence automations.Occurrence) error {
	l := luavm.Open()
	defer l.Close()
	chunk, err := l.Load(strings.NewReader(wrap(source)), chunkName(name))
	if err != nil {
		return luavm.Error(r.ctx, err)
	}
	made, err := luavm.Call(r.ctx, l, chunk, 1)
	if err != nil {
		return err
	}
	fn, ok := made[0].(*lua.LFunction)
	if !ok {
		return errors.New("the program did not compile to a function")
	}
	muxsy := r.muxsy(l)
	l.SetGlobal("muxsy", muxsy)
	_, err = luavm.Call(r.ctx, l, fn, 0, occurrenceTable(l, occurrence), muxsy)
	return err
}

// occurrenceTable is what a program receives as occ.
func occurrenceTable(l *lua.LState, occurrence automations.Occurrence) *lua.LTable {
	table := hook.Table{
		"automation": occurrence.Automation,
		"run_id":     occurrence.RunID,
		"host":       string(occurrence.Host),
		"trigger":    string(occurrence.Trigger),
		"due":        occurrence.Due.Format(time.RFC3339),
		"late":       occurrence.Late,
	}
	if ev := occurrence.Event; ev != nil {
		table["event"] = hook.Table{
			"name": ev.Name, "host": string(ev.Host), "agent": ev.Agent, "kind": ev.Kind,
			"session": ev.Session, "pane": ev.Pane, "outcome": ev.Outcome, "cause": ev.Cause,
		}
	}
	return luavm.Table(l, table)
}
