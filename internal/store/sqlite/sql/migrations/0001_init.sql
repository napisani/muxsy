CREATE TABLE sessions (
  no             INTEGER PRIMARY KEY AUTOINCREMENT,
  instance       TEXT NOT NULL,
  mux_id         TEXT NOT NULL,
  created        TEXT NOT NULL,
  category       TEXT NOT NULL DEFAULT '',
  alert          TEXT NOT NULL DEFAULT '',
  remove_blocked TEXT NOT NULL DEFAULT '',
  project        TEXT NOT NULL DEFAULT '',
  pull_request   TEXT NOT NULL DEFAULT '',
  UNIQUE (instance, mux_id)
) STRICT;

CREATE TABLE pairings (
  no         INTEGER PRIMARY KEY AUTOINCREMENT,
  label      TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  created    INTEGER NOT NULL
) STRICT;

CREATE TABLE peers (
  host   TEXT PRIMARY KEY,
  token  TEXT NOT NULL,
  target TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE ui_settings (
  client TEXT NOT NULL,
  key    TEXT NOT NULL,
  value  TEXT NOT NULL,
  PRIMARY KEY (client, key)
) STRICT, WITHOUT ROWID;

CREATE TABLE repo_trust (
  path    TEXT PRIMARY KEY,
  hash    TEXT NOT NULL,
  content TEXT NOT NULL DEFAULT ''
) STRICT, WITHOUT ROWID;

CREATE TABLE worktrees (
  path         TEXT PRIMARY KEY,
  repo         TEXT NOT NULL,
  repo_root    TEXT NOT NULL,
  name         TEXT NOT NULL,
  line         TEXT NOT NULL DEFAULT '',
  base         TEXT NOT NULL DEFAULT '',
  origin       TEXT NOT NULL CHECK (origin IN ('made', 'adopted', 'supplied')),
  created_line INTEGER NOT NULL DEFAULT 0,
  profile      TEXT NOT NULL DEFAULT '',
  state        TEXT NOT NULL CHECK (state IN ('creating', 'setting_up', 'ready', 'setup_failed', 'merging', 'removing', 'kept')),
  reason       TEXT NOT NULL DEFAULT '',
  instance     TEXT NOT NULL DEFAULT ''
) STRICT, WITHOUT ROWID;

CREATE TABLE worktree_sessions (
  path   TEXT NOT NULL REFERENCES worktrees (path) ON DELETE CASCADE,
  mux_id   TEXT NOT NULL,
  position INTEGER NOT NULL,
  PRIMARY KEY (path, mux_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE viewers (
  id         TEXT PRIMARY KEY,
  pid        INTEGER NOT NULL,
  session    TEXT NOT NULL,
  registered INTEGER NOT NULL,
  missing    INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;

-- What an engine counts in memory is saved here, so a restart goes on from it.
CREATE TABLE counters (
  name  TEXT PRIMARY KEY,
  value INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Observations keep what a query looks at in columns, and the rest as JSON.
CREATE TABLE agents (
  id   TEXT PRIMARY KEY,
  body TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE sends (
  id   TEXT PRIMARY KEY,
  body TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE waits (
  id       TEXT PRIMARY KEY,
  send     TEXT NOT NULL DEFAULT '',
  agent    TEXT NOT NULL DEFAULT '',
  turn     TEXT NOT NULL DEFAULT '',
  deadline INTEGER NOT NULL,
  answer   TEXT NOT NULL DEFAULT '',
  answered INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;

CREATE TABLE automations (
  name TEXT PRIMARY KEY,
  spec TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE automation_states (
  key  TEXT PRIMARY KEY,
  body TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE audit (
  no     INTEGER PRIMARY KEY AUTOINCREMENT,
  at     INTEGER NOT NULL,
  agent  TEXT NOT NULL,
  kind   TEXT NOT NULL,
  pane   TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT '',
  error  TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX audit_at ON audit (at);
CREATE INDEX audit_agent ON audit (agent, at);

CREATE TABLE layouts (
  slot     TEXT PRIMARY KEY CHECK (slot IN ('current', 'previous')),
  boot_id  TEXT NOT NULL,
  taken_at INTEGER NOT NULL,
  body     TEXT NOT NULL
) STRICT, WITHOUT ROWID;
