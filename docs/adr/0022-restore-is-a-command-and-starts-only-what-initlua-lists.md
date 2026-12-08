# Restore is a command, and starts only what init.lua lists

`muxsy restore` rebuilds the sessions in the pinned snapshot on its host. It
runs only when asked: the daemon never creates a session on its own, so a
restart cannot add sessions to a server you are already using. An opt-in
setting that restores on a new boot can be added without changing what the
command does.

A saved session whose name is live is skipped and reported, and the rest are
rebuilt, so a second run skips what the first made and never touches live work.
A session gets a new short id (ids are never reused); its category and removal
block are copied.

Every pane comes back as a shell in its saved directory unless its key is in
`restore.programs` in `init.lua`. An agent kind (`claude`, `codex`, `pi`) maps
to `true` and resumes on the conversation muxsy last saw in it; any other
program name maps to the command typed into the pane's shell. No agent
restarts unless it is listed. A conversation that cannot be resumed (none
known, or its session file gone) leaves a shell and a line in the report,
never a fresh agent: you asked for the old conversation.

The table is keyed by name, so two panes running one program share a rule, and
a program is matched by its name, not its arguments. muxsy never runs a command
you did not write, and never infers one from a process.

Rejected:
- Resuming agents without a list: a restore would start paid, long-running
  agents nobody chose to restart.
- Rerunning each pane's recorded command line: reruns one-off commands, and
  loses the environment, aliases and shell state the line depended on.
- Ordered match rules in Lua: more precise, but a rule engine and a pane type
  exposed to Lua for a table most people write in a few lines.
- Refusing unless the server is empty: one stray session after a reboot
  would block the whole restore.
