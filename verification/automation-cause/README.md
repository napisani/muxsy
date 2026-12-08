# Automation cause

[`AutomationCause.tla`](AutomationCause.tla) checks the cause the daemon
gives each rest of an agent, which decides whether an event-triggered
automation reacts to it. Run it with `verify.sh automations`.

| Configuration | Rule | Result |
| --- | --- | --- |
| `Cause.cfg` | latest Send typed before the rest, unless a turn started after its own (current) | both hold |
| `PersonsTurn.cfg` | latest Send typed before the rest (before the fix) | `NoMissedTrigger` breaks: the automation's turn ends, a person types a prompt into the pane, its rest is still put down to the automation |
| `ExactCount.cfg` | the Send whose rest count is one below | `NoSelfTrigger` breaks: a late hook rests the agent again |

The `PersonsTurn` path reproduced against the real daemon with the fake
Claude. `Deliverer.CauseOf` now also takes the agent's start count, and
`TestATurnTypedByHandAfterTheAutomationsTurnTriggersIt` replays the path for
each fake agent.
