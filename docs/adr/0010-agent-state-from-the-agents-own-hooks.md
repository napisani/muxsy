# Agent state comes from each agent's own hooks

Each agent program reports its turns through its own extension point: hooks for
Claude Code and Codex, which run `muxsy internal agent-event`, and an extension
for Pi, which posts to the daemon's socket itself. The daemon believes a report only when
the reporting process runs in the pane it names. Screen reading fills only what
hooks cannot report, such as a Claude turn interrupted or an action denied, and
every state records its source (`hook`, `screen`, `liveness`, `started`). A
process that disappears is seen exiting by liveness checks.

Hooks get the real end of a turn and a question apart from an approval, where
screen-only detection guesses. The cost is an adapter per program to keep in
step with its upgrades. muxsy prints each adapter (`muxsy agent adapter
pi|claude|codex`) and installs none; dotfiles-nix merges them into each agent's
config.

Agent-specific knowledge lives only in that agent's package,
`internal/agents/{claude,codex,pi}`, behind the interfaces in
`internal/agents/program.go`, and in `e2e/agents/...` for the fakes. Code
elsewhere asks an interface and never branches on an agent's name.

Rejected:
- Reading state from the screen alone: prose questions and silent work defeat it.
- An installer that edits each agent's user config.
