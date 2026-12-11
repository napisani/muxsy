# Clients: the event feed and replies

Clients keep a mirror of the session list from the daemon's numbered
events, resuming after a lost connection; the picker's reply bar sends a
draft to the agent it opened for.

## Properties

| Property | In plain words | Harm if broken | Model, config | Status |
| --- | --- | --- | --- | --- |
| `VisibleAfterReplay`, `VisibleAfterSnapshot` | After a reconnect, the picker shows the list it synchronized, whether the daemon replayed events or sent a snapshot. | The picker shows sessions that are gone, or misses new ones, until something else changes. | `picker-reconnect/PickerReconnect`, `Reconnect` | holds |
| `SendStaysWithRecipient`, `DraftStaysInItsEditor` | A draft goes only to the agent its editor opened for, and a failed one comes back only in that agent's editor. | A message reaches the wrong agent. | `picker-reply/PickerReply`, `Reply` | holds |
| every resume cursor rebuilds the list | Any cursor, across the event ring wrapping, either replays to the current list or gets a snapshot. | A client's list silently drifts from the daemon's. | exhaustive Go test over every cursor | holds |

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `feed.next` publishes the synchronized list after every successful reconnect | `TestTheFeedShowsChangesWhenTheFirstReconnectSucceeds` | `HiddenReplay`, `HiddenSnapshot` |
| the reply bar keeps its recipient (`replyingTo`) and refuses a changed target; `rememberFailedReply` keeps a failed draft for its recipient | `TestAnOpenReplyCannotBeSentToAReplacementAgent`, `TestALateFailedReplyDoesNotFillAnotherAgentsEditor` | `ChangedRecipient`, `LateFailure` |
| `hub.subscribe` replays the ring from a known cursor, else sends a snapshot | `TestEveryCursorAcrossRingWrapCanRebuildTheCurrentLocalList`, `TestPastTheRingASubscriberGetsASnapshot`, `TestResumingReplaysOnlyTheMissedEvents` | the exhaustive test fails |

For browser row identity, run `cd web && npm test -- api/mirror.history.test.ts`
from muxsy. The generated histories compare replay and snapshot checkpoints
with an independent host/ID map. `--e2e clients` also runs
`TestExternalWebClientKeepsTheOtherHostsSameID` on a paired external board
with a real peer. These exercise implementations, not the TLC picker model.

## Scope

- One picker, one reconnect, one daemon restart; two agent identities and
  one late failure for replies.
- Not modeled: other hosts' rows in the feed (the relay's own resume),
  the web page's reply and feed (`web/`), preview reads, and a subscriber
  dropped for falling behind (it resumes as a reconnect).

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/ui/picker/run.go` | `feed.subscribe`, `feed.next` |
| `internal/ui/picker/core/reply.go` | `OpenReply`, `ReplyInput`, `rememberFailedReply`, `reply` |
| `internal/daemon/events.go` | `hub.publish`, `append`, `subscribe` |
| `api/apiclient/mirror.go` | `Mirror.Apply` |
| `api/diff.go` | `Diff` |
