# Agent input

[`AgentInput.tla`](AgentInput.tla) models `agent.input`: two people answer
one dialog by the screen hash they saw, and the agent may move to another
dialog by itself, changing first and drawing it after. Run it with
`verify.sh agents`.

| Configuration | Result |
| --- | --- |
| `Input.cfg` | Pass: keys land only on the screen the pane showed when checked. |
| `NoLock.cfg` | Breaks on a multiplexer without guarded writes and without the input lock: both people type on one screen. |
| `UnguardedKeys.cfg` | Finding, on Rex: the check and the keys are two calls; a dialog drawn between them takes the keys. |
| `UndrawnMove.cfg` | Finding, everywhere: a dialog the agent has changed and not yet drawn takes the keys. |

## History

The check and the keys were two calls: a dialog drawn between them took the
keys (replayed through the daemon). On tmux, `Server.input` now writes all of
an input's keys and text in one guarded write
(`TestKeysAreHeldWhenTheDialogMovesAfterTheCheck`).
