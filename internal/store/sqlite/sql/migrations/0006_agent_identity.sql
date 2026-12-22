-- An agent keeps a short ID across its runs, and where and when one last ran.
ALTER TABLE agent_entries ADD COLUMN short TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_entries ADD COLUMN session TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_entries ADD COLUMN session_name TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_entries ADD COLUMN seen_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_entries ADD COLUMN last_run TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_entries ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;

UPDATE agent_entries
SET short = 'g' || (SELECT COUNT(*) FROM agent_entries AS earlier WHERE earlier.id <= agent_entries.id);

INSERT INTO counters (name, value)
SELECT 'agent_entries', COUNT(*) FROM agent_entries WHERE true
ON CONFLICT (name) DO UPDATE SET value = excluded.value;

CREATE UNIQUE INDEX agent_entries_short ON agent_entries (short);
CREATE INDEX agent_entries_seen ON agent_entries (seen_at);
CREATE INDEX agent_entries_last_run ON agent_entries (last_run) WHERE last_run <> '';
