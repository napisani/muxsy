-- Widgets a person pinned to this host's Home. Each outlives the Session it
-- was pinned from. body is the widget as JSON.
CREATE TABLE pinned_widgets (
  id      TEXT PRIMARY KEY,
  body    TEXT NOT NULL,
  pinned  INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
