# Attention is derived from the agent, and a person's marks live on it

An inbox lists the agents that want a person: one that asks, one whose turn
failed, one that finished since it was last looked at. muxsy derives that for
every tracked agent as its **Attention**: a status (`needs_you`, `unread`,
`working`, `idle`, `snoozed`, `settled`) and a reason (`asking`, `failed`,
`finished`, `exited`). The derivation is a pure function of the agent's record
and the time (`Agent.Attention`), and the status is never stored.

What a person sets is five **marks**, kept on the agent's own record and saved
with it: when it was seen, settled and snoozed, until when it is snoozed, and
whether it is pinned. Each is a time compared with `Agent.Since`, when the
agent last changed state, so marking edits no state:

- an agent that asks is `needs_you`; one whose last turn errored is too, until
  seen;
- one that came to rest after a turn that ended well, or exited, since it was
  seen is `unread`; every such turn counts, whoever started it, and a turn the
  person aborted does not;
- a snooze hides an agent until its time, unless it asks or fails again after
  the snooze began; a settle hides it until it next changes state, and never
  hides one that asks;
- the status of a snoozed agent comes back by itself at the time, since the
  daemon's next poll derives it again.

The unit is the agent's record, which the tracker already ties to the agent's
own session id: a new session id in a pane (`/clear`), a closed pane, or an
agent restore starts again, begins unmarked. An item lives only while its agent
does; nothing is kept for one that is gone.

Rejected:
- A table of conversations or inbox items: a second record to bind to the live
  agent, to prune and to migrate, for state that has no use once the agent is
  gone.
- Storing the status: a snooze ending would write it on a poll, and the stored
  value could disagree with the agent.
- Counting only turns a person started: it needs the origin of every turn from
  the delivery ledger, and hides a worker's result its person may want. The
  record of which agent spawned which is the lever for later.
- Keeping marks after the agent is gone, so a restore keeps a pin: a table
  keyed by the agent's session id, which can be added without changing this.
