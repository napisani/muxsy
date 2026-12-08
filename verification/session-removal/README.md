# Session removal blockers

[`SessionRemoval.tla`](SessionRemoval.tla) checks that a session removal
honors a hook's veto and a removal block, whenever the block is set. Run it
with `verify.sh sessions`.

| Configuration | Result |
| --- | --- |
| `Removal.cfg` | Pass: a veto or a block keeps the session. |
| `BlockDuringHook.cfg` | Breaks without the second check after the hooks. |
| `BlockAfterCheck.cfg` | Breaks if setting a block did not wait for a kill under way. |

## History

- A block set during the hooks was ignored; `Manager.kill` now checks again
  (`TestASessionBlockedDuringItsRemovingHookIsKept`).
- A block set between that check and the kill was ignored. Setting
  `remove-blocked` now goes through `Manager.HoldKills`, under the removal
  lock, so it lands before the check or after the kill
  (`TestABlockSetDuringAKillWaitsForIt`).
