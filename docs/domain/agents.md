# Agents, sends and waits

An **Agent** is a coding agent (Claude Code, Codex, Devin or Pi) running in a pane,
with an id such as `a3`. A pane has at most one: the outermost agent process in
it. A **Send** is a message queued for an agent (`m7`); a **Wait** waits for a
turn (`w2`). An **Input** is a person's keys or text answering what an agent
waits on.

## Agent states

```mermaid
stateDiagram-v2
  [*] --> Unknown: spawned, before its first report
  [*] --> Settled: comes up ready
  Unknown --> Settled
  Settled --> Working: a turn begins
  Working --> Settled: the turn ends (ok · aborted · errored)
  Working --> AwaitingApproval: asks to run an action
  Working --> AwaitingInput: asks a question
  AwaitingApproval --> Working: answered
  AwaitingInput --> Working: answered
  AwaitingApproval --> Settled: denied
  Working --> Blocked: its screen stands still
  Settled --> Blocked: a dialog where the composer was
  Unknown --> Blocked: a dialog before its first report
  Blocked --> Working: its screen moves, or it reports
  Blocked --> Settled: the dialog is gone, or it reports
  Settled --> Exited
  Working --> Exited
  AwaitingApproval --> Exited
  AwaitingInput --> Exited
  Exited --> [*]: its pane is gone
```

- **Settled** carries the outcome of the last turn: `ok`, `aborted` or
  `errored`, or none when the agent only came up ready.
- **Every state records its source:** `hook` (the agent's own report), `screen`
  (read from the pane), `liveness` (its process is gone) or `started` (muxsy
  started it and no report has arrived).
- **Restored.** An agent read back after a daemon restart is shown as
  restored until it reports again.
- **Failed launch.** A managed tmux pane kept after a process failure is
  still inspectable, but the Agent is exited, even if it never reported.
  Recovery targets that launch only. Retry starts a different Agent and
  never inherits the old queue. Only an explicit choice can create a new
  send from a dropped first prompt.
- **Pane gone.** An agent whose pane is gone is forgotten from whatever state
  it was in, and `agent.exited` is reported for it.
- **Not settled while work remains.** An agent with an open turn or a running
  subagent stays working.
- **Blocked** is a wait no report named, read from the screen: a turn whose
  screen stood still for ten seconds, or a dialog between turns. Pi reports
  questions directly: an unknown idle editor is not a dialog. It returns to
  the state it interrupted: a turn's once its screen moves by itself, one
  between turns once the dialog is gone, either on a report. With
  `AwaitingApproval` and `AwaitingInput` it is an **asking** state.
- **Followed from its screen.** An agent of a program that reports nothing,
  as a Devin Cloud session's, takes every state from its screen: unknown
  until its first turn, working while it shows itself busy, settled (`ok`,
  or `aborted` when it stopped for direction) once its status line is drawn
  under the latest prompt, and never awaiting an approval or input, only
  blocked. A restored one is current at its next read.

### Resource samples

A sample belongs to one run. The last request replaces the previous
sample as a whole, so a response without a measured duration never
inherits one. A reported zero duration is valid. An empty usage record
does not prove that a request was free. A context estimate expires on
a model change, compaction or new response until the program supplies
another. It estimates occupancy, not the remaining budget before automatic
compaction. A failure code accompanies an errored outcome, not later work.

### Observed turn timing

The first observed start opens a span until the agent settles with an
outcome. Overlapping submissions share that span. Tools and questions do
not reset it. A screen showing a complete turn between reads gives only
an end. Exit or coming up ready without an outcome discards the open span.
The last tool is a name, never its arguments or a claim it is still running.
Selection updates are not progress. The owning host records timestamps;
clients compute elapsed wall time, not inference time.

### Reported model and reasoning effort

A run can report either value or both. Missing fields preserve the last
observation, except that a different model invalidates the old effort.
The first observation of the current combination sets `selection_since`.
A selection belongs to the run, never the durable identity. Restoring a run
restores its last observation; a new run starts with neither field. A report
of just a selection can't confirm restored lifecycle state, end a block,
advance a Wait or change what needs attention.

### Agent events

Three moments are told to hooks and automations, at most once each, after
they happen. A burst beyond the daemon's queue is dropped and logged rather
than delayed:

| Event | When |
| --- | --- |
| `agent.settled` | a turn ended, with its outcome; coming up ready is not one |
| `agent.asked` | the agent waits on an approval, a question or a dialog (`blocked`, told once per block) |
| `agent.exited` | the agent's process or pane is gone |

Each names the host, agent, kind, session, pane and state, and the
**cause**: the automation whose prompt started the turn, if one did. A restarted daemon does
not report what agents did while it was down.

## Agent identities

An Agent is one run, `a3`. When a run reports a conversation its program
can reopen, the host remembers that conversation as an **agent identity**,
`g3`, with its directory, the Session it ran in and when it last
reported. Every later run that reports the same conversation, after a
restart, a restore or a resume, is a run of `g3`; a run is never reused,
so a Send or Wait naming `a3` cannot land on its successor.

- **Stopped.** An identity with no live run is stopped. Clients list the
  ones that reported in the last 7 days, newest 50 per host.
- **Resume.** Starts a new run on the conversation, in its directory: in a
  new window of the Session its last run was in, or, if that Session is
  gone, in a new Session of its name. A live run of the conversation, an
  unavailable transcript or directory, or a program that cannot resume
  refuses it.
- **Pins** move with the identity: a person's pin on a run is kept for the
  identity, and its next run starts pinned. Other marks, Sends and Waits
  stay with their run.
- **Initiator and labels** belong to the identity: who started its first
  run, and the `key=value` labels given at spawn or fork, together with
  those of the agent that started it. Every later run has them.
- **Send to an identity.** A send naming `g3` goes to the run that has the
  conversation open. A stopped identity takes it only with `wake`, which
  resumes it with the message as its first prompt.
- **Who resumes.** A person, an agent or an automation.
- **Automations** opt in with `target.continue_conversation`: each run
  prompts the identity's live run, or resumes it in the target session,
  instead of whichever agent the session has.

## Restart and resume

In the local tmux picker, restart replaces an idle run with an agent on
the same saved conversation, in the same pane and Session. It does not
close the Session, release its worktree, or forward requests to peers.
The replacement gets a new run ID; old Sends, Waits, and marks do not
move to it. Restart refuses an unsafe or unconfirmed stop rather than
force-killing the program or starting a blank conversation.

## Attention

An agent's **attention** is what it needs from a person: a status, a reason,
and four marks a person sets. The daemon derives it, as a pure function of the
agent's record and the time, and stores none of it
([ADR 0025](../adr/0025-attention-is-derived-from-the-agent-and-a-persons-marks-live-on-it.md)).

| Status | The agent |
| --- | --- |
| `needs_you` | asks (`asking`), or its last turn errored and has not been seen (`failed`) |
| `unread` | came to rest after a turn that ended well (`finished`), or exited (`exited`), since it was seen |
| `working` | works, or muxsy started it and it has not reported |
| `idle` | has nothing to look at: rested and seen, a turn the person aborted, or ready with no turn yet |
| `snoozed` | is hidden until a time, unless it asks or fails again after the snooze began |
| `settled` | is hidden until it next changes state |

- **Marks are times, compared with `Since`.** The agent's `Since` is when it
  last changed state, and is its `returned_at`. *Seen* is the latest time a
  person saw it: unread means it came to rest after that. A *snooze* records
  when it was set and when it ends. A *settle* hides the agent until `Since`
  moves past it. A *pin* is a flag that keeps an item in the inbox's first section,
  whatever its state. Marking changes no state.
- **Bulk marks cover the results shown.** A bulk seen marks through each
  row's `returned_at`. A settle with `through` refuses a different
  `returned_at` under the tracker's lock, so it cannot hide a newer turn.
- **Every turn counts.** A turn an automation or another agent started is
  unread like any other: separating them is left until it is needed.
- **Seen by looking.** At the host's own socket, a person's `session.switch`
  marks the agents in the window it shows seen, and their `agent.send` to or
  `agent.input` for an agent marks it seen as of that moment. A call over the
  network, such as another host's or a paired client's, marks nothing: that
  client marks with `agent.mark seen` and the `returned_at` it showed. A client
  attached to a terminal nobody watches is not looking.
- **Only a person marks.** An agent, a call another host forwards for an agent
  and a command muxsy runs for a hook or automation are refused
  ([ADR 0027](../adr/0027-only-a-person-marks-an-agent.md)).
- **Marks go with the record.** A new session id in the pane, a closed pane, or
  an agent started again by a restore begins unmarked. An item lives only
  while its agent does.
- **An asking agent is not settled away.** A settle never hides one that asks.
  A snooze hides one already asking until its time, or until it asks again
  after the snooze began.

## Sends

```mermaid
stateDiagram-v2
  [*] --> Queued
  Queued --> Held: busy, asking, a draft, or an earlier indeterminate Send, not dismissed, with no turn begun and ended since
  Held --> Submitting: clear again
  Held --> Queued: the daemon restarted
  Queued --> Submitting: saved before touching the pane
  Submitting --> Held: the final check could not confirm a clear composer
  Submitting --> Submitted: pasted, Enter pressed, the agent began a turn
  Submitting --> Indeterminate: no sign within 10 s, the paste or Enter failed, or the daemon stopped mid-paste
  Queued --> Dropped: the agent is gone
  Held --> Dropped: the agent is gone
  Submitted --> [*]
  Indeterminate --> [*]
  Dropped --> [*]
```

- **One at a time per pane,** in order, and only when the agent is settled
  (or still unknown, as a just-spawned agent is) with no dialog and an empty
  composer. The daemon checks the screen again after saving `submitting`,
  and on tmux pastes in the same step as that check, only onto the screen it
  read. A key the agent has read and not yet drawn cannot be seen.
- **Never typed twice.** Every step is saved before it touches the pane, and
  an indeterminate send is never retried, since it may have landed. It,
  or one a stopped daemon left `submitting`, holds later sends for the same
  agent: a late report cannot tell muxsy
  which send started the turn. The hold lifts once the agent has begun and
  ended a turn since that send was typed, or a person dismisses the send; a rest
  alone does not lift it. Sends for an agent that goes away are
  dropped, not delivered to a replacement.
- **From and Cause.** A send records the agent that sent it (`from`, empty for
  a person) and the automation that sent it (`cause`). A message from an agent
  arrives in an envelope naming the sender and saying how to answer.
- **Kept a day.** A finished send is kept 24 hours for status checks and
  waits. An indeterminate send also stays while its agent is tracked, so
  expiry cannot clear the hold.

## Waits

A wait waits for the turn a send started, or for an agent's turn by its own
id, until a deadline (10 minutes by default, 24 hours at most). It answers:

| Result | Meaning |
| --- | --- |
| `reached` | the turn ended |
| `needs_input` | the agent waits on an approval, a question or a dialog, which a person answers |
| `exited` | the agent is gone, or the send was dropped |
| `timed_out` | the deadline passed |
| `pending` | still waiting; call again with the wait id |

A wait outlives a lost connection and a daemon restart: it is kept with its
deadline, and the caller resumes it by id. Its answer is decided once: every
call after the first answer, from any caller, gets the same one. A wait on an indeterminate send
fails with its own error, since no turn is known to be that send's.

## Invariants

- A report counts only when the reporting process runs in the pane it names.
- A send's turn is the first turn that ends after the send was typed,
  measured from the agent's turn counts saved with the send.
- An agent can neither pass for a person nor for another agent: the caller is
  found from its process, never from what a call says.
- An agent may act on any session or agent, its own or not; what it does is
  recorded in the audit log. It may not answer another agent's dialog, or
  mark one.
- An agent's attention is derived from its record and the time, never stored.

## Resuming

`muxsy restore` starts an agent again on the conversation it was in: the
session id and session file its hooks last reported, saved with the layout
([restore.md](../architecture/restore.md)). The id follows the agent onto a
new conversation after `/clear`, `/new` or `/resume`, since a report with
another session id on the same pane replaces the agent's record. An agent that
has exited is not saved, and an agent whose conversation its program cannot
resume, or whose session file is gone, comes back as a shell, never as a fresh
agent. A resumed agent is a new agent with a new id, tracked as any spawned
one is.

## Inputs

A person answers a waiting agent with inputs: keys, such as `Down` and
`Enter`, or text, typed into its pane. Each input names the screen its
sender last saw, by hash, and returns the screen it left:

- **Only on the screen seen.** An input to a screen that changed since is
  refused and types nothing, so a key never lands in another dialog or, once
  the dialog closed, in the composer. On tmux the check and the keys are one
  step; a dialog the agent has changed and not yet drawn cannot be seen.
- **Only to a waiting agent,** and only from a person, never an agent or a
  command muxsy runs for a hook or automation; a message is a send.
- **Text is printable,** with no newline: Enter is a key, pressed on purpose.
- **Never retried,** and recorded in the audit log with the keys named and
  only how many characters were typed.
