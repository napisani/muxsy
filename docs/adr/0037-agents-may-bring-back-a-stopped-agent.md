# Agents may bring back a stopped agent

ADR 0036 kept resuming a stopped conversation a person's decision, and gave
agents no tool for it. An orchestrator then cannot pick up work it started
earlier: a worker that exited stays stopped until a person notices.
Resuming is easy to undo, since the resumed agent can be stopped or its
session closed, and it starts no new conversation. That is the line ADR 0013
draws for agents: they act with their user's rights, and the audit log
records what they did.

So people, agents and automations may call `agent.resume`, and agents get
`agent_resume` and `agent_stopped` over MCP. A send may also name an
identity (`g3`). It goes to the run that has the conversation open. A
stopped identity is refused unless the send says `wake`, which resumes it
with the message as its first prompt, the way a continuing automation already
does. The refusal keeps a typo or a stale id from opening a window nobody
asked for.

Answering dialogs and marking stay person-only (ADR 0020, ADR 0027).

Rejected:
- Waking on every send to an identity: a message to an old agent would open
  windows by surprise.
- Letting agents resume only what they started: ADR 0013 rejected guard
  rails of this kind.
