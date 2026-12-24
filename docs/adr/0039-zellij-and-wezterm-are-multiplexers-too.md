# Zellij and WezTerm are multiplexers too

`internal/mux/zellij` and `internal/mux/wezterm` implement the seam of
ADR 0007 beside tmux and Rex, picked per host by init.lua's `multiplexer`
(ADR 0028). Each drives the user's own program through its CLI, one command
per operation: `zellij --session NAME action ...`, and `wezterm cli`, which
reaches the WezTerm GUI or, with none running, its headless mux server.

What each provides is the floor, sessions and splitting. A Zellij session is
a muxsy session and a tab a window; WezTerm's workspace is a session and a tab
a window. Neither has client switching, host windows, change events, boot ids,
guarded writes or terminal streams through its CLI, so those features fail
with `ErrUnsupported`, the daemon polls for changes, and a host saves no
restore snapshots: a layout is pinned to the server run that made it, and
neither can name one.

Surprising choices, each forced by the CLI:

- **Zellij numbers panes and tabs within a session**, so muxsy's ids carry the
  session's name: `work:terminal_3`, `work:tab_1`. A caller in Zellij names its
  pane the same way from `$ZELLIJ_SESSION_NAME` and `$ZELLIJ_PANE_ID`, in
  `api.CallerFrom` and Pi's extension. A Zellij or WezTerm session's id is its
  name, with no creation time, so a session made again under a removed one's
  name takes its short id and settings.
- **The pane's process is found outside the multiplexer.** Agent reports are
  believed only from a process under the pane's root (ADR 0010), and neither
  CLI gives a pane's pid. WezTerm names the pane's terminal, and the root is
  the process on it whose parent is not. Zellij names a pane only in the
  environment of what runs in it, so the root is the process with that pane's
  variables whose parent is the session's server, in the socket directory the
  daemon's zellij uses; two candidates name none, which refuses the report.
- **Zellij opens no tab in a session no client shows**: a new tab is sized
  from the attached clients, and with none is empty and dropped
  (zellij-server's `Screen::size_for_client`, 0.45 and 0.46). Spawning a
  window there fails with `ErrNoClient` rather than putting the agent in a
  pane of another window. Sessions muxsy creates start with their agent's
  pane and need no tab.
- **Zellij takes text only as an argument.** Paste and type pass it on the
  command line, in pieces under Linux's limit on one argument, so a long
  message goes as several pastes in a row, and the command log holds the
  start of each.
- **WezTerm sends keys only as text**, so named keys go as the bytes a
  terminal sends for them, and `get-text` is given its end row, without which
  it reads two rows of scrollback more than asked.

Every backend that runs a real multiplexer passes `muxtest.Contract` and
`muxtest.Drive`, and `e2e/multiplexers` runs the daemon, the CLI and the
fake agents once per multiplexer. `make e2e-multiplexers` runs both in a
container holding tmux, Zellij and WezTerm, so none need be installed where
the tests start.

Rejected:
- A Zellij plugin, which could read pids and open tabs headless: it would be a
  second program to build, version and install, for gaps the CLI may close.
- Attaching a hidden client so Zellij opens tabs: a terminal muxsy would have
  to keep alive, which every client of the session would see resized.
- WezTerm's Lua events in place of polling: they run in the GUI, which a
  headless mux server and the daemon's CLI never load.
- kitty in this change: it has no sessions but OS windows, needs a display
  even headless, and quits with its last window. It is listed in
  `docs/future-features.md`.
