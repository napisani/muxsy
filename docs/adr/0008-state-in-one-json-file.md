# The daemon keeps its state in one JSON file, for now

Superseded by [ADR 0024](0024-state-lives-in-sqlite-behind-repositories.md).

Everything the daemon knows that tmux does not lives in `state.json` in its
state directory:
- the short ids it minted, and each session's category, alert and removal block;
- client UI settings, pairings and peer tokens;
- agents, sends and waits;
- worktree records, repo trust;
- runtime automations and every automation's runs.

Each change rewrites the file durably (a temporary file, fsync, rename), and a
damaged file is refused rather than trusted. Nothing is kept in tmux options:
the same store works on any multiplexer, and there is no option namespace to
manage.

Callers depend on `store.Store`, not the file, so SQLite or another backend can
replace it. That is the expected move once the state outgrows one file: each
change rewrites the whole file, which is fine at hundreds of panes and keeps no
history or queries. The audit log is a separate rotated file (ADR 0013).
