# Rex is a second multiplexer, picked per host

`internal/mux/rex` implements the seam of ADR 0007 for Rex. A host's daemon
watches one multiplexer, tmux unless init.lua sets `multiplexer = "rex"`, read
when the daemon starts; `muxsy doctor` warns while init.lua names another.
A caller names the multiplexer it runs in, and a daemon watching the other
refuses it rather than misreading its ids. The Rex backend drives the user's Rex server through
the `rex` executable: one `rex api call` per operation, and one `rex do` Lua
script that reads every session's view, block sizes and processes at once.

What Rex has, it provides: the floor, sessions, splitting, client switching,
change events and boot ids. Rex brings its own sessions back after a restart,
so a Rex host saves no layouts and `restore.run` is refused there. It has no
terminal client of its own to attach, so it has no host windows, attaching or
kept clients.

Rex's server does not know which session an app shows: the app attaches to
every session, and owns the blocks of each it has shown. So a Rex client's
current session is unknown. A pane's client is the app that owns its block, a
picker opened from Rex's `muxsy_pick` action names its app in `$REX_CLIENT`,
and removing the session an app shows leaves the app to pick the next.

Another host's sessions open only from a host of the same multiplexer. tmux
hosts keep the hidden window onto the peer; a Rex app reaches other Rex servers
itself, so a Rex host asks its app to show the peer's session by the peer
server's id. A switch across multiplexers is refused naming both. Each daemon
advertises its multiplexer in its hello and `daemon ensure` (protocol 3.13).
Listing, agents, sends, spawns, worktrees and automations work across the mix.

The Events group carries a `mux.Change`: tmux runs its command from a hook, Rex
streams `rex events --all` and calls its function, following it again when it
drops. The stream leaves out client events, which every snapshot raises by
attaching to each session.

Rejected:
- Rex's WebSocket API in place of the CLI: the CLI already resolves the server,
  its socket and authentication, and the tmux adapter runs a command per
  operation too.
- Several multiplexers behind one daemon: a composite backend, a target
  setting and nested-caller detection are the next step, not this one.
- Opening a Rex host's session from a tmux host, or the reverse: neither can
  attach the other's sessions.
- Reporting the app's current session from rex.lua: Rex raises no event when
  the app changes session.
