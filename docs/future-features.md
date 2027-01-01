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

See [Orchestration](#orchestration) for A11 (show delegated runs together).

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

- [Orchestration future features](orchestration-future-features.md): reliable agent observations, model selection, timing, usage and supervising groups of agents.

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

## Generative customization

The [generative customization spec](specs/generative-ui.md) records the
shipped surfaces. [ADR 0054](adr/0054-plugin-authoring-feedback.md) explains
why authoring uses paired tabs and local files.

### Themes

A light palette, a documented contract for the theme variables, and palettes
a plugin contributes. The page is dark only today. From bb, whose plugins
contribute palettes and code themes.

### Shared presence and further customization

Revisit ephemeral pointers or presence if a shared widget needs more than
synchronized state. Add a replacement surface when a concrete plugin cannot
use one of the existing parts. Keep the message text editable; a rich editor
or a replaceable application shell would need its own design.

## Clients

The [client parity checklist](client-parity.md) tracks the bundled clients. See the [user guide](user-guide.md) for `muxsy tui [VIEW]`.

### Keybindings in init.lua, the way Rex does them

A key mapping strategy and an init.lua API for the picker's keys, modeled on
`rex.lua`: `bind("ctrl+space>f", action, args)` with key sequences, named
actions that take arguments, modes a binding belongs to, and actions
written in Lua. Today the keys are fixed in `DefaultKeymap`
(`internal/ui/picker/core/keymap.go`); help and the footer are already built
from the keymap, so remapped keys would show there too.

### Hold the web contracts to the Go types

`web/api/contracts.ts` is written by hand from the types in `api/`, and only the
protocol version is compared. A field renamed in Go fails to decode if the page
requires it. If it is optional, the page reads it as missing and nothing fails.
No drift has been found, but the file changes often.

- **Shared samples (preferred).** Go writes an empty and a filled example of each
  message to a fixture. A web test decodes both, and checks that each field the
  page reads is in the filled one. A Go test fails when a new field is left out
  of the filled example. The picker and the page already share fixtures this way.
- **Comparing shapes.** Go describes its types and a web test walks the schemas
  against them. This needs a map from type to schema, and code tied to Effect's
  internals.
- **Generating the file.** Nothing can drift, but the checks, defaults and
  redaction written by hand need a layer over it, and the generator needs care.

## Operations

### Authenticate the initial browser page without manual certificates

[Noise NN](architecture/web.md) protects credentials, API calls and live
terminals against passive recording. It does not authenticate the HTTP page
or the daemon. A browser-trusted HTTPS link on the LAN would address active
attackers too. Keep [configured peer links](architecture/hosts.md#relay-links)
inside authenticated SSH tunnels.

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
