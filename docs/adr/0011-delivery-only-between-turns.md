# Messages are typed into the pane only between turns, never twice

`agent.send` queues a message and returns its id. The deliverer types it into
the agent's pane only when the agent is settled (or not yet reported, as a
just-spawned agent is), with no dialog on screen and
nothing half-typed in its composer; until then the send is `held`. It pastes,
presses Enter as a separate step, and confirms the agent started a turn. Every
step is saved before it touches the pane, so a daemon that dies mid-paste leaves
the send `indeterminate`. An indeterminate send is never typed again, since it
may have landed. Later sends for the same agent are held: a delayed report
for the indeterminate send could otherwise confirm a different one, until the
agent has begun and ended a turn since it: by then any report it owed has
landed. A rest alone is not enough, since the report may still be on its
way. Without that release a long-lived agent, such as one woken by
automations, took no message again after a single unconfirmed paste. A new
agent can take new sends sooner; the old sends are not redirected. A wait reports
a question apart from a finished turn.

A person may also dismiss an indeterminate send, which releases the hold at
once. A paste that never landed starts no turn, so without this the queue waits
until someone types in the pane. It stays `indeterminate` and is never typed
again. The accepted risk: a report it still owes, arriving after the dismissal,
could confirm the next send. Agents cannot dismiss, since the judgement rests on
reading the screen.

The deliverer checks the screen again after saving `submitting` so a draft
or dialog that appeared during the save holds the message. On a multiplexer
with guarded writes (tmux), that check and the paste are one step of the
multiplexer, so no drawn draft can slip between them. A key the agent has
read and not yet drawn still can: the terminal shows nothing of it.
Refusing to retry an unclear paste avoids typing the same prompt twice. The
terminal is the only channel to agents, so every program is reached the same
way.

A dialog is answered on purpose, by a person, with `agent.input` (ADR 0020).

Rejected:
- Refusing sends to a busy agent.
- Typing at once, as workmux does, with no check and no receipt.
- Typing into a running turn (steering): left to a program that supports it,
  and none is wired yet.
