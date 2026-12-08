# Future features

Features muxsy may build, none started. Each entry says what it is, what it
needs first, and which tool it comes from when another one has it
(agent-deck, agent-manager, t3code).
When one ships, remove its entry; its design belongs in `architecture/`,
`domain/` and, if needed, an ADR.

## Agent lifecycle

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
