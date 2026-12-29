# init.lua: hooks and settings

init.lua does two things. **Hooks** are functions registered with
`on(event, fn, options)` that run when an event happens, and may answer it.
**Settings** are globals the file assigns. Both are read every time the file
loads; the file runs top to bottom once per load.

## Hooks

```lua
on("session.removing", function(ev)
  local result = run_command(ev.host, { "git", "-C", ev.paths[1], "status", "--porcelain" })
  if not result or result.code ~= 0 then
    return false, "could not check for uncommitted changes"
  end
  if result.stdout ~= "" then
    return false, "uncommitted changes"
  end
end, { timeout = 20, on_error = "cancel" })
```

### Events

An `...ing` event runs before its moment: a hook returning `false` vetoes it,
with an optional second value as the reason, and later hooks do not run. An
`...ed` event reports that the moment happened; what its hooks return is
ignored. `nil`, `true` or nothing lets the moment go on.

| Event | When | What a hook's answer does |
|---|---|---|
| `session.listing` | each rebuild of the session list, once per session | `false` hides the session (it stays in `muxsy session list --all`) |
| `session.creating` | before a session is made | `false` cancels; the reason is the failure |
| `session.created` | once it exists | ignored |
| `session.removing` | before a session is killed | `false` cancels the removal |
| `session.removed` | after it died | ignored |
| `spawn.creating` | before muxsy starts an agent | `false` cancels the spawn |
| `spawn.created` | once the agent's pane runs | ignored |
| `worktree.creating` | before muxsy makes a worktree | `false` cancels; a path string instead supplies a worktree the hook made itself, which muxsy never sets up or removes |
| `worktree.created` | checked out and files copied, before setup | ignored |
| `worktree.removing` | before muxsy tears a worktree down | `false` keeps it, untouched |
| `worktree.removed` | once it is gone | ignored |
| `agent.settled` | an agent on this host finished a turn | ignored |
| `agent.asked` | an agent on this host waits on an approval, a question or a dialog on its screen; once per wait | ignored |
| `agent.exited` | an agent's process or pane on this host is gone | ignored |

### The `ev` table

Every hook gets one table, `ev`, with `event`, the event's name, and:

- **session events** (`session.*`): `host` (`"local"` or a name from
  `hosts`), `session.id`, `session.name`, and `paths`, each pane's working
  directory, read before the hooks run. A session not yet made has an empty
  `session.id` and no `paths`. `session.listing` adds `session.category`,
  `session.alert` and `session.project`, and has no `paths`.
- **spawn events**: `kind` (a registered agent kind), `session` (the new
  session's name, or the one the agent joins), `dir`, and once it exists
  `agent` (its id) and `pane`.
- **worktree events**: `repo`, `repo_root`, `name`, `path`, `line` (the
  branch), `base` and `profile`.
- **agent events**: `host`, `agent`, `kind`, `session`, `pane`, `outcome`
  (`ok`, `aborted` or `errored`, `agent.settled` only), `cause`, the
  automation whose prompt started the turn, else empty, and `state`: for
  `agent.asked`, `awaiting_approval`, `awaiting_input` or `blocked` (a dialog
  no hook reported, read from a screen that stood still). A command a hook
  runs with `run_command` may not answer the agent with `muxsy agent input`:
  only a person does. Each fires once per
  moment: two turns ending between two looks fire one `agent.settled`, and a
  restarted daemon does not report what happened while it was down.

### Options

`on(event, fn, options)`:

| Option | Values | Default |
|---|---|---|
| `mode` | `"blocking"` runs before the moment goes on, in registration order; `"async"` runs in the background, `...ed` events only | `"blocking"` for `...ing` events, `"async"` for `...ed` |
| `timeout` | seconds before the hook is cut off | `30`; `0.25` for `session.listing` |
| `on_error` | `...ing` events only: `"proceed"` warns and goes on, `"cancel"` vetoes | `"proceed"` |

An unknown event, `async` on an `...ing` event or `on_error` on an `...ed`
event stops the load. A hook that errors or times out is a warning in the
picker's footer, or a veto under `on_error = "cancel"`. Async hooks report to
the daemon's log only. `session.listing` hooks share 500 ms across the whole
list each rebuild; a session they fail on, or run out of time for, is listed.

### `run_command(host, argv, options)`

The only way a hook touches the machine. It runs `argv`, a list of words and
never a shell string, on `host` (`"local"` or a name from `hosts`, over ssh),
so pass `ev.host` to act where a session lives. `options.timeout` is seconds,
default 10.

- A command that ran, whatever its exit status: a table with `code`,
  `stdout`, and `stderr` when it exited non-zero.
- A command that did not run: `nil, message, kind`, where `kind` is
  `"timeout"`, `"unreachable"` or `"error"`.

Check both: `on_error` covers Lua errors, not a command's failure. It is
available inside hooks only, not while the file loads. `argv` is logged, so
keep secrets out of it. `print(...)` writes to the daemon's log.

## Settings

Assign each as a global. All are optional; each is checked when the file
loads, and a bad one stops the load.

| Setting | Shape | Meaning |
|---|---|---|
| `categories` | `{ "Active", "Review", "Parked" }` | the picker's tabs, in order; the first is the default for a session with none |
| `poll_interval` | seconds, 1 to 3600 | how often the daemon looks for what tmux's hooks miss, such as a pane's directory; 5 |
| `hosts` | name → `"user@host"`, or `{ ssh = "user@host", muxsy = "/path/to/muxsy", attach = "ssh" or "mosh" }` | the other machines; each daemon links to every other one and skips its own entry |
| `listen` | `"IP:port"` | the daemon's network address for other hosts; `127.0.0.1:0` (loopback, any free port) by default; other hosts reach it through an ssh tunnel. Read only when the daemon starts, so a change needs a daemon restart |
| `agents` | kind → `{ command = {...}, model = "...", effort = "..." }` | how each agent kind starts; every field optional |
| `default_agent` | a kind | the agent a client starts when it names none; else the first installed alphabetically; `agent_kinds` lists the target host's choices |
| `repos` | `{ roots = { "~/code" }, dirs = { "~/notes" } }` | repos the create form and `muxsy repo list` offer: `roots` holds main checkouts with a `.muxsy.lua` one or two levels down; `dirs` are repos with or without one |
| `prepare_layout` | a layout table, or a function of `ev` | the default windows and panes of a worktree's session; see `layout.md` |
| `automations` | name → entry | see `automations.md` |

### `hosts`

Every host lists the same machines; a daemon skips the entry that is itself.
Each other host must accept the user's ssh key without a prompt (ssh runs in
batch mode) and have muxsy installed; `muxsy` names it when it is not on that
login shell's `PATH`. `attach = "mosh"` opens windows onto that host over mosh
(needs `mosh` here and `mosh-server` there).

### `agents`

```lua
agents = {
  claude = { model = "opus", effort = "high" },
  pi     = { model = "anthropic/claude-opus-5-5", effort = "high" },
  codex  = { command = { "codex", "--search" } },
}
default_agent = "pi"
```

- `command` replaces the program's own (`claude`, `codex`, `pi`), as a list of
  words. muxsy adds its own arguments after it: the model and effort flags,
  and for Claude and Codex its MCP server for that run. A model listing runs
  this command with the listing's arguments after it, so keep it the program
  and its flags, not a wrapper that would misread them.
- `model` is what the agent's own model flag takes: `opus` or a full name for
  Claude, a model slug for Codex (`codex -m`), `provider/id` for Pi.
  `muxsy agent models KIND` lists what the agent offers.
- `effort` is the agent's own word: Claude `low`, `medium`, `high`, `xhigh`, `max`; Pi `off`,
  `minimal`, `low`, `medium`, `high`, `xhigh`, `max`; Codex each model's own,
  which `muxsy agent models codex` lists. The default effort applies only to a
  model that takes it, and a spawn naming an effort the model does not take
  is refused.
- A spawn's `--model`/`--effort` override these; without either, the agent's
  own config decides.
