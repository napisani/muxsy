# Clients require the daemon and reach it only through the API

The picker, the CLI commands and the MCP server read and change everything
through the daemon's API (`api`, `api/apiclient`). None of them reads tmux, runs
Lua or opens the state file. If the daemon cannot start, a client reports the
error and exits (the picker also names the daemon's log); nothing falls back to reading tmux
in-process.

One path means the picker and agents always see the same state, and a failing
daemon is impossible to miss. The cost is that a daemon that will not start
leaves you with tmux's own chooser until it is fixed, and the first open after
the daemon stops pays for starting it.

`internal/ui/boundary_test.go` holds the rule: code under `internal/ui/...`
imports only `api`, `api/apiclient`, `internal/private` and `internal/ui/...`.
A client that needs more needs a new API method.

Rejected:
- A read-only emergency mode in the picker.
- A full in-process core kept as a fallback: two implementations of everything.
