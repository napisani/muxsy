# Agents

muxsy tracks the coding agents running in multiplexer panes (Claude Code, Codex,
Devin, Pi), turns what they report into one state per agent, types messages into
them safely, waits on their turns, starts new ones, and serves all of it to
agents themselves over MCP. The states, sends and waits are defined in
[`../domain/agents.md`](../domain/agents.md).

```mermaid
flowchart LR
  subgraph pane["agent's pane"]
    agent["agent program"] --> adapter["hooks or TUI plugin → muxsy internal agent-event<br/>or Pi's extension"]
  end
  adapter --> |"POST /v1/agent<br/>(unix socket)"| ev["serveAgentEvents"]
  ev --> tracker["agents.Tracker"]
  refresh["refresh: Reconcile<br/>panes · pids · screens"] --> tracker
  tracker --> changes["Changes → moments"]
  changes --> hooks["agent.settled / asked / exited<br/>hooks"]
  changes --> autos["event-triggered automations"]
  tracker --> deliverer["delivery.Deliverer"]
  deliverer --> |"paste, submit, view"| pane
  send["agent.send"] --> deliverer
  wait["agent.wait"] --> tracker
```

## Agent programs

An agent program is a package under `internal/agents/` (`antigravity`,
`claude`, `codex`, `devin`, `opencode`, `pi`) implementing the interfaces in
`internal/agents/program.go`, registered in `internal/agents/kinds`. A package may hold more than one kind:
`devin` is Devin's CLI running here (`devin`) and driving a Devin Cloud
session (`devin-cloud`, started as `devin --cloud`), which share its screen
reading.

| Interface | Required | Answers |
| --- | --- | --- |
| `Reporter` | yes | folds one report from its adapter into the agent's state |
| `Prompt` | yes | reads from the screen whether a message can be typed: idle, a draft, a dialog |
| `Replies` | yes | the latest answer, from its session file |
| `Historian` | optional | the conversation as turns, a page at a time, from the record the program keeps ([ADR 0051](../adr/0051-a-conversation-is-read-from-the-agents-own-record.md)); every program but Devin Cloud |
| `Adapter` | yes | the hooks or extension `muxsy agent adapter <kind>` prints |
| `Hooks` | optional | turns a command hook's stdin into a report |
| `ScreenWatcher` | optional | what hooks miss: Claude's interrupted turn or denied action |
| `Quitter` | optional | native quit keys for a verified idle composer |
| `Resumer` | optional | arguments to reopen a known conversation |
| `IDResumer` | optional | it finds a conversation by ID alone, so restart and restore look for no session file (OpenCode) |
| `Launcher` | optional | the command that starts it (init.lua's `agents` setting may replace it) |
| `MCPServer` | optional | arguments that give one run of it muxsy's MCP server |
| `Tuner` | optional | the efforts it takes, and the arguments that start it on a model and effort, which `init.lua`'s `agents` and a spawn choose |
| `ModelLister` | optional | the models it can start on, each with its efforts when it says, by running its program; `agents.ModelCatalog` keeps each list six hours and lists again the first time it is needed after that |
| `SetupChecker` | optional | for `muxsy doctor`, from its own config files: its adapter installed and current, muxsy's MCP server registered, settings muxsy needs |
| `SkillLister` | optional | filesystem skill metadata and the text to insert, without starting the agent |
| `HookImporter` | optional | whether a hook written for another program was run by this one, as Devin runs Claude Code's |
| `ScreenOnly` | optional | that it reports nothing, so its `ScreenWatcher` follows its turns and its pane's process stands for it ([ADR 0039](../adr/0039-a-program-that-reports-nothing-is-followed-from-its-screen.md)) |

Nothing outside these packages names an agent. A new agent is a package and
a line in `kinds`, plus its fake in `e2e/agents` (a test fails until both
exist). See [ADR 0010](../adr/0010-agent-state-from-the-agents-own-hooks.md).

## Skill catalog

`agent.skills` reads skill frontmatter on the target host and caches it by
program and working directory for one minute. A running agent selects its
pane directory. For a new worktree, a client can ask about the source
checkout before the destination exists. Adapters decide how to format a
selection (`/skill:name` for Pi, `/name` for Claude Code, `$name` for Codex).

Muxsy scans these directories:

- [Pi](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/skills.md):
  `~/.pi/agent/skills` (or `$PI_CODING_AGENT_DIR/skills`), `~/.agents/skills`,
  the working directory's `.pi/skills`, and project `.agents/skills`. Pi 1.7.0
  also checks ancestors for `.agents/skills` outside Git; muxsy does not.
- [Claude Code](https://code.claude.com/docs/en/skills#choose-where-skills-load):
  `~/.claude/skills` (or `$CLAUDE_CONFIG_DIR/skills`) and project
  `.claude/skills`. Claude Code 2.1.333 does not discover `.agents/skills`
  directly, in a checkout or at home. A skill directory symlinked into
  `.claude/skills` is discoverable. Muxsy omits `user-invocable: false` skills.
- [Codex](https://developers.openai.com/codex/skills): `~/.agents/skills`,
  project `.agents/skills`, and `~/.codex/skills` (or `$CODEX_HOME/skills`),
  including its on-disk `.system` skills. Codex 0.172.0 recognizes the
  `.codex/skills` compatibility path; the catalog does not scan Codex's
  documented admin directory, `/etc/codex/skills`.
- [Devin](https://docs.devin.ai/cli/extensibility/skills/overview), as
  `devin skills paths` lists them in 3000.18.2: project `.devin/skills`,
  `.cognition/skills` and `.agents/skills`, and `~/.config/devin/skills`,
  `~/.config/cognition/skills` (`$XDG_CONFIG_HOME` moves both) and
  `~/.agents/skills`, inserted as `/name`. The skills Devin imports from other
  programs' directories are left to those programs' lists. `devin-cloud` has
  none here: its skills are on its own machine.

Muxsy checks project paths from the working directory up to its Git checkout
root, or only at the working directory outside Git. This is a filesystem
inventory, not an agent's effective command menu. It does not consult
plugins, package declarations, skills not on disk, settings overrides or the
agent's trust state, and never runs hooks or reads skill instructions into
the catalog. Each scan has a shared budget across its roots. Exceeding it
or encountering an I/O error fails the request instead of caching a partial
list. A refresh cannot be overwritten by a scan that began earlier.

## Reports

Claude Code, Codex and Devin hooks run `muxsy internal agent-event <kind>`,
which reads the hook's stdin, makes a report with the `Hooks` interface, and
posts it to `/v1/agent` on the daemon's socket. Pi's extension posts the same JSON
line itself. Pi queues reports in its terminal UI, sends them in order with
one second per request, and drains the queue on session shutdown. The worker
owns its socket requests; a daemon that does not answer never stalls a turn.
The extension is bundled with Effect and embedded in Muxsy, so installing it
through `muxsy agent adapter pi` requires no npm packages on the Pi host.

Antigravity CLI reports `SessionStart`, `PreInvocation` and `Stop` through
command hooks. Several model invocations can belong to one turn; Muxsy
opens it only on the first. Antigravity does not report approval or form
dialogs through these hooks, so the ordinary screen-blocked path covers them.

OpenCode 2.x loads a local TUI plugin. It reports only the active route and
marks the composer with its conversation ID (or `new`). Delivery checks that
marker before paste and again before Enter, with a guarded write when the
multiplexer supports it. On a route change the plugin retires the previous
pane binding. It reads native history when reopening a conversation and
reports a bounded latest reply with the turn result; the daemon saves that
reply in its agent snapshot. Resume takes the native conversation ID, not a
reply file. Both adapters use `muxsy internal agent-event`. Neither accepts
a per-run MCP server flag; configure MCP in the agent itself.

A report names the pane, the agent's own session ID, its PID and the event,
with a turn ID, tool, working directory, transcript path and reply when the
adapter has them. Muxsy resolves the reporting context from `api.CallerFrom`
and its runtime paths. `agent-event` uses that lookup for each hook; the Pi
and OpenCode plugins use `muxsy internal agent-context` at startup. It does
not contact the daemon and returns no context outside a pane. Neither plugin
needs to know which multiplexer runs it.

Devin also runs the hooks in Claude Code's settings, muxsy's among them, with
its own payloads. `agent-event` asks every `HookImporter` whether it ran a hook
written for another kind (Devin sets `DEVIN_PROJECT_DIR` for each hook it
runs), and reports that hook as the importer's, read by its `Hooks`, so a
Devin pane shows Devin, through Claude Code's hooks alone if need be. Devin
runs none of the Claude Code hooks for its session's start; a report of the
same turn from both sets counts once. A Devin Cloud session runs its hooks on its own machine, so
`devin-cloud` reports nothing: its `ScreenWatcher` starts a turn when the
screen shows it busy and ends it when the status line is drawn under the
latest prompt, and a new latest prompt already ended is a turn begun and
ended between two reads. Its answer is read from below that prompt. muxsy
follows only one it started, since only those it has a record of.

`serveAgentEvents` believes a report only when the process that connected
runs inside the pane it names: it compares the connecting process's ancestry
(`SO_PEERCRED`/`LOCAL_PEERPID`, read at accept) with the pane's root process.
This is why Codex's shared hook server, whose environment names the first
Codex's pane, is refused. A report from an agent nested inside the pane's
agent, such as Claude Code serving Pi a model, is dropped: the pane's agent is
the outermost.

Command hooks keep each encoded report within 64 KiB. If a reply would
push a report over that limit, omit optional observations first, then the
reply if necessary, so the daemon still sees the turn end.

### Reported model and effort

A lifecycle report can carry a partial `selection` (model and reasoning
effort). The command adapters read Claude Code's `model` and `effort.level`
and Codex's `model`. Pi reads the session's provider/model and thinking
level at startup and on each agent start. Claude's `PostModelSwitch`
(`to_model`) and Pi's `model_select` and `thinking_level_select` produce a
selection-only event. Neither Devin's last transcript step nor a model name
on a screen establishes a live selection.

The same admission rules cover resource-only reports. Pi 1.11's
`getContextUsage` returns estimates and can return null tokens after
compaction. Sample it at startup and settlement. `message_end` provides
the assistant usage and optional monotonic `durationMs`; `session_compact`
reports completion. Claude Code's [StopFailure](https://code.claude.com/docs/en/hooks#stopfailure)
and [PostCompact](https://code.claude.com/docs/en/hooks#postcompact)
provide error codes and compaction completion. Do not retain their free
text. The tracker persists samples with the run.

`Tracker.Observe` accepts a selection-only event only for the existing
non-exited run in that pane with matching kind, session, launch and PID.
It cannot create a run, replace one or update a durable entry.
`Agent.Apply` folds the selection before lifecycle processing, ignoring
subagent values. A selection-only report stops there: no unblock, state
timestamp change, turn, reply or attention change. A changed selection
refreshes the list even if the agent's state hasn't changed. The run stores
the selection separately from the launch plan.

## Durable agent entries

An admitted report with a conversation ID from a resumable agent program
records an entry on the owning host. muxsy assigns one stable ID per
program and provider conversation ID. A later report can fill in or update
the transcript reference or absolute working directory without changing
the ID. A report missing either field does not erase it.

Entries are separate from the tracker's pane-bound run observations, so
retiring an observation does not delete its entry. They do not contain
transcripts, environment variables, or a persisted claim that a run is
live. Each has a short ID (`g3`), minted from the `agent_entries` counter,
and the Session (short ID and name), latest run and time of the last
report. The time moves at most once a minute, so reports do not rewrite the
row. A report from a pane without a directory takes the pane's.

The daemon's `continuity` module (`internal/daemon/continuity.go`) owns
identities: `observe` remembers each admitted report's conversation and gives
the reporting run the entry's short ID as its `identity` (`Tracker.Identify`);
a run new to an identity takes its pin, initiator and labels. A mark that pins or unpins a run with an identity is kept on the
entry.

An entry also keeps the initiator and labels of the run that first reported
it ([ADR 0038](../adr/0038-agents-carry-an-initiator-and-labels.md)). A
spawn, fork or worktree agent records them in its `AgentRequest`, and
`Spawner.Start` reserves the launch with them (`Tracker.Expect`), so a run
that reports before its launch is remembered already has them, then saves
them in the launch plan. The run shows them until it has an identity. The
initiator comes from `callerOf`: this host's calling agent, an agent a paired
host names in `from`, that host, a command the daemon ran, or a person. An
automation's own spawn names the automation. A spawn or fork's `Prepare`
adds the calling agent's labels under the call's own before routing, since
the host that starts the agent cannot read another host's agents. A resume
and a retried launch carry the entry's or the plan's, and a later sighting
fills them in only on an entry that has none.

`agent.stopped` lists recent entries no live run has open, computed from
the tracker at the time of the call, not stored. `agent.resume`, an
automation with `continue_conversation`, restart and restore all start a
run through `Spawner.Start` with `AgentStart.Resume`; each refuses a
conversation a live run has open. The daemon's `continuity` module owns
that decision for `agent.resume` and continuing automations: it answers
whether a conversation runs, is starting or is stopped, and resumes one,
one decision at a time. A resumed run counts as live for its conversation
until it reports, since a new run has no conversation in the tracker before
then; a continuing automation's prompt goes to the live or starting run, or
becomes the resumed run's first prompt. A send naming an identity takes
the same path: `continuity.reach` delivers to the live or starting run, and
resumes a stopped one only when the send says `wake`. Restart and restore ask
it whether another run has a conversation open. One decision runs at a time,
and a caller whose call has ended stops waiting for its turn. `agent.stopped`
pages through the 7-day window until it has 50 matches. Anyone may resume
([ADR 0037](../adr/0037-agents-may-bring-back-a-stopped-agent.md)). An
automation keeps the identity it
continues, and the run it last prompted, in its state; until that run's
report names the identity, the entry's `last_run` finds it.

The daemon reserves the pane against delivery, prepares a normal spawn
with its hooks, then tmux compares the full captured screen, cursor and
pane-root PID in the same command queue as the program's quit keys. A
pane-local `remain-on-exit` protects the pane until a replacement launches,
including after an unresolved quit. A managed replacement inherits the
same failure protection as a new launch. Report admission and retirement serialize
per pane so a report from the old process cannot join the replacement.
Success requires the replacement to report the same conversation.

## Failed launches

Every managed start goes through `Spawner.Start`, including layout panes,
forks, automation launches and replacements. The tracker keeps the launch
directory, requested tuning, fork or resume source, worktree and first send
ID with the reserved launch ID. It never persists the command, prompt bytes
or environment values as part of the plan. Worktree retries resolve the
profile and any pane variables from trusted configuration, using the original
layout request and pane position. They never repeat setup. A native conversation change
within the launch does not lose the plan.

tmux sets pane-local `remain-on-exit failed` before starting the command.
The first tmux call returns the placeholder pane and PID. The second
replaces only that process. If the reply is lost, a bounded check independent
of caller cancellation removes only the original placeholder and accepts a
replacement only when the launch stamp matches its PID. Managed launches,
restarts and retries pass the tmux script on stdin so command diagnostics
do not include environment values.

A dead pane is
liveness evidence even before the agent reports a PID. The daemon joins
the dead pane to its exited launch for Sessions. It does not infer failure
from elapsed time or a missing turn.

Recovery locks pane input and refuses an in-progress delivery. The backend
checks the session, dead flag and launch/PID stamp in the same tmux command
queue as replacement or dismissal. tmux 3.8 clears `pane_pid` on exit.
For managed launches and guarded restarts, a pane option remembers the PID.
Between losing the live PID and seeing the dead flag, a restart keeps
polling. Only a dead pane with the expected PID confirms the exit.
A global `pane-created` hook updates it on respawn without changing the
launch stamp, so even a replacement that has already exited invalidates
the old recovery. Without that hook the guard requires tmux's own PID.
Last-pane dismissal goes through session removal with that conditional
close in place of an unconditional kill.
Retry goes through the spawner again, with a fresh launch ID. Only the
delivery ledger can authorize a requested first prompt: the original send
must be dropped and match launch, pane and program. The new send retains
its automation cause, not the old send ID.

## The tracker

`agents.Tracker` holds one `Agent` per pane:

- **`Observe`** folds a report in through the program's `Reporter`. A new
  agent session id in a pane replaces the agent there with a new id (`a7`).
- **`Reserve` and `Spawned`** give an agent muxsy starts its id before it
  reports, through `MUXSY_AGENT` in its environment. Its first report joins
  that record. Adapters include the launch ID when available. Once a newer
  managed launch owns the pane, a report tagged with an older launch does not
  update the tracker, remember a conversation, answer a wait or emit an event.
  An unmanaged process reopening a conversation after a confirmed exit
  gets a new run when its PID changes. A PID change alone is not proof.
- **`Reconcile`**, on every refresh, forgets agents whose pane has left, as
  `snapshot.Watcher` decides, exits
  those whose process is, and lets a `ScreenWatcher` read the screen. The
  checks run without the tracker's lock, so a slow capture holds up no report.
  A replacement or lifecycle report invalidates an in-flight check even
  if the visible state stays the same. Selection and resource samples alone
  leave those checks valid.
- **`blocked`.** `Reconcile` also hands every agent not waiting on a report
  to `Agent.Look`, at most once a second each, which needs no program's
  knowledge beyond its `Prompt`. An agent whose screen (text and cursor)
  stood still for `BlockedAfter` (10 s) while working, or which shows a
  dialog, or no composer once it has reported, between turns, is `Blocked`,
  remembering the state it was in. For a `DialogReporter` such as Pi, a
  missing composer between turns still prevents a paste but does not
  indicate a question. Its extension reports questions directly.
  Each program redraws a spinner or a timer
  while it works, so a still screen means it waits on something no hook
  named. A turn's block ends when the screen moves by itself; a block between
  turns when the composer is back with no dialog, whether the screen moved or
  not, since an answer can leave an idle screen that never moves again. Any
  lifecycle report ends either, before the program's `Reporter` reads it, and the
  screen must then stand still afresh. `Tracker.Typing` and `Typed` bracket
  an input: no look reads the screen while one is under way, nor one begun
  before it ended. `Changes` tells `agent.asked` once per block in a turn,
  however often its screen moves under the dialog.
- **Activity.** Compare starts and turns ended around both a native report
  and a screen finding. Keep [observed times](../domain/agents.md#observed-turn-timing)
  on the run. List projection joins the oldest pending Send per agent from
  one ledger snapshot. Clock ticks alone do not publish a new list.
- **Counts.** `Starts` and `Settles` count turns begun and rests reached;
  `Ended` keeps the latest finished turn ids. Waits and the automation loop
  guard measure against them.
- **Restarts.** Agents are saved to the store and read back marked
  `Restored` until they report again.

### Agent events

`Tracker.Changes` returns what agents did since the last call: a turn ended
(`agent.settled`, with its outcome, told by the rest count rising even if the
next turn has already begun), a wait for an approval or answer
(`agent.asked`), or an exit (`agent.exited`). Agents read back at start count
as already heard of, so a restart reports nothing they did before it.

The daemon turns each change into a `Moment` after every refresh: the
host, the session the pane is in, the time the state changed, and the
automation that caused the turn. Moments are queued (256 at most; past that
they are dropped and logged) to one goroutine that fires the hook event and
then starts the automations it triggers. Hooks of these events run in the
background unless one asks to block, and each automation run is its own
goroutine, so only the order they start in is fixed. See
[automations.md](automations.md).

## Attention

`Agent.Attention(now)` (`internal/agents/attention.go`) derives what an agent
needs from a person: a status and a reason from its state, outcome and `Since`,
then the person's hiding. The marks are five fields (`Marks`: seen, settled,
snoozed at and until, pinned) embedded in `Agent`, so they are saved with the
agent by the existing flow (`Tracker.Unsaved`, the `agents` table's JSON body)
and go with the record ([ADR 0025](../adr/0025-attention-is-derived-from-the-agent-and-a-persons-marks-live-on-it.md)).
`wireAgents` derives it for every list, so it rides on `api.Agent` in
`session.list`, `list.changed` and a peer's `host.changed`
([ADR 0026](../adr/0026-attention-rides-on-the-agent-list.md)). It holds
statuses and times only, so `api.Diff` is quiet until something happens, and a
snooze ending is noticed by the next poll, within `DefaultPollInterval`.

`agent.mark` (`internal/daemon/mark.go`) is routed to the owning host like
`agent.read`. `prepareMark` refuses an agent, a forwarded agent and a command
the daemon runs, where the call arrives and where it is applied, as
`prepareInput` does ([ADR 0027](../adr/0027-only-a-person-marks-an-agent.md)).
`Tracker.Mark` applies the action under the tracker's lock and bumps the
version; `Changes: true` refreshes the list. A person's `session.switch`
(`seenOnSwitch`, the agents in the window it shows), `agent.send` and
`agent.input` (as of the moment of the answer) mark the agent seen through
`Tracker.MarkSeen` and `Tracker.Mark`, when the caller is a person at this
socket (`caller.person`): not an agent's, not a hook's or automation's, and not
over the network. The relay passes a peer's attention on,
dropping one whose status it does not know. `present.Inbox`
(`internal/ui/present/inbox.go`) is the one grouping and ordering every client
shares. Pinned agents have a section of their own at the top, ordered by
session name rather than by when they returned, so a pinned one never moves or
folds away as its state changes.

## Delivery

`internal/agents/delivery` types messages into panes, one at a time per pane
([ADR 0011](../adr/0011-delivery-only-between-turns.md)):

1. `Enqueue` saves the send as `queued` and wakes its pane's worker.
2. The worker holds it (`held`, with a reason) until the agent is settled (or
   still `unknown`, as a just-spawned agent is), pane input is enabled, no
   dialog is on screen, and the composer is empty. It rechecks every second,
   since enabling input or clearing a draft need not raise an event.
3. It saves `submitting` with the agent's turn counts, then reads the screen
   again. If the composer is no longer clear or the screen cannot be read,
   it saves `held` without writing to the pane. Otherwise it pastes onto that
   screen only (`mux.Guarded`), holding the send if the screen changed, waits
   100 ms so Enter is not read as part of the paste, and presses Enter.
4. It confirms within 10 s that the agent began a turn: `submitted`.
   Until then it asks the daemon to read the agents again each second
   (`Deliverer.LookAgain`), since an agent followed from its screen is seen
   starting only when its screen is read. Otherwise the send is `indeterminate` and never typed again. An earlier
   send that may have reached the agent (indeterminate, or left `submitting`
   by a daemon that could not restore it) holds later sends for the same
   agent until the agent's start and ended-turn counts have both passed
   those saved with it, or a person dismisses that send (`Remove`, which leaves it
   `indeterminate`). The ledger keeps that send while the agent is tracked,
   including across restart. Pi's reports name their turn, so a later one begins
   a turn whose `agent_start` was lost, and a start arriving after its turn ended
   is ignored.
5. A send to an agent that left is `dropped`.

A held send to an agent that has shown no prompt says what it waits for: its
worktree's setup (`Deliverer.Starting`), or after two minutes, that it has not
started.

`Queue` lists what an agent has yet to take, and `Remove` lets a person take a
send off it until step 3 saves `submitting`. The worker reads a send before it
saves a move, so `save` refuses to move one removed in between.

A send to an agent observed waiting on someone (`State.Asking`: an approval,
a question or `blocked`) is held. On tmux the final check and the paste are
one step. The guard checks `pane_in_mode`, since copy mode would take the
Enter, and `pane_input_off` alongside the screen and cursor:
tmux can discard input without an error or any visible change. A drawn draft
holds the send, but a key the agent has read and not yet drawn cannot be
seen, and Rex has no such guard.
The text goes through stdin to a named tmux buffer. A separate
`source-file -` reads the quoted `if-shell -F` check from stdin, so neither
the prompt nor the screen has to fit in a tmux command argument. A balanced
tree of comparisons keeps tall panes within tmux's format nesting limit.
Only an explicit refusal means the paste can safely be retried.

For a queued send, status and waits report the oldest pending send on that
pane and its reason. The worker and status use the same ordering. The reason
is derived at read time so it disappears when the earlier send moves on.

Every move is saved before it touches the pane (`delivery.Book`, kept in the
database by `daemon.StoreBook`). On start, `Restore` makes a send caught
`submitting` indeterminate and puts held sends back in the queue. A send
records `From` (the sending agent) and `Cause` (the automation), which the
loop guard reads back through `CauseOf`.

### Who is sending

The daemon tells who made a call in one place, `Server.callerOf`
(`internal/daemon/provenance.go`), from the connection and the connecting
process, never from the call's params. It finds this host's calling agent,
the nearest agent among the process's ancestors, an agent of a `ScreenOnly`
program being the process its pane runs; the agent a paired peer's
daemon names in `from`, believed only on a peer's connection; the pairing; and
whether a command this daemon ran made the call. Each use asks it its own
question: the sender for envelopes and the audit log, whether an agent or a
command muxsy ran is behind a dialog answer or a mark, whether a person made
the call at this socket, the initiator of an agent it starts, and the `from` a
forwarded call carries. A message from an agent is wrapped
in an envelope (`delivery.Envelope`) naming the sender and saying how to
answer, between fences carrying a token the sender cannot know.

## Waits and reads

`agent.wait` waits for the turn a send started (its turn ends when the agent
ends a turn past the count recorded with the send, even if it starts another;
coming up ready ends no turn) or for an agent's turn by its own id.
It answers `reached`, `needs_input` (a question or approval), `exited` or
`timed_out`. Each call holds at most 25 s and answers `pending` with a wait id
when still running, so it never outlives a call timeout. The wait is kept in
the database with its deadline (10 minutes by default), so a caller resumes
it after a restart. Its first answer is saved before it is given, and stands:
a later call, or another caller on the same wait, gets that one, and an
answer the database could not save is not given, so the call answers
`pending` to be asked again (`internal/daemon/waits.go`). An indeterminate
send cannot be waited on, since no turn is known to be its.

`agent.read` returns an agent's screen as text, or with `last_reply` the
answer its latest turn ended with: the reply a Claude or Codex hook reported,
else a reply saved in its observation (OpenCode) or the program's session
file, read through the daemon's reply cache.

`agent.history` returns the conversation as turns. `internal/conversation`
assembles a page: what fits in one, when a record is worth reading again, who
sent each prompt, which widget a step opened, and why there is nothing to show.
`agents.ReadTurns` scans a session file backward to the prompt a page begins at
and, when records name their parent, follows them. Pi, Claude, Codex and
Antigravity share it and each supplies a `ReadRecord` for one line. Devin's
transcript is one document, read whole. OpenCode is asked through its `api`
command. The daemon names a prompt's sender from the send that typed it, while
the ledger keeps it, or else from the wrapping muxsy put around the text
(`delivery.ReadPrompt`), which must be whole. It keeps the last pages read, cut to
what it sends, until the file changes or, for a program it asks, a moment has
passed. Clients that ask together share one reading. A program without a
`Historian`, a record that cannot be read, or an answer with no conversation
around it comes back as a `problem`; a file not written yet is an empty
conversation. Clients show the last reply with the problem, except that a page
already showing the conversation keeps it and says that it is behind.

## Answering a waiting agent

`agent.input` (`internal/daemon/input.go`, [ADR 0020](../adr/0020-a-person-answers-an-agents-dialogs.md))
is how a person answers what an agent waits on, from the picker's answer mode
or `muxsy agent input`. It is routed to the agent's host like `agent.read`,
and in order:

1. **Caller.** `prepareInput` refuses a call made by an agent, found from
   the process's ancestry or a forwarded call's `from`, where it arrives and
   again where it is answered, and one from a command the daemon itself runs
   for a hook or automation (its pid among the caller's ancestors). Text must
   be printable: a newline would press Enter after the one screen check.
2. **State.** The agent must be asking (`State.Asking`).
3. **Screen.** The pane's `mux.View` must hash (`View.Hash`: text and
   cursor, not colors) to the `screen` the caller names, the hash of the
   screen it was last shown. A changed screen refuses with the screen now.
4. **Input.** Named keys are pressed together, characters and text typed
   through a buffer without bracketing, since tmux splits `send-keys`
   arguments at a trailing `;`. All of them go in one guarded write
   (`mux.Guarded`), only onto the screen just checked; a screen that moved
   since refuses as in 3. One input runs at a time.
5. **Receipt.** It reads the pane every 25 ms until the screen stands still
   for 100 ms, at most a second, ends the input with that screen
   (`Tracker.Typed`), and answers with it and its hash for the next input.

The hash chain means a key reaches only a screen its sender saw: once a
dialog closes, the agent's spinner moves the screen and the next key is
refused. Every input is audited, a person's too (`AuditPeople`), with the
method's own `Detail`: keys by name, characters and text only counted, since
a person may type a secret.

## Spawn

`internal/spawn` starts an agent in a new session, a new window of an
existing session, or a worktree's session:

1. pick the command for the requested kind: init.lua's `agents` profile, else
   the program's `Launcher`. Spawn needs a kind; clients default it from
   `agent.kinds` (init.lua's `default_agent`, else the first installed), as an
   automation recipe without one does;
2. add muxsy's MCP server for that run when the program is an `MCPServer`;
3. fire `spawn.creating` (a hook may veto), reserve the agent id, and start
   the pane with `MUXSY_AGENT` set;
4. record the agent, fire `spawn.created`, and queue the first prompt as an
   ordinary send, which waits until the agent is ready.

With a new worktree, spawn hands the request to the worktree manager, which
opens the worktree's session with the agent in its layout's agent pane. The
first prompt then also waits for setup ([worktrees.md](worktrees.md)).

A fork (`agent.fork`, `internal/daemon/fork.go`) is a spawn of the agent's
kind with `spawn.Request.Fork` set to its conversation, in a new worktree
whose line starts at the one the agent's pane has checked out, or with
`here` in a new session in the pane's directory. The worktree's line is new:
`worktrees.Manager.ForkStart` refuses a name the repo has as a line, or with
no name given takes the first free `-N`, since checking out an existing line
would not start from the agent's. Spawn asks the program's
`Forker` for the command, before tuning and MCP arguments: Claude Code
`--resume ID --fork-session`, Codex `fork ID`, Pi `--fork FILE`. Claude Code
finds a session only in the project of the directory it runs in
(anthropics/claude-code#5768), so its `Fork` first copies the session file
into the new directory's project, replacing an earlier copy, and renames it
into place whole so a failed copy leaves nothing behind. In a new worktree the conversation goes to
the first agent pane only, as the first prompt does.

## MCP

`muxsy agent mcp` (`internal/ui/mcp`) is a stdio MCP server. Its tools call
the local daemon, with the same noun-first names as the CLI commands:
[session, agent, repo, worktree, automation, configuration and host tools](../../README.md#mcp-for-coding-agents).
The tool inventory and the daemon enforce the same `MCPMode.Allows` policy.
The adapter connects
afresh for each call, so it outlives a daemon restart. MCP clients time tool
calls out, so `agent_wait` returns within the 25 s hold and the agent calls it again
with the wait id ([ADR 0012](../adr/0012-agents-reach-muxsy-through-stdio-mcp.md)).
The server's `Instructions` (`internal/ui/mcp/instructions.go`), sent to every
agent when it connects, teach how the tools fit together: handing off a task,
replying to an envelope, worktrees, configuration and automations. Each tool's description
carries its parameters, states and outcomes. Nothing else needs installing in
an agent. The tool list and descriptions are held by the golden file
`e2e/mcp/testdata/tools.json`.

When `dev_feedback` is on, the server also advertises `send_feedback` and
optional `telemetry.intent` on every tool. Middleware removes telemetry before
validating ordinary arguments, even if a client missed an opt-out. After the
call, it sends the intent and outcome in a separate background RPC. At most
four writes can be in flight. If all slots are busy or the server exits, an
intent can be dropped without delaying the tool reply.
