# The daemon mints short stable ids; names are aliases

Each host's daemon gives every session (`s4`) and agent (`a3`) a short id, kept
in its state file and mapped to tmux's own ids with the session's creation time,
so a reused tmux id is never mistaken for an old session. Sends (`m7`), waits
(`w2`), automation runs (`u12`) and pairings (`p1`) are numbered the same way.
Ids of other hosts are qualified: `supermicro/a3`. Callers may also use a
session's name; an ambiguous or stale name fails with its own error code rather
than guessing.

Ids survive renames and daemon restarts, so agents' scripts and waits keep
working. tmux ids (`$3`, `%12`) are kept out of addresses, matching the seam
(ADR 0007).
