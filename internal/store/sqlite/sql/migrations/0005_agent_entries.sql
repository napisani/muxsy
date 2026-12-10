CREATE TABLE agent_entries (
  id           TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
  kind         TEXT NOT NULL CHECK (kind <> ''),
  conversation TEXT NOT NULL CHECK (conversation <> ''),
  transcript   TEXT NOT NULL DEFAULT '',
  dir          TEXT NOT NULL DEFAULT '',
  UNIQUE (kind, conversation)
) STRICT, WITHOUT ROWID;
