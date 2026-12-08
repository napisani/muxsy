# Example clients

- [`web/`](web/) is a static session board. Run `make web-example`, mount
  `dist/session-board/` with `web.apps`, and pair with `muxsy web session-board`.
  The build includes the shared browser module and needs no runtime dependencies.
- [`tui/`](tui/) is a standalone Bubble Tea picker. Run `go run ./examples/tui`
  from the Muxsy module to list and preview sessions; run it inside tmux or
  Rex to switch as well.

Both read their own `ui_config` block and recover the session list after the
daemon restarts. See the [client quickstart](../docs/client-quickstart.md)
for setup, discovery, pairing, and subscription recovery.
