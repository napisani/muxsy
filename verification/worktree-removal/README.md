# Worktree removal

[`WorktreeRemoval.tla`](WorktreeRemoval.tla) models one removal, one daemon
restart, and a person who may open sessions in the checkout or edit it at
any time. Run it with `verify.sh worktrees`; the `muxsy-verify` skill's
worktrees reference lists the properties, guards and scope.

## History

- The sweep found that a restart deleted a line despite `--keep-line` and
  discarded a checkout a live session used. Both reproduced in
  `e2e/worktrees` and were fixed in `resumeRemoval`.
- The model then let a person act only while the daemon was down. Letting
  them act at any time found two more paths, both in normal removals: a
  session opened during the teardown loses its checkout (reproduced against
  the real daemon, Git and tmux), and an edit between Git's change check and
  the rename is discarded (not replayed).
- `Git.Remove` now moves the checkout aside first, then checks the moved copy
  for changes and, through `stillFree`, for sessions by either path, and puts
  it back if either is found (`TestASessionOpenedDuringTeardownKeepsTheWorktree`,
  `TestRemoveChecksTheMovedCheckoutAndPutsItBackOnARefusal`). Both paths
  are broken variants now. The promise is that a checkout is never deleted
  under a session or with edits; for the few milliseconds it is aside, a
  session's directory is briefly gone. A crash in that window leaves the copy
  aside, which the restart prunes from git and leaves on disk.
