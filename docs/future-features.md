# Future features

Features muxsy may build. Each entry says what it is, what it
needs first, and which tool it comes from when another one has it
(agent-deck, agent-manager, t3code).
When one ships, remove its entry; its design belongs in `architecture/`,
`domain/` and, if needed, an ADR.

## Decisions from the T3 Code capability audit

Snapshot of the December 10, 2026 Surface audit (`t3-code-muxsy-capability-audit`, v2).
The IDs match its feature cards. Fit is out of 5: **5** already works, **4** is a small
addition, **3** a natural extension, **2** substantial work, and **1** a change of direction.
The decision is separate from the grade: a low-fit idea can still be worth exploring.

### Pursue

| Card | Fit | What to pursue |
|---|---:|---|
| A02 | 3 | **Support more named agent programs.** Choose one adapter at a time. Tracking a program need not imply it is safe to send to it or resume its conversations. |

### Explore, not yet committed

| Card | Fit | Question to investigate |
|---|---:|---|
| A11 | 3 | **Show delegated runs together.** Each agent now records its initiator, and `agent list --initiator` finds what one started. What remains is a client view that groups an agent's children under it, so the person can jump straight to the child asking for help. |

A14 (try one prompt with several models) is now planned under
[Orchestration](#orchestration) as one prompt to several agents.

### Pass and undecided

**Pass:** A01 (Claude Code, Codex and Pi support) and A04 (model/effort at launch)
are already implemented; no new work or removal is proposed. A03 (install arbitrary
agents from an ACP registry) and A05 (switch providers mid-thread by replaying context)
are not directions to pursue. A02 is about adding named adapters, not adopting a registry.

**Undecided:** All 105 other cards had no saved decision. They remain open, not passed
or added to the roadmap. These audit marks do not supersede proposals recorded separately below.

## Agent lifecycle

### Compare the last N turns

Show the net checkout change across one conversation's last N ended executions.
Unlike T3 Code, Muxsy doesn't own the agent's execution queue. This needs a
verified execution sequence and private before/after snapshots. If a turn is
missing, explain the gap instead of showing a shorter range. See the
[Last N turns tech spec](specs/last-n-turns.md). Recording is deferred.

### Stop, interrupt and restart on an empty context (deferred)

Stop ends a running agent's process to free memory, leaving its identity
stopped and resumable. Restart on an empty context starts a new conversation
in the same pane, a new identity, with the old one stopped and resumable.
Interrupt cancels a turn. From agent-deck (`D`, `T`) and agent-manager
(`x`/`X`, `R`).

Deferred because each types keys into a live agent: an interrupt, a dialog's
cancel, the agent's quit keys. That is safe only with a guarded write, which
checks the screen and types in one step, and only tmux has one. A feature
that works on tmux alone is a poor fit for muxsy.

- **Rex:** a spike (December 2026) found a Rex script can read a pane and
  type into it, but 1.4 to 2.7% of read, check and write sequences met a
  changed screen under load, and Rex has no lock, conditional write or
  content revision. Revisit when Rex offers a conditional write on a
  terminal (a `write_if` taking the expected cursor and lines, or an
  `if_revision` on writes) and a way to relaunch a kept pane. Only
  `internal/mux/rex` would change: it would implement `mux.Guarded` and
  `mux.PaneRestarter`.
- **Other multiplexers:** WezTerm, Zellij and herdr offer no check and write
  in one step either. WezTerm keeps an internal content sequence number a
  small upstream change could expose.
- **Starting design when it returns:** stop interrupts the turn, then quits;
  each agent's package implements one pure step function, screen in and next
  keys out, replacing `agents.Quitter`, and the core runs a short guarded
  loop. A stop may cancel a dialog, never choose an option (amending ADR
  0020). Messages still queued are dropped with the reason "agent stopped".
  The pane drops to a shell in the agent's directory, and a resume or wake
  reopens there while that shell is idle. A fresh restart takes one agent and
  carries its labels, initiator and pin. After a daemon restart, a stop whose
  process is gone is done and one whose process lives is failed, never typed
  again. Idle stopping is an automation a person writes with a `muxsy.stop`
  function, not a default.

### Agents name their own sessions

A `session_rename` MCP tool and `muxsy session rename`. A session spawned
without a name gets a placeholder, and its first prompt asks the agent to
rename it after the feature it is working on. From agent-manager.

## Orchestration

Each agent records its initiator and labels, selectors filter `agent list`
and `agent stopped`, and a send can wake a stopped identity (ADRs 0037,
0038). These build on that. Fit uses the T3 audit's scale; size is S, M or L.

### Wait on several agents (fit 3, M)

Wait for any or all of the agents a selector names, on any host, in one
call. The calling host fans out to each owning host's existing wait and keeps
one durable record. Members are fixed when the call is made and listed in the
answer. An unreachable host is retried until the wait's deadline, then its
members answer `unreachable`. A question from any member ends the wait with
every member's state, as a wait on one agent does.

### One prompt to several agents (fit 3, M)

The create and fork flows in the picker, web and CLI take a list of
variants (kind, model, effort) and one prompt. Each variant starts with a
shared job label, optionally in its own worktree from one commit so their
edits cannot collide. One wait on the label collects them, and their replies
show side by side, with diff sizes for worktrees. `muxsy agent explore` is
the CLI form. No new daemon method. Needs waiting on several agents.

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

## Talking to agents

### Read what a dialog asks

Carry what the agent's screen showed when it started waiting, not a parsed
dialog. ADR 0020 already treats the screen as the source of truth, and
`blocked` detects waits for agents that report nothing, so this works for any
agent, plugin or dialog without per-adapter parsing.

- **When:** once an agent enters an asking state (`awaiting_approval`,
  `awaiting_input` or `blocked`), wait for its screen to stand still, as an
  input already does, then read it through the multiplexer seam.
- **What:** plain text with colors removed and trailing blank rows dropped,
  the last 20 to 30 rows, size-capped. No options, buttons or titles are
  extracted.
- **Where:** `screen` and `screen_hash` on `agent.asked` hooks and
  automation events, so a notification or log shows what was asked and a
  client can answer against that exact screen.
- **Later, optional:** a label from an agent that reports one (a Pi prompt's
  kind and title, a Claude tool name), shown above the screen, never required.

Trade-offs: the excerpt may include output above the dialog, and hooks then
receive terminal text, which a forwarding hook (a push service, say) could
leak; document it and consider an opt-in. The web Text view and the picker's
answer mode already show the screen, so this mostly serves hooks, automations
and notifications.

### Copy the last reply or a code block

A picker key copies the selected agent's last reply, or one code block from
it, to the clipboard. From agent-deck and agent-manager (`y`).

## Clients

The [client parity checklist](client-parity.md) tracks the bundled clients. See the [user guide](user-guide.md) for `muxsy tui [VIEW]`.

### Keybindings in init.lua, the way Rex does them

A key mapping strategy and an init.lua API for the picker's keys, modeled on
`rex.lua`: `bind("ctrl+space>f", action, args)` with key sequences, named
actions that take arguments, modes a binding belongs to, and actions
written in Lua. Today the keys are fixed in `DefaultKeymap`
(`internal/ui/picker/core/keymap.go`); help and the footer are already built
from the keymap, so remapped keys would show there too.

## Operations

### Encrypt browser and peer connections without managing certificates by hand

Opening the Web UI from a phone on the LAN should produce a browser-trusted
HTTPS link with no certificate warning. Protect pairing, API calls and live
terminal streams from the first request onward. Today a [direct LAN link](architecture/web.md)
uses plain HTTP; [configured peer links](architecture/hosts.md#relay-links)
already run inside authenticated SSH tunnels. Keep that zero-extra-setup path
for the mesh, and require any direct peer transport to authenticate the remote
host and encrypt traffic before exchanging credentials.

The open design question is how a new browser learns to trust the host and
how that trust renews without manual certificate copying. Pairing and revocation
still control access; encryption must not enable a listener, require a public
relay, or silently fall back to plaintext when trust fails.

### Rex's unguarded writes

On Rex, delivering a message and answering a dialog (`agent.input`) check the
screen and then type in a separate call. The Rex spike measured 1 to 3% of
such writes meeting a changed screen while the screen changed every 20 ms;
an idle or waiting agent rarely changes in that gap. Undecided: refuse dialog
answers on Rex until it has a conditional write, so a key never lands on a
dialog nobody saw, or keep them and document the race in the user guide.

### kitty as a multiplexer

kitty has no sessions but OS windows, and its remote control (`kitten @ ls`)
gives each window's pid, directory and kitty session name, so an OS window
could be a muxsy session and a tab a window. It needs a display even
started hidden, which the container tests would give it with Xvfb, and it
quits with its last OS window, so an empty host has no server to ask
([ADR 0039](adr/0039-zellij-and-wezterm-are-multiplexers-too.md)).

### What Zellij and WezTerm leave out

Zellij's and WezTerm's backends have the floor, sessions and splitting
([ADR 0039](adr/0039-zellij-and-wezterm-are-multiplexers-too.md)). Each
further group needs something of its program first:

- **Change events.** `zellij --session NAME events` streams one session's
  changes, so a Zellij backend would follow one stream per session, joining
  each as it appears; a boot id would then name each session's server run.
  WezTerm's CLI has no events.
- **Switching clients.** `zellij action switch-session` moves the client it
  runs in, not one the daemon names; WezTerm switches workspace only from its
  Lua config.
- **Guarded writes** and **terminal streams**: `zellij subscribe` streams a
  pane's screen, which a stream could start from.
- **Spawning into a session nobody shows** on Zellij, once a new tab no
  longer takes its size from the attached clients.

### Link restored sessions to their worktrees

A session restore makes for a worktree's session is not linked to the
worktree's record (`worktrees.Manager.Link`), so removing that session does not
release the worktree as it would have before the restart. Restore would link a
session whose panes sit in a worktree muxsy tracks.
