# Layout pin ordering

[`LayoutPin.tla`](LayoutPin.tla) checks that a capture started before a
multiplexer restart cannot overwrite the saved layout from that run after a
new layout is saved. Refresh and restore can both capture layouts.

## Run it

From the repository root:

```sh
model_dir=$(mktemp -d)
cp pub/muxsy/verification/layout-pin/*.tla pub/muxsy/verification/layout-pin/*.cfg "$model_dir/"
cd "$model_dir"
everystate -workers 1 -config Pin.cfg LayoutPin
```

With TLC, replace `everystate` with `java -cp "$TLC_JAR" tlc2.TLC`, where
`TLC_JAR` is the absolute path to `tla2tools.jar`. TLC 2.19 (TLA+ Tools
v1.7.4) and EveryState 0.4.6 agreed on both configurations.

- `Pin.cfg`: pass, all 8 reachable states explored.
- `LateCapture.cfg`: exit 12. Start the first boot's capture, restart the
  multiplexer, pin the first boot's layout, save the second boot's layout,
  then receive the first capture. The old code treated that capture as a
  second restart and overwrote the pin with the second boot's layout.

## Scope and replay

The model covers two boot IDs, one capture that can finish out of order,
nonempty saved layouts, and a successful store. A single step represents the
second layout settling and being saved. It assumes that a capture belongs to
the boot it names; it does not check a reboot between reading the boot ID and
reading the topology, or restore creating sessions.

[`TestALateCaptureCannotReplaceThePinFromThePreviousBoot`](../../internal/restore/saver_test.go)
feeds the corresponding captures to the real saver in completion order.
The daemon now timestamps captures when they begin. The saver ignores an
older capture once it has received a newer one.
