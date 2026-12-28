# Send delivery model

[`SendDelivery.tla`](SendDelivery.tla) checks that a Send is never pasted
twice, across daemon crashes, and never lands in a person's draft. A key the
person types reaches the agent before the agent draws it, so the model tells
a draft the screen shows from one it does not yet. The delivery policy is in
[ADR 0011](../../docs/adr/0011-delivery-only-between-turns.md). Run it with
`verify.sh send-delivery`.

| Configuration | Result |
| --- | --- |
| `Recovery.cfg` | Pass: no duplicate paste, nothing of a removed Send typed, and no paste into a draft the screen shows, on a multiplexer with guarded writes. |
| `RetryOnCrash.cfg` | Breaks: if `Restore` requeued a `submitting` Send, a crash after the paste would paste it again. |
| `UncheckedRemoval.cfg` | Breaks: if `save` moved a Send a person removed after its worker picked it up, it would be typed. |
| `UnguardedPaste.cfg` | Finding, on Rex: the final check and the paste are two calls; a draft drawn between them meets the paste. |
| `DraftSafety.cfg` | Finding, everywhere: a key the agent has read and not yet drawn is invisible to any screen check, and the paste lands after it. |

## History

- The first model found a draft started during the `submitting` save meeting
  the paste; a second screen read fixed it
  (`TestASendReturnsToHeldIfDraftAppearsBeforePaste`), replayed on real tmux.
- A draft drawn after that read still met the paste. On tmux, `typeIn` now
  pastes through `mux.Guarded`: tmux checks the cursor and every line's row
  and pastes in one `if-shell -F`, else the Send is held
  (`TestAPasteIsHeldWhenADraftAppearsAfterTheLastCheck`,
  `TestAGuardedWriteLandsOnlyOnTheScreenItRead` on a real tmux server).
- What remains needs the agent's help: a Send cannot be told apart from a
  key the agent has not drawn without the agent saying what it received.

## A delayed report can confirm the wrong Send

[`SendConfirmation.tla`](SendConfirmation.tla) models two Sends and a delayed
start report. The first Send times out. The second reaches the terminal,
but Enter does not start its own turn. The first Send's delayed report
then raises the agent's start count above the second Send's baseline. The
Go deliverer used to mark the second `Submitted` even though the fake
agent recorded only the first prompt. The
[orchestration test](../../e2e/orchestrate/delivery_test.go) replays that
order through the real daemon and a private tmux server. It holds the first
start hook until the second Enter reaches tmux. With the hold in place, the
second Send never presses Enter while the old report is outstanding, and is
typed only once that turn has ended. The [delivery tests](../../internal/agents/delivery/delivery_test.go)
also check expiry, dropping an old Send, and delivery to a replacement.

`DelayedReport.cfg` shows the old counterexample on both checkers.
`IndeterminateHold.cfg` checks the hold with anonymous reports, released once
a reported turn has ended. `ReleaseOnRest.cfg` breaks: releasing on a rest
with no start report lets the old report confirm the second Send.
`CorrelatedReport.cfg` passes by assuming that reports reliably identify the
Send they acknowledge. Muxsy's terminal transport does not supply that
identity; this configuration does not represent shipped behavior.

`DismissedSend.cfg` is an accepted finding: a person may dismiss the first
Send to release the hold ([ADR 0011](../../docs/adr/0011-delivery-only-between-turns.md)),
and its report arriving afterwards can still confirm the second.
