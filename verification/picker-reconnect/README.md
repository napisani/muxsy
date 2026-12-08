# Picker reconnect

[`PickerReconnect.tla`](PickerReconnect.tla) checks that the picker shows
its synchronized session list after a reconnect, even when the first
attempt succeeds and no further events arrive.

## Run it

From the repository root:

```sh
model_dir=$(mktemp -d)
cp pub/muxsy/verification/picker-reconnect/*.tla pub/muxsy/verification/picker-reconnect/*.cfg "$model_dir/"
cd "$model_dir"
everystate -workers 1 -config Reconnect.cfg PickerReconnect
```

With TLC, replace `everystate` with `java -cp "$TLC_JAR" tlc2.TLC`, where
`TLC_JAR` is the absolute path to `tla2tools.jar`. TLC 2.19 (TLA+ Tools
v1.7.4) and EveryState 0.4.6 agreed on all three checks.

| Configuration | Result |
| --- | --- |
| `Reconnect.cfg` | Pass: all 19 reachable states explored. |
| `HiddenReplay.cfg` | Exit 12: disconnect, miss an update, replay it, and leave the picker showing the old list. |
| `HiddenSnapshot.cfg` | Exit 12: disconnect, restart the daemon, get its new snapshot, and leave the picker showing the old list. |

## Scope and replay

One picker disconnects and reconnects once. The daemon holds one replayable
change, can publish up to two changes while the picker is away, and can
restart once. A generation and sequence number stand in for a distinct
session list. The model assumes the daemon replay or snapshot correctly
updates the picker's internal mirror. It checks that the mirror reaches
the view, not the correctness of the replay buffer or every event payload.

[`feed.next`](../../internal/ui/picker/run.go) only sent a fresh snapshot
to the picker after it had announced a failed reconnect. An immediate
success updated the mirror but sent no snapshot. The rows stayed stale
until a later event changed the list. Now every successful reconnect sends
the snapshot before processing subsequent events.

[`TestTheFeedShowsChangesWhenTheFirstReconnectSucceeds`](../../internal/ui/picker/run_test.go)
uses a real daemon subscription to exercise both replay and a fresh snapshot.
Both cases failed before the fix and show the new session immediately after it.
