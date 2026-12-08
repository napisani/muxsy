# Agents have their user's rights, and an audit log records what they did

Any process of yours that reaches the socket can do anything, as with tmux
itself. An agent may send to, read, spawn, remove and automate anything,
including sessions it did not start. The daemon records each call an agent makes to a
method marked `Audited`: everything that acts (sends, spawns, removals,
worktree and automation changes) and reads of another agent's screen or a
session's pane; listings and status checks are not recorded, here or
forwarded from another host, in the `audit` table of its database ([ADR 0024](0024-state-lives-in-sqlite-behind-repositories.md)): one row per action, the newest 50000 of the last 90 days kept. `muxsy agent log` filters it.

Nothing needs tracking or enforcing, and orchestration never hits a refusal.
The cost is accepted: one wrong alias and an agent removes your working session,
and the log explains a mistake after the fact rather than preventing it.

Amended by ADR 0020: an agent may not answer another agent's dialogs, and a
person's answers are in the log too.

Rejected:
- Guard rails that let agents remove only what they spawned.
- A Lua policy hook deciding each call.
