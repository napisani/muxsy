# Network access is opt-in and independent of federation

The daemon is useful with only its private Unix socket. The picker is a
local client and has no daemon switch. The bundled web app and inbound
federation are independent opt-ins. Either opens the shared TCP listener;
`listen` chooses its address. Outbound federation uses only the listed peers
and does not need an incoming port. A daemon that accepts a peer need not
dial it back.

New network credentials carry a verified browser or peer purpose, independent
of their label. With a coordinated upgrade, require one-time re-pairing
rather than guessing the purpose of old credentials. Preserve unrelated
state. The shared dotfiles must explicitly enable web and federation before
the fleet upgrade.

Rejected:
- A separate TCP enable switch, which can disagree with every consumer.
- Using a pairing's label to infer what its holder may access.
- A daemon policy for picker or browser presentation. Future clients can own
  their configuration; the daemon does not interpret their UI preferences.

This narrows the pairing decision in [ADR 0029](0029-the-browser-client-is-served-by-the-daemon-and-pairs-like-a-host.md).
The browser still uses the daemon's wire interface, pairing exchange, and
shared listener when enabled.
