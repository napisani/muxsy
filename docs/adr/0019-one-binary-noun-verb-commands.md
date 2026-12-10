# One binary, with noun-verb commands

muxsy is one binary: the daemon, the picker, the CLI, the MCP server and the
commands tmux, ssh and agent hooks run. One name and one version per host keeps
a fleet's versions easy to compare, and one package to install.

`tui`, `daemon`, `web`, `restore` and `doctor` can run without a verb. `doctor` checks
every noun at once, so it belongs to none, and it is the name people try
first. Everything else is a verb under the noun it acts on: `session`, `agent`, `host`, `repo`, `worktree`,
`automation`, `config`. Commands only tmux, ssh and hooks run sit under
`internal`, listed in root help so integrators can discover them. New commands follow the same shape, and no aliases are kept for old
names.
