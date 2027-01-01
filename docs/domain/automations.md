# Automations

An **Automation** is a trigger and what it does, run only by the daemon of
the Host it names and addressed `host/name`. An **Occurrence** is one time it
is due: a scheduled time, an agent event, or a manual run. A **Run** is an
occurrence passed through the policy, and what came of it.

## Triggers

- **Schedule:** every interval (at least a minute), daily at a time on chosen
  weekdays, or once at a time, in the owning host's time zone. An occurrence
  more than two minutes late was missed while the host was down: `missed =
  "skip"` records it skipped, `"once"` runs one for all that were missed.
- **Event:** `agent.settled`, `agent.asked` or `agent.exited` of an agent on
  the owning host, narrowed by session, kind and outcome. Only events after
  the automation was set up count.

## What a run does

A **program**, a Lua function given the occurrence and the `muxsy.*`
functions, decides whether and how to act: prompt an agent, spawn one, run a
command, alert a session, read sessions, agents and replies, or skip. A
**prompt** with a **target** is shorthand for a program that only prompts: the
same session each run, started from its recipe when gone, or a new session
per run.

## The policy

Each occurrence is checked in this order, and the first rule that applies
skips it, recording why:

1. The automation is paused.
2. It was missed and `missed` is `skip`.
3. The previous run is still running.
4. A prompt the latest acting run sent is still queued, held or being typed.
5. It already acted `cap` times (20 by default) in the past hour. Runs the
   policy skipped do not count; a run whose program called `muxsy.skip`
   acted, so it does. This also pauses it.

Otherwise the run acts. It is recorded before its program starts, lasts at
most its timeout (60 s by default), and never waits for an agent.

## Run outcomes

| Outcome | Meaning |
| --- | --- |
| `done` | the program returned, or the prompt was queued |
| `skipped` | the policy skipped it, or the program called `muxsy.skip` |
| `failed` | the program errored, a call was refused, or it ran out of time; calls already made stand |
| `interrupted` | the daemon stopped during it; it is never run again |

## Work history and reports

The recent view keeps the last 20 occurrences. The work view omits idle skips.
A run with a send remains eligible even if Lua later fails or skips. Unresolved
sends and completed work have separate windows of 20. A running program also
keeps its slot. Overflow is visible; absence of evidence never means success.

An agent report belongs only to the exact submitted send's first local turn.
An observed wait stays visible after that turn; it is not proof a person acted.
Blocked can become done on that same turn. Reports do not change admission,
the program outcome, or session removal.

Runtime edits check the revision and preserve the creator, history, pause,
continuation, cap and schedule. Each run keeps the expectation and runtime
revision it began with. Removal discards history. A later add gets a new token.

## Agent work

The program clock stops when the program returns. A prompt can still be in
the queue. The daemon matches each local send ID to its confirmed submission
and the next completed turn of that agent. The pane, kind, start, settlement
and completed-turn counts must agree. A lost boundary, ambiguous delivery
or send to another host leaves the run unmeasured. Later follow-ups outside
the program do not count.

The host saves each match with its call in the retained history. It publishes
the sum of the turn spans only when it has every match. Spans include tools
and waiting for input; simultaneous turns add rather than overlap. Pi counts
input and output across assistant responses within a turn. A missing usage
sample withholds the token total, not the time. Neither measure changes
scheduling, admission, failure counts or the outcome.

## Closing sessions

`close_after` closes a session a run created on the owning host. It is due
when its agent's latest turn ended `ok` and the agent has been settled that
long. The wait is read from the agent's own record, so nothing about it is
stored and it survives a daemon restart. A removed automation, or one without
`close_after`, closes nothing; a paused one still does.

The session stays open while any of these holds:

- the agent is in any other state, or its turn ended `errored` or `aborted`;
- the agent is pinned, was resumed, or has a send waiting or in doubt;
- another agent is in the session, or a client is attached to it;
- its removal is blocked, or a `session.removing` hook vetoes it.

So an automation's session still open after its wait is one that wants a
person, or that a person keeps.

## Pauses

```mermaid
stateDiagram-v2
  [*] --> Running
  Running --> user: paused through the API
  Running --> cap: cap reached within an hour
  Running --> failing: 3 failed runs in a row
  user --> Running: resumed
  cap --> Running: resumed (cap restarts)
  failing --> Running: resumed (failures restart)
  Running --> shadowed: init.lua defines the same name
  shadowed --> Running: init.lua drops it
```

`shadowed` applies only to an automation added at runtime. It sits on top of
any other pause, which returns when the shadow lifts. A pause stops a run in
progress at its next `muxsy.*` call.

## Invariants

- An automation runs only on the host it names.
- Only a session a run created is ever closed, never `target.session`.
- Names are unique per host across init.lua and the API. A runtime add with a
  taken name is refused, and init.lua's name wins later.
- A turn an automation's own prompt started never triggers that automation.
- At most one run of an automation is in flight, and none acts while its
  previous prompt waits.
- A program added at runtime runs alone, in a fresh state each time, and
  reaches muxsy only through the `muxsy.*` functions. A program in init.lua
  may use init.lua's helpers. It runs in one of init.lua's pooled states, so a
  global it sets may or may not be there next run: keep lasting state in a
  file or a session, never in Lua.
- Who added a runtime automation is recorded: a person, an agent (with its
  kind and session) or the paired host that forwarded it. An agent's
  automation prompts other agents in that agent's envelope.
