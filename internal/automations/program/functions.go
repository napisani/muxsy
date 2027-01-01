package program

import (
	"context"
	"fmt"
	"strings"

	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/luavm"
)

// run is one run of a program: what it called and whether it skipped.
type run struct {
	ctx     context.Context
	fns     Functions
	paused  func() bool
	calls   []automations.Call
	skipped bool
	reason  string
}

// function is one muxsy function: its name in Lua, what it does, and its
// signature and description for the generated definitions. The list below is
// everything a program can reach.
type function struct {
	name      string
	call      func(r *run, l *lua.LState) int
	signature string
	doc       string
}

var allowed = []function{
	{"prompt", (*run).prompt, "fun(session: string, text: string): string",
		`sends text to a session's agent, "impl" or "host/impl"; returns the send's id`},
	{"spawn", (*run).spawn, "fun(recipe: {host?: string, dir: string, kind?: string, model?: string, effort?: string, worktree?: string, profile?: string}, name: string, text: string): string",
		"starts an agent in a new session with text as its first prompt; returns that send's id"},
	{"run_command", (*run).runCommand, "fun(host: string, argv: string[], options?: {timeout?: number}): {code: integer, stdout: string, stderr: string}?, string?, string?",
		"runs argv on this host, as run_command does in hooks"},
	{"alert", (*run).alert, "fun(session: string, text?: string)", "rings a session's bell in the picker; no text clears it"},
	{"skip", (*run).skip, "fun(reason?: string)", "ends the run as skipped"},
	{"sessions", (*run).sessions, "fun(host?: string): {host: string, name: string, category: string, alert: string}[]", "a host's sessions, or every host's"},
	{"agents", (*run).agents, "fun(host?: string): {id: string, host: string, kind: string, session: string, pane: string, state: string, outcome: string}[]",
		"a host's agents, or every host's"},
	{"plugin", (*run).plugin, "fun(id: string, operation: string, params?: table): any", "calls a plugin operation on this host"},
	{"last_reply", (*run).lastReply, "fun(agent: string): string", "an agent's latest answer, empty before it has one"},
}

// Names are the muxsy functions a program can call.
func Names() []string {
	names := make([]string, len(allowed))
	for index, entry := range allowed {
		names[index] = entry.name
	}
	return names
}

// LuaTypes are the LuaLS classes of a program's occ and muxsy.
func LuaTypes() []string {
	functions := []string{"---@class (exact) muxsy.automations.Functions"}
	for _, entry := range allowed {
		functions = append(functions, fmt.Sprintf("---@field %s %s # %s", entry.name, entry.signature, entry.doc))
	}
	return []string{occurrenceClass, strings.Join(functions, "\n") + "\n"}
}

const occurrenceClass = `---@class (exact) muxsy.automations.Occurrence
---@field automation string
---@field run_id string # the host run, not a work item key
---@field host string
---@field trigger "schedule"|"event"|"manual"
---@field due string # RFC 3339
---@field late boolean # due while the host was down
---@field event? {name: string, host: string, agent: string, kind: string, session: string, pane: string, outcome: string, cause: string}
`

// muxsy is the table of muxsy functions in l. Each stops the run first when
// it is out of time or its automation was paused.
func (r *run) muxsy(l *lua.LState) *lua.LTable {
	table := l.NewTable()
	for _, entry := range allowed {
		table.RawSetString(entry.name, l.NewFunction(func(l *lua.LState) int {
			switch {
			case r.skipped:
				l.RaiseError("muxsy.%s: the run was skipped", entry.name)
			case r.ctx.Err() != nil:
				l.RaiseError("muxsy.%s: the run is out of time", entry.name)
			case r.paused != nil && r.paused():
				l.RaiseError("muxsy.%s: the automation was paused", entry.name)
			}
			return entry.call(r, l)
		}))
	}
	return table
}

// fail records call with err's text and raises it, ending the run.
func (r *run) fail(l *lua.LState, call automations.Call, err error) int {
	call.Error = err.Error()
	r.calls = append(r.calls, call)
	l.RaiseError("muxsy.%s: %s", call.Fn, err)
	return 0
}

// prompt is muxsy.prompt(session, text), returning the send's id.
func (r *run) prompt(l *lua.LState) int {
	session, text := l.CheckString(1), l.CheckString(2)
	call := automations.Call{Fn: "prompt", Target: session}
	send, err := r.fns.Prompt(r.ctx, session, text)
	if err != nil {
		return r.fail(l, call, err)
	}
	call.Send = send
	r.calls = append(r.calls, call)
	l.Push(lua.LString(send))
	return 1
}

// spawn is muxsy.spawn(recipe, name, text), with recipe a table of host,
// dir, kind, model, effort, worktree and profile; it returns the first
// prompt's send id.
func (r *run) spawn(l *lua.LState) int {
	fields, name, text := l.CheckTable(1), l.CheckString(2), l.CheckString(3)
	field := func(key string) string {
		value, ok := fields.RawGetString(key).(lua.LString)
		if !ok && fields.RawGetString(key) != lua.LNil {
			l.RaiseError("muxsy.spawn: recipe.%s must be a string", key)
		}
		return string(value)
	}
	recipe := automations.Recipe{
		Dir: field("dir"), Kind: field("kind"), Worktree: field("worktree"), Profile: field("profile"),
		Tuning: agents.Tuning{Model: field("model"), Effort: agents.Effort(field("effort"))},
	}
	on := host.Name(field("host"))
	call := automations.Call{Fn: "spawn", Target: name}
	if on != "" {
		call.Target = string(on) + "/" + name
	}
	send, err := r.fns.Spawn(r.ctx, on, recipe, name, text)
	if err != nil {
		return r.fail(l, call, err)
	}
	call.Send = send
	r.calls = append(r.calls, call)
	l.Push(lua.LString(send))
	return 1
}

// runCommand is muxsy.run_command(host, argv, options), as run_command is
// in hooks; a command that ran is recorded with its exit code.
func (r *run) runCommand(l *lua.LState) int {
	call := automations.Call{Fn: "run_command", Target: l.CheckString(1)}
	if argv, ok := l.Get(2).(*lua.LTable); ok {
		if word, ok := argv.RawGetInt(1).(lua.LString); ok {
			call.Target += ": " + string(word)
		}
	}
	returned := luavm.RunCommand(r.ctx, l, "muxsy.run_command", r.fns.Runner)
	if result, ok := l.Get(-returned).(*lua.LTable); ok && returned == 1 {
		if code, ok := result.RawGetString("code").(lua.LNumber); ok {
			exit := int(code)
			call.Exit = &exit
		}
	} else if message, ok := l.Get(-returned + 1).(lua.LString); ok {
		call.Error = string(message)
	}
	r.calls = append(r.calls, call)
	return returned
}

// alert is muxsy.alert(session, text); empty text clears the alert.
func (r *run) alert(l *lua.LState) int {
	session, text := l.CheckString(1), l.OptString(2, "")
	call := automations.Call{Fn: "alert", Target: session}
	if err := r.fns.Alert(r.ctx, session, text); err != nil {
		return r.fail(l, call, err)
	}
	r.calls = append(r.calls, call)
	return 0
}

// skip is muxsy.skip(reason): the run ends as skipped, even when the
// program catches the error that stops it.
func (r *run) skip(l *lua.LState) int {
	r.skipped, r.reason = true, l.OptString(1, "skipped by the program")
	r.calls = append(r.calls, automations.Call{Fn: "skip"})
	l.RaiseError("muxsy.skip: %s", r.reason)
	return 0
}

// sessions is muxsy.sessions(host), a list of the host's sessions.
func (r *run) sessions(l *lua.LState) int {
	return r.list(l, r.fns.Sessions)
}

// agents is muxsy.agents(host), a list of the host's agents.
func (r *run) agents(l *lua.LState) int {
	return r.list(l, r.fns.Agents)
}

func (r *run) list(l *lua.LState, read func(context.Context, host.Name) ([]hook.Value, error)) int {
	listed, err := read(r.ctx, host.Name(l.OptString(1, "")))
	if err != nil {
		l.RaiseError("%s", err)
	}
	l.Push(luavm.ToLua(l, listed))
	return 1
}

// lastReply is muxsy.last_reply(agent), "" before the agent has answered.
func (r *run) plugin(l *lua.LState) int {
	id, name := l.CheckString(1), l.CheckString(2)
	call := automations.Call{Fn: "plugin", Target: id + "." + name}
	params, err := luavm.EncodeJSON(l, l.OptTable(3, l.NewTable()))
	if err != nil {
		return r.fail(l, call, err)
	}
	answer, err := r.fns.Plugin(r.ctx, id, name, params)
	if err != nil {
		return r.fail(l, call, err)
	}
	value, err := luavm.DecodeJSON(l, answer)
	if err != nil {
		return r.fail(l, call, err)
	}
	r.calls = append(r.calls, call)
	l.Push(value)
	return 1
}

func (r *run) lastReply(l *lua.LState) int {
	reply, err := r.fns.LastReply(r.ctx, l.CheckString(1))
	if err != nil {
		l.RaiseError("muxsy.last_reply: %s", err)
	}
	l.Push(lua.LString(reply))
	return 1
}
