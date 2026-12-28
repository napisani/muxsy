# The API is JSON-RPC 2.0 over one WebSocket

HTTP pairing outside the SSH tunnel: superseded by [ADR 0045](0045-noise-for-direct-network-connections.md).

Calls, their answers and pushed events share one WebSocket, in JSON-RPC 2.0. A
few plain HTTP endpoints serve hello, pairing and tickets. Local clients connect
over a per-user unix socket (mode 0600). Every daemon also listens on TCP,
loopback by default and a wider address only when init.lua's `listen` asks;
there, everything but hello and pairing needs a paired token.

JSON-RPC has the same message shape as MCP, which agents already speak, and one
connection carries calls in both directions. The format enforces no schema:
`api` and `docs/api.md` are the schema, and a test holds the document to every
method and event.

Event streams resume by number: a subscriber gives the last sequence number and
generation it saw, and gets the events since then from a bounded in-memory ring,
or a fresh snapshot when it fell too far behind.

Rejected:
- Connect RPC (protobuf): a code generator, and no shared shape with MCP.
- REST plus a separate event stream: two channels to keep in step.
- TCP for local clients too: a token on every local call for no gain.
