# Only a person marks an agent

`agent.mark` sets the marks of ADR 0025: seen, snooze, unsnooze, settle,
unsettle, pin and unpin. Only a person may call it. An agent, a call another
host's daemon forwards for an agent, and a command muxsy runs for a hook or an
automation are refused with `CodeAgentCaller`, where the call arrives and
again where it is applied. It is the second method refused by caller, after
`agent.input` (ADR 0020): an orchestrator that marked its workers seen or
settled would silence the inbox of the person who has to read them. Allowing
it later is an addition; taking it back would break whoever used it. It has no
MCP tool.

A person is also seen to look. When a call is a person's at the daemon's own
socket (not an agent's, not a command muxsy runs, not over the network), the
daemon marks an agent seen:

- in the window a `session.switch` shows (the named window, else the session's
  active one), at that moment;
- that it is sent a message with `agent.send`, at that moment;
- that is answered with `agent.input`, as of the moment of the answer, so a
  turn it ends while the screen settles stays unread.

A call over the network, another host's daemon forwarding a switch or a send, or
a paired client, carries no provenance beyond the agent it names, and marks
nothing. That client marks with `agent.mark`, which is checked where it starts
and routed to the owning host. `seen` takes the time of what the client showed
(`through`, never later than now), so a result that arrived after the client drew
its row stays unread.

Nothing marks an agent seen because a terminal is attached to its session. An
attached terminal may be one nobody is watching, and the picker's own switch is
already counted. Typing in a pane directly, or moving between windows in
tmux, is not seen by muxsy; the agent stays unread until a client marks it.

Rejected:
- Letting any caller mark: the orchestration this protects is the reason muxsy
  has agents calling it.
- Marking seen from the attached clients the multiplexer reports: noise for a
  terminal nobody is at, and a guess a person cannot see or undo.
- A hook event for a mark: marks are a person's own bookkeeping, not an event an
  automation should react to.
