# Pure functions

Functions whose answer depends only on their input are checked on
generated inputs: Go fuzz targets run the real code, and `verify.sh` fuzzes
each for 5 s (`go test` alone runs only their seed inputs). No order of
events is involved, so no TLA+ model.

## Properties

| Fuzz target | In plain words | Harm if broken | Status |
| --- | --- | --- | --- |
| `FuzzLayoutHoldsEveryPaneOnce` (`internal/mux`) | Whatever rectangles and tree the multiplexer reports, a window's layout holds each pane exactly once. | A restore drops or duplicates panes. | holds |
| `FuzzAMirrorRebuildsTheNextList` (`api/apiclient`) | A mirror of any list, given the events `api.Diff` makes to any next list, holds the next list's rows. | A client's list drifts from the daemon's. | holds |
| `FuzzPrintableLeavesNoControlCharacters` (`internal/agents/delivery`) | A Send's text reaches the pane with no control character but newline and tab, C1 included. | A message moves the cursor or opens an escape sequence in the agent's terminal. | holds |
| `FuzzAnEnvelopeKeepsTheBodyBetweenItsFences` (`internal/agents/delivery`) | Whatever an agent's names and text, the envelope's first line is muxsy's alone and the body sits whole between its fences. | Another agent's text passes for the user or for muxsy. | holds |
| `FuzzAttentionKeepsAnAskingAgentInView` (`internal/agents`) | An asking agent is never settled away, nor snoozed once it asks after the snooze; a snooze ends at its time; marking twice is marking once and changes no state (ADR 0025). | A person never sees an agent waiting on them. | holds |
| `FuzzTheNextTimeIsLaterThanNowAndOnTheSchedule` (`internal/automations`) | A schedule's next time is after now and on its grid: whole intervals after the occurrence, or the daily clock on an allowed weekday within a week. | An automation runs twice at once, or drifts off its schedule. | holds |
| `FuzzAShortIDIsNeverReused` (`internal/store/sqlite`) | Over any run of tmux sessions, including tmux reusing an id, a short id names one session, and a living session keeps its id (ADR 0009). | A command addressed to one session acts on another. | holds |
| `FuzzTrackedPatchOwnership` (`internal/vcs/git`) | A raw Git record gets its own patch(es), or a missing section is rejected. | A user reviews the wrong diff or a falsely empty one. | holds |

The Git target exposed a missing patch accepted as empty. Each earlier target failed on a scratch break of the code it guards: `evenRow`
dropping a pane, `Mirror.Apply` ignoring removals, `Printable` keeping
`0x9b`, `Envelope` printing the session unquoted, `Attention` settling an
asking agent, `Schedule.After` returning now, `reconciled` ignoring the
creation time.

## Triage

A failing input is saved under the package's `testdata/fuzz/<target>/`.
Rerun it with `go test -run '<target>/<file>'`, fix the code, and commit the
input as a regression seed. If the input is outside what the function is
promised (the property is wrong), narrow the generator and say why.

## Coverage

Git parser: `changes.go:trackedChanges`, baseline `ded52900` plus the missing-section fix.

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/mux/topology.go` | `Window.Layout`, `derive`, `evenRow`, `Layout.holds`, `Layout.Panes` |
| `api/diff.go`, `api/apiclient/mirror.go` | `Diff`, `Mirror.Apply` (session rows) |
| `internal/agents/delivery/delivery.go`, `envelope.go` | `Printable`, `Envelope`, `word`, `oneLine` |
| `internal/agents/attention.go` | `Agent.Attention`, `base`, `Mark` |
| `internal/automations/schedule.go` | `Schedule.After`, `daily` |
| `internal/store/sqlite/sessions.go` | `Sessions.Mint`, `minted`, `Forget` |
