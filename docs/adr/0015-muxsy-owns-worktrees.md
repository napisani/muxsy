# muxsy owns worktrees, configured by a trusted .muxsy.lua

muxsy makes, sets up, merges and removes worktrees itself (`internal/worktrees`),
replacing workmux. A repo's settings live with the repo in `.muxsy.lua`:
- the worktree directory and base, and the files to copy;
- setup and teardown commands, merge settings and profiles;
- `prepare_layout`, the hook that lays out the worktree's session.

The file is code the repo supplies, so muxsy reads it only once the user has
trusted its exact content on that host. A changed file must be trusted again.
It is evaluated in a Lua state that can compute its table and nothing else.
Setup runs in a pane of the worktree's session, where its output is visible,
and an agent's first prompt waits until setup succeeds.

Git runs only in `internal/vcs/git`, behind the `vcs.VCS` interface, phrased in
Repo, Worktree and Line terms, with Git as its only implementation. It runs none
of a repository's git hooks.

Rejected:
- Keeping workmux behind muxsy hooks: two tools, two records of each worktree,
  and repo hooks run without asking.
- Repo lifecycles in the user's init.lua: settings could not travel with the repo.
- A source-control plugin registry before a second system exists.
