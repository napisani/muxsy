# Orchestration future features

**The multiplexer is the control channel. It doesn't have to be the only
observation channel.** A supervisor should be able to tell which model a
worker selected, how long it has been working and what it needs without
opening its pane or sending it another prompt.

These are proposals, not a list of shipped capabilities. See
[agent programs](architecture/seams.md#agent-programs) for today's interfaces
and [agents, sends and waits](domain/agents.md) for the guarantees they serve.
As features ship, move their contracts there and remove the proposals here.

## What earns support

Prefer a reliable answer on some programs to a guess on all of them. A
capability belongs in muxsy when callers can ask the same question and trust
the meaning of the answer across implementations. A program can report
a model even if it can't change it.

- **Unknown** means the program could answer, but this run hasn't supplied
  enough evidence. A missing token count isn't zero. A launch default isn't
  an observation. Show the source and age of a last-known value.
- **Unsupported** means there's no dependable way to answer or act. Leave
  that implementation out. Don't substitute a prompt, a footer regex or a
  sequence of menu keys. Defer the whole feature if it only works with one
  theme, a private configuration or a particular multiplexer's timing.
- **Unconfirmed** means an action may have taken effect. Report the doubt;
  don't retry it blindly. Being able to type a command doesn't establish
  that the agent accepted it.

For example, a model switch can leave a picker open, ask for confirmation
or finish without starting a turn. None of those is a [Send's receipt](adr/0011-delivery-only-between-turns.md).
[A person answers dialogs](adr/0020-a-person-answers-an-agents-dialogs.md).

## Three observation channels

Give each program access to the evidence it needs through the
[agent seams](../internal/agents/program.go). Prefer native reports for
live changes, session files for recorded facts and the screen for what only
the terminal shows. Use more than one when they answer different questions.

| Channel | Context to supply to the program | What to trust |
|---|---|---|
| **Native reports** | The hook payload through `Hooks`, or the extension's own event and session context. Keep the run, conversation, turn and subagent identifiers when reported. `Reporter` interprets the event. | [Admitted reports](architecture/agents.md#reports) of starts, stops, model choices and tool calls. A subagent's model isn't its parent's. An absent event proves nothing. |
| **Session files** | The owning host's known conversation ID and transcript reference, the turn or request sought when known, and a bounded read outside the tracker lock. `Replies` reads the latest answer today; add an optional reader for other facts when needed. | A recorded response's model, usage or duration. A file can lag a hook, be incomplete or contain earlier branches. Don't pass off the previous answer as the new one or rescan a whole transcript on every poll. |
| **Screen observation** | A captured view (text and cursor), its observation time and the run it belongs to. `Prompt` reads the view; `ScreenWatcher` reads text and applies its finding against tracked state. | Composer, draft, dialog and recognizable busy or interrupted states. Mark these as screen observations. A clipped footer, spinner or line of prose can't establish token usage, request timing or successful control. |

**Keep the sources separate at the seam.** A program should be able to use
any of the three without needing all three. Extend the relevant input when
a capability needs more context, rather than giving every program the daemon
or making every report trigger a file read and a screen capture. Only the
program's package knows event names, file formats and screen conventions.
The owning host admits reports, captures views and timestamps observations.
It checks the run and conversation again after a slow read. Clients and
automations consume the same facts without branching on program names.

For example, a hook reports model A, the transcript shows that a fallback
model B served the last request, and the screen shows a picker highlighting
model C. The adapter can report A as the last selection, B as last used and
an open dialog. Neither the transcript nor the highlight confirms a switch.

**An observation alone must not advance a turn.** A usage update must not
clear a block, reset state age, confirm a Send or wake a Wait. Follow the [reported selection](architecture/agents.md#reported-model-and-effort)
example: attach metadata to existing lifecycle reports where possible and
handle observation-only updates separately.

## Priorities

[Turn timing, activity, selection and resource samples](domain/agents.md#resource-samples)
are available where the agent reports them. [Fork and resume](user-guide.md#choosing-a-model-on-fork-or-resume)
accept model and effort overrides on supported programs.
Keep extending coverage from native evidence. Do not infer usage, request
duration or failures for programs without the measurements.

The remaining control proposal is a **confirmed live change** (fit 2,
size M+). It needs both a safe control path and independent confirmation.
Fit follows the [feature audit](future-features.md#decisions-from-the-t3-code-capability-audit).

### What the numbers mean

- **Timing.** Show how long a Send has been queued, how long the agent has
  been in its current state (`Since`), and how long the current or last turn
  took. A turn continues through tools and questions. Show time awaiting
  input separately where observed. The gap from settlement to the next start
  is idle time. Expose timestamps to the picker, web, CLI and MCP rather than
  changing the agent list every second.
- **One message needn't mean one turn.** Steering, retries and queued prompts
  can share a start or stop. A screen-only turn can fit between polls. If a
  boundary is missing, leave the duration unknown. These are observations,
  not a [verified history of executions](specs/last-n-turns.md).
- **Request time isn't inference time.** A turn might take 15 minutes,
  including 12 minutes of tests and two waiting for approval. The remaining
  minute isn't necessarily model computation. Even a measured request
  includes network and provider wait time.
- **Context isn't spend.** Remaining context helps a supervisor decide
  whether to continue or delegate fresh work. Token usage describes work
  already done. Keep input, output and cache counts in their reported scope
  (attempt, turn or session). Don't sum cumulative snapshots, double-count
  retries or infer a session total from incomplete reports.

### Choosing a model

Keep **requested** (launch arguments), **selected** (the agent's last
reported choice) and **last used** (the model that served a particular
request) distinct. A fallback can serve a request without changing the
selection. A model catalog says what can be requested, not what is running.

Fork and resume accept launch tuning requests. **Switch in place** only
if the adapter can target the exact run, change the selection safely
between turns and confirm the result. Pi's `setModel` and `model_select`
make it a candidate, but the extension doesn't provide a control channel.
Don't type `/model` through `agent.send`.

## Evidence by program

These are starting points for verification, not promises about every version.
All four local programs report turns and tools. Their evidence for the other
capabilities differs.

| Program | Available evidence | Limits to check |
|---|---|---|
| Claude Code | [Recorded hooks](../internal/agents/claude/testdata/hooks.jsonl) carry startup model and effort on some events. [Native hooks](https://code.claude.com/docs/en/hooks#postmodelswitch) include model changes, compaction and failure reasons. | Distinguish session switches from one-request fallbacks. Check assistant usage in the transcript before considering a person's [status line](https://code.claude.com/docs/en/statusline). |
| Codex | [Recorded hooks](../internal/agents/codex/testdata/hooks.jsonl) carry the model throughout a turn. [Request hooks](https://developers.openai.com/codex/hooks/) can report attempt status and optional token usage. | A manual switch while idle may not be visible until the next report. Verify hook versions, retries and nested agents. |
| Pi | The [extension API](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/extensions.md) provides session model, model and thinking-level changes, context usage and compaction. Assistant messages can carry usage, response model and request duration. | Read the initial selection on session start, including restore. Context can be estimated and duration absent. |
| Devin | [Local transcript](../internal/agents/devin/testdata/transcript.json) records model names per step. [Lifecycle hooks](https://docs.devin.ai/cli/extensibility/hooks/lifecycle-hooks) report context before compaction and successful compaction. | A step's model isn't a live selection. A pre-compaction sample isn't continuous usage. |
| Devin Cloud | [Screen only](adr/0039-a-program-that-reports-nothing-is-followed-from-its-screen.md). A managed pane can show work and settlement. | No local transcript or reports. Leave model, tokens and request duration unsupported. Don't invent timestamps for work between polls. |

Before claiming support, record the real program and version, check its
[fake against the recording](architecture/seams.md#agent-programs) and test
the same promise through the client. Include a missing or delayed report,
a stale read after replacement and a manual change outside muxsy. For a
control, test rejection and lost confirmation as well as success. If the
adapter can't tell those apart, don't enable it.

## Group supervision

Each agent records its initiator and labels, selectors filter `agent list`
and `agent stopped`, and a send can wake a stopped identity (ADRs 0037,
0038). These proposals build on that.

### Show delegated runs together (A11, fit 3, explore)

`agent list --initiator` already finds what an agent started. Group those
children under their initiator in the clients so a person can jump straight
to the one asking for help.

### Conversation search (fit 3, L)

A transcript reader for each of Claude Code, Codex and Pi feeds a full-text
index in muxsy's database, caught up hourly in the background and again
before each search. Results join muxsy's own facts (host, directory, repo,
branch, initiator, labels) by kind and conversation, and cover conversations
muxsy never saw. Resuming or forking such a result first records it as an
agent identity. The readers follow each agent's transcript format, so an
agent upgrade can need a reader change.

### Fork to another host (fit 2, L)

Fork a stopped conversation onto a linked host. The source commits
uncommitted work to a private ref, bundles the line with git and sends it,
with the transcript, over the daemons' link; the target makes a worktree from
the bundle and starts the agent through the fork path. A copy, never a move:
the original stays stopped. Agents keep absolute paths in their transcripts,
and hosts can differ in agent versions, MCP servers and secrets.

### Edit an agent's labels

Labels are set when an agent is spawned or forked. Setting and removing them
later, as for an agent started by hand, would be one more method.

### Headless workers over ACP

Workers an orchestrator starts could run headless over the Agent Client
Protocol, whose cancel, permission and resume calls work on any multiplexer.
muxsy would then show those conversations itself, Claude would run on the
Agent SDK rather than the Claude Code CLI, and the agent seam would gain a
second kind of program. A change of direction; it needs its own design.
