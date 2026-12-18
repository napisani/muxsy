# Saved layouts

The daemon saves the multiplexer's layout as it changes and, when the
multiplexer restarts, pins the last run's layout for `muxsy restore`.

## Properties

| Property | In plain words | Harm if broken | Model, config | Status |
| --- | --- | --- | --- | --- |
| `PinBelongsToPreviousBoot` | The pinned layout is the previous run's, even when a capture begun before the restart finishes after it. | `muxsy restore` brings back the wrong sessions, and the real ones are lost. | `layout-pin/LayoutPin`, `Pin` | holds |

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `saveLayout` serializes captures and timestamps each when it begins; the saver ignores one older than the newest it has seen | `TestALateCaptureCannotReplaceThePinFromThePreviousBoot` | `LateCapture`: the old run's capture lands after the new run's layout is saved and pins it |
| Background `Saver.Keep` saves no empty layout, and only one that stood still for the settle time on one boot | `TestAnEmptyServerOrNoServerSavesNothing`, `TestAChangeThatDoesNotStandStillIsNotSaved`, `TestALayoutSeenOnAnotherBootStartsItsWaitAgain`, `TestARestartedServerPinsTheLastLayoutAndCannotOverwriteIt` | none modeled |
| `Saver.Checkpoint` saves the remaining layout after a successful, explicit removal | `TestRestoreKeepsTheLastOpenSessionsAfterRemoval`, `TestRestoreDoesNotBringBackAnExplicitlyClosedLastSession` (e2e) | none modeled |

## Scope

- Two boots, one late capture. The model tracks which boot owns the saved slot, not the contents of the layout.
- A capture crossing a restart is rejected by the daemon's boot ID read before and after reading the topology.
- Not modeled: `restore.Run` racing a person who creates a session of a
  saved name (tmux refuses the duplicate, so the saved one is reported
  failed), and two restores (`Server.restoring` serializes them).

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/restore/saver.go` | `Saver.Keep`, `Saver.Checkpoint` |
| `internal/daemon/restore.go` | `saveLayout`, `restoreRun` |
| `internal/daemon/daemon.go` | `removeSession` |
| `internal/store/sqlite/layouts.go` | `Save`, `Pin`, `Current`, `Previous` |
