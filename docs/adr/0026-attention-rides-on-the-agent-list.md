# Attention rides on the agent list

A client gets an agent's Attention on `api.Agent`, in the `Agents` of
`session.list`, of `list.changed` and of a peer's `host.changed`, as it gets
the agent's state. There is no inbox method, no inbox event and no second
sequence to resume: a daemon derives each agent's Attention where it lists the
agent, and the relay passes another host's on, dropping the Attention of one
whose status this build does not know and clearing a reason it does not know.

Attention holds statuses and times only, never a duration, so `api.Diff` says
nothing while nothing changes, and says one thing when a snooze ends.

It holds no text. A client that shows what the agent said reads it with
`agent.read` and `last_reply`, routed to the host that owns the agent, as the
picker's reply preview does.

What every client shares is `present.Inbox`: the agents of a `SessionList`
joined to the sessions that show their panes, grouped by status, pinned first
and newest first. A client that lists agents differently has a reason to, and
the daemon's statuses are what it starts from.

A peer older than this protocol (3.11) sends no Attention; `present.Inbox`
places its agents by their state, and `agent.mark` is refused for them.

Rejected:
- An `inbox.*` API with its own events: cleaner for a client that reads only
  the inbox, such as a menu-bar app, but a second family of methods, a relay
  path and a sequence to keep in step. Nothing here prevents adding it later
  over the same derivation.
- A snippet of the agent's reply in Attention: up to a line more on every agent
  in every event, and a rule for picking the question that each program's reply
  would test.
- A call that returns many agents' snippets at once: a second call after every
  change, for the rows a client shows.
