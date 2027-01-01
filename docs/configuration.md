# Muxsy configuration and lifecycle hooks

Use this reference to configure a host, set preferences for a client, or
define a repo's worktree rules. It describes the settings and hook events
exposed by this revision. For another release, compare against
`muxsy config types` from the build that the daemon actually runs.

- [Find and validate your config](#find-and-validate-your-config)
- [All host settings](#all-host-settings)
- [Configure clients with `ui_config`](#configure-clients-with-ui_config)
- [Lifecycle hooks](#lifecycle-hooks)
- [Configure automations](#configure-automations)
- [Configure a repo](#configure-a-repo)
- [Lay out worktree sessions](#lay-out-worktree-sessions)
- [Generated schema and field types](#generated-schema-and-field-types)

## Find and validate your config

| Location or variable | What it controls |
| --- | --- |
| `MUXSY_CONFIG` | Host Lua file override. Otherwise use `$XDG_CONFIG_HOME/muxsy/init.lua` or `~/.config/muxsy/init.lua`. |
| `.muxsy.lua` | Repo worktree settings. Put it at the root of the main checkout, and review and trust its exact contents before use. |
| `MUXSY_RUNTIME_DIR` | Daemon socket, log and locks. Default: `~/Library/Caches/muxsy` on macOS or `~/.cache/muxsy` elsewhere. Clients and daemon must use the same path. |
| `MUXSY_STATE_DIR` | Directory containing `muxsy.db`. Default: `~/Library/Application Support/muxsy` on macOS or `~/.local/state/muxsy` elsewhere. |
| `MUXSY_LOG` | Debug log path. The daemon also writes its own `daemon.log` in the runtime directory. |
| `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `PI_CODING_AGENT_DIR` | Agent config directory overrides read from the daemon's environment when it discovers agent integration and skills. |

The daemon supplies `muxsy_host`, the lowercase short hostname, before
evaluating the shared host file. No file means defaults. An invalid file at
startup prevents startup; an invalid live edit leaves the last good config
in use. The daemon watches both the file and its symlink target, waits for
75 ms of quiet after a save and also checks every five seconds. Use `muxsy doctor`
to check load errors and see which changes need a restart. Restart a
supervised daemon through its service manager. For an on-demand daemon, run
`muxsy daemon stop` and reconnect.

### For people and coding agents

Declare portable settings in `init.lua`. Muxsy keeps assignments and history
in its database. Neither the daemon nor any client writes Lua.

| Task | CLI | MCP |
| --- | --- | --- |
| Find the file to edit, following symlinks | `muxsy config path` | `config_show` → `source` |
| Inspect the last good evaluation and defaults | `muxsy config show` | `config_show` |
| Look up valid Lua declarations | `muxsy config types` | `config_types` |
| Check the file on disk | `muxsy config validate` | `config_validate` |
| Apply now and check for errors | `muxsy config reload` | `config_reload` |
| Check startup-only settings and host health | `muxsy doctor` | `doctor` |

The summary lists declared settings, selected values and names, not source,
commands or prompts. Compare `capabilities` with `running_capabilities`.
The CLI can resolve the path and validate before a daemon starts, even if a
mistake prevents startup. With a daemon running, its path and host apply.
Validation does not install an edit or suspend automatic reload.

Read the resolved source with your editor. Merge into existing tables rather than
replacing other hosts, apps, or hooks. Do not overwrite a repo's trust or
restart a production daemon as a side effect of drafting config.

```sh
muxsy doctor
muxsy config types > muxsy-types.lua
```

Keep the generated LuaLS definitions beside `init.lua` if you want editor
completion. Set `"runtime.version": "Lua 5.1"` in `.luarc.json`. The
daemon's decoder, not the editor, decides whether a file is valid. After a
change, check `muxsy doctor` again. For a repo, inspect
`muxsy repo status DIR` and let the user review `muxsy repo trust DIR`.

## All host settings

Each setting is an optional global in `init.lua`. Unknown keys and wrong
types in typed settings fail validation. `ui_config` is the exception for
app-defined field names: its JSON shape is checked, but its keys belong to
the client.

| Setting | Shape and default | When it takes effect |
| --- | --- | --- |
| `capabilities` | Per-host policy. See [Host capabilities](#host-capabilities). | Restart |
| `web` | `{ default_web_ui = true, apps = { ops = "/path/to/dist" } }`. Neither the built-in UI nor custom mounts are enabled by default. | Restart |
| `dev_feedback` | Boolean, default `false`. Accept [private feedback](user-guide.md#developer-feedback) from the CLI, MCP and paired browsers. Adds `send_feedback` and optional `telemetry.intent` when MCP tools are available. | Lua reload; reopen the page to update the button. Connected MCP adapters refresh automatically. |
| `ui_config` | Client ID → JSON-compatible Lua object. Unset IDs return an empty object. | Lua reload; clients fetch on open or reconnect |
| `multiplexer` | One backend per daemon. See [Multiplexer](#multiplexer). | Restart |
| `categories` | Ordered names, defaulting to Active, PR and Parked. Empty assignments use the first. Unknown assignments appear under Uncategorized until moved or declared again. | Lua reload |
| `hosts` | Host name → SSH destination string or `{ ssh, muxsy?, attach?, listen? }`. No peers by default. | Peer list reloads; changing this host's listener needs a restart |
| `poll_interval` | Seconds, 1–3600. Default: 5. Covers changes the multiplexer does not report. | Lua reload |
| `listen` | `"IP:port"`; default `"127.0.0.1:0"`. This host's `hosts` entry can override it. Has no effect unless browser or inbound federation is enabled. | Restart |
| `agents` | Agent kind → `{ command?, model?, effort? }`. Defaults to the agent program and its own settings. | Next launch |
| `default_agent` | A registered [agent kind](user-guide.md#agent-state). When unset, Muxsy chooses the first installed kind alphabetically. | Next launch |
| `restore` | `{ programs = { [name] = true or "command" } }`. No programs started by default; tmux layouts can still be collected. | Next restore |
| `repos` | `{ roots = { ... }, dirs = { ... } }`. No configured repos by default. `roots` finds eligible main checkouts with a `.muxsy.lua` one or two levels down; `dirs` lists explicit repos. | Lua reload |
| `automations` | Name → automation entry, no file-defined jobs by default. See [Configure automations](#configure-automations). | Lua reload when runtime enabled |
| `prepare_layout` | Layout table or function of `ev`. Built-in layout used if neither file supplies one. See [Lay out worktree sessions](#lay-out-worktree-sessions). | Next worktree session create or open |

### Multiplexer

Muxsy watches one backend per host. The supported backends are tmux (the
default), Rex on macOS, Zellij and WezTerm. To select another, name it in
`init.lua` and restart the daemon:

```lua
multiplexer = "rex" -- or "zellij" or "wezterm"
```

Use [Rex setup in the user guide](user-guide.md#rex) for picker bindings and
the differences in restore and remote attachment, and
[Zellij and WezTerm](user-guide.md#zellij-and-wezterm) for what those two
leave out.

### Workstation settings

```lua
categories = { "Active", "Review", "Parked" }
poll_interval = 5
repos = {
  roots = { "~/code" },
  dirs = { "~/projects/notes" },
}
agents = {
  claude = { model = "sonnet" },
  pi = { command = { "pi" } },
}
default_agent = "pi"
restore = { programs = { pi = true, nvim = "nvim ." } }
```

In `agents`, use the program's model and effort names. Query the available
values with `muxsy agent models KIND`; a launch's explicit model and effort
override the defaults. A `command` is an argument list, not a shell command.
Muxsy adds its agent arguments to the list. A restore entry of `true` resumes
a supported conversation; a string is typed into a pane for a matching
program name. A failed agent resume leaves a shell. Rex handles its own
restore and does not use this allowlist; Zellij and WezTerm hosts save no
layouts to restore.

### Host capabilities

The daemon sets `muxsy_host` to its lowercase hostname
without the domain before evaluating `init.lua`. Use it to select policy
when several hosts use the same file:

```lua
capabilities = {
  automations = muxsy_host == "buildbox",
  restore_snapshots = muxsy_host ~= "buildbox",
}
```

These two capabilities default to enabled where supported. Turning off
`automations` stops scheduled, event-driven, and manual runs without deleting
definitions or history. Re-enabling skips occurrences due during suspension.
Occurrences due during ordinary downtime before suspension still follow each
job's `missed` setting. A Send already
queued remains queued under the usual delivery rules. Turning off
`restore_snapshots` stops collecting and restoring layouts without deleting
the snapshots. Rex still handles its own restore, and Zellij and WezTerm
hosts take no snapshots whatever this says. Capability changes take
effect on daemon restart; `muxsy doctor` reports when a restart is pending.

| Capability | Default | What it controls |
|---|---|---|
| `automations` | `true` | Local configured and runtime jobs. A disabled local runner can still list and manage enabled peers' jobs. |
| `restore_snapshots` | `true` on tmux | Saving layouts and Muxsy's explicit restore. |
| `federation.dial` | `true` | Dial configured `hosts`. No listed peers means no connections. |
| `federation.accept` | `false` | Allow peer daemons to pair and connect. |
| `web` | `false` | Accept browser pairings and serve the UIs configured by the separate `web` setting. |
| `agents.track` | `true` | Track agents without requiring launch or interaction. |
| `agents.send`, `agents.answer`, `agents.launch` | Same as `track` | Queue messages, answer through Muxsy, and spawn, fork or restore agents. Enabling an action requires tracking. A launch with a first prompt requires sending too. |
| `mcp.multiplexer_tools` | `"control"` | `"off"` offers no tools; `"read-only"` lets agents inspect configuration, diagnostics, pairings, sessions, replies, queues, audit entries, repos, worktrees and jobs; `"control"` offers the full tool set subject to host policy. |
| `mcp.install_mcp` | `true` unless tools are off | Register the adapter for supported agents at launch. `false` leaves manual registration alone. |
| `vcs.worktrees` | `true` | Manage worktree checkouts. When off, removing a session leaves its checkout and tracking record intact. |
| `vcs.review_metadata` | `true` | Fetch code review metadata. Turning it off keeps checkout facts, diffs and deliberate PR checkout; cached metadata is not deleted. |

Connected MCP adapters refresh their tool lists after a daemon restart and
notify clients that subscribe to tool-list changes. The daemon enforces the
current policy on every call, even before the client sees the update.

The daemon opens a TCP listener only if `web` or `federation.accept` is true.
`listen` chooses its address. The picker and CLI use the private Unix socket,
and outbound federation does not need an incoming listener. Upgrade hosts
together; old network pairings need to be replaced once.

This shared file makes the laptop an outbound-only client and the build box a
headless automation host reachable by SSH peers. An unlisted machine runs
without federation or a browser.

```lua
hosts = {
  laptop = "dev@laptop",
  buildbox = "dev@buildbox",
}

local profiles = {
  laptop = {
    automations = false,
    federation = { dial = true, accept = false },
    mcp = { multiplexer_tools = "read-only", install_mcp = false },
  },
  buildbox = {
    automations = true,
    federation = { dial = false, accept = true },
    vcs = { review_metadata = false },
  },
}

capabilities = profiles[muxsy_host] or {
  automations = false,
  federation = { dial = false, accept = false },
  web = false,
}
```

### Network, peer, and browser settings

Each host that receives peer connections must set
`capabilities.federation.accept = true`. Outbound federation uses
`hosts` and does not require the local listener. In a host entry, `ssh`
takes one login destination or an ordered list of SSH destinations for the
same machine. `muxsy` overrides the remote binary path,
`attach` selects `"ssh"` (default) or `"mosh"` for a terminal handoff,
and `listen` overrides the top-level address on that host. Peer and
browser credentials are not interchangeable.

```lua
hosts = {
  laptop = { ssh = { "dev@laptop.local", "dev@laptop.example.ts.net" } },
}
```

Each destination can be an OpenSSH alias. Configure host keys and login
credentials in OpenSSH as usual; a list does not change which networks
this machine can reach. A link tries the configured order at first, remembers
the last working destination in the running daemon, and doesn't move a healthy
link. Terminal attach uses the selected destination. `muxsy doctor` shows it
and reports failures from destinations tried before it.

To enable the bundled browser UI on the local machine without opening it
to the network:

```lua
capabilities = { web = true }
listen = "127.0.0.1:7323"
web = { default_web_ui = true }
```

After a restart, open the link from `muxsy web`. To mount a custom build
instead, use `web = { apps = { ops = "~/ui/ops/dist" } }` and pair with
`muxsy web ops`. Each build directory needs `index.html`; the app owns
its asset and router prefix under `/ui/<name>/`. Mount only builds you
trust: the path does not isolate credentials. Browser access without a
build is distinct from mounting the bundled app. Browser connections automatically use
[Noise](api.md#direct-network-transport-40). Use a trusted network:
the page itself still loads over HTTP.

## Configure plugins

The serving host watches `web.plugin_source` ([setup](web-plugins.md)).
Only point it at trusted code: a backend can run commands as the daemon user.
**Settings → Web plugins** shows configuration problems and the schema a
Lua backend declares with `plugin.configure`, including public values,
descriptions and defaults. The copyable Lua entry mirrors those configured
values, leaving defaults implicit. Check the backend validation result after
editing; a missing required field is a prompt, not a usable value. It never edits your file or resolves credentials.

Give each plugin its own settings by manifest id:

```lua
plugins = {
  ["acme.deploys"] = {
    settings = { team = "ops" },
    secrets = { token = "$DEPLOY_TOKEN" },
    tools = false,
  },
}
```

Settings can reach paired browsers. Only give secrets by reference:
`$NAME` reads the daemon environment and `!command` reads a local command's
output. The backend resolves them on demand and caches them for five minutes.
`tools` defaults to true. False withdraws the plugin's MCP tools and
instructions, not its operations, listeners or schedules. Reload init.lua
after editing this table. Use `muxsy plugins disable acme.deploys` to stop both
halves. See the [backend guide](../internal/agentdocs/plugins.md#the-lua-backend).

## Configure clients with `ui_config`

`ui_config` is a map from client IDs to opaque JSON objects. The daemon
validates the wire shape and size, not the names or meanings of an app's
fields. An unset ID returns `{}`. Each client validates its own fields and
owns its defaults; the daemon does not merge this block with remembered
state from `ui.get` and `ui.set`.

```lua
ui_config = {
  web = { sort = "branch", inbox_view = "text" },
  picker = { sort = "review", preview = true, preview_text = "agent", theme = "kanagawa-dragon" },
  ["my-tui"] = {
    theme = "catppuccin-mocha",
    keymaps = { quit = "q" },
    hidden_categories = empty_array(),
  },
}
```

The built-in UIs read these on open or reconnect. For options written in
Lua, Lua wins over remembered choices at that point. Changing a preference
in the UI still works during the current connection. In the web UI, `view` and
`inbox_view` set how a session you haven't opened in that browser starts.

| Client | Supported Lua fields |
|---|---|
| `web` | `sort`: `recency`, `branch`, or `review`; `category`: tab name; `view` and `inbox_view`: `text` or `terminal`. |
| `picker` | `sort`: `recency`, `branch`, or `review`; `category`: tab name; `preview`: boolean; `preview_text`: `agent` or `terminal`; `theme`: `kanagawa-dragon` (default) or `catppuccin-mocha`; `diff_command`: an array with the executable and its arguments; `diff_comparisons`: true for viewers that honor both supplied endpoints. |

Custom clients request their block with `ui.config`, passing
`{"ui":"my-tui"}`. Go clients can call `client.UIConfig(ctx, "my-tui")`.
Read it from the daemon the client is connected to, not from a session's
owning peer. Use a distinct ID of 1–64 lowercase letters, digits, dots,
underscores, or hyphens, starting with a letter or digit. Document the
accepted fields. The keymap in this example is a custom-client field.
The built-in picker theme colors its interface and Markdown preview; it
does not recolor captured terminal output or change the terminal background.

For example, set `ui_config.picker.diff_command` to
`{ "nvim", "-c", "DiffviewOpen" }` to open Diffview with capital `C` in
the terminal Inbox or Sessions command mode. Diffview's default view separates
staged and unstaged changes. For one combined view against HEAD, including
untracked files, use a viewer or adapter that supports that comparison.
Use a program on `PATH` or an absolute executable path. Muxsy passes the
arguments as written, without a shell, and runs the command with the
selected local pane's checkout as its working directory. The command gets
`MUXSY_DIFF_ROOT` and `MUXSY_DIFF_BASE` (`HEAD`). If the daemon can
identify the selected pane's live agent, it also provides
`MUXSY_DIFF_AGENT_KIND` and `MUXSY_DIFF_CONVERSATION`; otherwise those
values are empty. This setting is not a daemon, browser, or MCP launcher.

Set `ui_config.picker.diff_comparisons = true` only if the command accepts
the comparison contract. Capital `C` then opens a menu. Protocol 3.29
resolves the selected range on the local daemon. `MUXSY_DIFF_COMPARISON`
is `worktree`, `published`, or `everything`. `MUXSY_DIFF_BASE` is the resolved
base object, not a branch name. For `published`, use that object and
`MUXSY_DIFF_AFTER` as the two fixed endpoints, excluding all checkout-only
files. For the other two modes, `MUXSY_DIFF_AFTER` is empty: compare the
base to live files including non-ignored untracked files. Reject unsupported
or incomplete inputs. The handoff is a one-time resolution; reopen after a
branch switch, commit or push. Muxsy sets `GIT_NO_LAZY_FETCH=1` and
`GIT_NO_REPLACE_OBJECTS=1` for comparison-aware viewers. Preserve these
settings in Git subprocesses and report missing objects rather than
fetching or substituting another version.

Each block is a JSON object up to 64 KiB. Lua strings, finite numbers,
booleans, named tables, and dense lists pass through. An empty table is
an object; use `empty_array()` for an empty JSON list. A Lua `nil` leaves a
field out. Unsupported values such as functions make the block invalid.
The client ID is a namespace, not access control. **Keep secrets out of
`ui_config`.** Paired browser and local clients can read any block.

For example, the block above gives the custom client
`{"theme":"catppuccin-mocha","keymaps":{"quit":"q"},"hidden_categories":[]}`.
A typed client can map those values onto its own preferences; nothing in
this block changes host capabilities. Browser clients using the shared
module can fetch it with `rpc.uiConfig("my-tui")` in `prepare`.

## Lifecycle hooks

Register a hook with `on(event, fn, options)` in `init.lua`. Hooks and
automation triggers are separate: hooks can veto a lifecycle action, while
an automation runs a job on one of the supported schedules or agent events.

### Events and payloads

Blocking hooks for vetoable events run in registration order. A hook can
return `false` and an optional reason; later hooks for that event do not run.
Notification events ignore return values.

| Event | When | A veto |
|---|---|---|
| `session.listing` | each time the list is rebuilt, once per session | hides the session; it stays in `muxsy session list --all` |
| `session.creating` | before a session is made | cancels the creation; the reason is its failure text |
| `session.created` | once it exists | — |
| `session.removing` | before a session is killed | cancels the removal; the reason is its failure text |
| `session.removed` | after it died | — |
| `spawn.creating` | before `muxsy agent spawn` starts an agent | cancels the spawn |
| `spawn.created` | once the agent's pane runs | — |
| `worktree.creating` | before muxsy makes a worktree | cancels it; a hook may instead return a path, a worktree it made itself, which muxsy then never sets up or removes |
| `worktree.created` | once the worktree is checked out and its files copied, before setup | — |
| `worktree.removing` | before muxsy tears a worktree down and discards it | keeps the worktree, untouched |
| `worktree.removed` | once it is gone | — |
| `agent.settled` | an agent on this host finished a turn; a fresh agent coming up ready is not one | — |
| `agent.asked` | an agent on this host waits on an approval, a question or a dialog on its screen (`blocked`) | — |
| `agent.exited` | an agent's process or pane on this host is gone | — |

Every hook gets one table, `ev`, with `event` (the event's name). Session
events add `host` (`"local"` or a configured host), `session.id` and
`session.name`. Listing adds `session.category`, `session.alert`, and
`session.project`. The lifecycle events add `paths`, the working directory of
each pane, read before any hook runs; a session that does not exist yet has an
empty `session.id` and no `paths`. A hook warning during creation goes to the log. For a session started
from a branch or PR, the picker also shows warnings before switching. Spawn
events add `kind`, `session` (the new session's name, or the one the agent
joins), `dir`, and once it exists `agent` and `pane`. Worktree events add
`repo`, `repo_root`, `name`, `path`, `line`, `base` and `profile`. Agent
events add `host`, `agent` (its id), `kind`, `session` (the session its pane is
in), `pane`, `outcome` (`ok`, `aborted` or `errored`, for `agent.settled` only),
`cause`, the automation whose prompt started the turn, or empty, and `state`
(for `agent.asked`, `awaiting_approval`, `awaiting_input` or `blocked`). Each
fires once per moment, after it happened; two
turns ending between two looks at the agents fire one `agent.settled`, and a
restarted daemon does not report what agents did while it was down.

### Hook options

| Option | Values | Default |
|---|---|---|
| `mode` | `"blocking"` runs before the moment goes on, in registration order; `"async"` runs in the background, for notification events only | `"blocking"` for vetoable events; `"async"` for notification events |
| `timeout` | seconds before the hook is cut off | `30`; `0.25` for `session.listing` |
| `on_error` | for vetoable events: `"proceed"` warns and goes on; `"cancel"` vetoes the moment | `"proceed"` |

An unknown event, an async hook on a vetoable event, or `on_error` on a
notification stops `init.lua` loading and reports the line. `nil`, `true`,
or no value from a hook lets the moment go on. A hook that errors or times out is reported as a
warning in the footer (`kill` prints it to stderr), and so are hooks that could
not run because no Lua VM would load; with `on_error = "cancel"` either vetoes
the moment. `session.listing` runs over every session at each rebuild, so its
hooks share 500 ms across the whole pass; a session they fail on, or run out of
time for, is listed, and the failure is logged. An async hook cannot report in
time, so its failures go to the log only; async hooks still running when the
daemon stops are given fifteen seconds to finish. Control characters are
stripped from every hook message before it is shown, so another host's output
cannot send escape sequences to your terminal.

### Hook examples

Require ticket IDs on new sessions, and hide temporary sessions without
hiding them from `muxsy session list --all`:

```lua
on("session.creating", function(ev)
  if not ev.session.name:match("^%u+%-%d+") then
    return false, "name the session after a ticket, like ENG-42-fix-login"
  end
end)

on("session.listing", function(ev)
  return not ev.session.name:match("^scratch%-")
end)
```

Keep a session when a pane's Git checkout has changes or cannot be checked.
Apply this only to sessions named `work-...`, whose panes you expect to be
in Git checkouts:

```lua
on("session.removing", function(ev)
  if not ev.session.name:match("^work%-") then return end
  if #ev.paths == 0 then return false, "no pane directory to check" end
  for _, dir in ipairs(ev.paths) do
    local result = run_command("local", { "git", "-C", dir, "status", "--porcelain" })
    if not result or result.code ~= 0 then
      return false, "could not check " .. dir
    end
    if result.stdout ~= "" then return false, "uncommitted changes in " .. dir end
  end
end, { timeout = 20, on_error = "cancel" })
```

Observe a request for help without answering it on the person's behalf:

```lua
on("agent.asked", function(ev)
  print(ev.agent .. " in " .. ev.session .. " needs attention: " .. ev.state)
end, { mode = "async" })
```

### Lua helpers and sandbox

`run_command("local", argv, options)` runs a command on the host whose
hook is executing. When a lifecycle request is forwarded to another host,
that host runs the hook and `"local"` means that host. `argv` is a list of
words, never a shell string. `options.timeout` is in seconds (default 10).
It returns a table with `code` and `stdout` for any command that ran, whatever
its exit status, and `stderr` when it exited non-zero (a successful command's
stderr is not kept), and `nil, message, kind` for one that did not, where
`kind` is `"timeout"`, `"unreachable"` or `"error"`. The command line is written
to the log when `MUXSY_LOG` is set, so keep secrets out of `argv`. It is
not available while `init.lua` loads, only inside hooks.

**What Lua can reach.** The base, `string`, `table` and `math` libraries.
`os`, `io`, `require`, `dofile`, `load` and friends are removed, so a config
touches the machine only through its `run_command` runner. The
engine is [gopher-lua](https://github.com/yuin/gopher-lua) (Lua 5.1); a run
past its timeout is stopped, but a huge `string.rep` is not interruptible, so
treat `init.lua` as your own code. `print` writes to the log. A repo's
`.muxsy.lua` runs only once you trust it, in a state of its own without `on`,
`run_command` or `print`.

## Configure automations

An automation runs on a schedule, or when one of its host's agents finishes a
turn, asks something or exits. It either prompts an agent (the shorthand) or
runs a short Lua program. init.lua's `automations` maps a name to an entry:

```lua
automations = {
  -- shorthand: a prompt for a session's agent, started from the recipe when gone
  ["deps-report"] = {
    host = "supermicro",
    schedule = { daily = "09:00", weekdays = { "mon", "tue", "wed", "thu", "fri" } },
    target = { session = "deps", dir = "~/code/app", kind = "claude", model = "sonnet" },
    prompt = "List outdated dependencies. Do not change any file.",
  },
  -- a program that checks a local checkout before prompting
  ["review-dirty"] = {
    host = "supermicro",
    schedule = { every = "30m" },
    run = function(occ, muxsy)
      local r = muxsy.run_command(occ.host, { "git", "-C", "/home/dev/code/app", "status", "--porcelain" })
      if not r or r.code ~= 0 then error("could not check worktree") end
      if r.stdout == "" then return muxsy.skip("no changes to review") end
      muxsy.prompt("review", "Review the changes in /home/dev/code/app. Do not edit files.")
    end,
  },
  -- an event trigger that acts on another host
  ["review-impl"] = {
    host = "supermicro",
    event = { on = "agent.settled", session = "impl", outcome = "ok" },
    run = function(occ, muxsy) muxsy.prompt("mac/review", "impl finished; review its changes") end,
  },
}
```

### Entry keys

A name is lowercase letters, digits, `.`, `_` and `-`, starting with a letter
or digit. Names are one namespace per host.

| Key | Values |
|---|---|
| `host` | required: the host that runs it, never `"local"` (every host shares the file). A daemon runs the automations naming it: a key of `hosts`, or its own name, the hostname lowercased without its domain (`"host"` in `muxsy daemon ensure --json`). One naming no host loads without error and runs nowhere |
| `schedule` | exactly one of `every = "30m"` (a duration, at least `1m`), `daily = "09:00"` with optional `weekdays = { "mon", ... }`, or `at = "2026-12-01 15:00"` (once). In the host's time zone |
| `event` | `on` = `agent.settled`, `agent.asked` or `agent.exited`, narrowed by `session`, `kind` and, for `agent.settled` only, `outcome` (`ok`, `aborted`, `errored`). Only this host's own agents |
| `run` | a program: `function(occ, muxsy) ... end` |
| `prompt` | instead of `run`: the text to send, with `target` |
| `expect` | optional result description (up to 1024 bytes). Local agent prompts include it and ask for a report. It grants no permissions. Upgrade all hosts reading the file before using it. |
| `target` | for `prompt`: exactly one of `session` (the same session every run) or `new` (a new session per run, named from a template), plus the recipe that starts its agent: `dir`, `kind`, `model`, `effort`, `worktree` (a line template; the agent then works in that worktree), `profile`. `continue_conversation = true`, with `session` only, keeps one agent across runs (below) |
| `missed` | `"skip"` (default) or `"once"`: what an occurrence due while the host was down does |
| `cap` | runs allowed within an hour before it pauses; default 20 |
| `timeout` | how long one run may take, `1s` to `10m`; default `60s` |
| `close_after` | how long a session a run created stays open once its agent has finished successfully and stayed idle, such as `"10m"` or `"24h"`; without it, sessions stay open. Not with `target.session` (below) |

An entry has exactly one of `schedule` and `event`, and exactly one of `run`
and `prompt`. Breaking any rule stops init.lua's load, like any other setting.

**Templates.** `{date}` (`2026-12-01`), `{time}` (`1504`), `{name}` (the
automation's) and, for event triggers, `{session}` and `{agent}` fill
`prompt`, `target.new` and `target.worktree`. An unknown placeholder stays as
written.

**The shorthand's target.** With `target.session`, a session on this host
without an agent gets one started from the recipe, and a missing session is
made, but only when `target.dir` is set. Without `dir`, a run whose session
has no agent fails. `kind` defaults to the host's default agent.

**Continuing one conversation.** By default a session target prompts
whichever agent runs in the session, and starts a fresh one from the recipe
when none does. With `continue_conversation = true` the automation keeps the
agent its first run reached (its identity, such as `g3`): each later run
prompts that agent's live run, or resumes its conversation in the target
session when it has stopped, even if another agent runs there. Until the
first run's agent has reported its conversation, a run prompts the session
as usual. The target session must be on the automation's host;
`continue_conversation` with `new` is refused at load, since a new session
per run starts a new conversation each time.

```lua
-- One entry of automations:
automations = {
  triage = {
    host = "supermicro",
    schedule = { daily = "09:00" },
    prompt = "Triage yesterday's alerts; you have your notes from before.",
    target = { session = "triage", dir = "~/code/ops", kind = "pi", continue_conversation = true },
  },
}
```

**Closing finished sessions.** With `close_after`, muxsy closes a session a
run created on this host, by `target.new` or `muxsy.spawn`, once its agent's
latest turn ended well and it has been idle that long. A new turn starts the
wait again. Any other ending keeps the session open: an error, a question, an
exit, or a turn you stopped. So does pinning the agent, a terminal attached to
the session, another agent in it, `remove-blocked`, or a `session.removing`
hook that refuses. A browser showing the session is not attached to it. An
agent you resumed stays open too. muxsy looks once a minute, and only on tmux
and Rex, which say who is attached. Closing a worktree's last session removes
the worktree unless it has changes.

A turn that ends well is not proof that the job was done: an agent that says
"I could not log in" ended its turn well. Ask it, in the prompt, to keep its
session open when it could not finish or needs you:

```sh
muxsy session set "$(tmux display-message -pt "$TMUX_PANE" '#S')" remove-blocked "could not log in"
```

**Continuing after an error.** An event automation can prompt an agent whose
turn failed. It runs once per failure, since a turn its own prompt started
never triggers it. It prompts at once, so it helps with a dropped connection
more than with a long rate limit.

```lua
local continue = { ["auto-review"] = true }

automations = {
  ["continue-errored"] = {
    host = "supermicro",
    event = { on = "agent.settled", outcome = "errored" },
    run = function(occ, muxsy)
      if not continue[occ.event.cause] then return muxsy.skip("not opted in") end
      muxsy.prompt(occ.event.session, "That turn failed. Check what you already did, then continue.")
    end,
  },
}
```

### Programs

`occ` describes the occurrence: `run_id` (the ID in run history), `automation`, `host`, `trigger` (`schedule`,
`event` or `manual`), `due` (RFC 3339), `late` (due while the host was down)
and, for events, `event` with `name`, `host`, `agent`, `kind`, `session`,
`pane`, `outcome` and `cause`.

`muxsy` is everything a program can reach:

| Function | Does |
|---|---|
| `muxsy.prompt(session, text)` | sends text to a session's agent, `"impl"` on this host or `"host/impl"` on another; returns the send's id |
| `muxsy.spawn(recipe, name, text)` | starts an agent in a new session `name` with text as its first prompt; `recipe` is `{ host?, dir, kind?, model?, effort?, worktree?, profile? }`; returns the send's id |
| `muxsy.run_command(host, argv, options)` | as `run_command` in hooks, this host only; returns `{code, stdout, stderr}` or `nil, message, kind` |
| `muxsy.alert(session, text)` | rings a session's bell in the picker; no text clears it |
| `muxsy.skip(reason)` | ends the run as skipped |
| `muxsy.sessions(host)` | a host's sessions, or every host's with no argument: `{host, name, category, alert}` |
| `muxsy.agents(host)` | a host's agents, or every host's: `{id, host, kind, session, pane, state, outcome}` |
| `muxsy.plugin(id, operation, params)` | calls a local plugin operation with a table and returns its answer |
| `muxsy.last_reply(agent)` | an agent's latest answer, `""` before it has one |

A program in init.lua can call init.lua's own local functions, but it runs in
one of a pool of Lua states, so a global it sets may be gone next run. Keep
lasting state in a file (through `run_command`) or a session.

### How runs behave

- A run lasts at most its timeout and never waits for an agent's answer. For
  a next step, write another automation with an event trigger on that agent.
- An occurrence is skipped while the prompt the previous run sent is still
  waiting to be typed.
- A turn the automation's own prompt started never triggers it again.
- What a run already did stands when it fails later. Three failed runs in a
  row pause it (`failing`), and so do `cap` runs within an hour (`cap`).
  `muxsy automation resume HOST/NAME` restarts it.
- A run the daemon's stop cut off is `interrupted` and never run again.

### Checking

- `muxsy automation list`: every host's automations, with state and next and
  last runs. One missing from it names a host no daemon answers to.
- `muxsy automation run HOST/NAME`: run one now (`trigger = "manual"`). This
  bypasses scheduling only, not pause, cap, overlapping-run, or pending-prompt
  guards. A program can still call `muxsy.skip`.
- `muxsy automation runs HOST/NAME`: its latest runs and every call each made.

### Runtime automations

People, scripts and agents can also add automations without init.lua, through
`muxsy automation add` or MCP's `automation_add`. These live in the daemon's
state, not in a file, and `muxsy automation remove` deletes them. An init.lua
automation can only be paused at runtime; change or remove it by editing
init.lua. A name init.lua takes later pauses the runtime automation of that
name as `shadowed`, so pick a name `muxsy automation list` does not show.

## Configure a repo

`.muxsy.lua` sits at the root of the repo's main checkout and returns one
table, which says how muxsy makes, sets up, lays out, merges and removes the
repo's worktrees. Commit it to share it, or keep it local (ignored). A repo
without one takes every default.

```lua
---@type muxsy.repoconfig.File
return {
  name = "app",
  worktree = {
    base = "master",
    dir = "{repo}__worktrees/{name}",
    on_remove_line = "delete_merged",
  },
  files = { copy = { ".editor-local" }, symlink = { "node_modules" } },
  setup = { commands = { "pnpm install", "scripts/db create" } },
  teardown = { commands = { "scripts/db drop" } },
  merge = { strategy = "squash", into = "base", commands = { "make check" }, remove_after = true },
  profiles = {
    review = { setup = false, files = false, teardown = false, category = "Reviews", env = { REVIEW = "1" } },
  },
  prepare_layout = { panes = { { agent = true } } },
}
```

### What the file can do

It runs in a Lua state of its own with the base, `string`, `table` and `math`
libraries only: no `on`, no `run_command`, no `print`, no files. It computes
its table and nothing else. Everything but `prepare_layout` is data, and an
unknown key or a wrong type makes the whole file invalid (`muxsy repo status`
says why).

### Trust

muxsy reads the file only once the user has trusted its exact content. Any
change, yours included, makes it untrusted again, and `muxsy worktree create`
then refuses the repo. After editing, show the user the change and ask them
to run `muxsy repo trust DIR`, which shows the file, or the diff since they
last trusted it, and records its hash once they agree. Pass `--yes` only when
the user says to. `muxsy repo status DIR` shows `absent`, `untrusted`,
`invalid` (with the problem) or `trusted`, and what it sets.

### Keys

Every key is optional.

| Key | Meaning | Default |
|---|---|---|
| `name` | the repo's name in listings and the create form | the main checkout's directory name |
| `worktree.base` | what a new line starts from: `"current"` (the main checkout's line), `"auto"` (the repo's default line) or a revision such as `"master"` | `"current"` |
| `worktree.dir` | where a worktree goes: `{repo}` is the main checkout's path, `{repo_name}` its directory name, `{name}` the worktree's (its line, `/` as `-`) | `"{repo}__worktrees/{name}"` |
| `worktree.on_remove_line` | what removing a worktree does to its line: `"keep"`, `"delete_merged"` or `"delete"` | `"keep"` |
| `files.copy`, `files.symlink` | paths, relative to the repo, copied or linked from the main checkout into each new worktree: ignored files a fresh checkout lacks, such as `.env` or `node_modules`. A path may not leave the repo | none |
| `setup.commands` | shell commands run in order in the new worktree's setup pane | none |
| `teardown.commands` | shell commands run before a worktree is discarded | none |
| `merge.strategy` | `"merge"`, `"rebase"` (onto the target, then fast-forward) or `"squash"` | `"merge"` |
| `merge.into` | `"base"`, the line the worktree started from, or a line name | `"base"` |
| `merge.commands` | checks run in the worktree before merging; one failing stops the merge | none |
| `merge.remove_after` | remove the worktree and its merged line after a merge | `true` |
| `profiles` | name → profile, chosen with `--profile NAME` or in the create form | none |
| `prepare_layout` | the worktree session's windows and panes, a table or a function; overrides init.lua's. See [Lay out worktree sessions](#lay-out-worktree-sessions) | init.lua's |

#### Profiles

A profile varies one worktree, such as a review checkout that skips setup:

| Key | Meaning | Default |
|---|---|---|
| `setup` | run `setup.commands` | `true` |
| `files` | copy and link `files` | `true` |
| `teardown` | run `teardown.commands` | `true` |
| `category` | the picker category the worktree's session is filed under | none |
| `env` | variables added to setup, teardown and every pane | none |

### How setup and teardown run

Both run in the user's own shell, in the worktree, with these set, plus the
profile's `env`:

| Variable | Value |
|---|---|
| `MUXSY_WORKTREE` | the worktree's path |
| `MUXSY_WORKTREE_NAME` | its name |
| `MUXSY_REPO` | the repo's name |
| `MUXSY_REPO_ROOT` | the main checkout's path |
| `MUXSY_LINE` | the worktree's line (branch) |
| `MUXSY_BASE` | the line it started from |

Setup runs in the setup pane, where the user watches it, with no time limit.
An agent pane waits for setup to finish, and the agent's first prompt waits
for the agent. A failed setup leaves the worktree `setup_failed` and the
agent's pane a shell; `muxsy worktree setup NAME [--files]` runs it again in
the user's terminal. A failing teardown keeps the worktree, with the reason.

Nothing from the repository runs while a worktree is made, its git hooks
included: only these commands, and only once the file is trusted. A pull
request from a fork runs no setup and copies no files until the user has read
it and runs `muxsy worktree setup --files NAME`.

### Writing good commands

- Each command is one shell line; make it idempotent, because a failed setup
  is run again from the start.
- Use the variables above rather than hardcoded paths, so the file works for
  every worktree and on every host.
- A command that needs a secret fetches it as it runs (a secrets CLI); never
  write the secret into the file.
- Keep slow, optional work out of `setup`, or put it behind a profile that
  turns setup off.

## Lay out worktree sessions

`prepare_layout` answers how the session of a new or reopened worktree is laid
out. init.lua's sets the default for every repo; a repo's `.muxsy.lua`
overrides it. Without either, the session is one pane for the agent, where
setup runs first.

It is a layout table, or a function of `ev` returning one. A function that
returns `nil` passes: a repo's falls back to init.lua's answer, and init.lua's
to the built-in layout.

```lua
-- init.lua: an editor with setup beside the agent
prepare_layout = function(ev)
  return { panes = {
    { command = "nvim", focus = true, setup = true },
    { agent = true, split = "horizontal", size = 40 },
  } }
end
```

```lua
-- .muxsy.lua: init.lua's layout, plus a window for the dev server
return {
  prepare_layout = function(ev)
    local layout = ev.default or { panes = { { agent = true } } }
    if ev.profile == "review" then return layout end
    local windows = layout.windows or { { name = "work", panes = layout.panes } }
    table.insert(windows, { name = "server", panes = { { command = "pnpm dev" } } })
    return { windows = windows }
  end,
}
```

### `ev`

| Field | Holds |
|---|---|
| `host` | the host the worktree is on |
| `repo` | `{ name, root }`, root being the main checkout's path |
| `worktree` | `{ name, path, line?, base? }` |
| `profile` | the profile's name, or nil |
| `agent` | `{ kind, prompt }` when an agent was asked for (`prompt` is whether it has a first prompt), else nil |
| `reason` | `"create"` for a new worktree, `"open"` for reopening one |
| `default` | in `.muxsy.lua` only: init.lua's answer for this `ev`, or nil |

### The layout table

Exactly one of `panes` (one window) or `windows = { { name = "...", panes =
{...} }, ... }`. A window holds 1 to 8 panes.

Each pane is one of three things:

- `command = "..."`: runs in the user's interactive login shell, as if typed,
  so their aliases and functions work; the shell stays when the command ends.
- `agent = true`: the requested agent. `agent = "claude"` (a kind) starts that
  agent when none was requested.
- neither: a login shell.

| Pane key | Meaning |
|---|---|
| `split` | `"horizontal"` (side by side) or `"vertical"` (stacked). Required on every pane after a window's first, and not allowed on the first |
| `target` | which earlier pane of the window to split, counted from 1; default the pane just before |
| `size` | percent of the split pane this one takes, 1 to 99 |
| `focus` | select this pane; at most one pane in the layout has `focus` or `zoom` |
| `zoom` | select and zoom this pane |
| `setup` | setup runs here; at most one pane |
| `dir` | start in this directory, relative to the worktree, inside it |
| `env` | variables added to this pane, beside the profile's `env` and the `MUXSY_*` variables |

A pane cannot set both `agent` and `command`.

### When a layout breaks the rules

A layout that breaks a rule, or a function that errors, is a warning, and
the next one is used: the repo's, then init.lua's, then the built-in. A layout
without an agent pane still gets the requested agent beside its last pane.
Setup goes to the `setup` pane, else the first pane that is not an agent's,
else a window of its own.

To check a layout, create a throwaway worktree (`muxsy worktree create
try-layout`), look at the session and any warning the command prints, then
`muxsy worktree remove try-layout --delete-line`.

## Generated schema and field types

The [generated LuaLS definitions](../cmd/muxsy/testdata/muxsy-types.lua)
list all registered settings, nested fields, hook payloads, callback
signatures, and automation functions. Generate a copy for the exact daemon
release with `muxsy config types`.
