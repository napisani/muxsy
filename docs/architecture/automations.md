# Automations

An automation is a trigger and what it does. It runs only in the daemon of the
host it names ([ADR 0017](../adr/0017-automations-run-in-the-owning-daemon.md)).
Anyone, agents included, may add one at runtime
([ADR 0018](../adr/0018-anyone-may-add-an-automation.md)). The user-facing
reference is [Configure automations](../configuration.md#configure-automations);
the run policy and states are in the [domain model](../domain/automations.md).

With `capabilities.automations = false`, startup records the suspension
without loading job definitions or installing the runner. Listing on that
host refuses local jobs but can still aggregate enabled peers. On re-enable,
overdue schedules that first came due during suspension advance to the next
occurrence. An older overdue occurrence follows the job's ordinary `missed`
policy. The store clears the suspension timestamp in the same transaction
that saves the schedule state. Definitions and history are retained.

```mermaid
flowchart TB
  cfg["init.lua automations"] --> eng["automations.Engine"]
  api["automation.add / update / report / remove / set / run"] --> eng
  clock["runAutomations loop<br/>(rechecks at least every minute)"] --> |Due| eng
  moments["agent moments"] --> |OnEvent| eng
  eng --> |"Begin: a run the policy admits, and its Carry"| run["Carry → daemon automationActor.Act"]
  run --> |shorthand| prompt["automationPrompt / spawnRecipe"]
  run --> |program| prog["program.Run<br/>muxsy.* allow-list"]
  prog --> fns["daemon.programFunctions"]
  fns & prompt --> |"delivery (Cause = name) · spawn · routes"| world["agents, sessions, other hosts"]
  eng --> store[("store: Automations")]
```

## Packages

| Package | Owns |
| --- | --- |
| `internal/automations` | definitions (`Automation`, `Schedule`, `EventFilter`, `Target`, `Recipe`), the `automations` setting and its checks, schedule maths, and the `Engine`: what is due, the run policy, runs and pauses. It knows nothing of tmux, JSON-RPC or Lua. |
| `internal/automations/program` | runs a program: a function in init.lua through `Config.CallFunction`, or runtime source in a fresh `luavm` state. Holds the `muxsy.*` allow-list and records each call. |
| `internal/daemon` (`automations.go`, `programs.go`, `moments.go`) | the clock loop, event triggering, the shorthand prompt and spawn, the allow-list's backing (`programFunctions`), the `automation.*` methods, and their wire types. |

## Definitions

An automation comes from init.lua (`Source` `config`) or the API (`runtime`).
Both pass through `automations.Entry` and the same checks, so a mistake is
refused the same way wherever it was written:

- `host` is required. init.lua is shared, so `local` is refused there.
- Exactly one trigger: `schedule` (`every`, at least 1 minute; `daily` with
  optional `weekdays`; or `at`, all in the owning host's zone), or `event`
  (`on` one of the agent events, narrowed by `session`, `kind` and, for
  `agent.settled`, `outcome`).
- Exactly one action: `run` (a program), or `prompt` with a `target`
  (`session` for the same session each run, or `new` for a new session per
  run, plus a recipe of `dir`, `kind`, `worktree` and `profile`).
- `missed` (`skip` or `once`), `cap` (runs per hour, 20) and `timeout` (1 s to
  10 min, 60 s by default).
- `close_after`, a duration, refused with `target.session`.

On a running host a daily clock that does not exist on a spring-forward day
is skipped. When the clock repeats in autumn the automation runs once, at the
occurrence Go resolves. Neither rule changes elapsed intervals or downtime policy.

A runtime program is Lua source, the body of `function(occ, muxsy)`.
`program.Check` compiles it when it is added, and a syntax error is refused
with its line. Names are one namespace per host: a runtime add with a taken
name is refused (code 1017). A name init.lua takes later pauses the runtime
automation as shadowed, keeping its own pause for when the shadow lifts.

## Work and definition changes

`Engine.sent` records a call before the program returns. Finish merges its
measurements and report into the program's detailed calls. On refresh the
deliverer matches local sends against turn boundaries and `RecordTurns` freezes
completed work. A failed write leaves the observations pending for the
next refresh, even if no new turns arrive. An active matched automation
turn keeps its submission past the usual 24-hour receipt window. The run
total is available only after the program and all sends finish.
Both views use the same retained records. The server resolves
a local reporter from process ancestry and accepts only a unique active send.
A worker can call back before the delivery ledger confirms Enter. In that
case `ReportingTurn` waits only for the submission matching the caller's
original counters, bounded by the confirmation timeout. A remote handoff
does not carry the local cause. Reports and waits never drive retries or
cause propagation.

`Engine.Update` checks the runtime revision under the engine lock. Persistence
failure leaves the old definition visible. The editor is recorded separately
from the original creator. The action and expectation each retain their
author until their text changes. This keeps an agent's instructions inside
an attributed envelope even when a person edits the other field.
Edits apply to the next admitted program. Config
source is owned by the file and does not have a runtime revision.

## The engine

`Engine` holds init.lua's automations for this host and the `Saved` state:
runtime definitions, and per automation (keyed `config/<name>` or
`runtime/<name>`) its next due time, pause, failure count, the run in
progress, the sends of its latest acting run, its acting times in the last
hour, and one set of runs shared by recent and work history. A run in progress keeps its slot until it finishes,
even when newer occurrences keep getting skipped. Changes are written through the `Book` before the
call returns. The one exception is a paused schedule moving to its next time
with nothing due, which is kept in memory until the next write.

| Method | Does |
| --- | --- |
| `Configure` | takes init.lua's automations and settles states: due times for new or changed schedules, shadowing |
| `Due(now)` | scheduled occurrences due, marking those more than 2 min late; moves each schedule to its next time after now |
| `OnEvent(ev)` | occurrences for every automation whose filter matches, except one whose own prompt started the turn, or one set up after the event |
| `Begin(occ, actor, now)` | the whole life of one occurrence: asks `actor.Pending` about the latest acting run's sends outside the engine's lock, applies the policy below, and records the run before anything acts. A run that acts comes with its `Carry` |
| `Carry(ctx)` | acts through `actor.Act` within the automation's timeout, recording each send the moment the run queues it, then records the outcome and calls, counts failures and may pause. A run whose context ends while it acts is left unfinished (`Ending.Stopped`) |
| `Add`, `Remove`, `SetPaused`, `List`, `Get`, `Paused` | the API's operations |

`Begin` skips an occurrence, recording why, when the automation is paused;
when the occurrence was missed and `missed` is `skip`; while its previous run
is still running; while a send of its latest acting run is still queued,
held or being typed; when its Send list changed during the delivery check;
or when it already acted `cap` times in the past hour,
which also pauses it. Otherwise the run acts.

## Running

The daemon's `automationActor` is the `Actor`: `Pending` asks the
deliveries, on any host, whether a send still waits, and `Act` runs the
automation. `finishOccurrence` runs the `Carry` and logs the ending; a manual
run (`automation.run`) answers with the run as it began and carries it on in
the background.

- **Shorthand.** `automationPrompt` delivers the prompt to the target
  session's agent, tagged with `Cause`, the automation's name. With no agent
  there and a recipe, `spawnRecipe` starts one in that session, or in a new
  session when the session is gone. A `new` target spawns a new session per
  run.
- **Programs.** `program.Run` calls the function with `occ` (automation,
  host, trigger, due, late, and the event for event triggers) and the `muxsy`
  table. Each `muxsy.*` call first checks the run is in time and the
  automation is not paused.
- **Placeholders.** `{date}`, `{time}` and `{name}`, and for events `{session}`
  and `{agent}`, fill the prompt, the session template and the worktree line.
- **Sends** are recorded through `Act`'s `record` as they are queued, so a
  run cut off still holds back the next occurrence.
- **Envelopes.** An automation an agent added prompts other agents wrapped in
  that agent's envelope.

A run cut off by the daemon stopping is left unfinished, and the next start
marks it `interrupted`. Calls a failed run made stand.

### Closing finished sessions

`closeFinishedSessions` (`automation_sessions.go`) looks at the tracked agents
once a minute. `closeDue` decides from the agent's record alone: its
initiator names the automation, its launch plan says it was not resumed, and
`Outcome` and `Since` say how and when it came to rest. The run history plays
no part. `closeSessionOf` then checks the session: its only agent, no attached
client, no removal block. It removes the session through `removeSession`
inside `Deliverer.WhileIdle`, which refuses while a send waits and holds new
ones until the session is gone. It is off on a multiplexer without
`ClientSwitcher`, which cannot say who is attached.

### The allow-list

`allowed` in `program/functions.go` is everything a program can reach. Each
entry is a Lua name, its call, and its signature and description for `muxsy
config types`:

| Function | Backed by |
| --- | --- |
| `prompt(session, text)` | `automationPrompt`: local delivery, or `agent.send` routed to another host |
| `spawn(recipe, name, text)` | `spawnRecipe`, or `agent.spawn` routed to `recipe.host` |
| `run_command(host, argv, options)` | the daemon's command runner, on the owning host only |
| `alert(session, text)` | `session.set … alert` |
| `skip(reason)` | ends the run as skipped, even when the program catches it |
| `sessions(host)`, `agents(host)` | the merged session list, as plain tables |
| `last_reply(agent)` | `agent.read` with `last_reply` |

Adding a function is one entry here plus its method on `program.Functions`.
`cmd/muxsy/automations_test.go` checks that the configuration reference and
MCP `automation_add` description name every function.

## Event triggers and the loop guard

After each refresh the daemon turns agents' changes into moments. For a turn
that ended or asks, a moment carries its `Cause`: the automation whose send
started the turn: the cause of the last send typed into the agent before it
came to rest (`Deliverer.CauseOf`). A person's or an agent's later send clears
it. The latest send decides rather than an exact turn count, since an agent's
hooks run as separate processes and may report one turn's end twice. `OnEvent` never triggers the automation named by the
cause, so an automation reacting to a session's turns never reacts to the turn
its own prompt started. The cause stays on the host that sent it: a prompt
forwarded to another host carries none, since that host's automations are not
this one's.

## API

Protocol 6.2 adds `automation.update` (routed by address), `automation.report`
(local active turn only), the optional expectation and the work history view.
Older peers cannot receive these requests.

Protocol 3.5: `automation.add` (routed by `host`), `automation.remove`,
`automation.set` (pause or resume), `automation.run` (run now under the same
policy) and `automation.runs` (routed by address), and `automation.list`
(every host's, each peer asked in turn). Errors: no automation (1016), name
taken (1017), init.lua's automation (1018). An agent's add records it as the
creator, with its kind and session; an add forwarded from another host records
the pairing it came through, and may not claim one of this host's agents. The
CLI is `muxsy automation …`, and the MCP tools are `automation_*`.

Every change the engine makes passes through its save hook, where the daemon
also publishes `automation.changed` (3.7) naming its host; peers' notices
are relayed. The picker's automations screen (`internal/ui/picker`,
`automations.go`) lists every host's automations when it opens and again on
each notice, and on a host's link coming back, since notices sent while it was
down are not resent.
