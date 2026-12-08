---
name: muxsy-build-tui
description: Build a standalone Muxsy terminal client, such as a session picker or pane previewer. Use when implementing a TUI that talks to the Muxsy daemon or hands off to tmux or Rex through Muxsy.
---

# Build a Muxsy TUI

1. **Find the contract.** Work in the consumer's project. Locate a Muxsy
   checkout or Go module source that matches the daemon the client will use.
   If it is unavailable, ask for its path or revision rather than guessing
   wire fields. Paths below start at the Muxsy module root (`pub/muxsy` in the
   monorepo). Read `docs/client-quickstart.md` under Terminal. Use
   `examples/tui/` for a complete Go and Bubble Tea client, and `docs/api.md`
   for additional methods and error codes. Keep the consumer's TUI framework
   if it already has one.

2. **Connect on the user's private Unix socket.** Use the public `api` and
   `api/apiclient` Go packages. Resolve it with `apiclient.DefaultPaths`,
   check the directory with `Paths.Prepare`, and pass `Paths.Socket()` to
   `apiclient.Dial`. For other languages, use `/v1/rpc` on `daemon.sock` in
   `MUXSY_RUNTIME_DIR` or the platform's Muxsy runtime directory. Check the
   negotiated protocol before calling newer methods. Treat this as a normal
   executable: it needs neither browser pairing nor plugin registration.
   Assume a separately managed daemon unless the user asks the client to
   own startup. Keep tmux queries and daemon storage out of the client.

3. **Keep the view current.** Start with the snapshot from `events.subscribe`.
   Apply events after its sequence. On reconnect, use the last applied
   sequence and its generation for replay, or take a fresh snapshot. Replace
   cached rows when the daemon returns a new snapshot. Use `apiclient.Mirror`
   in Go. Keep the host with the row ID; IDs can repeat across hosts. If the
   app accepts Lua settings, read `ui.config` with its own client ID on open
   and reconnect. Validate and default its fields in the client, and keep
   secrets out of the block. Mark cached rows stale while disconnected.

4. **Add terminal actions only if requested.** For preview, use
   `session.preview` and strip terminal controls before displaying plain text.
   Ignore late replies once a newer preview request or selection replaces them.
   For `session.switch`, pass the selected row's `host`, `id`, `short_id`,
   and `name` in the fields required by the method. Use
   `api.CallerFrom(os.Getenv)` for the terminal to move, not the destination.
   Without a tmux or Rex caller, list and preview still work; do not guess
   an existing client to switch. Read Hand off to a terminal in the quickstart
   if the app needs local attachment outside a multiplexer. Allow the daemon
   its remote switch deadline plus time to reply. Treat a lost reply as an
   unknown outcome, not as permission to retry a switch.

5. **Verify the requested path.** Build the executable in the consumer repo.
   Check that a list or preview works against a test daemon. If the app keeps
   a live view, leave it open through a daemon restart and check that a new
   session appears and any Lua preferences are reread. Test switching in the
   caller terminal the app supports. For tmux tests, clear inherited `TMUX`
   and `TMUX_PANE` and pass `-L` or `-S` on every tmux invocation so tests
   cannot reach the user's server.

Report the build and launch commands, any `ui_config` entries, and the
behaviors verified against a daemon. Name any supported terminal path that
was not exercised.
