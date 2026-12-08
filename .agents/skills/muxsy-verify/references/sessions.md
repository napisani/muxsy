# Session removal

A removal refuses a blocked session, hands the asking client off, runs the
`session.removing` hooks (any may veto), checks the block again, parks
other hosts' viewers and kills the session.

## Properties

| Property | In plain words | Harm if broken | Model, config | Status |
| --- | --- | --- | --- | --- |
| `VetoKeepsSession`, `ObservedBlockKeepsSession` | A veto, or a block the final check sees, keeps the session. | A session someone protected is killed with its work. | `session-removal/SessionRemoval`, `Removal` | holds |
| `BlockAtKillKeepsSession` | A session blocked when it would be killed is kept: a block set during a removal lands before its final check or after the kill. | Same. | `session-removal/SessionRemoval`, `Removal` | holds |

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `Manager.kill` checks the block again under `lifecycleMu`, after the hooks | `TestASessionBlockedDuringItsRemovingHookIsKept` | `BlockDuringHook`: a block set during the hooks is ignored |
| `Server.setSession` sets `remove-blocked` through `Manager.HoldKills`, under the lock `Manager.kill` holds from its final check to the kill | `TestABlockSetDuringAKillWaitsForIt` | `BlockAfterCheck`: a block set after the final check is ignored |
| `Manager.remove` checks the block before the client handoff; a hook's veto stops it | `TestSessionRemovalBlockRefusesBeforeClientHandoff`, `TestARemovalRefreshesAndReportsItsHooksVeto` | covered by `Removal` |

Replay seams: `internal/lifecycle` tests' `fakeHooks.during` (runs while
an event's hooks run), and a `Viewers` fake whose `Park` runs between the
final check and the kill.

## Scope

- One session, one removal, one person setting a block.
- Not modeled: two removals of one session (`reserveAndHandoff` refuses
  the second), the asking client's handoff, viewers switching between
  parking and the kill (`Viewers.Reconcile` parks them later), and the
  worktrees a removal releases (see worktrees).

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/lifecycle/remove.go` | `Manager.Remove`, `remove`, `checkRemovalBlock`, `kill`, `reserveAndHandoff`, `HoldKills` |
| `internal/daemon/daemon.go` | `Server.setSession` |
| `internal/daemon/sessions.go` | `Sessions.Set` (`remove-blocked`), `RemovalBlocked` |
