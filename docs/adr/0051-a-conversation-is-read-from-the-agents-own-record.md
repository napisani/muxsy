# A conversation is read from the agent's own record

Text view shows the conversation, not only the last reply. muxsy reads it from
where the agent keeps it: a session file, or for OpenCode its own `api` command.
Each agent's package turns its records into **turns**, a prompt with the steps
and the answer that came of it, and nothing outside it knows the format.
`agent.history` answers on the agent's own host and stores nothing.

The records are the programs' own, and an update can change them. So a reader
skips what it does not know, and an agent with an answer but no conversation is
reported as unreadable, with its last reply in its place. Nothing is guessed
from prose or from the screen.

A file is read from its end, a page at a time, because files of hundreds of
megabytes exist. A record names its parent in Pi's and Claude's files, and
following it leaves out a prompt that was taken back.

Rejected:
- Reading the terminal: it is wrapped, redrawn and cut to its scrollback.
- A copy in muxsy's database: a second store of private text to keep in step.
- OpenCode's database: its schema is private, while its command is an interface.
- Sending messages from the OpenCode plugin as they come: it knows nothing of
  what was said before it was installed.
