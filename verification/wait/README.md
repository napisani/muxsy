# Send waits

[`WaitTurn.tla`](WaitTurn.tla) checks that a Send's Wait answers from the
Send's own turn: a later turn's question does not answer it, and an agent
coming up ready does not end it. [`WaitStore.tla`](WaitStore.tla) checks
that pruning preserves a recently saved answer and cannot cause an unsaved
answer to be returned.

## Run it

From the repository root:

```sh
model_dir=$(mktemp -d)
cp pub/muxsy/verification/wait/*.tla pub/muxsy/verification/wait/*.cfg "$model_dir/"
cd "$model_dir"
everystate -workers 1 -config Turn.cfg WaitTurn
everystate -workers 1 -config Store.cfg WaitStore
```

With TLC, replace `everystate` with `java -cp "$TLC_JAR" tlc2.TLC`, where
`TLC_JAR` is the absolute path to `tla2tools.jar`. TLC 2.19 (TLA+ Tools
v1.7.4) and EveryState 0.4.6 agreed on all configurations.

| Configuration | Result |
| --- | --- |
| `Turn.cfg` | Pass: 38 reachable states, with the current rule. |
| `WrongTurn.cfg` | Exit 12, the rule before the sweep: the Send's turn ends, the next turn asks a question, and the Send's Wait returns `needs_input`. |
| `ReadyIsNoTurnEnd.cfg` | Exit 12, the sweep's first fix: a just-spawned agent reports ready after its first prompt was typed, its turn starts, and the Wait returns `reached`. |
| `Store.cfg` | Pass: 8 reachable states. |
| `UnstoredAnswer.cfg` | Exit 12: a caller reads an old Wait, another caller's new Wait prunes it, and the first caller gets an answer that was never saved. |
| `FreshAnswerPruned.cfg` | Exit 12: a caller answers a Wait after its deadline is old; another caller immediately prunes that fresh answer. |

## Scope and replay

The turn model types the Send while a just-spawned agent has not reported,
so a ready report can come after it. Each answer is judged by the facts when
it was decided, since the first answer stands. It does not check how a delayed report is matched
to a Send, or what happens when the agent disappears. The store model has
one Wait and two callers, a read followed by a decision, and separate
retention rules for the deadline and the answer. It checks the retention
window, not SQLite's durability across process failure.

[`TestAWaitOnAFinishedSendDoesNotSeeTheNextTurnsQuestion`](../../e2e/orchestrate/orchestrate_test.go)
replays the two-turn sequence with the real daemon and a fake of each agent
program. The sweep's first fix counted any rest, and the full orchestration
suite then answered `reached` for spawned agents' questions; the model had
left out the ready report. The current rule counts only rests that end a
turn (`TurnsEnded`, recorded with the Send), then a question, then a rest.
[`TestAComingUpReadyAfterTheSendIsNotItsTurnEnding`](../../internal/daemon/waits_internal_test.go)
replays the ready case. The
[SQLite repository tests](../../internal/store/sqlite/repositories_test.go)
exercise both the expired record and the freshly answered record. Expiry
now uses the answer time if an answer exists, and deciding a pruned Wait
returns the same missing-Wait error as another lookup.
