# Automation admission

[`AutomationAdmission.tla`](AutomationAdmission.tla) checks that a second
occurrence cannot act while the previous occurrence's Send is still queued.
The engine cannot hold its lock during the Send status query: another host
may own the Send.

## Run it

From the repository root:

```sh
model_dir=$(mktemp -d)
cp pub/muxsy/verification/automation-admission/*.tla pub/muxsy/verification/automation-admission/*.cfg "$model_dir/"
cd "$model_dir"
everystate -workers 1 -config Admission.cfg AutomationAdmission
```

With TLC, replace `everystate` with `java -cp "$TLC_JAR" tlc2.TLC`, where
`TLC_JAR` is the absolute path to `tla2tools.jar`. TLC 2.19 (TLA+ Tools
v1.7.4) and EveryState 0.4.6 agreed on both configurations.

- `Admission.cfg`: pass, all 32 reachable states explored.
- `StaleSendCheck.cfg`: exit 12. The second occurrence sees no queued Sends;
  the first then queues a Send and finishes; the second acts on its stale
  result while the first Send is still queued.

## Scope and replay

The model has one automation, two occurrences, one Send and a status query
that succeeds. It does not check failed status lookups, event feedback,
restarts, or races between queueing a Send and recording its ID.

[`TestAnOccurrenceCannotActOnAnOutdatedSendCheck`](../../internal/automations/automations_test.go)
replays the order against the engine. `Begin` now compares the list of IDs
checked by the caller with the IDs it sees under the engine lock. A stale
check causes a recorded skip rather than starting another run.
