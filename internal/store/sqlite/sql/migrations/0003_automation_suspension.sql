CREATE TABLE automation_suspension (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  disabled_at_ns INTEGER NOT NULL
) STRICT;
