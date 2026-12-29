-- What was kept as GitHub's pull requests is kept as any host's reviews. The
-- answers cached in the old form are dropped, to be looked up again.
ALTER TABLE sessions RENAME COLUMN pull_request TO review;
UPDATE sessions SET review = '';
-- work is what the session's checkout holds that others may not have, as JSON.
ALTER TABLE sessions ADD COLUMN work TEXT NOT NULL DEFAULT '';
-- fork names the review a worktree's code came from, when that was a fork.
ALTER TABLE worktrees ADD COLUMN fork TEXT NOT NULL DEFAULT '';
UPDATE worktrees SET fork = 'pull request #' || fork_pr WHERE fork_pr > 0;
ALTER TABLE worktrees DROP COLUMN fork_pr;
