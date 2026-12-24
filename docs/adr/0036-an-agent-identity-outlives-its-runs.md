# An agent identity outlives its runs

Amended by ADR 0037: agents and automations may resume a stopped agent.

An Agent (`a3`) is one run of a program in a pane. Its conversation is what
a person cares about across runs: after a restart, a restore, a crash or a
clean exit, they want the same work back. The host now remembers each
resumable conversation as an agent identity with a short ID, `g3`, and each
run reporting it carries that ID as `identity`.

Runs keep their own IDs. Sends, Waits, marks other than a pin, and the audit
log name runs, so a delayed delivery or a script waiting on `a3` can never
reach a different process that happens to continue the conversation. A pin
is a person's statement about the work, so it moves with the identity.

An identity is a conversation, not a slot that can change conversations.
Starting fresh in its place is a new identity; muxsy cannot tell that two
conversations are "the same agent" without an adapter saying so.

Resume starts a new run in the directory the conversation ran in, in a new
window of its last session, or a new session of that name if the session is
gone. It refuses while a run has the conversation open, rather than starting
a second process on one conversation. Stopped identities are listed, not
pushed: `agent.stopped` is read on demand, bounded to the last 7 days and 50
per host, so the event stream and session mirror are unchanged.

Automations choose explicitly. `target.continue_conversation = true` keeps
one identity across runs and resumes it when stopped; without it a session
target prompts whichever agent runs there, starting a fresh one when none
does, and `target.new` starts a new session per run. Continuing needs a
session target on the automation's own host.

Agents get no new MCP tool for resume: reviving another agent's conversation
is a person's decision, and `agent_spawn` covers starting new work.
