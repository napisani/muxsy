# Config and Lua

The user's `init.lua` changes muxsy through three kinds of declared point:
**events** that hooks attach to with `on()`, **settings** it assigns as
globals, and **callbacks**, globals muxsy calls when it needs an answer. All of
it runs in the daemon ([ADR 0014](../adr/0014-lua-config-runs-in-the-daemon.md)).
See the [configuration reference](../configuration.md) for settings and
examples. `muxsy config types` writes LuaLS definitions for every point.

## Packages

| Package | Role |
| --- | --- |
| `internal/hook` | declares events (`hook.NewEvent`), settings (`hook.NewSetting`) and callbacks (`hook.NewCallback`), and decodes values strictly. Imports nothing of muxsy's, so any package can declare a point. |
| `internal/config` | evaluates init.lua: `Engine` runs hooks, decodes settings, answers callbacks and calls automation programs; `Live` reloads it. |
| `internal/luavm` | the sandbox every muxsy Lua state is made from, the value conversions, and `run_command`. |
| `internal/luatypes` | writes the LuaLS definition file from the same declarations. |
| `cmd/muxsy/config.go` | the lists of every event, setting and callback init.lua may use: the only place they are gathered. |

## Declaring a point

The package that owns a moment or a value declares it, next to the code that
uses it:

- **Events**: `lifecycle.SessionCreating` and three others,
  `spawn.SpawnCreating` and `SpawnCreated`, the four `worktrees.*Event`s,
  `snapshot.Listing`, and `agents.SettledEvent`, `AskedEvent` and `ExitedEvent`.
- **Settings**: `category.Setting` (`categories`), `host.Setting` (`hosts`),
  `daemon.PollIntervalSetting` and `ListenSetting`, `spawn.AgentsSetting` and
  `DefaultAgentSetting`, `worktrees.ReposSetting` and `automations.Setting`.
- **Callbacks**: `layout.PrepareLayout`.

An event's `Spec` names it, says how hooks answer and bounds each hook. Its
payload type's `lua`-tagged fields become the hook's `ev` table. A setting
names its global and the shape init.lua writes, and converts it to the Go
type its owner uses. A point is live once it is added to the lists in
`cmd/muxsy/config.go`; the engine never names one. The golden file
`cmd/muxsy/testdata/muxsy-types.lua` changes with every added point, and its
test prints the command that rewrites it.

### How hooks answer

| `hook.Answer` | Used by | Hooks |
| --- | --- | --- |
| `None` | past-participle events (`session.created`, `agent.settled`, …) | run in the background unless `mode = "blocking"`; answers ignored |
| `Veto` | `session.creating`, `session.removing`, `spawn.creating`, `worktree.removing`, `session.listing` | run in registration order before the moment; `false` (with an optional reason) stops it and the hooks after |
| `Supply` | `worktree.creating` | a `Veto` that may also return a string, such as a path the hook made itself |

Each hook has a timeout (the event's default, or `timeout = seconds`). A hook
that errors or times out warns, or vetoes with `on_error = "cancel"`.
`session.listing` runs over every session at every refresh, with a short
budget.

### Decoding settings

`hook.Decode` reads a Lua value into the setting's shape strictly: a missing
required field, an unknown key, a wrong type or a value outside a field's
enum is an error naming its path (`hosts.omarchylab.attach: must be "ssh"
or "mosh"`). A type may also accept a string or boolean shorthand, and may check
itself with `Validate`. A function is accepted only where the shape holds a
`hook.Function`: the value records that a function was written, and muxsy
calls it by path, as automations' `run` is (`Engine.CallFunction`).

## The engine

`config.Load` evaluates init.lua in a fresh state and decodes every declared
setting. A bad value fails the load, naming its path. The engine keeps a pool
of states that each evaluated the same file, since a gopher-lua state is not
safe for concurrent use and removals run concurrently:

- **`Fire`** runs an event's blocking hooks on one state, payload by payload,
  stopping at a veto, then starts the async ones in the background. A run cut
  short may leave its state half changed, so that state is discarded rather
  than returned to the pool.
- **`Setting`** returns a decoded value; `Call` answers a callback;
  `CallFunction` calls a function at a path among the globals, with arguments
  made in that state.
- **Loading.** While init.lua loads, `run_command` is refused, since the
  file is evaluated once per pooled state and a command would run each time.

`config.Live` watches the directories containing the configured path and
its symlink target for edits and atomic replacements. It waits for 75 ms
of quiet and checks every 5 s even without notifications. It compares
contents, not timestamps. Explicit reloads and the watcher serialize
evaluation and the dependent updates. Validation evaluates a separate
candidate; it never swaps engines. A failed load keeps the last good engine,
and the failure becomes the `Problem` every session list reports. An initial
load failure stops startup before it resolves capabilities; a missing file
uses defaults. The daemon then reapplies what depends on config: relay links, a refresh, and automation
definitions if the runtime is enabled.

The local socket serves `config.show`, `config.validate`, `config.reload`
and `config.types`. The status report reads one evaluation and lists
names rather than forwarding executable source or opaque client data.
Agents use their normal editor on the resolved path ([ADR 0044](../adr/0044-declare-settings-and-store-references.md)).

`muxsy_host` is set before each config VM evaluates the file. It uses the
daemon's lowercase short hostname, so one file can choose a different
`capabilities` table on each host without Lua performing I/O. The daemon
takes startup capabilities from that table. Reload changes the requested
policy, not the running policy. Doctor reports when they differ
([ADR 0031](../adr/0031-the-daemon-resolves-host-capabilities-at-startup.md)).
The composition root installs optional work and network admission
([ADR 0032](../adr/0032-network-access-is-opt-in-and-independent-of-federation.md)).
The owning host enforces action policy on local and forwarded operations
([ADR 0033](../adr/0033-capabilities-are-enforced-by-the-host-that-acts.md)).
The `web` setting selects hosted builds at startup without changing
browser admission ([ADR 0034](../adr/0034-the-daemon-hosts-trusted-browser-builds-at-named-paths.md)).
`ui_config` follows live Lua reload, not startup policy. The daemon validates
the JSON shape and size, then returns a single block to a requesting client.
An empty Lua table is an object; `empty_array()` represents an empty list.
Clients own the fields and apply them on open or reconnect
([ADR 0035](../adr/0035-client-configuration-passes-through-the-daemon.md)).

## The sandbox

`luavm.Open` makes every Lua state muxsy runs: init.lua's, a repo's
`.muxsy.lua`, and each runtime automation program's. gopher-lua is a VM, not a
sandbox, so:

- **Libraries.** Only the base, `string`, `table` and `math` libraries are
  opened: no `os`, `io` or `coroutine`.
- **Removed globals.** `dofile`, `loadfile`, `load`, `loadstring`, `require`,
  `module`, `collectgarbage`, `print`, `_printregs` and `newproxy` are
  removed. init.lua gets back a `print` that writes to the daemon's log.
- **Deadlines.** Every call runs under a context deadline the VM checks on
  every instruction, so a runaway loop is cut off.

init.lua's states also get `on()` and `run_command(host, argv, options)`,
which runs argv with no shell on this host and returns its code, stdout and
stderr, or nil, a reason and a kind. `.muxsy.lua` gets neither and can only
compute its table. A runtime automation program gets only the `muxsy.*`
functions ([automations.md](automations.md)).
