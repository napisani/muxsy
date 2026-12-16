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
| A08 | 3 | **[Reopen a stopped Agent by identity](#resume-an-agent-on-its-conversation).** Resume the exact saved conversation on its owning host; refuse a duplicate live run. |
| I05 | 4 | **Triage the Inbox by project.** Group or filter agents by project and offer “send and advance” to the next agent without changing delivery semantics. |
| T10 | 4 | **Make Changes easier to navigate and read.** Add next/previous search match and configurable diff contrast. If whitespace filtering follows, keep annotations on their original lines. |

### Explore, not yet committed

| Card | Fit | Question to investigate |
|---|---:|---|
| A11 | 3 | **Show delegated runs together.** Can Muxsy record the parent at explicit delegation time so the person can jump straight to the child asking for help? |
| A14 | 4 | **Try one prompt with several models.** Would a client command that opens an isolated worktree per attempt and reports each launch result be enough? |
| G14 | 1 | **Edit workspace files in the browser.** Which tasks require writing rather than a read-only file jump or opening the existing editor? Editing needs explicit write authority and protection against overwriting concurrent edits. |
| J02 | 4 | **[Create scheduled tasks from the TUI](#add-automations-from-the-picker) or web UI.** A prompt-automation form can use the existing add operation; editing a live definition in place is a separate decision. |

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

### One agent across runs

The [store already remembers resumable conversations](architecture/agents.md#durable-agent-entries).
The rest of the lifecycle model adds an optional current **Run** to the view of an **Agent**. An Agent
has a stable, host-owned ID and a current conversation reference. A Run is
one execution in a pane. Names and pins belong to the Agent; sends, waits,
pending approvals, and unread state belong to the Run. Existing `a…` IDs
keep identifying runs so a delayed action cannot land on a replacement.

Reassociate a run only when its adapter identifies the same conversation; a reused pane
or working directory is not enough. An agent is stopped when its host
knows there is no run, and unreachable when that host cannot be contacted.
A stopped agent can outlive its pane without keeping its worktree alive.

The local tmux picker can already restart a running agent on the same
conversation. Resume after a run or pane is gone, keeping pins on the
Agent, and exposing the durable identity to clients remain open. Start
fresh keeps the Agent and changes its conversation only after the new run
reports; Fork creates a separate Agent. The agent program still owns the
transcript.

### Resume an agent on its conversation

`muxsy agent resume` starts an agent again on the conversation it had:
`claude --resume <id>`, `codex resume <id>`, or Pi on its session file.
`muxsy restore` already resumes agents this way, through `agents.Resumer`
([restore.md](architecture/restore.md)), from the conversation each agent's
hooks last reported, so this is the command and the picker key for one agent
that exited or was stopped. The next two entries depend on it. From
agent-deck (restart) and agent-manager (`v`).

### Restart on an empty context

Same session, directory, worktree and agent kind, but a new conversation, for
an agent that has piled up context you are done with. Asks first when the
agent is working. Needs resume, to know which conversation to retire. From
agent-deck (`T`) and agent-manager (`R`).

### Stop an agent but keep its row

Ends the agent's process to free memory and leaves it in the picker, marked
stopped, until it is resumed. The store needs a record for an agent with no
pane. From agent-deck (`D`) and agent-manager (`x`/`X`).

### Agents name their own sessions

A `session_rename` MCP tool and `muxsy session rename`. A session spawned
without a name gets a placeholder, and its first prompt asks the agent to
rename it after the feature it is working on. From agent-manager.

## Inbox concept

The picker as an inbox once many agents run: what needs you, what is working,
what is parked, what is done. Mostly from t3code's thread sidebar.

- **Settle, snooze and pin.** Settling moves finished work out of the active
  list without ending it; snoozing hides a session until a time; pinning keeps
  one on top. State per session in the store, with undo. From t3code
  (settle, auto-settle, snooze) and agent-deck (archive, undo).
- **Attention filter and unread.** Show only sessions that need you (asked,
  settled with an unread reply, failed), and mark one unread again. Built on
  the agent states muxsy already has. From agent-deck (`! @ #`, `u`) and
  agent-manager (`w`, `.`).
- **Notifications.** A notice when an agent asks or settles. Possible today as
  an automation on `agent.asked` that calls `muxsy.run_command`; this would make
  it a setting or a shipped example. From agent-deck, agent-manager and t3code.
- **Cleanup when work settles.** Settling a session in a worktree runs a repo
  script there (`cargo clean`, say) and stops its dev-server panes. From t3code
  (`runOnSettle`, `stopOnSettle`).

## Talking to agents

### Read what a dialog asks

An agent's question, its options and the action an approval is for, read
from its hooks where they carry them (Claude's and Codex's tool input, Pi's
`ui_prompt_start` kind and title), shown above its screen in the picker's
answer mode and in `agent.asked` hooks. Answering stays keys on the screen
(ADR 0020); this only names what is asked.

### Copy the last reply or a code block

A picker key copies the selected agent's last reply, or one code block from
it, to the clipboard. From agent-deck and agent-manager (`y`).

## Clients

The [client parity checklist](client-parity.md) tracks the bundled clients. See the [user guide](user-guide.md) for `muxsy tui [VIEW]`.

### Add automations from the picker

The picker's automations screen (`a`) lists, pauses, resumes, runs and
removes automations; adding one is still `muxsy automation add` or MCP. A
Tab-through form like the create form would add prompt automations: host,
name, trigger, target session, agent and prompt.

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

### Restore on its own after a restart

A setting that has the daemon run `restore.run` when it sees a new boot id and
the server holds no session of the user's, so a reboot needs no command. Off by
default: ADR 0022 keeps restore a command so a restart cannot add sessions to a
server in use, and the setting must keep that. Needs only the daemon start-up
and boot-change code, which already pins the layout.

### Link restored sessions to their worktrees

A session restore makes for a worktree's session is not linked to the
worktree's record (`worktrees.Manager.Link`), so removing that session does not
release the worktree as it would have before the restart. Restore would link a
session whose panes sit in a worktree muxsy tracks.

### Environment profiles per spawn

`--env NAME` on `agent spawn` and the create form, and as an agent kind's
default, from named environment profiles: variables set in the agent's pane
before it starts, such as a second `CLAUDE_CONFIG_DIR` for a work account, or
`AWS_PROFILE` and `KUBECONFIG` for its tools. Plain values could live in
init.lua; secrets must not, since init.lua is in dotfiles, so a profile could
name a wrapper command (such as `secret_inject`) that fetches them at start.
Model and effort per spawn already exist. From agent-manager (`env`) and
agent-deck (per-group accounts).
