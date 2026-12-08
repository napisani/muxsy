# A person answers an agent's dialogs, through its screen

An agent waiting on an approval, a question or any dialog is answered by
`agent.input`: keys or text typed into its pane. muxsy reads no dialog's
options; the caller reads the screen (`agent.read`, the picker's answer mode)
and decides. Each input names the hash of the screen the caller saw, and
returns the hash of the screen it left, which the next input names, so a key
never lands on a screen nobody saw: a dialog that changed, or a composer
back once the dialog closed. On tmux the hash check and the keys are one
step of the multiplexer (`mux.Guarded`), so the screen cannot change
between them. An input waits for the screen to stand still
before it answers. The agent must still wait on someone; a dialog no report
names counts, as `blocked`, once the agent's screen stands still in a turn or
shows a dialog between turns.

Only a person may call it, never an agent nor a command muxsy runs for a
hook or automation. It is the first method muxsy refuses by caller,
amending ADR 0013: an orchestrator that answered its workers' dialogs could
approve what their permission settings leave to a person. An agent can still
type into a pane with tmux itself; the refusal keeps muxsy from being the
easy way, and every input, a person's too, is in the audit log, with the
keys it named and only how many characters it typed. Messages are
untouched (ADR 0011): `agent.send` still never answers a dialog.

Keys through the screen work the same for every agent, plugin and dialog,
with nothing to keep in step with their upgrades. The cost is that a caller
must read a screen, and that `blocked` is a guess, flagged up to a poll late
and cleared once the agent's screen moves by itself or it reports.

Rejected:
- Reading each agent's dialogs into questions and options: a parser per
  program and dialog, broken by each upgrade.
- An MCP tool for agents to ask through: they ask in their replies.
- Answering through agents' hooks, such as a permission decision: per agent,
  and a hook that waits hides the agent's own dialog.
- Letting agents answer questions but not approvals: `blocked` cannot tell
  which a dialog is.
