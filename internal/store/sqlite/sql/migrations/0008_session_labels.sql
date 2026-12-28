-- A person's key=value labels on a session, as a JSON object.
ALTER TABLE sessions ADD COLUMN labels TEXT NOT NULL DEFAULT '';
