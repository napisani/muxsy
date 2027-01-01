# The store

`internal/store` keeps everything a host's daemon knows that tmux does not, in
one SQLite database, `muxsy.db` in the state directory (`MUXSY_STATE_DIR`, else
`~/Library/Application Support/muxsy` or `~/.local/state/muxsy`)
([ADR 0024](../adr/0024-state-lives-in-sqlite-behind-repositories.md)).

Two packages split the work:

- `internal/store` holds the models (`Session`, `Pairing`, `Worktree`, …) and
  one small repository interface per aggregate (`Sessions`, `Pairings`,
  `Peers`, `UISettings`, `RepoTrust`, `Worktrees`, `Viewers`, `Waits`,
  `Agents`, `AgentEntries`, `Deliveries`, `Automations`). It imports no driver. The audit log
  (`audit.Log`) and the saved layouts (`restore.Snapshots`) are interfaces of
  the packages that use them.
- `internal/store/sqlite` implements all of them over `database/sql` with
  `modernc.org/sqlite`, with hand-written SQL, one file per aggregate. It is
  the only importer of the driver. `sqlitetest.Open` gives a test a database in
  a temporary directory.

Every repository call takes a `context.Context`. Callers with none, which are
engines running their own loops, bound the call with `storeTimeout`.

## Opening

`sqlite.Open` makes the state directory private to the user, then:

- refuses a file that belongs to another application (`application_id`) before
  it writes anything to it, and one from a newer muxsy (`user_version`);
- sets every pragma through the DSN (WAL, `synchronous=NORMAL`,
  `foreign_keys`, `busy_timeout`), so every connection has it;
- opens two pools over the file: a writer of one connection that begins
  transactions `IMMEDIATE`, and a reader pool (`query_only`), so reads never
  wait on a write;
- requires SQLite 3.51.3 or later, which fixes the WAL-reset corruption bug,
  and runs `PRAGMA integrity_check` on a database that already existed;
- migrates (below).

## Migrations

Forward-only scripts, `sql/migrations/NNNN_name.sql`, are embedded and numbered
from 1 without gaps. Each runs in one transaction with the bump of
`PRAGMA user_version`. Before migrating a database that has content,
`VACUUM INTO` writes `muxsy.db.vN.bak`. To change the schema, add the next
script; never edit one that has shipped.

## Guarantees

- **Durable before it returns.** A write is a transaction on the writer; a
  failed one leaves the database as it was.
- **A session is forgotten when told.** `Sessions.Mint` gives ids and keeps a
  session its caller does not list; `Forget` removes one, with its settings and
  its plugins' values.
- **Ids are not reused.** A short id, a pairing id, and the wait, send, agent
  and run counters only grow, even when the row they named is gone.
- **Whole-value saves diff.** The agents, delivery ledger and automations are
  held in memory by their engines and saved whole; their repositories write the
  rows whose JSON changed and delete the rows that are gone.
  `Deliveries.Save` takes the agents to save in the same transaction, because a
  send records the agent's turn counts as the baseline its turn is measured
  from.
- **Reads that must agree** run in one read transaction (`DB.inReadTx`), as a
  worktree and its sessions do.
- **Time** is an integer of Unix milliseconds. Tables are `STRICT`.
- **Private.** The directory and the files in it are this user's only
  (`internal/private`).

`muxsy daemon reset-state`, run with the daemon stopped, moves the database
aside with its `-wal` and `-shm` files, to a name with the time in it, and
starts empty.

## Tables

| Table | Holds | Written by |
| --- | --- | --- |
| `sessions` | each session's short id, its multiplexer identity (instance, id, creation time) and settings: category, alert, removal block, cached project, review and work | `daemon.Sessions`, enrichment |
| `ui_settings` | each client's own settings, by client name | `ui.set`; the daemon never reads them |
| `pairings` | hosts allowed to use this daemon over the network: label and token hash | `internal/auth` |
| `peers` | this daemon's token for each other host, and the ssh target it paired through | the relay |
| `agents` | the agent runs last seen, at most a second stale, with the marks a person set on them | the tracker, through `saveAgents` and every delivery step |
| `agent_entries` | stable agent IDs, provider conversation references, and reported working directories | the daemon, after admitting a report from an adapter |
| `viewers` | other hosts' clients attached to this host's sessions | `daemon.Viewers` |
| `sends` | every send and its state; finished ones kept 24 h | the deliverer, through `daemon.StoreBook` |
| `waits` | waits running, with their deadline, and lately decided ones | `agent.wait` |
| `worktrees`, `worktree_sessions` | each worktree muxsy made, adopted or was handed, by path, and the sessions linked to it | `internal/worktrees` |
| `repo_trust` | each trusted `.muxsy.lua`, by path: its hash and content | `repo.trust` |
| `automations`, `automation_states` | runtime automations, and every automation's next due time, pause, failures, sends and last 20 runs | the automations engine |
| `audit` | what agents did and every input; the newest 50000 entries of the last 90 days | `daemon.Server.audit` |
| `plugin_values` | JSON values by plugin, scope and key; Session values expire with the Session | Lua backend store, 256 KiB per value and 10,000 values or 32 MiB per plugin |
| `pinned_widgets` | the widgets pinned to this host's Home, each as JSON | `widget.pin`, `widget.unpin`, and document or state changes on Home |
| `layouts` | the layouts saved for a restore: `current` and `previous` | `restore.Saver` ([restore.md](restore.md)) |
| `counters` | the wait, send, agent and run counters | the repositories above |

Agents are observations, so they are saved a second after they change and
trusted only once an agent reports again. Delivery saves them with every send
step anyway (`StoreBook`): a restart must not restore older counts.

## Adding a table

1. Add the next migration script.
2. Add the model and a repository interface to `internal/store`, or to the
   package that uses it.
3. Implement it in `internal/store/sqlite`, with a test against
   `sqlitetest.Open`.
4. Hand it to the packages that need it in `cmd/muxsy/daemon.go` and
   `daemontest.DepsFrom`.
