# Automations run in the owning host's daemon, as short Lua programs

An automation is a trigger, either a schedule or an event of an agent on its
host, and a program. It runs only on the daemon of the host it names. init.lua
is shared by every host, so `host` is required there.

The program is a Lua function that reaches muxsy only through the `muxsy.*`
allow-list in `internal/automations/program/functions.go`. A target and a prompt
are shorthand for a program that only prompts. A program in init.lua runs beside
init.lua's helpers. One added at runtime runs alone, in a fresh sandboxed state
each time.

A run lasts at most its timeout (60 s by default) and never waits for an agent.
A next step is another automation's event trigger. Calls a run made stand when
it fails later.

Triggers hear only their own host's events, but a program acts anywhere by
address (`muxsy.prompt("mac/review", …)`), so events are never relayed between
hosts.

Rejected:
- Timers in init.lua: no durable schedule or history, lost on every reload.
- OS timers calling the CLI: a file per OS per automation, and a second
  always-on process for events.
- A durable workflow engine with journals and replay, as in t3code.
- A gate script plus a fixed action: logic could not choose the agent or the
  prompt.
- Commands as programs: not sandboxed, and muxsy sees only their CLI calls.

See `docs/architecture/automations.md`.
