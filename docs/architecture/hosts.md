# Hosts

Every machine runs a daemon, and each links to every other host so any
machine shows all hosts' sessions and agents and can act on them
([ADR 0001](../adr/0001-every-host-runs-a-daemon.md)). This page covers the
hosts list, the relay links, pairing, routing calls to peers, and the windows
that show you another host's sessions.

## The hosts list

init.lua's `hosts` setting is one table shared by every machine, deployed by
dotfiles-nix. It is keyed by host name, and each value is an ssh destination
or a table with `ssh`, the `muxsy` command to run there, and `attach`.
`ssh` may also be an ordered list of destinations for the same machine:

```lua
hosts = {
  supermicro = { ssh = "nick@supermicro", attach = "mosh" },
  mbp = { ssh = { "mbp.local", "mbp.tail1234.ts.net" } },
}
```

`host.Peers` checks it (lowercase names, no `local`, no duplicates, no ssh
target starting with `-`) and drops the entry for this machine, by name or by
any of its SSH destinations' host names. An entry that turns out to reach this daemon
under another name is dropped too, once its link finds out. `host.SelfName`
is the machine's host name, lowercased and without its domain.

## SSH setup before pairing

`muxsy mesh status` and `muxsy mesh exchange-ssh` read the same local hosts
setting without contacting a daemon. Status probes each destination with
fresh, strict OpenSSH public-key authentication. Exchange can enroll a new
host key for one explicitly named destination. OpenSSH collects the key in a
disposable trust file without offering credentials. Muxsy requires a matching
key from local known_hosts or an independently verified fingerprint, asks
before appending, and checks the route with strict SSH before using it.
Login-key authorization is separately approved in each direction. These
steps do not reuse a daemon's SSH connection or token and do not pair muxsy
daemons.

## Relay links

`internal/relay` keeps one link per peer. A link runs, on its own and in
parallel with the others. With several destinations it tries each route
through subscription before committing to it. The last successful destination
goes first on a reconnect in the same daemon run. A live link isn't probed or
moved to another route. A protocol incompatibility or disabled inbound
federation is a host problem, not a route failure.

1. **Ensure.** `ssh <target> muxsy daemon ensure --json` starts the peer's
   daemon if needed and returns its host name, protocol, capabilities and
   loopback port. It uses fresh SSH rather than a shared master so every
   retry checks the route on the current network. A different major
   protocol marks the link incompatible; it retries every 5 minutes, until
   one side is upgraded.
2. **Tunnel.** `ssh -N -L <private socket>:127.0.0.1:<port>` forwards a unix
   socket reserved for this attempt to the peer's port, and the link checks
   that hello through the tunnel names the daemon that answered Ensure. It uses a unix socket rather
   than a local TCP port, which another local user could take between choosing
   and binding it.
3. **Dial, pairing when needed.** The link connects with its token. With no
   token, or one the peer refuses, `ssh <target> muxsy host pair <self>
   --json` mints a one-time code over fresh SSH, which the link exchanges over
   the tunnel for a token. Pairings are stored separately per logical host
   and SSH destination; switching routes never sends the other route's token.
4. **Subscribe.** The link subscribes with `own`, so the peer sends
   only its own sessions and agents, never what it relays (one hop). It
   resumes by sequence number when it reconnects to the same daemon run.
5. **Live.** Rows are merged under the peer's host name, and calls aimed at
   the peer go down this connection. On loss the rows show as stale and the
   link retries with jittered backoff from 1 s to 1 min. A link that had stayed
   up for 30 s starts again from 1 s. Neither a failed startup attempt nor a
   network change requires restarting the daemon. SSH trust or login failures
   stay distinct from network failures; a responding SSH server is not yet a
   live Muxsy peer.

A host's state (`api.HostState`) tells clients whether its rows are live,
connecting or stale, and why. `Relay.Merge` adds every peer's sessions, state
and agents to the local list each time it is served.

## Pairing and the network listener

Each daemon listens on TCP for peers' tunnels: on the `listen` of its own
entry in the hosts list (`host.Own`, the entry `host.Peers` drops, found by
name or ssh destination's host), else init.lua's `listen`, else `127.0.0.1:0`.
One init.lua serves every host, so an entry's `listen` opens one host alone. `internal/auth` decides who may use it:

- **Who may connect.** Connections from outside this machine, private networks
  and tailnets are dropped before they are read (`auth.Trusted`).
- **Pairing.** `muxsy host pair NAME` mints a short-lived code. `POST
  /v1/pair` exchanges it for a token over SSH on loopback, where only
  peer codes are accepted. The daemon keeps only the token hash.
- **Tickets.** A peer on loopback buys a ticket with `POST /v1/ticket`
  and spends it on `GET /v1/rpc?ticket=…`. Browsers and clients using a
  direct TCP address instead use [Noise](../api.md#direct-network-transport-40)
  for all exchanges, including the ticket and pane. Both paths track
  connections by their verified pairing.
- **Revoking.** `muxsy host revoke` removes a pairing and closes its open
  connections at once.

A token can do everything the local socket can
([ADR 0005](../adr/0005-a-pairing-grants-full-control.md)).

## Calls to other hosts

Routing is declared per method (see [daemon.md](daemon.md#the-route-registry)
and [ADR 0006](../adr/0006-calls-run-on-the-owning-host.md)):

- **`host` field.** `session.create`, `session.preview`, `session.remove`
  (the session's `host`), `repo.*`, `worktree.*` but `worktree.setup` and
  `setup_done` (run on the worktree's own host by its terminal),
  `agent.kinds`, `automation.add`, and `agent.spawn` (else the host of its
  `in` session) name a host.
- **Address.** `session.set`, `agent.send`, `agent.read`, `agent.wait`,
  `agent.send_status` and the other `automation.*` methods carry an address
  such as `supermicro/a3`.
- **Merged lists.** `session.list`, `events.subscribe` and `automation.list`
  already cover every host.

Before forwarding, the daemon checks the peer advertises the method at the
protocol the params need. A peer too old is refused with a message naming it
and what to upgrade. An unreachable peer is code 1011; a name not in the
hosts list is 1005.

A forwarded call is answered by the peer as if a client there had made it,
with its own paths, config, trust and tmux. Ids in the answer come back
qualified with the peer's name. A call an agent made carries `from`, so the
peer's audit log names it, and an automation an agent adds on another host
records the pairing it came through.

## Terminals on another host

A browser's live terminal on a peer's pane passes through the daemon it paired
with ([ADR 0048](../adr/0048-a-daemon-passes-on-its-peers-terminals.md)).
`relay.Connection.OpenTerminal` opens one more WebSocket through the live link's
tunnel, with the link's token, and `relayTerminal` in `internal/daemon` copies
messages both ways without reading them.

- **Either end closing ends both.** The peer gives a fitted pane its size back
  only when its stream closes.
- **A slow browser** holds up its own copy only. The peer drops what it falls
  behind on, past 1 MiB, and draws the screen again. ssh and the sockets buffer
  some output before that, so it can lag further behind than on its own host.
- **A lost link** ends its terminals; the page opens them again as it does its
  own host's. Opening one is given up after ten seconds.
- **A home host that vanishes**, such as a laptop put to sleep, closes nothing,
  and sshd can hold the tunnel's connections open for hours. The home daemon
  therefore says it is alive every 15 seconds, and the owner ends a stream that
  is silent for a minute, giving the pane its size back.
- **`HostState.Terminals`** is set for a peer at protocol 4.3 or later whose
  multiplexer streams. It stays set while the link is stale, so an open terminal
  retries rather than falling back to a polled screen.

## Host windows

Another host's session opens only from a host of the same multiplexer, which
each daemon advertises in its hello and `daemon ensure`; a switch across them
is refused naming both. A Rex app reaches other Rex servers itself, so a Rex
host asks its app to show the peer's session by the peer server's id, and
`muxsy doctor` warns of a Rex peer its Rex hosts list lacks
([ADR 0028](../adr/0028-rex-is-a-second-multiplexer-picked-per-host.md)).
The rest of this section is tmux's.

To show you a session on another host, muxsy keeps one hidden local session
per peer and local client, `_muxsy_to_<host>_<client>`, attached to that
host's tmux ([ADR 0016](../adr/0016-host-windows.md)).

```mermaid
sequenceDiagram
  participant P as picker (mac)
  participant D as mac daemon
  participant W as window _muxsy_to_supermicro_…
  participant S as supermicro daemon
  P->>D: session.switch {host: supermicro, id}
  D->>W: open if missing: ssh/mosh … muxsy internal attach-client --id mac.<client>
  W->>S: client.register {id, pid} (the attach's tmux client)
  D->>S: client.switch {id, session}
  S->>S: switch-client -c <registered client>
  D->>D: switch your client to the window
```

- **Opening a window.** `daemon.Windows` (`windows.go`) opens a window when
  none is live. It runs `muxsy internal host-window <peer> -- <attach>`, where
  the attach is ssh, or mosh when the host entry asks and mosh is installed,
  running `muxsy internal attach-client` there over the live relay's SSH
  destination. Each SSH attach uses a fresh connection, including the
  fallback from mosh. After three unanswered five-second keepalives, SSH
  exits so the window retries even if TCP never reported a disconnect.
  The window keeps its destination in a tmux session option,
  so it can be reused after a daemon restart. On the next switch, a window
  on a different destination is replaced. A live terminal does not migrate
  as soon as a relay changes route.
- **Registering.** On the remote host, `attach-client` registers its tmux
  client's pid as viewer `<host>.<client>` and attaches to the session that
  viewer last showed, else `_muxsy_landing`.
- **Viewers.** `daemon.Viewers` (`viewers.go`) is the remote side: it moves
  registered clients between its sessions. Before killing a session it parks
  the viewers showing it on `_muxsy_landing`, and it forgets a viewer missing
  for 2 minutes.
- **Pruning.** Windows of clients that left, or of hosts no longer linked, are
  closed on refresh.
- **Hidden.** Sessions whose names start with `_muxsy_` are the daemon's own
  and are never listed.
