DELETE FROM pairings;
ALTER TABLE pairings ADD COLUMN kind TEXT NOT NULL DEFAULT 'peer' CHECK (kind IN ('browser', 'peer'));
