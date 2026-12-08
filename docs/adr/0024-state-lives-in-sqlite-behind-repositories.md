# State lives in SQLite, behind repositories

Everything the daemon keeps that its multiplexer does not, now `state.json`,
the audit log and the saved layouts, moves into one SQLite database in the
state directory. This is the move ADR 0008 expected once the state outgrew one
file: that file is rewritten whole on every change, holds no history and
cannot be queried, and a change across several sections is not atomic.

The shape follows what Syncthing and Memos do, and what PocketBase and others
report running with:

- **One database, one writer.** WAL mode, two `database/sql` pools over the
  same file: a writer pinned to one connection that begins transactions
  `IMMEDIATE`, and a reader pool. Every pragma is set through the DSN, so every
  connection has it. The daemon is the only process that opens the file
  (ADR 0002); a client reaches state through the API.
- **`modernc.org/sqlite` through `database/sql`.** Pure Go, so the Nix build and
  cross-compiling need no C toolchain. The driver must bundle SQLite 3.51.3 or
  later, which fixes the WAL-reset corruption bug, and the daemon runs
  `PRAGMA integrity_check` when it opens a database it did not create in this
  run.
- **Hand-written SQL.** A package `internal/store/sqlite` holds one file per
  aggregate, and the SQL in it. There is no code generator and no ORM: the
  schema is a few dozen columns, and the queries are short. sqlc supports
  SQLite and can be adopted if the queries sprawl.
- **Embedded, numbered, forward-only migrations**, run in one transaction each
  by a small runner on `PRAGMA user_version`, with `application_id` naming the
  file as muxsy's. A database newer than the binary is refused, as a newer
  `state.json` is today. Before a migration, `VACUUM INTO` keeps a backup.
- **Models and interfaces without SQL in `internal/store`.** `State`, `Read`
  and `Update(func(*State))` go: they copy a whole value, which suits a file
  and not a database. Each aggregate has a small repository interface in
  `internal/store`, and `internal/store/sqlite` implements them. There is no
  general transaction type: the one change that spans aggregates, a send step
  that also saves the agents' counts, is `Deliveries.Save`'s `alongside`
  argument, which writes both in one transaction.
- **Whole-value saves diff in the repository.** The agents, the delivery
  ledger and the automations are observed by engines that hold them in memory
  and save the whole value; their repositories write only the rows whose JSON
  changed, and drop the rows that are gone.
- **Conventions.** Tables are `STRICT`; enums are `CHECK`s; relations are
  foreign keys. Time is an integer of Unix milliseconds, never text. A counter
  such as the next short id is an `AUTOINCREMENT` rowid, so an id is never
  reused, with its `s` or `a` prefix and base only in the code that shows it.
  Opaque, nested observations, such as an agent's turns or a saved layout, are
  JSON columns until a query needs to look inside.
- **Every call takes a `context.Context`.** The daemon's store calls have none
  today; threading one through is the largest part of the change.

Nothing is imported from `state.json` or the audit log: an earlier import
shipped and every host has moved to the database, so the file store, its
migrations and its backups are deleted outright.

`daemon reset-state` moves the database aside, with its `-wal` and `-shm`
files, and the audit log's size-based rotation becomes a retention rule on its
table.

Rejected:
- One database for durable data and another for observations that rebuild
  themselves (agents, waits, viewers): `reset-state` could drop one only, but
  two files, two migrations and two pools buy that one convenience.
- `mattn/go-sqlite3`: the reference C build and extensions, but cgo in a Nix
  build and in every cross-compile, for nothing muxsy uses.
- `zombiezen`/`crawshaw`'s low-level API: a connection per goroutine and
  prepared-statement caching are real advantages, but `database/sql` is what a
  reader of Go expects, and the volume here does not need either.
- sqlc or an ORM now: a build step and a tool pin for queries a person can
  read in one screen, which Syncthing and Memos also write by hand.
- goose or golang-migrate: a dependency for a runner of sixty lines.
- Keeping the whole-`State` interface as a layer over tables: it would copy
  every row on every read to preserve a shape that exists only for the file.
