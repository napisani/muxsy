# Picker reply recipients

[`PickerReply.tla`](PickerReply.tla) checks that a reply stays with its
original recipient, even if the picker resolves the row to another agent
or an earlier send fails while another reply is open.

## Run it

From the repository root:

```sh
model_dir=$(mktemp -d)
cp pub/muxsy/verification/picker-reply/*.tla pub/muxsy/verification/picker-reply/*.cfg "$model_dir/"
cd "$model_dir"
everystate -workers 1 -config Reply.cfg PickerReply
```

With TLC, replace `everystate` with `java -cp "$TLC_JAR" tlc2.TLC`, where
`TLC_JAR` is the absolute path to `tla2tools.jar`. TLC 2.19 (TLA+ Tools
v1.7.4) and EveryState 0.4.6 agreed on these results:

- `Reply.cfg`: pass, all 26 reachable states explored.
- `ChangedRecipient.cfg`: exit 12. Open a reply to A, resolve the row to B,
  type a draft in the open editor, then send it to B.
- `LateFailure.cfg`: exit 12. Open a reply to B, then receive a send failure
  for A. A's draft appears in B's editor.

## Scope and replay

The model has two agent identities, one editor, and one late send failure.
The selected recipient stands in for a change to the row or its agent. It
assumes IDs distinguish the agents and does not model browser replies.

The [picker core tests](../../internal/ui/picker/core/reply_test.go) replay
an agent replacement in the same pane, and a failed Send that arrives after
another editor opens. The picker now keeps the editor's original recipient,
refuses to send after it changes, and restores a failed draft only for the
recipient of that Send.
