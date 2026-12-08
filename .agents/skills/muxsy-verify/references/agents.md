# Agent tracking and input

The tracker folds agents' reports and its own screen and process checks
into one state per agent; `agent.input` types a person's answer into a
waiting agent's pane, only on the screen they saw.

## Properties

| Property | In plain words | Harm if broken | Model, config | Status |
| --- | --- | --- | --- | --- |
| `NewReportStands` | A screen or process check begun before a report cannot overwrite what the report said. | An old screen aborts a new turn, or an old PID check marks a live agent exited. | `agent-observation/AgentObservation`, `Observe` | holds |
| `KeysOnlyOnTheShownScreen` | Keys land only on a screen their sender saw, as the pane shows it: not another person's answer, not a dialog the agent drew since (ADR 0020). | `Enter` confirms a dialog the person never saw. | `agent-input/AgentInput`, `Input` | holds on tmux |
| `KeysOnlyOnTheShownScreen`, Rex | Same, on a multiplexer without guarded writes. | Same. | `agent-input/AgentInput`, `UnguardedKeys` | **finding** |
| `KeysOnlyOnTheScreenSeen` | Keys land only on the dialog their sender saw, even one the agent has changed and not yet drawn. | Same. | `agent-input/AgentInput`, `UndrawnMove` | **finding** |

`UnguardedKeys` path (Rex): the hash matches, the agent draws another
dialog, the keys land on it. `UndrawnMove` path (everywhere): the agent
moves to another dialog and has not drawn it, the hash still matches, the
keys reach the new dialog; no screen check can see it.

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `Tracker.Reconcile` drops a finding when the agent's report version moved (`reportVersion`) or the agent was replaced | `TestAnOldScreenCannotSettleANewTurn`, `TestAnOldPIDCheckCannotExitAnAgentThatReportedANewPID` | `StaleFinding`: read a finding, a report lands, the finding is applied |
| `Server.input` holds `s.inputs` from the screen check to the end of the keys | `TestTwoInputsOnOneScreenAnswerOnce` | `NoLock`: without guarded writes, both people check the same screen and both type |
| `Server.input` compares the screen hash, then writes every key and text in one guarded write (`writeIfShown`, `mux.Guarded`) | `TestAnInputAnswersAWaitingAgentOnTheScreenTheCallerSaw`, `TestKeysAreHeldWhenTheDialogMovesAfterTheCheck` | `UnguardedKeys`: a dialog drawn after the check takes the keys |
| `Typing`/`Typed` keep a look from reading the input's own screen change as the agent moving | `TestAnInputsScreenKeepsTheAgentBlocked` | none modeled |

Replay seams: in `internal/daemon` tests, set `deps.Backend` to a wrapper
of `muxtest.Backend` overriding `View` or `Keys`; `report` posts an agent's
hook lines.

## Scope

- One agent, one report racing one finding; two people, one screen change.
- Not modeled: a late report from an agent the pane has since replaced
  (`Observe` makes a new record for the old session id), blocked
  detection timing, agents nested in a pane, and agent events told once
  (`Tracker.Changes`).

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/agents/tracker.go` | `Observe`, `Reconcile`, `Typing`, `Typed` |
| `internal/agents/agents.go` | `Agent.Apply`, `Look`, `Exit` |
| `internal/daemon/input.go` | `Server.input`, `inputsOf`, `writeIfShown`, `settle` |
| `internal/mux/tmux/tmux.go` | `WriteIfShown`, `shownFormat` |
| `internal/daemon/agents.go` | `serveAgentEvents`, `agentChecks` |
