# Architecture overview

muxsy is a daemon on each host that is the source of truth for that host's
tmux sessions, or the Rex, Zellij or WezTerm sessions where init.lua picks one, and the coding agents
running in them, plus the clients that use
it: the picker, the CLI and an MCP server for agents. This page is the map:
the processes, how they talk, the packages and the rules between them. Each
subsystem has its own page, listed at the end. Words such as Session, Agent,
Send and Worktree are defined in [`CONTEXT.md`](../../CONTEXT.md); why things
are this way is in the [ADRs](../adr/).

## Processes

```mermaid
flowchart LR
  subgraph mac["host: mac"]
    picker["muxsy tui<br/>(tmux popup)"]
    cli["muxsy session / agent / …"]
    mcp["muxsy agent mcp<br/>(one per agent using it)"]
    hooks["agent hooks / Pi extension"]
    dmac["muxsy daemon"]
    tmuxmac[("tmux server")]
    picker & cli & mcp --> |"JSON-RPC over<br/>unix socket"| dmac
    hooks --> |"POST /v1/agent"| dmac
    dmac --> |"tmux commands"| tmuxmac
    tmuxmac --> |"hooks: muxsy internal notify"| dmac
  end
  subgraph sm["host: supermicro"]
    dsm["muxsy daemon"]
    tmuxsm[("tmux server")]
    dsm --> tmuxsm
  end
  dmac <--> |"ssh tunnel + paired token<br/>(one link each way)"| dsm
```

- **The daemon** (`muxsy daemon`) runs once per user per host, guarded by a
  lock file. Any client that finds none starts it, and on your own hosts a
  launchd or systemd user service also runs it
  ([ADR 0003](../adr/0003-the-daemon-starts-on-demand-and-as-a-service.md)).
  It listens on a 0600 unix socket and on a loopback TCP port for other
  hosts' daemons.
- **Clients** are short-lived: the picker opens in a tmux popup, CLI commands
  run and exit, and `muxsy agent mcp` runs on stdio for each agent registered
  with it: every Claude Code or Codex muxsy spawns, and agents whose own
  config names it. The web page, which the daemon serves on its network
  listener, is a paired browser's ([web.md](web.md)). Each reaches its own host's daemon only through the API
  ([ADR 0002](../adr/0002-clients-require-the-daemon.md)).
- **Agent adapters** run inside each agent: Claude Code and Codex hooks run
  `muxsy internal agent-event`, and Pi's extension posts directly. Each
  reports the agent's turns to the daemon
  ([ADR 0010](../adr/0010-agent-state-from-the-agents-own-hooks.md)).
- **tmux** tells the daemon of structural changes through global hooks the
  daemon installs (`muxsy internal notify`); on a Rex host, the daemon follows
  `rex events` itself
  ([ADR 0028](../adr/0028-rex-is-a-second-multiplexer-picked-per-host.md)). A
  poll catches what no hook reports.
- **Other hosts' daemons** are linked one hop each way, over ssh tunnels with
  paired tokens ([ADR 0001](../adr/0001-every-host-runs-a-daemon.md)).

## How a call flows

```mermaid
sequenceDiagram
  participant C as client
  participant D as daemon (dispatch)
  participant R as route
  participant P as peer daemon
  participant H as hub
  C->>D: JSON-RPC request over WebSocket
  D->>R: decode, Prepare, Target
  alt target is this host
    R->>R: Local handler (lifecycle, agents, worktrees, …)
  else target is another host
    R->>P: forward over the link (Requires checked first)
    P-->>R: answer (FromPeer qualifies ids)
  end
  R-->>D: result, audited when an agent called
  D-->>C: response
  D->>H: Refresh when the method Changes the list
  H-->>C: numbered events to every subscriber
```

Every method but `events.subscribe` and `pair.revoke`, which answer with a
follow-up on the connection, is declared once in `internal/daemon/methods.go`; see
[daemon.md](daemon.md) and
[ADR 0006](../adr/0006-calls-run-on-the-owning-host.md).

## Packages

| Layer | Packages | Role |
| --- | --- | --- |
| Contract | `api`, `api/apiclient` | Methods, events, types, protocol version; the Go client and daemon start-up. |
| Composition | `cmd/muxsy` | Commands; wires the daemon's dependencies in `newServer`; lists every init.lua event, setting and callback. |
| Server | `internal/daemon` | Listeners, dispatch, routes, the event hub, and adapters between the API and the modules below. |
| Domain modules | `internal/agents` (+ `delivery`, `kinds`, one package per agent), `internal/spawn`, `internal/restore`, `internal/lifecycle`, `internal/snapshot` (this host as last read, and what has left it), `internal/conversation`, `internal/worktrees`, `internal/repoconfig`, `internal/layout`, `internal/automations` (+ `program`), `internal/relay`, `internal/auth`, `internal/audit`, `internal/enrich` (+ Enrichers), `internal/category`, `internal/facets` (each row's filterable values), `internal/metadata` | Each owns one part of the domain and knows nothing of JSON-RPC. |
| Config | `internal/config`, `internal/hook`, `internal/luavm`, `internal/luatypes` | init.lua, the declarations it binds to, the Lua sandbox, editor types. |
| Persistence | `internal/store`, `internal/restore` | The daemon's state behind `store.Store`; the saved layouts behind `restore.Snapshots`. |
| Seams | `internal/mux` (+ `tmux`, `rex`, `zellij`, `wezterm`), `internal/vcs` (+ `git`), `internal/command`, `internal/host`, `internal/forge` (+ `github`), `internal/process`, `internal/private` | Everything that touches tmux, git, other processes, ssh, GitHub, the process tree or private files. |
| Clients | `internal/ui/picker` (+ `core`, `theme`, …), `internal/ui/cli`, `internal/ui/mcp`, `internal/ui/present`; `web/` and `internal/webui` | The picker, the CLI verbs, the MCP tools, how facts are shown, and the browser client and the handler that serves it. |

### Rules between them

Most rules are held by a test (run by `make test` and the monorepo's `make
check`) or by the linter (`make lint`). The rest are conventions a reviewer
holds; each says which.

- `api` imports nothing else of muxsy's. A change to it is a protocol change:
  bump `api.Current` and update [`api.md`](../api.md)
  (`api/doc_test.go` requires `api.md` to name every method and the current
  protocol).
- The daemon converts its types to the API's in `internal/daemon/wire.go`
  (convention; a few handlers build small API results inline).
- Code under `internal/ui/...` imports only `api`, `api/apiclient`,
  `internal/private` and `internal/ui/...`
  (`internal/ui/boundary_test.go`).
- Agent-specific code lives only in `internal/agents/{claude,codex,pi}`,
  registered in `internal/agents/kinds`, and in `e2e/agents/...` for the
  fakes. Elsewhere code asks an interface, never an agent's name (convention;
  `e2e/agents` checks every program has a fake).
- Only `internal/command` imports `os/exec` in non-test code, and only
  `internal/vcs/git` runs git (`internal/vcs/git/boundary_test.go`).
- Only `internal/hook` and `internal/luatypes` import `reflect` (the
  linter's `noreflect` allow-list).
- Every daemon method, CLI command and MCP tool is in one row of
  `cmd/muxsy/parity_test.go`, and a side that leaves a method out says why
  ([seams.md](seams.md#clients)).
- The `internal/automations` engine imports no tmux, JSON-RPC or Lua; the
  daemon runs programs and keeps what it records (convention).

## Where state lives

| What | Where | Owner |
| --- | --- | --- |
| Sessions, windows, panes | the tmux server | tmux; read through `internal/mux` |
| Short ids, session settings, agents, sends, waits, worktrees, trust, pairings, peer tokens, client UI settings, automations | `muxsy.db` in the state directory | `internal/store`, `internal/store/sqlite` ([store.md](store.md)) |
| The layout to restore: the running multiplexer's, and the last run's, pinned | the `layouts` table of `muxsy.db` | `internal/restore` ([restore.md](restore.md)) |
| What agents did | the `audit` table of `muxsy.db` (newest 50000, 90 days) | `internal/audit` |
| The daemon's log | `daemon.log` in the runtime directory | `cmd/muxsy` |
| User config | `init.lua` (`MUXSY_CONFIG`, else `$XDG_CONFIG_HOME/muxsy/init.lua`, else `~/.config/muxsy/init.lua`) | `internal/config` ([config.md](config.md)) |
| Repo config | `.muxsy.lua` at a repo's root, read only once trusted | `internal/repoconfig` ([worktrees.md](worktrees.md)) |

The state directory is `MUXSY_STATE_DIR`, else `~/Library/Application
Support/muxsy` on macOS or `~/.local/state/muxsy`. The runtime directory,
holding the daemon socket, locks, log and peer tunnel sockets, is
`MUXSY_RUNTIME_DIR`, else `~/Library/Caches/muxsy` on macOS or
`~/.cache/muxsy`. It derives from `HOME` alone, so a shell, a popup and a
login service all find the same daemon (`apiclient.DefaultPaths`).

## Subsystems

- [seams.md](seams.md): the interfaces put in place on purpose: where muxsy
  is meant to grow (multiplexer, agents, source control, store, clients,
  enrichers, forge, remote access, config points, automation functions) and
  the internal ports between modules.
- [daemon.md](daemon.md): listeners, dispatch, the route registry, events,
  refreshes, shutdown, audit.
- [store.md](store.md): the database and its tables.
- [restore.md](restore.md): saving each host's layout, pinning it when the
  multiplexer restarts, and restoring it.
- [agents.md](agents.md): agent programs, the tracker, agent events, delivery,
  waits, spawn and MCP.
- [hosts.md](hosts.md): the hosts list, relay links, pairing, routing to
  peers, host windows.
- [worktrees.md](worktrees.md): repos, `.muxsy.lua` and trust, source control,
  the worktree lifecycle, layouts.
- [config.md](config.md): init.lua, events, settings, callbacks, the Lua
  sandbox.
- [automations.md](automations.md): schedules, event triggers, programs and
  their policy.
- [picker.md](picker.md): the picker's core and view.
- [web.md](web.md): the browser client, how it pairs and connects, and what it
  ports from the picker.
- [testing.md](testing.md): the end-to-end harness, fakes and other hosts.

Lifecycles, with their states and invariants, are in [`../domain/`](../domain/).
