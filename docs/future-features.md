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
| A11 | 3 | **Show delegated runs together.** Can Muxsy record the parent at explicit delegation time so the person can jump straight to the child asking for help? |
| A14 | 4 | **Try one prompt with several models.** Would a client command that opens an isolated worktree per attempt and reports each launch result be enough? |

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

### Restart on an empty context

Same session, directory, worktree and agent kind, but a new conversation, for
an agent that has piled up context you are done with. Asks first when the
agent is working. An agent identity is one conversation (ADR 0036), so the
fresh run is a new identity; the old one stays stopped and resumable. From
agent-deck (`T`) and agent-manager (`R`).

### Stop an agent but keep its row

Ends a running agent's process to free memory, gracefully as restart quits
it, leaving its identity stopped and resumable. Stopped agents are already
listed and resumed (`agent.stopped`, `agent.resume`); this is the stop
action. From agent-deck (`D`) and agent-manager (`x`/`X`).

### Agents name their own sessions

A `session_rename` MCP tool and `muxsy session rename`. A session spawned
without a name gets a placeholder, and its first prompt asks the agent to
rename it after the feature it is working on. From agent-manager.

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

### Link restored sessions to their worktrees

A session restore makes for a worktree's session is not linked to the
worktree's record (`worktrees.Manager.Link`), so removing that session does not
release the worktree as it would have before the restart. Restore would link a
session whose panes sit in a worktree muxsy tracks.
