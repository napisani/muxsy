# Every host runs a daemon, and each relays all the others

Each machine runs its own muxsy daemon, the authority for that machine's tmux
sessions and agents. Each daemon also holds one link to every other host in
init.lua's `hosts` list and merges their sessions into the list it serves. A
client talks only to its own host's daemon and still sees every host. A host
without a daemon is not reachable; there is no plain-ssh fallback.

Relaying is one hop. A link asks its peer for that peer's own sessions only,
and never forwards what it received from a third host, so every pair of hosts
is linked twice, once from each end. This is a full mesh: servers keep working
while laptops sleep, there is no hub to lose, and any machine shows the same
sessions under the same addresses. It grows as n·(n−1) links, which suits a
dozen machines.

Rejected:
- One daemon per machine reaching other hosts over plain ssh: two code paths,
  and a remote scan cache with its own limits.
- Each client connecting to every host's daemon itself: puts ssh on the picker's
  open path and repeats every reconnect in every client.
- A hub host that relays everyone: a single point of failure.

See `docs/architecture/hosts.md`.
