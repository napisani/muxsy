# The daemon

`internal/daemon` serves one host's tmux sessions and agents to clients and
other hosts' daemons. It owns the listeners, the dispatcher, the route
registry, the event hub and the background loops. The domain modules
(agents, worktrees, lifecycle, automations, relay) do the work, and the daemon
adapts them to the API.

## Wiring

`cmd/muxsy/daemon.go` (`newServer`) is the composition root. It builds the
tmux backend, the live init.lua (`config.Live`), the agent tracker,
the deliverer, the spawner, the worktree manager, the session lifecycle, the
relay and the enrichers, then hands them to `daemon.New` as `daemon.Deps`. The store is opened by
`runDaemon` once the daemon lock is held, and passed in. A nil
dependency switches its feature off: no `Relay` means no other hosts, no
`Deliverer` means no sends. The tests build the same `Deps` over an in-memory
backend (`internal/daemon/daemontest`).

`daemon.Run` takes the daemon lock (`daemon.lock`; a second daemon gets
`ErrRunning`), removes a dead daemon's socket, listens and calls
`Server.Serve`.

## Listeners

| Listener | Serves | Who may use it |
| --- | --- | --- |
| Unix socket `daemon.sock`, mode 0600 | `GET /v1/hello`, `GET /v1/rpc` (WebSocket), `POST /v1/agent` (agent reports), `POST /v1/notify` (tmux hooks; Rex's events are followed directly) | this user; for agent reports, only a process inside the pane it names |
| TCP, `listen` in init.lua, default `127.0.0.1:0` | `GET /v1/hello`, `GET /v1/noise`, plus loopback-only peer exchanges | connections from this machine, private networks and tailnets (`auth.Trusted`); RPC only with a ticket bought with a paired token |

The direct network handler accepts a bounded number of pending handshakes,
then reads one encrypted opening message. Only after spending a ticket
and registering for revocation does it hand off to RPC or the terminal.
The `messageConn` port keeps record handling out of those loops.
`internal/transport/noisews` implements it alongside the private WebSocket.
See [ADR 0045](../adr/0045-noise-for-direct-network-connections.md).

A network connection carries its pairing in the call's context, and a revoked
pairing's connections close at once. Pairing is covered in
[hosts.md](hosts.md).

Hello, RPC upgrades and pairing answers name the daemon's protocol
(`Muxsy-Protocol`) and host (`Muxsy-Host`). A caller on another major protocol gets `426 Upgrade
Required`. Within a major version, methods and fields are only added, and a
call that needs a newer peer is refused before it is sent (see
[api.md](../api.md)).

## Dispatch

Each RPC message is one JSON-RPC request, and each runs on its own
goroutine, so a removal waiting on its hooks does not hold up a switch. Batch
requests are refused. `dispatch`:

1. decodes the request and looks the method up in the route table;
2. bounds it with the method's timeout (10 s unless the route says otherwise);
3. runs it, with two methods that answer with a follow-up handled specially:
   `events.subscribe` and `pair.revoke`;
4. audits it when the route is `Audited` and an agent made the call;
5. triggers a refresh when the route `Changes` the session list.

## The route registry

Every method but `events.subscribe` and `pair.revoke` is one `Method[P, R]`
entry in `internal/daemon/methods.go`:

| Field | Meaning |
| --- | --- |
| `Local` | the handler on this host |
| `Prepare` | runs where the call arrived, before routing: validation, and naming the calling agent |
| `Target` | the host the call is for, read from its params: `onHost` reads a `host` field, `atAddress` an address such as `supermicro/a3` |
| `ToPeer`, `FromPeer` | adapt a forwarded call and its answer, such as qualifying ids with the peer's name |
| `After` | runs where the call arrived, on any successful answer |
| `Requires` | the protocol a peer needs to take these params |
| `Timeout`, `Changes`, `Audited`, `Optional` | the call's bound; whether the list may be stale after it; whether an agent's call is recorded; whether params may be absent |

`Method.serve` decodes, prepares, resolves the target and answers locally or
forwards through the relay after checking the peer advertises the method at
the required protocol (`takes`). A forwarded call an agent made carries `from`,
naming that agent, so the peer's audit log, envelope and initiator record who
did it (`withOrigin`). The forwarding host writes `from` itself and drops any
`from` the call carried: only the connection says who called. A method's
`ToPeer` and `FromPeer` translate names between hosts: the peer names its own
agents bare, so `api.Selector.To` drops the peer's prefix from a selector
going there, and `api.Initiator.RelayedFrom` adds it to an initiator coming
back, the same rule the relay applies to a peer's listed agents. This is
[ADR 0006](../adr/0006-calls-run-on-the-owning-host.md).

The daemon calls its own routes the same way when it acts for an automation
(`callRoute`), so a program reaching `mac/review` is routed as a client's call
would be.

## Events and refreshes

```mermaid
flowchart LR
  hook["tmux hook<br/>muxsy internal notify"] --> T[trigger]
  stream["rex events stream"] --> T
  call["a method that Changes"] --> T
  report["agent report"] --> T
  T --> |"debounce 50 ms"| R[refresh]
  P["poll every poll_interval<br/>(default 5 s)"] --> R
  R --> S["read tmux, attach short ids<br/>and settings, run session.listing"]
  S --> A["tracker.Reconcile<br/>(panes, processes, screens)"]
  S -.-> |"something is missing"| S
  A --> H["hub.publish:<br/>list + diff as numbered events"]
  H --> M["agent moments<br/>→ hooks and automations"]
  H --> V["viewers and host windows<br/>reconciled"]
```

- **The hub** (`events.go`) keeps the current `SessionList`, a sequence
  number, a generation (random per daemon run) and a ring of the last 1024
  events. `events.subscribe` registers the subscriber before reading, so no
  event falls between the snapshot and the stream. A subscriber that gives a
  sequence number and generation still in the ring gets the events since
  if the replay fits in one message. Otherwise it gets a fresh snapshot. A subscriber more than 256 events behind
  is disconnected and must resume. Events about other hosts' sessions are
  numbered in the same sequence and marked relayed. The hub's current list
  holds only this host's sessions, and other hosts' rows are merged in each
  time a list is served. Another daemon subscribes with `own`, so
  it gets only this host's sessions.
- **The refresher** gathers triggers into one refresh after 50 ms, and polls
  for what no hook reports, such as a pane's directory. Before each polled
  refresh it checks the multiplexer's change notice is in place, keyed by its
  server's boot id, since it dies with its server, and removes the old one
  when the id changes: tmux's hooks, or on a Rex host the `rex events` stream
  the daemon follows itself, again after it drops, leaving out the client
  events its own snapshots raise. A Zellij or WezTerm host has no notice, and
  its list follows on the poll alone.
- **What has left** is decided in one place, `snapshot.Watcher`
  ([ADR 0055](../adr/0055-nothing-has-left-until-two-reads-lack-it.md)). A
  refresh looks at the host once. When something the daemon keeps is missing
  from that read, the look reads again before it says so, and judges nothing
  newer than itself. Short ids and their settings, agents and widgets are
  forgotten only on its word. Any other read of the list gives new sessions an
  id and forgets nothing.
- **A refresh** looks at the host, forgets what has left, has the agent tracker
  check panes, processes and screens, publishes the list and its diff, and queues agent
  moments for hooks and automations ([agents.md](agents.md)). Then it saves the
  layout ([restore.md](restore.md)) and reconciles other hosts' viewers and
  this host's windows ([hosts.md](hosts.md)). A starting daemon answers clients
  once its first list is published, and does the rest after.

A Sessions snapshot includes recovery choices only for dead panes with an
exited managed launch. The owning daemon handles `session.recover` for people,
including paired browser users. It rechecks the session, pane, launch and
delivery state; clients supply neither commands nor prompt text. See
[failed launches](agents.md#failed-launches).

## Background loops

Started by `Serve`, all ending with the daemon's context. Before them,
`Worktrees.Reconcile` runs once, finishing or failing what a stopped daemon
left half done.

| Loop | Does |
| --- | --- |
| refresher | the refreshes above |
| saveAgents | writes agents' changes to the store at most once a second |
| runMoments | takes agent moments in order, starts each one's hooks (async unless a hook asks to block) and starts the automations it triggers |
| Deliverer.Run | rechecks held sends every second; per-pane workers start when a send is queued |
| runAutomations | takes scheduled occurrences as they fall due, checking the wall clock at least every minute |

## Shutdown

On stop the daemon closes its listeners, refuses new calls and waits up to
15 s for calls in flight (`DrainGrace`). It then writes the agents once more
and removes its tmux hooks. Work cut off by the stop is recorded so the next
start can account for it: a send mid-paste becomes `indeterminate`, a removal
under way finishes, and an automation run becomes `interrupted`.

## Audit and logs

`Server.audit` records each audited call an agent made, here or forwarded,
in the `audit` table (`internal/audit` declares the log; `store/sqlite` keeps
it). An entry holds the agent, the method, the target and a detail: a
message's text, a setting, an automation and what an add defines. Appending
prunes to the newest 50000 entries of the last 90 days; `audit.query`
(`muxsy agent log`) reads it. Network clients and local agent or daemon-run
commands do not see legacy feedback entries in audit queries. Other logs go to
`daemon.log` as structured lines named for their subsystem (`rpc`,
`agent.settled`, `automation.run`, `relay.*`, …). `agent.report` marks each
turn boundary an adapter reports, with the agent's `starts` and `turns_ended`
after it, so a report that never arrived shows.

## Developer feedback

`dev_feedback` is a live setting. The daemon checks it on every write.
`feedback.submit` accepts local CLI and MCP reports and `ui.feedback` accepts
paired browsers only. All use the [same private Markdown inbox](web.md#developer-feedback).
`feedback.intent` accepts only MCP calls. It uses the same writer in the
`intent/` subdirectory with independent limits. Failure to save intent does
not change the tool outcome. No feedback method forwards to a peer.

## Other per-request work

- **Session settings** (`sessions.go`): mints short ids and keeps categories,
  alerts and removal blocks in the store; `session.set` changes them.
- **Client UI settings** (`ui.go`): `ui.get` and `ui.set` keep each client's
  own settings under its name; the daemon never reads them.
- **Enrichment** (`enrich.go`): `session.enrich` runs the Enrichers: project
  and branch from Git, read on the session's own host, and its review,
  asked of its forge by the daemon the client called, so a host without `gh`
  still shows reviews. Answers are cached in the session's settings.
- **Work** (`work.go`): the session's own daemon reads what only its checkout
  has (`vcs.Standing`) after an agent's turn ends there, and after
  `session.enrich`, `session.checkout` or a newly cached review. One session is
  read at a time, since reading a large repository's edits takes about a second,
  and not again within ten seconds unless a turn ended. A reading that fails
  leaves the last one. The end of a turn also looks the review up again, on its
  own queue, so a slow forge holds back no session's work.
- **Refreshing metadata:** `session.refresh_metadata` takes one snapshot of visible sessions across
  hosts and forces the same lookup serially, pausing 250 ms between sessions.
  The connected daemon admits one pass at a time across all clients. Failures
  count per session and do not stop the remaining lookups.
- **Comparisons** (`changes.go`, `reviews.go`): the session host checks the
  live pane and keeps the 256 most recently used reviews in memory. A handle
  must match the multiplexer instance, session IDs and pane. Each read
  resolves the pane's checkout again, not its current revision. Subdirectories
  of the same checkout work; a different root requires a new comparison.
  Restart drops all handles. No diff contents are cached. Unlike enrichment,
  PR review always uses the session host's own forge credentials. It resolves
  the published versions only at open; a relay must negotiate 3.28 for PR
  selections. A live PR review also checks the local branch and revision.
  The local-person-only `session.diff_context` uses the same resolver
  for editor handoff (3.29) but does not allocate a browser read handle.
- **Files** (`files.go`): the owning host resolves the live pane and checks
  a digest of host, multiplexer, session, pane, checkout path and directory
  identity on follow-up requests. Each call pins its checkout directory.
  Up to six page requests run at once. Git streams candidate names; directory pages validate only
  immediate files and the first eligible descendant of each folder. Fuzzy
  matching filters names before checking live entries. Every read checks
  eligibility again. Up to three live searches use bounded parallel reads
  (at most six workers each), merge matches in Git order and report limits
  at 500 matching lines or a 256 MiB budget, including rejected binary reads.
  The owning daemon remembers up to 256 early stops for 15 seconds so Stop
  can arrive before its matching search ID registers. Listings, reads and searches have a 15-second
  deadline. Paging and cancellable search require protocol 3.33 on a relay.
  Kind filtering and counts require 3.34. The owner filters before pagination
  or content reads and counts eligible files separately, without reading text.
- **Preview** (`preview.go`): `session.preview` captures a session's or
  window's active pane, with colors.
- **Checks** (`doctor.go`): `host.check` reports this host's setup, from the
  daemon's own state, init.lua, each installed agent's `SetupChecker` and the
  worktrees, then asks each peer for its own; `muxsy doctor` compares every
  report's build with its own.
- **Replies** (`replies.go`): `agent.read --last-reply` reads the agent's
  session file through a small cache that rereads a working agent's file at
  most every 5 s.
