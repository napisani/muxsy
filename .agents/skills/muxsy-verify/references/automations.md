# Automations

An automation's occurrence passes a policy before it acts, and an
event-triggered automation must not react to the turn its own prompt
started.

## Properties

| Property | In plain words | Harm if broken | Model, config | Status |
| --- | --- | --- | --- | --- |
| `NoRunWhilePriorSendPending` | An occurrence does not act while the previous run's prompt is still queued, held or being typed. | Prompts pile up behind a busy agent. | `automation-admission/AutomationAdmission`, `Admission` | holds |
| `NoSelfTrigger` | A turn an automation's own prompt started never triggers it, even when the agent reports that turn's end twice (ADR 0018). | An automation loops on itself. | `automation-cause/AutomationCause`, `Cause` | holds |
| `NoMissedTrigger` | A turn a person typed into the pane triggers the automation like any turn. | An automation silently stops reacting to a session. | `automation-cause/AutomationCause`, `Cause` | holds |

`CauseOf` takes the latest Send typed before the rest, so a turn's end
reported twice stays the automation's, unless the agent has started another
turn since that Send's own, as a prompt typed by hand.

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `Engine.Begin` compares the Sends the caller checked with the run's Sends under its lock | `TestAnOccurrenceCannotActOnAnOutdatedSendCheck` | `StaleSendCheck`: the check reads no Sends, the previous run queues one and finishes, the occurrence acts |
| `Engine.Begin` skips while a run is running or its prompt waits | `TestARunStillRunningHoldsBackTheNext`, `TestAnOccurrenceWhileThePreviousPromptWaitsIsSkipped`, `TestAWaitingPromptOutlastsManySkipsAndARestart` | covered by `Admission` |
| `Deliverer.CauseOf` takes the latest Send typed before the rest; `Engine.OnEvent` skips the cause | `TestTheCauseOfATurnIsTheLastSendTypedBeforeItsRest`, `TestAnEventItsOwnPromptCausedDoesNotTriggerTheAutomation`; e2e `TestAnEventTriggerFollowsATurnButNotTheTurnItStarted` | `ExactCount`: a late report rests the agent again and the automation triggers itself |
| `Deliverer.CauseOf` names no cause once the agent's start count passed the Send's own turn (`causeOf` passes `Starts`) | `TestTheCauseOfATurnIsTheLastSendTypedBeforeItsRest`; e2e `TestATurnTypedByHandAfterTheAutomationsTurnTriggersIt` | `PersonsTurn`: a prompt typed by hand after the automation's turn is put down to the automation |

Replay seams: `e2e/automations` with a fake agent; a person's prompt is
`s.Tmux("send-keys", "-t", SESSION, "-l", TEXT)` then `Enter`.

## Scope

- One automation, one Send, one person's prompt, one repeated rest.
- Not modeled: schedules, missed occurrences, the hourly cap, pauses,
  runtime programs and their calls, a Send on another host whose status
  cannot be read (`pendingSends` treats it as not pending and logs it),
  and an interrupted run across a restart (guarded by
  `TestARunTheDaemonStoppedDuringIsInterrupted`).

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/automations/automations.go` | `Engine.Begin`, `Sends`, `Sent`, `Finish`, `OnEvent` |
| `internal/daemon/automations.go` | `beginOccurrence`, `finishOccurrence`, `pendingSends`, `queued` |
| `internal/daemon/moments.go` | `causeOf` |
| `internal/agents/delivery/delivery.go` | `CauseOf` |
| `internal/agents/agents.go` | `Agent.Set` (the rest count), `Start` and each program's `Report` (the start count) |
