# A browser streams its own host's panes live

The terminal upgrade URL: superseded by [ADR 0045](0045-noise-for-direct-network-connections.md).
Streaming only the serving host's panes: superseded by [ADR 0048](0048-a-daemon-passes-on-its-peers-terminals.md).

The browser client draws a pane live and types into it, through xterm.js and a
WebSocket per pane at `/v1/terminal` (3.15). A phone has no terminal of its own
to attach, which is why ADR 0016 could reject streaming terminals through the
daemons' API; this amends it for the browser. Each multiplexer streams through
an optional `Terminals` group: tmux through a control-mode client that ignores
its size, Rex through its documented data connection, typing through
`terminal.write`. The first screen is drawn from a capture (tmux) or `format`
(Rex), since Rex's own snapshot is a format only its terminals read.

A stream is no client of the multiplexer. Read only, it resizes nothing: the
browser draws the pane at the pane's size and scales its font. A pane sized for
a wide desk is unreadable that way, so while the person types the browser asks
for the size that fits it at a readable font, and the pane's window takes that
size, which the desk sees too, until typing stops or the stream ends (tmux
pins the window's size, then unsets it). Rex applies it only while no app owns
the block. `Clients` and `PaneClient` leave control-mode clients out, so a
switch never moves the browser's stream in place of the person's terminal,
and the stream attaches to its session by id, so it selects no window.

Only the host whose page is open streams, and only its own panes: the relay
link carries calls and events, not byte streams, and a pane on another host is
reached by opening that host's page. Each terminal has its own WebSocket, so a
burst of output to a slow phone slows only that terminal and never drops the
page's event subscription; past 1 MiB behind, its output is dropped and the
screen drawn again.

A terminal types anything into any of the host's panes, which loosens ADR
0020: `agent.input` remains the careful path to a waiting agent, and a terminal
is the person's own keyboard. It needs a pairing's ticket, as everything on the
network listener does, so agents, which reach muxsy through the unix socket,
cannot open one; opening and closing are audited with the pairing's label, a
pairing holds at most sixteen, since a page keeps the last few it showed, and revoking it closes them. The page types only
once the person clicks or taps the terminal or presses Type, and does not answer the program's queries to
its terminal, which the pane's own terminal answers.

Rejected:
- Polling the screen into xterm.js and sending keys: a second behind, and full
  screen programs flicker.
- A tmux client in a pseudo-terminal: tmux sizes a window to its clients, so a
  phone would shrink the desk's terminal.
- Output as notifications on the JSON-RPC socket: one slow terminal would drop
  the page's events.
- Streaming other hosts' panes through the relay: a byte channel over every
  link, with backpressure across two hops, for what opening that host's page
  already gives.
