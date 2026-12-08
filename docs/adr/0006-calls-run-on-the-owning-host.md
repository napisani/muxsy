# Every call runs on the daemon of the host it concerns

The daemon of the host where a session, agent, repo, worktree or automation
lives decides, validates and acts, with its own paths, config, trust and tmux.
Any other daemon only routes. Each method is declared once in
`internal/daemon/methods.go` (all but `events.subscribe` and `pair.revoke`,
which answer with a follow-up on the connection): how its params decode, which host it targets
(a `host` field, or an address such as `supermicro/a3`), its timeout, whether it
changes the session list and whether an agent's call is audited. One dispatcher
reads the declaration and answers locally or forwards to the peer.

A peer that does not serve a method, or whose protocol is older than the params
need, is refused with an error naming the host and what to upgrade, never sent
a silently reduced call. An unknown host is code 1005, an unreachable one 1011,
and a too-old one 1001 with a message naming the host. Addresses of other hosts' agents, sends and waits come back
qualified (`host/id`); paths stay the owning host's.

This replaced per-method forwarding written by hand, and made repos, worktrees,
spawns and automations reachable on every linked host.
