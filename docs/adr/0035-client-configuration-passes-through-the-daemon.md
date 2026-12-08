# Client configuration passes through the daemon

Operators can configure their clients in the same Lua file as the daemon.
`ui_config` maps a client ID to a JSON-compatible object. The daemon checks
that the data fits on the wire and serves one block through `ui.config` on
request. It does not validate client fields, apply defaults, resolve theme
names or bind keys. A client ID is not an identity or a permission check;
these blocks are not for secrets.

This differs from `ui.get` and `ui.set`: those store remembered UI state,
while `ui.config` is read-only and follows the last good Lua reload. Clients
read it on open or reconnect; there is no JSON merge on the daemon or push
notification. The built-in clients give explicitly configured preferences
priority over remembered state when they connect. Other clients own their
schema and how they apply it.

This extends the daemon/client seam in [ADR 0032](0032-network-access-is-opt-in-and-independent-of-federation.md)
without making presentation a capability or changing network admission.
