# Reports racing agent observations

[`AgentObservation.tla`](AgentObservation.tla) checks that an older screen
or process observation cannot supersede a report received while that
observation was in flight.

## Run it

From the repository root:

```sh
model_dir=$(mktemp -d)
cp pub/muxsy/verification/agent-observation/*.tla pub/muxsy/verification/agent-observation/*.cfg "$model_dir/"
cd "$model_dir"
everystate -workers 1 -config Observe.cfg AgentObservation
```

With TLC, replace `everystate` with `java -cp "$TLC_JAR" tlc2.TLC`, where
`TLC_JAR` is the absolute path to `tla2tools.jar`. Both TLC 2.19 (TLA+
Tools v1.7.4) and EveryState 0.4.6 explored all 9 states for `Observe.cfg`
without a violation. With `StaleFinding.cfg`, both found a violation:
read a finding, receive a newer report, and apply the old finding anyway.

## Scope and replay

The model has one tracked agent, one in-flight observation, and a report
that preserves the agent's identity. It covers old screen and process
findings. It does not check the order in which two reports arrive or how an
adapter identifies a process.

The [tracker tests](../../internal/agents/tracker_test.go) replay an old
interruption screen that aborted a new turn, and an old PID check that exited
a live agent. Reconciliation now compares the agent's report version
before applying the finding. Both regression tests keep the clock fixed:
a valid report need not change the visible state or have a different time.
