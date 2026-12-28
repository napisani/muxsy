# Send delivery and its Waits

muxsy types a Send into a live agent's terminal, tells callers whether it
landed, and answers Waits on it.

## Properties

| Property | In plain words | Harm if broken | Model, config | Status |
| --- | --- | --- | --- | --- |
| `NoDuplicatePaste` | A Send is pasted at most once, across daemon crashes and restarts. | The agent runs the same instruction twice. | `send/SendDelivery`, `Recovery` | holds |
| `NoRemovedPaste` | Nothing of a Send a person removed from the queue is typed. | The agent does what the person took back. | `send/SendDelivery`, `Recovery` | holds |
| `SubmissionNeedsItsOwnReport` | `submitted` means that Send's own turn started, even after an earlier Send went `indeterminate`. | A caller trusts a receipt for a message the agent never got. | `send/SendConfirmation`, `IndeterminateHold` | holds |
| `SubmissionNeedsItsOwnReport`, dismissed | Same, after a person dismissed the earlier Send. | Same. | `send/SendConfirmation`, `DismissedSend` | **finding**, accepted |
| `QuestionIsTheSendsTurn`, `ReachedMeansItsTurnEnded` | A Wait on a Send answers from that Send's own turn: not a later turn's question, not the agent coming up ready. | An orchestrator moves on before the work is done, or waits on a question that is not its own. | `wait/WaitTurn`, `Turn` | holds |
| `OnlySavedAnswers`, `FreshAnswerStays` | A Wait gives only an answer it saved, and keeps it 10 minutes from the answer, whatever its deadline. | A caller asking again gets a different answer, or none. | `wait/WaitStore`, `Store` | holds |
| `NoPasteOverShownDraft` | A Send never lands in a draft the screen shows. | The person's draft and the Send are submitted as one prompt. | `send/SendDelivery`, `Recovery` | holds on tmux |
| `NoPasteOverShownDraft`, Rex | Same, on a multiplexer without guarded writes. | Same. | `send/SendDelivery`, `UnguardedPaste` | **finding** |
| `NoPasteOverDraft` | A Send never lands in a draft at all, even one the agent has not drawn yet. | Same. | `send/SendDelivery`, `DraftSafety` | **finding** |

`UnguardedPaste` path (Rex): the final screen check finds the composer
empty, a person's draft is drawn, the paste lands in it. Rex has no step
that checks and writes at once.

`DraftSafety` path (everywhere): a person types a key, the agent reads it and
has not drawn it, the final check finds the composer empty, the paste lands
after the key. No screen check can see a key the agent has not drawn;
catching it needs the agent to say what it received.

`DismissedSend` path: the first Send times out, a person dismisses it, the
second is typed but starts nothing, and the first's late report marks it
`submitted`. ADR 0011 accepts this so a paste that never landed cannot jam
the queue.

## Guards

| Guard in the code | Guard test | Variant that removes it |
| --- | --- | --- |
| `typeIn` saves `submitting` before any pane write; `Restore` makes `submitting` `indeterminate`, never `queued` | `TestACrashAtEachStepNeverTypesASendTwice` | `RetryOnCrash`: paste, crash, requeue, paste again |
| `Remove` refuses a Send being typed or that may have landed; `save` refuses to move one removed since its worker read it | `TestARemovedSendIsNeverTyped`, `TestASendBeingTypedCannotBeRemoved` | `UncheckedRemoval`: picked up, removed, saved `submitting`, pasted |
| `typeIn` re-reads the screen after saving `submitting`, then pastes through `mux.Guarded` only onto that screen; tmux's `WriteIfShown` checks the cursor and each line's row and pastes in one `if-shell -F` | `TestASendReturnsToHeldIfDraftAppearsBeforePaste`, `TestAPasteIsHeldWhenADraftAppearsAfterTheLastCheck`, `TestAGuardedWriteLandsOnlyOnTheScreenItRead` (real tmux), the multiplexer contract | `UnguardedPaste`: a draft drawn after the check meets the paste |
| `deliver` holds a Send while an earlier one to its agent is `indeterminate` or left `submitting` (`priorUnclearReason`); `prune` keeps that one while its agent is tracked | `TestAnIndeterminateSendHoldsItsAgentAcrossRestartAndExpiry`, `TestASendLeftSubmittingHoldsTheAgentsLaterSends`, `TestAPersonDismissingAnIndeterminateSendReleasesTheHeldOnes`, `TestPiCountsATurnWhoseStartReportWasLost`; e2e `TestALateStartReportCannotConfirmTheNextSend` | `DelayedReport`: first Send times out, second is typed but starts nothing, the first's late report marks the second `submitted` |
| `confirmed` waits for a reported start, not an emptied composer | `TestTheNextSendWaitsForTheTurnToStartThoughThePromptCleared`, `TestAnEmptiedPromptWithNoTurnStartingIsIndeterminate` | none modeled |
| `waiter.outcome` counts `TurnsEnded` past the Send's before asking; `Agent.Set` counts a turn end only with an outcome | `TestAComingUpReadyAfterTheSendIsNotItsTurnEnding`; e2e `TestAWaitOnAFinishedSendDoesNotSeeTheNextTurnsQuestion` | `WrongTurn` (asking first), `ReadyIsNoTurnEnd` (any rest counts) |
| `Waits.Add` prunes by the answer's time when answered; `Waits.Decide` returns `ErrNotFound` for a pruned Wait, which `waiter.decide` refuses | `TestAFreshWaitAnswerSurvivesAnOldDeadline`, `TestWaitsGetAnIdKeepTheirAnswerAndPruneWhatNothingWillAskAbout` | `FreshAnswerPruned`, `UnstoredAnswer` |

Replay seams: the deliverer's `step` hook (runs after each saved move; an
error acts as a crash), `muxtest.Backend.Hook` (runs on each paste and
Enter), and an e2e sandbox for reports from a real agent process.

## Scope

- One pane, one worker and one daemon (the daemon lock); two Sends at most.
  `SendConfirmation` models only the sequence after a Send goes
  `indeterminate`; the hold passes by never typing the later Send.
- `WaitStore` has one Wait and two callers; not SQLite's durability.
- Not modeled: queue order across panes, paste and save failures, blocked
  and exited agents, a person typing a prompt by hand (its start report
  cannot be told from a Send's without a receiver-side Send id), relay to
  other hosts, and liveness: a held Send can wait forever.
- Startup: when `Restore` cannot save, a Send left `submitting` holds later
  Sends as an indeterminate one does (`TestASendLeftSubmittingHoldsTheAgentsLaterSends`);
  not modeled.

## Coverage

Sync commit: `0b4b44f0`.

| File (under `pub/muxsy/`) | Functions |
| --- | --- |
| `internal/agents/delivery/delivery.go` | `Restore`, `Enqueue`, `Remove`, `prune`, `deliver`, `priorUnclearReason`, `hold`, `typeIn`, `paste`, `finishAttempt`, `confirmed`, `move`, `save`, `wake`, `work`, `next` |
| `internal/daemon/orchestrate.go` | `StoreBook.Update` |
| `internal/daemon/waits.go` | `waiter.wait`, `waiter.decide`, `waiter.outcome` (the Send branch) |
| `internal/store/sqlite/waits.go` | `Waits.Add`, `Waits.Decide` |
| `internal/agents/agents.go` | `Agent.Set`, `Start`, `End`, `Ready`, `SettleIfIdle` |
| `internal/agents/claude/claude.go`, `codex/codex.go`, `devin/devin.go`, `pi/pi.go` | `Report`: which events start, end or ready a turn |
| `internal/agents/devin/cloud.go` | `ApplyScreen`: a screen-only agent's turns start and end, a turn begun and ended between reads included |
| `internal/mux/mux.go` | `Guarded`, `GuardedOf`, `Input` |
| `internal/mux/tmux/tmux.go` | `WriteIfShown`, `shownFormat`, `Paste`, `Submit`, `View` |
| `internal/mux/rex/rex.go` | `Paste`, `Submit`, `View` (no guarded writes) |
| `cmd/muxsy/daemon.go` | `Restore` before delivery runs |
