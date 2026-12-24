-- Who started an agent's conversation, and the labels it carries across runs.
ALTER TABLE agent_entries ADD COLUMN initiator_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_entries ADD COLUMN initiator_id TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_entries ADD COLUMN labels TEXT NOT NULL DEFAULT '{}';
