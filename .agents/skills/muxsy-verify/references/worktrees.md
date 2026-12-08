# Worktree removal

muxsy removes a worktree on request or when its last session closes:
check for changes, mark it `removing`, close its sessions, tear it down,
move the checkout aside, check the moved copy for changes and sessions, then
put it back or delete it, and apply the line policy. A daemon restart resumes a
`removing` worktree.

## Properties

| Property | In plain words | Harm if broken | Config | Status |
| --- | --- | --- | --- | --- |
| `KeepRequestedLine` | A removal the caller asked to keep the line for keeps it, across a restart. | Unmerged commits on the branch are deleted. | `Removal` | holds |
| `RecoveryRespectsLiveSessions` | A restart never resumes a removal over a session using the checkout. | A session's directory vanishes under it. | `Removal` | holds |
| `NoDeleteUnderSession` | A checkout is never deleted while a session uses it, one opened during the teardown included. | A session's directory vanishes under it. | `Removal` | holds |
| `NoLostEdits` | A checkout with uncommitted edits is never deleted without force. | Uncommitted work is lost. | `Removal` | holds |

All in `worktree-removal/WorktreeRemoval`.

The checks run once the checkout is moved aside, where nothing reaches it by
its path: a session or edit by the old path lands before the move, and is
seen, or nowhere. The promise is about deleting: while the copy is aside, a
few milliseconds, a session's directory is briefly gone, and a crash then
leaves the copy aside on disk, pruned from git. An editor holding a file
open across the move can still write into the moved copy; not modeled.

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `resumeRemoval` reads the users and keeps a used checkout, or one whose users cannot be read | `TestARemovalResumedAtStartKeepsACheckoutASessionUses`; e2e `TestAnInterruptedRemovalPreservesTheLineAndAnyLiveWorktree` | `SkippedSessionCheck`: crash before the sessions close, a restart discards their checkout |
| `resumeRemoval` passes `repoconfig.Keep`, never the repo's default | e2e `TestAnInterruptedRemovalPreservesTheLineAndAnyLiveWorktree` | `LostLinePolicy`: crash mid-removal, the restart deletes the line |
| `Git.Remove` moves the checkout aside, then checks the moved copy for changes unless forced and with `stillFree` for sessions by either path, and puts it back on a refusal | `TestRemoveChecksTheMovedCheckoutAndPutsItBackOnARefusal`, `TestRemoveRefusesChangesUnlessForcedAndFreesThePathAtOnce`; e2e `TestASessionOpenedDuringTeardownKeepsTheWorktree`, `TestAWorktreeWithChangesOrAFailingTeardownIsKept` | `SessionDuringRemoval`, `EditBeforeMove`: checking at the path, then moving, deletes a session's checkout or an edit made in between |

Replay seams: an e2e worktree sandbox with a teardown command that waits
for a file (as `TestARemovalADaemonStopDroppedIsFinishedWhenItStarts` did),
`sandbox.StopDaemon` for a crash, and `s.Tmux` for a person's session.

## Scope

- One worktree, at most two sessions, one edit, one crash. The removal
  trigger is either path: a request or the last session closing.
- Not modeled: forced removal, a teardown or hook that fails or vetoes,
  supplied worktrees, the background `RemoveAll` of the moved checkout,
  merges, creation, and two repos.

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/worktrees/remove.go` | `Remove`, `remove`, `discard`, `stillFree`, `closeSessions`, `panes`, `users`, `Released`, `release`, `Reconcile`, `resumeRemoval` |
| `internal/worktrees/worktrees.go` | `setState`, `restoreState`, `drop` |
| `internal/vcs/vcs.go`, `internal/vcs/git/git.go` | `VCS.Remove`, `Git.Remove`, `Changes`, `DeleteLine` |
| `internal/lifecycle/remove.go` | `Manager.release` |
| `internal/daemon/daemon.go` | `Worktrees.Reconcile` at start |
