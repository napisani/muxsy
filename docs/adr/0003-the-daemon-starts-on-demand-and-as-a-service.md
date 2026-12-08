# The daemon starts on demand, and a login service also keeps it running

Any client that finds no daemon starts one (`apiclient.Connect` with a start
lock), so muxsy works with nothing installed but the binary. On your own hosts,
dotfiles-nix also runs it as a launchd or systemd user service, so agent
tracking and automations survive a crash without waiting for someone to open
the picker.

Both paths agree on one socket and one lock: a second daemon finds the lock
held and exits (`daemon.ErrRunning`). An upgraded binary does not replace a
running daemon by itself. Stop it (`muxsy daemon stop`) or let the service
manager restart it, since an old daemon answering a new binary's calls is the
mismatch the protocol version refuses.

Rejected:
- Only a service, which leaves a host without one unusable.
- Starting the daemon from the tmux server, which ties its life to one server.
