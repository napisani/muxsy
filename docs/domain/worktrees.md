# Repos and worktrees

A **Repo** is a source-controlled codebase with a main checkout on one Host;
any directory of it, or of its worktrees, names it. A **Worktree** is another
working copy of a repo in a directory of its own, on a **Line** (with Git, a
branch). The Repo File, `.muxsy.lua`, holds the repo's worktree settings and
is read only while its content matches what the user trusted.

## Origins

| Origin | Made by | muxsy sets it up, tears it down and removes it |
| --- | --- | --- |
| made | muxsy | yes |
| adopted | made elsewhere, taken over with `worktree adopt` | yes |
| supplied | a `worktree.creating` hook, which returned its path | never |

## Lifecycle

```mermaid
stateDiagram-v2
  [*] --> creating: worktree.create
  creating --> [*]: checkout or file copy fails (rolled back)
  creating --> setting_up: checked out, files copied, setup to run
  creating --> ready: checked out, no setup
  setting_up --> ready: setup succeeded
  setting_up --> setup_failed: setup failed, or its session went
  setup_failed --> setting_up: muxsy worktree setup
  ready --> setting_up: muxsy worktree setup
  kept --> setting_up: muxsy worktree setup
  ready --> merging: worktree.merge
  kept --> merging: worktree.merge
  merging --> ready: merged and kept, or the merge failed
  merging --> removing: merged; removed after
  ready --> kept: removal asked, but it has changes
  setup_failed --> kept: removal asked, but it has changes
  ready --> removing: worktree.remove, or its last session removed
  setup_failed --> removing: worktree.remove, or its last session removed
  kept --> removing: removed again, or forced
  removing --> kept: a hook keeps it, or teardown fails
  removing --> [*]: discarded; line policy applied
```

**Changes** are uncommitted edits or untracked files: what discarding the
working copy would lose. Commits not yet pushed are not changes, since the
line keeps them. A removal checks for changes before it starts, and again
once the checkout is moved aside, where nothing reaches it by its path; a
forced one skips both. A session found in it then, by either path, keeps it
too, so a session opened during the teardown keeps its checkout. A worktree kept by a removal nobody waited on, such as
one started by its last session closing, shows `kept` with its reason in
`muxsy worktree list`.

A daemon that stops mid-way settles the state on its next start: a creation
whose checkout exists becomes `setup_failed`, one with nothing on disk is
dropped, and `merging` returns to `ready`. An interrupted removal finishes
only if the daemon can confirm that no live session is using the worktree.
Recovery keeps the line; the caller's line policy does not survive a restart.

## Invariants

- **Trust first.** Nothing a repo supplies runs until the user has trusted that
  exact file content on that host. A changed file is untrusted again.
- **Never forced by default.** muxsy never removes a repo's main checkout and
  never removes a worktree with changes unless forced. It deletes a line with
  unmerged work only under the `delete` policy: the repo's `on_remove_line =
  "delete"`, `--delete-line --force`, or after a squash merge, whose line is
  unmerged by nature.
- **Teardown before removal.** Teardown runs only when the worktree is about
  to be removed, and a failing teardown keeps it.
- **Supplied stays untouched.** A supplied worktree is never set up, torn down
  or removed by muxsy.
- **Nothing half made.** A creation that fails while checking out, copying
  files or starting its agent rolls back the checkout, a line muxsy created,
  and the record. A session that will not open leaves a worktree being set up
  `setup_failed`, to be set up again.
- **Setup before the agent.** An agent in a worktree under setup starts, and
  gets its first prompt, only after setup succeeds.
- **Fork PR setup is opt-in.** A fork PR worktree starts only a shell or an
  explicitly requested agent until the user approves setup. Muxsy does not
  launch configured layout panes or copy files before that approval.
- **No repo code from git.** A repository's own git hooks never run.
- **Merge never switches a line and never commits.** A worktree with changes
  is refused; a target checked out nowhere is merged in a temporary worktree.
  A failed merge leaves the target where it was; a rebase conflict is left in
  the source worktree.
- **Ownership.** A worktree belongs to one repo. A session may use several
  worktrees, and a worktree several sessions; removing a worktree's last
  session removes the worktree.

## Line policy on removal

`keep` leaves the line; `delete_merged` deletes it when merged into the base;
`delete` deletes it, merged or not. The repo's `on_remove_line`
sets the default, and a removal may override it. A squash-merged line has
commits its base lacks, so `delete_merged` keeps it.
