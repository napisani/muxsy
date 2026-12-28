# The browser client is served by the daemon and pairs like a host

Plaintext browser exchanges: superseded by [ADR 0045](0045-noise-for-direct-network-connections.md).

muxsy has a fourth client, a web page for a phone or another computer, built
from `web/` (React, Vite) and embedded in the binary by `internal/webui`. The
daemon serves it on its network listener, the one other hosts reach, beside
the API it uses: one process, one port, and a page that always matches its
daemon's protocol.

Browser and peer credentials now have separate purposes, and both inbound
roles are opt-in ([ADR 0032](0032-network-access-is-opt-in-and-independent-of-federation.md)).
They still share the same pairing exchange. `muxsy web` mints a pairing code and
prints the page's address with the code in its fragment, which the browser
never sends to a server or keeps in history. It prints one link, each with its own
code, for each way to reach the computer: its `.local` name, its Tailscale name,
and loopback. The page is plain HTTP, so the local network's link says that its
code and the browser's token cross that network unencrypted; Tailscale
encrypts its own. The page trades the code for a
token at `/v1/pair`, keeps the token in its origin's storage, and buys a ticket
at `/v1/ticket` for each WebSocket, as a peer daemon does. `muxsy host
pairings` lists it and `muxsy host revoke` ends it. The listener still accepts
only loopback, private and tailnet peers, and the page's content security
policy keeps it to its own origin. A browser cannot set a header on a
WebSocket upgrade, so the protocol also travels as a `protocol` query
parameter (3.14), and the hello names the listener's address so `muxsy web`
can print a link.

The page is a client like the picker: it reaches the daemon only through the
API, keeps its settings under `ui.*` as `web`, and decides how facts look. It
ports the picker's presentation rules (the inbox's grouping and order, the
filter, the sort orders, the event mirror) rather than having the daemon
render for it. It leaves out quick-jump tags, which exist to type a code on a
keyboard. A phone has no terminal, so switching moves one of the person's
attached terminals.

The flake builds the page with `buildNpmPackage` and the Go build copies it in;
nothing generated is committed. A binary built without it serves a page that
says how to build it.

Rejected:
- A separate `muxsy web` gateway process, as tether-web is: a second port and
  its own authentication, for the same API the daemon already serves.
- Committing the built bundle: every change would carry a minified diff.
- Basic authentication or a shared password: the pairing tokens already name,
  list and revoke each client.
