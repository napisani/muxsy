-- Values a plugin's backend keeps, for the host or, with a session, for as
-- long as that session is there.
CREATE TABLE plugin_values (
  plugin  TEXT NOT NULL,
  session INTEGER REFERENCES sessions (no) ON DELETE CASCADE,
  key     TEXT NOT NULL,
  value   TEXT NOT NULL
) STRICT;

CREATE UNIQUE INDEX plugin_values_key ON plugin_values (plugin, coalesce(session, 0), key);
CREATE INDEX plugin_values_session ON plugin_values (session);
