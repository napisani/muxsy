# Muxsy user guide

Use this guide once Muxsy is running. The [configuration reference](configuration.md)
documents Lua settings and hooks; the [client quickstart](client-quickstart.md)
documents how to build a client.

- [Daemon, Rex, Zellij and WezTerm](#the-daemon)
- [Agent state, messages, and spawning](#agent-awareness-and-orchestration)
- [Automation commands](#automations)
- [Linked hosts](#every-hosts-sessions)
- [Sessions, worktrees, and restore](#session-and-repository-workflows)
- [Picker, browser, CLI, and MCP](#clients)
- [Logging and diagnostics](#operations)

## The daemon

One daemon runs per user on each host. It watches one multiplexer, tracks
its sessions and agents, and enforces the host's policy when it acts.
Local clients use its private Unix socket rather than reading tmux or
Rex directly. Browser access and incoming peer connections are
independent opt-ins: either opens the shared TCP listener.

The daemon evaluates `init.lua` and keeps its state in `muxsy.db`, not in the
multiplexer. The database lives in `MUXSY_STATE_DIR`, or by default in
`~/Library/Application Support/muxsy` on macOS and `~/.local/state/muxsy`
elsewhere:

```sh
muxsy session list --all                  # also the sessions session.listing hooks hide
muxsy session kill SESSION                # removes like the picker's x
muxsy session set SESSION category PR     # SESSION: short id, name, or host/either
muxsy session set SESSION alert "tests failed"    # an empty value clears a setting
muxsy session set SESSION remove-blocked "agent still running"
muxsy daemon stop                         # the next client starts a fresh one
muxsy daemon reset-state                  # with the daemon stopped: move its database aside and start empty
```

Its categories, and how often it polls for changes tmux's hooks do not report
(such as a pane's directory), come from `init.lua`, as does the multiplexer it
watches, read when the daemon starts:

```lua
categories = { "Active", "Review", "Parked" }
poll_interval = 5 -- seconds, 1 to 3600; the default is 5
multiplexer = "tmux" -- or "rex", "zellij" or "wezterm"; see below
```

The daemon adds its own entries to tmux's global hooks while it runs, beside
yours, and removes them when it stops. Clients receive updates as sessions
change. Sessions whose names start with `_muxsy_` belong to the daemon and
are never listed.

### Rex

On macOS, muxsy can watch [Rex](https://www.superlogical.com/rex) in place of
tmux. Set it in `init.lua` and restart the daemon (`muxsy daemon stop`);
`muxsy doctor` warns until you do, and a picker opened in the multiplexer the
daemon does not watch is refused:

```lua
multiplexer = "rex"
```

The daemon finds `rex` in Rex.app, else on `PATH`, and follows Rex's own
events, including a pane's directory and program changing. Agents report from
Rex terminals through `$REX_BLOCK` as they do from tmux panes. Open the picker
from a Rex action that runs `env REX_CLIENT=<ctx.client_id> muxsy tui` in a
floating layer, so the picker knows which app to switch; dotfiles-nix's
[`rex.lua`](https://github.com/napisani/dotfiles-nix/blob/main/mods/dotfiles/rex.lua)
binds one, `muxsy_pick`, to `ctrl+space` `f`.

What differs from tmux:

- Rex restores its own sessions after a restart, so `muxsy restore` has nothing
  to do on a Rex host.
- Rex does not say which session the app shows. Removing it leaves the app to
  pick the next session.
- Another Rex host's sessions open in the Rex app itself, so add each one to
  Rex's hosts under its muxsy host name: `rex hosts add NAME ENDPOINT`.
  `muxsy doctor` warns of one that is missing.
- A host of the other multiplexer is listed, and its agents, sends, spawns,
  worktrees and automations work, but its sessions open only from a host of
  its own multiplexer.

### Zellij and WezTerm

muxsy can watch [Zellij](https://zellij.dev) (0.45 or later, for its JSON
listings) or [WezTerm](https://wezterm.org) in place of tmux:

```lua
multiplexer = "zellij" -- or "wezterm"
```

The daemon runs `zellij` from `PATH`, and reaches the sessions in Zellij's
socket directory, `$ZELLIJ_SOCKET_DIR` when the daemon has it. It runs
`wezterm cli`, which reaches the WezTerm GUI you run, else a headless
`wezterm-mux-server`, which the daemon starts when it makes a session and
none runs. A WezTerm workspace is a muxsy session and a tab its window; a
Zellij session is a session and a tab its window. Agents report from Zellij
panes through `$ZELLIJ_SESSION_NAME` and `$ZELLIJ_PANE_ID`, and from WezTerm
panes through `$WEZTERM_PANE`. Install the adapters as for tmux.

What differs from tmux:

- Neither tells muxsy when something changes, so the list follows on the
  daemon's poll (`poll_interval`, five seconds by default).
- Switching clients, windows onto other hosts and the browser's live terminal
  need what neither CLI offers, and are refused; listing, preview, agents,
  sends, spawns, worktrees and automations work.
- Neither names one run of its server, so the host saves no layouts and
  `muxsy restore` has nothing to restore.
- A session's id is its name. A session made again under the name of one you
  removed takes back its short id and settings.
- Zellij opens a new tab only in a session a client shows, so an agent spawned
  into a session nobody is attached to (`agent spawn --in`) is refused; one
  spawned in a session of its own, or by a worktree, is not. Zellij halves a
  pane it splits, whatever size a worktree layout asks for, and a long message
  reaches an agent as several pastes in a row.
- Messages to agents in Zellij travel on Zellij's command line, so the
  daemon's command log, at debug level, holds their first words.

## Agent awareness and orchestration

### Agent state

The daemon tracks Pi, Claude Code, Codex, Devin, Google Antigravity CLI and
OpenCode running in its panes: working, awaiting approval, awaiting input,
blocked, settled (ok, aborted or errored), unknown or exited. Each agent reports through a small adapter; the picker shows
the state as status icons (🤖 working, ✋ approval, 💬 input, ⏸ blocked, ✅ ok,
⏹ aborted, ❌ errored, ❔ not confirmed since the daemon restarted), and `muxsy agent list` lists
them. Adapters report from supported panes and never start the daemon. Print the
copy matching your muxsy with `muxsy agent adapter KIND` and install it as below.
The agent process needs `muxsy` on its `PATH` to find its pane or report events.

### Choosing a model on fork or resume

Use `muxsy agent fork` or `muxsy agent resume` with `--model`, `--effort`
or both. The picker and browser fork forms have the same fields. To resume
with overrides, fill in Model and Effort in the browser's stopped agent
list or press Tab on a stopped agent in the picker's recovery menu.

Claude Code, Codex and Pi accept these requests. Check the reported
selection: launch success doesn't confirm which model the program selected.

### Reading resource use

Refresh the Pi and Claude adapters after upgrading. Native measurements
appear in the picker preview, web agent details, CLI list and MCP.
Use `agent list --json` to inspect timestamps and `features`.

In the web Inbox or Sessions, select the status beside the session name
to inspect the displayed agent. When available, `~38% left` means the
estimated share of the context window still available. Escape or Close
dismisses the panel without leaving the conversation.

- **Pi:** approximate context tokens left out of the full window, last
  assistant response's input, output, cache reads and writes, provider
  request wall time in milliseconds when available, and last compaction.
  A request is not a turn. Don't add samples to estimate a bill.
- **Claude Code:** last completed compaction and a native error code on
  a failed turn when available. The next turn clears the code. Error
  prose and compaction summaries do not appear in these fields.
- **Other programs:** absent resources are unknown or unsupported.
  A missing measurement isn't zero. Screen text is never a token counter.

### Reading activity

The preview, web agent details and `muxsy agent list` show observed wall time
for the current and previous turn, last activity and tool, time awaiting
input and the oldest pending message when known. A turn includes tools
and pauses, not just model requests. `muxsy agent queue AGENT` shows each
waiting message's age. JSON and MCP give timestamps in `activity`.

The picker preview title, web agent header and MCP `agent_list` show the
last model and reasoning effort the agent reported. `muxsy agent list`
prints them in columns 10 and 11 (blank if unknown). With `--json`, look
for `model`, `effort` and `selection_since`, when this combination was first
observed. These aren't launch defaults or proof that a particular request
used that model. Changing models clears the old effort.

Refresh the Pi extension and Claude Code hooks below after upgrading.
Pi reports both values on startup and changes. Claude reports the model
on startup and switches, and effort on hooks that include it. Codex reports
the model on its next hook, not necessarily while idle. Neither Devin mode
reports a live selection.

- **Pi:** create the extensions directory and save the self-contained
  adapter there. Pi does not need a separate npm install:

  ```sh
  mkdir -p ~/.pi/agent/extensions
  muxsy agent adapter pi > ~/.pi/agent/extensions/muxsy-agent-state.ts
  ```

- **Claude Code:** merge the `hooks` of `muxsy agent adapter claude` into
  `~/.claude/settings.json`, or try it for one session with
  `claude --settings <(muxsy agent adapter claude)`. Claude runs hooks with the PATH
  of your login shell, so `muxsy` must be on it.
- **Codex:** merge the `hooks` of `muxsy agent adapter codex` into
  `~/.codex/hooks.json`. Codex asks you to review new hooks before it runs
  them; accept muxsy's on the next launch. The `notify`
  setting is not needed: muxsy ignores it. By default Codex runs every
  session's hooks in one shared background server, whose environment names
  the pane of the Codex that started it, so muxsy cannot tell which pane a
  report is from and refuses them all. Track Codex by turning that server off
  in `~/.codex/config.toml` (`[features]` `daemon_auto_start = false`), at the
  cost of what else uses it. Codex reports nothing until its first prompt, so
  a new Codex appears after one.
- **Devin:** merge the `hooks` of `muxsy agent adapter devin` into
  `~/.config/devin/config.json` (or under `$XDG_CONFIG_HOME`); `/hooks` in
  Devin lists what it loaded. Devin also runs the hooks in Claude Code's
  settings and loads its MCP servers, unless its `read_config_from` turns
  that off, so with muxsy's Claude Code adapter and MCP server in place Devin
  reports already, as Devin: all but its session's start, so a new Devin
  appears at its first prompt. A denied action or an interrupted turn reaches
  no hook: muxsy reads Devin's "Canceled" notice from the screen. muxsy
  resumes a Devin (`devin -r`) but cannot restart one in place: its hooks
  report from a child of the process its pane runs.
- **Google Antigravity CLI** (`agy`, kind `antigravity`): sign in and finish
  onboarding in `agy` first. Merge the `muxsy` entry from
  `muxsy agent adapter antigravity` into `~/.gemini/config/hooks.json`, keeping
  any other top-level entries. `muxsy` must be on the hook's `PATH`. For MCP,
  run `agy mcp add muxsy muxsy agent mcp`. Muxsy resumes a reported conversation
  by ID and reads its native transcript. Approval and question screens can
  show as blocked; Antigravity's hooks don't name them.
- **OpenCode 2.x** (`opencode`, tested with 2.5.0): install the TUI plugin:

  ```sh
  config=${OPENCODE_CONFIG_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/opencode}
  mkdir -p "$config/plugins/muxsy"
  muxsy agent adapter opencode > "$config/plugins/muxsy/tui.js"
  ```

  The plugin reports the active conversation. The home screen has no
  conversation until you send a prompt or open one.
  The `muxsy:` label at the prompt tells Muxsy which conversation can receive
  a queued message. Muxsy keeps a bounded copy of the latest reply in its
  agent snapshot so it can read it after a daemon restart. For MCP, run
  `opencode mcp add --global muxsy -- muxsy agent mcp`. Muxsy starts OpenCode
  with `--standalone` so local MCP servers inherit the pane's environment.
  Use the same flag when starting it by hand with MCP. OpenCode chooses its
  model and effort in its own UI or configuration.
- **Devin Cloud** (`devin --cloud`, kind `devin-cloud`) runs its hooks on the
  session's own machine, so it reports nothing and needs no adapter. muxsy
  follows a cloud session it started from its screen alone: busy, the status
  line under the latest prompt (aborted when it says "Action required"), and
  the answer drawn above it, which a daemon restart forgets. It cannot resume,
  fork or restart one, nor tell an approval from any other dialog, which shows
  as blocked. A `devin --cloud` you start by hand is not tracked.

Hooks are the source of state. An agent is **blocked** when its screen says it
waits on something no hook reported, such as a plugin's dialog: its screen
stood still for ten seconds in a turn (each agent turns a spinner or a timer
while it works), or it shows a dialog between turns, as Claude's question
about trusting a new folder. Pi reports its questions directly. An unfamiliar
Pi editor alone does not count as waiting. A blocked agent waits until
its screen moves by itself or it reports. Two more things only the screen
shows are read from Claude's pane, and marked as such: a turn interrupted, or an action denied,
ends with "Interrupted" on screen or an idle screen. An agent killed outright
is seen exiting when its process is gone. A report counts only when the
process sending it runs in the pane it names, and an agent run by the pane's
agent, such as Claude Code serving Pi a model, is not the pane's agent.

### Orchestrating agents

Agents, scripts and you can hand an agent a message, wait for its turn and
read what it said. AGENT is an agent id as `muxsy agent list` prints it
(`host/AGENT` for another host's), its pane, or a session with one agent:

```sh
muxsy agent send AGENT "run the tests"  # prints the send's id and state; TEXT - reads stdin
muxsy agent wait m3                     # the turn m3 started: reached, timed_out, needs_input or exited
muxsy agent wait --timeout 0 m3         # where m3 stands now: "timed_out: held (a draft is in the composer)"
muxsy agent wait --turn TURN AGENT      # an agent's turn by its own id
muxsy agent read AGENT                  # its screen; --lines N adds scrollback
muxsy agent read --last-reply AGENT     # its latest answer, from its session file
muxsy agent log --agent a2 --since 1h   # what agents did through muxsy
muxsy agent input --screen HASH AGENT Down Enter   # answer what it waits on
muxsy agent mark AGENT seen             # you looked: its result is no longer unread
```

For long or multiline prompts, use `muxsy agent send AGENT - < prompt.md`.
The CLI reads up to 8 MiB from stdin. The whole JSON request, including
escaping, must fit in 16 MiB. Muxsy sends the text in one paste; the agent's
own input and context limits still apply. If another message blocks yours,
`muxsy agent queue AGENT` lists what still waits, and `muxsy agent unsend SEND`
removes a message until Muxsy begins typing it.
`muxsy agent wait --timeout 0 SEND` shows the earlier ID and why it waits.
Check before resending: queued copies can still go through.

A message reaches an agent only between turns. It is typed into the agent's
prompt when the agent is settled, with no question or dialog on screen and
nothing half-typed in its prompt. Until then the send is `held`. If tmux
pane input is disabled, or the pane is in copy mode (scrolled back), Muxsy
holds the send and resumes automatically. You don't need to resend it. Typing
in the web terminal leaves copy mode first.

Muxsy pastes the message, presses Enter, and marks it `submitted`
when it observes a turn start. An unconfirmed paste is `indeterminate` and
never retried. Every step is saved before it touches the pane, so a daemon
that stops mid-send also leaves it `indeterminate`.

An indeterminate send holds later sends for that agent, even after a daemon
restart: the terminal cannot tell muxsy which send a late report belongs to.
The hold lifts once the agent has begun and ended a turn since, as when a
person prompts it: any report the send owed has landed by then. You can also
check the agent's screen and dismiss the send, with **Dismiss** in the web
client or `muxsy agent unsend SEND`. The dismissed send is not typed again, and
the held ones are delivered. Only a person can dismiss one.

`agent wait` exits 0 when the turn ends, 3 when it times out (`--timeout`, 10
minutes by default), 4 when the agent asks something and 5 when it exits. The
daemon keeps the wait with its deadline, so it outlives a daemon restart.

**Answering.** An agent that waits on an approval, a question or a dialog
takes no message until it is answered, and only a person answers it: in the
picker (`r`), in its pane, or with `muxsy agent input`. `agent read` prints
the screen, and on stderr `screen HASH`, its hash; `agent input --screen HASH
AGENT KEY...` presses keys there (`Enter`, `Escape`, `Tab`, `BTab`, `Space`,
`BSpace`, `Up`, `Down`, `Left`, `Right`, `Home`, `End`, `PageUp`, `PageDown`, or
single characters), or `--text TEXT` types text, printable and on one line,
only while the screen is still the one with that hash. It prints the screen the input left, and its
hash for the next input; a screen that changed meanwhile is refused, typing
nothing, with the screen as it is now. A call from an agent, even through its
shell, or from a command muxsy runs for a hook or automation, is refused, so
an orchestrator cannot approve what its workers leave to you. The audit log
keeps the keys named, but of what you typed only how many characters.

**What needs you.** Every agent in `muxsy agent list --json` carries an
`attention`: `needs_you` when it asks or its last turn failed, `unread` when it
finished (or exited) since you last looked, `working`, `idle`, and `snoozed` or
`settled` when you hid it. `muxsy agent mark AGENT ACTION` sets what you mark:
`seen`, `snooze --until 2h` (up to 30 days), `settle`, `pin`, and `unsnooze`,
`unsettle` and `unpin`. A snooze ends by itself, or earlier if the agent asks
again; a settle ends when the agent next changes state. Switching to an
agent's session, and sending to or answering the agent, mark it seen. Only you
mark: a call from an agent, or from a command muxsy runs, is refused. The
marks go with the agent: a new conversation, a closed pane or a restore
starts it again unmarked. A UI builds its inbox from `attention` with no more
calls than `session.list`; see [docs/api.md](api.md).

A message an agent sends, from a process it runs, is wrapped in an envelope
naming the sender. It asks the receiver to answer in its reply, which the
sender reads with `agent wait` and `agent read --last-reply`, and names the
`muxsy agent send` that reaches the sender later. `--last-reply`
gives the answer the turn ended with, as Claude's and Codex's hooks report it,
or else reads the agent's session file.

Everything an agent does through muxsy (sending, reading, waiting, changing
sessions), every input a person gives an agent, and every terminal a
browser opens, is recorded in
the `audit` table of its database, which keeps the newest 50000
entries of the last 90 days; `muxsy agent log` filters it by `--agent`, `--action`
(`agent.send`, or a prefix such as `session`), `--since` and `--limit`.

### Spawning agents

`muxsy agent spawn` starts Claude Code, Codex, Devin, Devin Cloud or Pi in a new session, or in a
window of an existing one, in the current directory, another one or a new
worktree, and queues its first prompt:

```sh
muxsy agent spawn claude "fix the flaky test"            # a new session, here
muxsy agent spawn --name review codex                    # named, no prompt
muxsy agent spawn --in api pi "add pagination"           # a window of session api
muxsy agent spawn --dir ~/src/app__worktrees/feat claude # an existing checkout
muxsy agent spawn --worktree feat/login --base main claude "build it"
muxsy agent spawn --model sonnet --effort high claude "review the diff"
```

It prints the agent's id at once. The agent knows it too, as `MUXSY_AGENT`.
The first prompt is held until the agent's prompt shows on screen, then goes
through the same delivery as `agent send`; `agent wait` follows its turn.

`muxsy agent fork` starts a new agent of an agent's kind on a copy of its
conversation, on the agent's host, leaving the agent as it is: Claude Code
with `--resume --fork-session`, Codex with `codex fork`, Pi with `--fork`. The
copy gets a new worktree branched from the line the agent has checked out, or
with `--here` a new session in its directory. The name defaults to the
agent's session's with `-fork`, or the next free `-N`; a name the repo
already has as a branch is refused, since the fork must start from the
agent's line. A prompt is its first message, as spawn's:

```sh
muxsy agent fork a3                                  # worktree web-fork, off a3's line
muxsy agent fork --name try-redis a3 "use redis instead"
muxsy agent fork --here supermicro/a1                # same checkout, another session
```

An agent forks once its program has reported its conversation, after its
first prompt. Uncommitted changes stay in the source's checkout.

With `--worktree LINE`, the agent gets a new worktree of the repo of `--dir`,
and its session, laid out as the repo says, with the agent in its agent pane;
the start flags of `worktree create` (`--base`, `--existing`, `--remote`,
`--pr`, `--profile`, `--open-if-exists`) apply. The first prompt then also
waits for the worktree's setup. See [Repos and worktrees](#repos-and-worktrees).

```lua
agents = {
  claude = { model = "opus", effort = "high" },
  pi     = { model = "anthropic/claude-opus", effort = "high" },
  codex  = { command = { "codex", "--search" } },  -- the default is the program's name
}
default_agent = "pi"  -- the agent a client starts when it names none
```

`--model` and `--effort` start an agent on a model and a reasoning effort of
its own; without them it starts on its kind's `model` and `effort` in
`agents`, else its own config's. The model is what the agent's own flag takes
(`claude --model opus`, `codex -m …`, `pi --model provider/id`,
`devin --model swe-2-1-low`), and the effort the agent's own word for it.
Devin takes no effort: each of its models names its own, and muxsy cannot
choose a Devin Cloud session's model. The web and picker forms omit Model
and Effort for that kind. `worktree create --agent`, an automation's
target and `muxsy.spawn`'s recipe take a `model` and an `effort` too.

Each agent lists its models itself, and muxsy keeps a host's list six hours,
asking the agent again the first time it is needed after that: Codex from its
catalog (`codex debug models`), with each model's efforts; Pi from `pi
--list-models`; Devin from `devin models list --format json`, every
variant of every family; Claude Code, which cannot list them, offers its
model aliases. An effort a listed model, or else the agent, does
not take is refused before the agent starts; a model no list has is passed
on for the agent to judge.

```sh
muxsy agent models codex                 # each model, and the efforts it takes
muxsy agent models --host supermicro pi
```

Without `default_agent`, a host's default is the first agent installed there,
alphabetically. `--host` starts an agent on another host.

**Who started an agent, and its labels.** Every agent records its
initiator: you, the agent identity that spawned or forked it, the automation
that started it, or the host that forwarded the call. Give an agent labels
with `--label KEY=VALUE` on `spawn` or `fork`. An agent that starts another
passes its own labels on, and the new agent's labels win on the same key,
so one `job` label reaches every agent of a job. The agent's identity keeps
both, so a resumed agent has them too. Labels are set at start and not edited
later.

```sh
muxsy agent spawn --label job=explore-7 --label model=opus claude "try it"
muxsy agent list --label job=explore-7          # every agent of the job
muxsy agent list --initiator g4                 # what agent g4 started
muxsy agent stopped --label job=explore-7       # the job's stopped agents
```

A key starts with a lower-case letter and holds `a`–`z`, `0`–`9`, `_`, `.`
and `-`, at most 32; a value is at most 64 bytes; an agent has at most 16.
`agent list` prints the initiator and labels in columns 8 and 9, and
`--json` carries them as `initiator` and `labels`.

### Recover a failed agent

When an agent that Muxsy started in tmux exits unsuccessfully, the pane
keeps the terminal output and exit status. A slow start is not an exit.
A clean exit still closes the pane.

In **Sessions**, select the session or window. In the picker, leave the
search with Escape, press `u`, choose a pane and action with the arrows,
then press Enter. In the browser, use the controls beside the failed pane.

- **Retry without sending** starts the launch again in the same pane with
  current agent settings. It does not rerun worktree setup or the automation
  that launched the agent. A fork forks again; a resume reopens its original
  conversation. A fresh launch does not resume a later conversation.
- **Retry and send unsent prompt** appears only when Muxsy can prove the
  first prompt was dropped before typing. It queues a new send. An
  unconfirmed delivery never qualifies, even if there is no reply.
- **Open shell** replaces the failed process with a login shell in its
  launch directory. **Dismiss** closes the pane. Dismissing the last pane
  removes the session under the usual removal rules.

Muxsy rebuilds worktree environment variables from trusted configuration,
not from saved secrets. If the layout no longer identifies the agent pane,
retry stops rather than starting it with the wrong environment.

### Resume a stopped agent

Each conversation an agent reports gets an agent ID such as `g3`, shown as
column 7 of `muxsy agent list`. The ID stays when the run ends: a
clean exit, a closed window or a removed session leaves the agent
**stopped**, and you can start it again on the same conversation. Its run
ID (`a3`) changes each time; its `g3` does not, and a pin moves with it.

```sh
muxsy agent stopped                   # stopped in the last 7 days, newest first
muxsy agent resume g3
muxsy agent resume supermicro/g3
```

- **Web:** open **Stopped agents** at the bottom of Inbox, or see **Stopped
  here** in a session's panel, and choose **Resume**. The page opens the
  session it runs in.
- **Picker:** select the session, leave the search with Escape and press
  `u`. Stopped agents of that session are listed after any failed panes.

Resume opens a new window in the session the agent last ran in, or a new
session with that name if it is gone, in the agent's directory. It refuses
an agent that is already running or still starting from another resume,
and one whose directory or saved transcript is gone. An agent may resume
another too, through `agent_resume` over MCP or the command line, and the
audit log records it.

A send can name an agent identity instead of a run. It goes to the agent
running that conversation; a stopped one is refused unless `--wake` resumes
it with the message as its first prompt:

```bash
muxsy agent send g3 'Rebase on main'          # refused if g3 is stopped
muxsy agent send --wake g3 'Rebase on main'   # resumes g3 if it is stopped
```

## Automations

An automation runs a prompt or a short Lua program on a schedule or an
agent event. For declarations, trigger filters, and the Lua API, see the
[configuration reference](configuration.md#configure-automations).

Automations can also be added at runtime, by you, scripts or agents. An
agent's is recorded as its creator, and its prompts to other agents carry
that agent's envelope, as a message it sent would. Names are one namespace per host; a name
`init.lua` takes later pauses the runtime one as `shadowed`.

```sh
muxsy automation list                                   # every host's, with next and last runs
muxsy automation add --name nudge --host supermicro --every 2h --session impl "status?"
muxsy automation add --name fix-ci --every 30m --run fix-ci.lua
muxsy automation add --name review --on agent.settled --from-session impl --outcome ok --session review "review impl's changes"
muxsy automation pause|resume|run|remove supermicro/nudge
muxsy automation runs supermicro/nudge                  # its latest runs and each call they made
```

Use `--expect "One digest or a confirmed empty week"` on add to tell a
local worker what to report. Inspect the returned host zone and setup notes.
For a runtime correction, copy the current revision from `automation list --json`:

```sh
muxsy automation update --revision REV --expect 'One receipt per week' work/digest
muxsy automation runs --view work work/digest
```

Updates affect future runs only. A stale revision means someone changed
the job: reread before editing. For config jobs edit the owner's `init.lua`.
**Work** in the browser or `w` in the picker keeps sends, completed programs
and failures visible through skipped polls. A finished program can leave
an agent waiting for input. Only that active local worker can call
`muxsy automation report --state done --ref 741 'Sent digest'` or report
`blocked`. A report is a claim, not a verified receipt. No report does not
mean failure. A command-only program has no agent to report.
See the optional [authoring and review skills](../skills/README.md).

With `--close-after 10m` (`close_after` in `init.lua`), muxsy closes each
session a run created once its agent has finished successfully and stayed
idle that long. One that failed, asks you something, is pinned or has a
terminal attached stays open. See [closing finished
sessions](configuration.md#entry-keys).

Over MCP the same are `automation_list`, `automation_add`,
`automation_remove`, `automation_pause`, `automation_resume`,
`automation_run`, `automation_runs`, `automation_update` and `automation_report`.

In both the picker and the browser, **Source** shows **Config** for
automations defined in `init.lua` and **Runtime** for ones added through the
CLI or API.

Press `a` in the picker's normal mode or open **Automations** in the browser.
Both show the connected machine first (**This host**), then the other hosts
alphabetically. Each heading counts the matching automations. Search by
hostname to narrow the list to one machine, or by name, trigger or action.

Above **Definition** and **Runs**, each column is one run, oldest on the
left, up to 20. Press **←** or **→** in the picker or on the browser chart
to inspect the same run across both plots. You can also hover or tap in the
browser. **Runs** lists durations, reasons and calls, newest first.

- **Automation duration** measures the program. For a prompt, **done** can
  mean queued. This chart appears until there is measured agent work.
- **Agent time** adds the time from start to finish of each turn the
  automation sent, including tools and waits. Two agents working together
  for a minute count as two minutes. The program time stays in the readout.
- **Tokens** stacks input and output when the agent reports both for every
  response. Pi supports this with the current adapter. Separately reported
  cache reads and writes don't count.

A dash means unavailable, not zero. A failed run has a × and a skip a dot
when no measurement is available. Older runs aren't backfilled. Compare
runs with similar work: shorter runs alone don't tell you whether the
agent finished the job.

Both clients' definition views show the source again and list the target's
agent, model, effort, directory, worktree, and profile separately. These are
launch settings, not the live settings of an existing agent. A Lua program
decides whether and how to launch agents at run time.

Below the picker list is the selected one's definition, or with `t` its
latest runs and the calls each made. `Space` pauses or resumes, `r` runs now, `x` removes one
added through the CLI or MCP (an init.lua one can only be paused there), `/`
filters, `v` hides the detail and `Ctrl-U` / `Ctrl-D` page it. `Esc` stops
editing the search without leaving Automations. Press `P` for the session
picker or `I` for the inbox.

## Every host's sessions

List your machines in `init.lua`, the same list on each; a daemon skips its
own entry. Each host accepting incoming peers must opt in:

```lua
capabilities = { federation = { accept = true } }

hosts = {
  supermicro = "nick@supermicro",
  omarchylab = { ssh = "nick@omarchylab.local", muxsy = "/home/nick/.nix-profile/bin/muxsy", attach = "mosh" },
}
```

An entry whose daemon turns out to be this one, as an alias whose name and
address differ from the hostname, is skipped too. Each daemon then links to
every other host: over ssh it runs `muxsy daemon
ensure --json` there, pairs on first contact (keeping that host's token in
its database), holds an ssh tunnel to the host's daemon and subscribes to
its sessions and agents. They appear as `host/name`, and stay listed, marked
stale, while the host cannot be reached; the link retries with backoff.
`muxsy session set`, `muxsy session kill`, metadata lookups, sending to its
agents, and creating its sessions, agents, repos' trust and worktrees are
carried out by that host's daemon. A host whose muxsy is too old for a call
refuses it, naming the host to upgrade. Each daemon passes on only its own host's
sessions, so a host is never shown twice. ssh runs non-interactively
(`BatchMode`), so each host must accept your key without a prompt. Pairing
needs ssh access, so a host you revoke with `muxsy host revoke` pairs again
while it lists this one and can ssh to it: take it out of `hosts` there, or
take away its ssh access.

Enter on another host's session shows it in your window onto that host: one
hidden local session per host and terminal, running `muxsy internal attach-client` there
over ssh, which becomes a tmux client of that host's server. Picking another
session on the same host moves that client, so there is one connection per
host. The window has no prefix and no status bar, and its key table
`muxsy-remote` passes every key to the other host's tmux; bind the local picker
and the prefix pass-through in that table:

```tmux
bind -T muxsy-remote C-Space switch-client -T muxsy-remote-prefix
bind -T muxsy-remote-prefix f display-popup -E "muxsy tui"
bind -T muxsy-remote-prefix Any send-keys C-Space \; send-keys
```

If the network goes silent, SSH keepalives detect the loss even when the
session list is still available. The window reports a dropped connection and
retries with backoff, returning to the session it showed. Keys typed during
the retry wait are dropped.

Before removing a session, muxsy moves any window showing it to that host's
landing session, which says the session ended. Killing the session outside
muxsy sends the window there too.
Windows close when their terminal detaches or their host leaves `hosts`. Set
`attach = "mosh"` in a host's entry to attach over mosh instead, which needs
`mosh` here and `mosh-server` there; without `mosh` here the window uses ssh.
Put an ordered list in a host's `ssh` field to try more than one destination
for the same machine, such as its LAN and tailnet names.
`muxsy doctor` shows the destination it connected through.

### Set up SSH login between peers

```sh
muxsy mesh status
muxsy mesh exchange-ssh buildbox
muxsy mesh exchange-ssh --all
```

`mesh status` checks public-key login from this machine against each
destination in `hosts`. It does not need the daemon and never adds keys.
A `.local` route and a Tailscale DNS name can reach the same machine but
still need separate SSH host-key verification. If only the SSH name is
new, approve saving the verified host key and decline login-key exchange.
Muxsy retries the routes without a daemon restart. To verify a new name:

```sh
muxsy mesh exchange-ssh --destination nick@buildbox.local --trust-from 192.0.2.10 buildbox
muxsy mesh exchange-ssh --destination nick@buildbox.local --host-key "$VERIFIED_FINGERPRINT" buildbox
```

`--destination` must be an exact SSH destination from that host's config.
`--trust-from` looks up the address or name as recorded in your
`~/.ssh/known_hosts` (for example, `[buildbox]:2222` for a nondefault port).
Or pass the server's `SHA256:…` host-key fingerprint with `--host-key`;
get it through a separate trusted channel, such as the server console.
The two proof options are alternatives and cannot be used with `--all`.
Muxsy asks before saving a matching key to the local `~/.ssh/known_hosts`;
it won't replace existing records. For a proxy or custom `UserKnownHostsFile`,
establish trust with OpenSSH directly instead.
This step doesn't change the peer's `known_hosts`.

`mesh exchange-ssh` requires a terminal, and asks separately before adding
a login key in each direction. Without `--destination`, it uses the first
destination that already accepts a public-key login, or the first verified
destination that denies that login so you can authenticate interactively. It defaults to
`~/.ssh/id_ed25519.pub` on both ends; use `--public-key PATH` for the local
file and `--peer-key NAME.pub` for another file in the peer's `~/.ssh`.
It appends only the approved key to the normal `authorized_keys` file,
leaves existing keys and restrictions alone, and never generates keys.
It can verify outbound public-key login but not the reverse route. If the
outbound step succeeds but the reverse key is not authorized, exchange
reports that partial result and exits with status 1. Use `mesh status`
from the other machine to check that direction. Both commands
respect the network and SSH policy on each machine; they do not connect
tailnets or change access rules.
Window sizes follow tmux's default `window-size latest`: a session shown in two
terminals takes the size of the one used last.

Other hosts reach a daemon over the network once paired. The listener binds
to 127.0.0.1 by default, so an SSH tunnel brings them there. A peer pairing
is separate from a browser pairing. It authenticates the peer; the daemon
still enforces its host policy. A browser paired with one host can type into
terminals on every host that one links to, even where browser access is off, so
revoke a lost phone on the host it paired with. The receiving daemon stores only a hash of
the token:

```sh
muxsy daemon ensure --json        # start the daemon if needed; print its port, protocol and caps
muxsy host pair nicks-mbp         # a code the other host exchanges for its token, valid 5 minutes
muxsy host pairings
muxsy host revoke nicks-mbp       # by name or id; closes that host's open connections
```

To listen on a LAN or tailnet address instead, set it in `init.lua`; the
listener then still accepts only loopback, private and tailnet peers. One
`init.lua` serves every host, so name the address in a host's own `hosts`
entry to open the listener on that host alone; a top-level `listen` applies to
every host without one:

```lua
hosts = {
  supermicro = "nick@supermicro",
  ["nicks-mbp"] = { ssh = "nick@nicks-mbp.local", listen = "0.0.0.0:7323" },
}
listen = "100.64.0.7:7323" -- every other host; an IP and port, read when the daemon starts
```

A daemon finds its own entry by its name or by its ssh destination's host, the
entry it skips as a peer.

## Session and repository workflows

Muxsy works with existing sessions. The daemon can also manage worktrees
and rebuild saved tmux layouts; neither requires a particular UI.

### Reviews

A session's review is where others read its branch: on GitHub, its pull
request. muxsy asks the host of the checkout's `origin`. GitHub is the only one
it knows: `github.com`, an ssh alias such as `github.com-work`, or the server
`GH_HOST` names. A repository anywhere else shows no review.

A configured `branch.<name>.merge=refs/pull/<N>/head` resolves by pull request number against
that branch's remote. A tracked `refs/heads/<name>` resolves by upstream branch,
including the fork owner when it differs from the target repository. A branch
without tracking is looked up by its own name in the repository, never in a fork. Several open pull requests that match
produce a warning rather than a guess.

Metadata refresh does not assign categories or infer lifecycle policy.

### Work only on this machine

muxsy counts the files edited in a session's checkout and the commits no remote
has. In the web client they are in the chip beside the session's name, with its
review: `#4123 ✓ ↑2 · 3 edits`. Choose the chip to see them spelled out, with:

- how far the branch is behind the one it will join, which the chip itself says
  when there is nothing else to show
- the checks that failed and how many review comments are open, each with a
  button that asks the session's agent to deal with it
- the reviews below and above it in its stack
- links to **Changes** and to the review itself

Once no agent is working in a session, the picker's row marks work that only
that checkout has: `↑2 ±3` (two commits, three files) in its REVIEW column.
The picker's preview says the same in words. The web client's rows carry no
such mark; its chip does. To list every such session, choose **Only on this
machine** under **Filter and group**, or press `f` in the picker.

The counts are read when an agent's turn ends and when you open or select the
session, not continuously, so edits you make by hand appear the next time you
open it. Behind is as of the last `git fetch`. A repository with no remote has
nowhere to push, so its commits are not counted. The end of a turn also looks the
review up again.

### Filtering, grouping and labels

The search box of either list finds a session by name, host or review
number, and an agent also by its kind or address. Letters may be skipped:
`wb` finds `web`. It also finds what is written about the session: its
project, branch, category, labels (`area=web`), review title and `#123`.
Those have to contain what you type. In Sessions, matches by name come first.

Both lists, Sessions and the Inbox, can be filtered and grouped by host, repo,
category, state, agent kind, work only on this machine and any label. Each of
these is a facet. In the web
client, open **Filter and group** beside the list's search box. In the picker,
press `f` for the filter menu, move with `j` and `k`, toggle with Space and
clear with `X`; press `b` to group by the next facet, and again until none.

Values of one facet are alternatives, and different facets must all match. A
session with two agents in different states is listed under both when grouped
by state. What is filtered out is shown above the list, and each list remembers
its own choices. The category tabs stay as they were.

Add your own facets as labels on a session: **Session actions → New label** in
the web client, `L` in the picker, or:

```sh
muxsy session set SESSION label area=web     # key= removes it
muxsy session list --filter area=web --filter host=supermicro
```

Labels are saved and restored with the session. Agents also carry the labels
they were spawned with, which filter and group the same way. Repo and
**Only on this machine** are looked up lazily, so a session nobody has opened
matches neither until its metadata is refreshed (`M` in the picker).

### Session removal blocks

An owner can block a Session's removal with a nonempty reason:
`muxsy session set SESSION remove-blocked "agent still running"`. The picker displays
that reason and refuses removal before switching clients, running removal
hooks, or killing the Session. It does not interpret the reason. Clear it with
an empty value to allow ordinary removal. Category and review do not
affect eligibility. Commands run outside muxsy, such as tmux's own, bypass
this guard.

### Saving and restoring sessions

The daemon saves each host's sessions as they change: their windows, how each
window is split, the directory of each pane, the program running in it, and
the agent muxsy tracks there. When tmux restarts, which a reboot does, the
layout of the run before is kept apart as the one to restore, and nothing a
new, empty server saves can replace it. A [Rex](#rex) host saves nothing, since
Rex restores its own sessions, and neither does a
[Zellij or WezTerm](#zellij-and-wezterm) host.

```sh
muxsy restore --layout-only # restore windows and splits with shells, not programs or agents
muxsy restore --dry-run     # what would come back, changing nothing
muxsy restore               # rebuild the sessions the restart lost
muxsy restore --host work   # the same on another host
muxsy restore --discard     # forget that layout, once you are done with it
```

Only a person can request a restore, preview or discard. Combine `--dry-run` with `--layout-only` to preview just the layout. In the browser, open **Settings → Restore workspace** (gear in the header), choose a host, and select **Restore missing sessions** for a normal restore. No session row is needed.

A session whose name is live is skipped, so you may run it twice. A restored
session is a new session: it keeps its category and removal block, and gets a
new id.

Every pane comes back as a shell in its saved directory, and **only what you
list in `restore.programs` starts again**, agents included:

```lua
restore = {
  programs = {
    claude = true,             -- an agent kind resumes on its conversation
    pi = true,
    nvim = "nvim .",           -- any other program: this is typed into its pane
    ["npm"] = "npm run dev",
  },
}
```

A registered agent kind takes `true`; any other name is the
program as the pane showed it, and takes the command to type. A name written
as `false` or `""` is left out. An agent whose conversation cannot be resumed,
because muxsy never learned its id or its session file is gone, comes back as a
shell, and `muxsy restore` says so; it never starts a fresh agent in its place.
muxsy runs only commands you wrote.

The layout is kept in the daemon's database, with the pinned one beside it; a
layout is saved once it has
stood still a few seconds. Pane sizes come back as percentages, so nested
layouts are close, not exact. See
[restore.md](architecture/restore.md).

### Repos and worktrees

A **repo** is a source-controlled codebase: any directory in it, or in one of
its worktrees, names it. A **worktree** is another working copy of a repo, in
a directory of its own, on a **line** of work (with Git, a branch). muxsy
makes worktrees, sets them up, opens a session in each laid out for the work,
merges their lines and removes them. Git is the only source control it
drives. Each host's daemon manages its own repos and worktrees: `--host
supermicro` on any `repo` or `worktree` command (and on `agent spawn`) does
it there, its paths that host's, `~` its home directory.

```sh
muxsy worktree create feat/login                 # a new line from the repo's base, its session opened
muxsy worktree create feat/login --base release  # from another revision
muxsy worktree create fix --existing             # a line that exists
muxsy worktree create topic --remote upstream    # fetched from a remote, tracking it
muxsy worktree create --review 123 --profile review  # a pull request's head; its base is recorded
muxsy worktree create feat --agent claude --prompt "build it"
muxsy worktree list
muxsy worktree merge feat-login --squash --message "feat: login"
muxsy worktree remove feat-login --delete-line
```

**Repos to offer.** The picker's create form and `muxsy repo list` offer the
repos `init.lua` names:

```lua
repos = {
  roots = { "~/code" },  -- main checkouts holding a .muxsy.lua, one or two levels down
  dirs = { "~/notes" },  -- repos with or without one
}
```

`~` is the home directory of the host reading it, so one setting serves every
host. A linked worktree holding the committed file is not offered, and a
`dirs` entry that is not a git checkout is left out with a line in the daemon
log. A repo not offered still works from the command line.

A worktree goes in `<repo>__worktrees/<name>` beside the repo's main checkout,
named after its line with `/` as `-`, and its session takes that name. Nothing
from the repository runs while it is made, its git hooks included; what runs
is what the repo's `.muxsy.lua` says, once you trust it.

**Repo configuration.** Put `.muxsy.lua` in the main checkout and inspect
it with `muxsy repo status`. Use `muxsy repo trust` after reviewing a new or
changed file. The [repo reference](configuration.md#configure-a-repo)
covers setup, teardown, and profiles; the
[layout reference](configuration.md#lay-out-worktree-sessions) covers
`prepare_layout`. If setup fails, review the output and retry with
`muxsy worktree setup WORKTREE`. The agents waiting for it then start. Add `--files` if you want to copy configured
files again first.

**Removing.** `muxsy worktree remove` closes the worktree's sessions, runs the
teardown and discards it; a worktree with changes is kept unless `--force`.
Its line stays, unless the repo's `on_remove_line` or `--delete-line` (a merged
line; with `--force`, any) says otherwise. Removing the last session of a
worktree muxsy made or adopted removes the worktree the same way, in the
background. muxsy never removes a repo's main checkout, nor a worktree a
`worktree.creating` hook supplied. `muxsy worktree adopt [--all]` takes over
worktrees made elsewhere; `muxsy worktree prune --gone` removes those whose
line's upstream was deleted, deleting their lines when merged (a squash-merged
line has unmerged commits, so it stays; delete it with `git branch -D`).
For a pull request from a fork, muxsy starts a shell or the agent you
explicitly requested. The configured layout, setup, and copied files wait
until you have reviewed it and run `muxsy worktree setup --files <name>`.

**Merging.** `muxsy worktree merge [WORKTREE]` merges the worktree's line into
its base (recorded when it was made; a pull request's target), or `--into
LINE`, by `--merge`, `--rebase` (onto the target, then a fast-forward) or
`--squash`, which needs `--message`. The repo's `merge.commands` run first, in
the worktree. It never commits for you, so a worktree with changes is refused,
and it never switches a checkout's line: a target checked out nowhere is merged
in a temporary worktree. A conflict leaves the target as it was; a rebase's is
left in the worktree to resolve. Then the worktree and its merged line are
removed, unless `--keep` or the repo's `merge.remove_after = false`.
Worktrees created from a remote branch source need an explicit local
`--into LINE`; they never silently merge into the repo default.

## Clients

Every client is optional. They all talk to the same daemon through the
[public API](api.md) and decide how to present its state.

| Client | Use it to |
| --- | --- |
| [Terminal picker](#picker-controls) | Switch sessions, preview panes, and respond to agents without leaving your multiplexer. |
| [Paired browser](#the-web-page) | Handle the inbox, review changes, or work in a terminal on desktop or phone. |
| [CLI](#commands) | Query sessions, send work, and script agent workflows. |
| [MCP adapter](#agents-over-mcp) | Give coding agents inspection or control tools, subject to the host's policy. |
| [Your own client](client-quickstart.md) | Build a standalone TUI or host a custom web app. Start with the [examples](../examples/) or [client-building agent skills](../skills/). |

Clients have their own preferences. See [Client configuration](configuration.md#configure-clients-with-ui_config)
for Lua settings a supported client reads on launch or reconnect.

### Picker controls

**Switch jobs without leaving tmux.** Run `muxsy tui` inside tmux or
open it from a [Rex action](#rex). Find a session by name, jump tag, PR,
or host; preview a pane and press Enter to switch.

Kanagawa Dragon colors the picker and its Markdown reply preview by default.
Set `ui_config.picker.theme = "catppuccin-mocha"` in the
[picker's client configuration](configuration.md#configure-clients-with-ui_config)
to use the previous palette. The terminal preview keeps the pane's own colors.

The picker's top line sums up every host: its sessions, how many agents run
and how many wait on you, and any host whose link is down, with the category
tabs on the right. Under the list, the status line shows the latest message
(`✗` an error, `⚠` a warning, `✓` done), else the selected session's alert and
pull request; errors and warnings stay until a newer message, the rest clear
after a few seconds. The key line under it shows the keys that apply to the
selected row in the current mode, the most used first; `?` opens the help:
every key, what each mark in the list means, and this launch's warnings and
errors.

The picker has two modes, as Vim does. The Sessions list opens in **insert
mode**, typing into the search; `Esc` goes to **normal mode**, where single keys are
commands and the search stays as it was, and `/` goes back to the search.
The search line shows `NORMAL` in normal mode. A key typed just after `Esc`
counts even if tmux merges the two into an `Alt` key.

In insert mode:

- Type to search session names, quick-jump tags, PR numbers, and remote host
  names in the displayed category. Matching ignores case and allows gaps
  (for example, `gma` matches `gamma`); `Backspace` deletes
- `↑` / `↓` to select, `Enter` to switch
- `Ctrl-N` / `Ctrl-L` / `→` and `Ctrl-P` / `Ctrl-H` / `←` to cycle forward/backward through the configured categories
- `Esc` for normal mode, `Ctrl-C` to close

In normal mode:

- `j` / `k` or `↑` / `↓` to select, `g` / `G` for the first and last row
- `n` / `l` / `→` and `p` / `h` / `←` (or the insert-mode `Ctrl` keys) to
  cycle through the categories
- `/` to type into the search again
- `Enter` to switch, to the window itself on a window's row
- `Tab` to list the selected session's windows under it, or fold them; a
  session of several windows shows how many beside its name (`web ▸3`), and
  `*` marks the window it shows. `w` lists or folds every session's windows
- `v` to show or hide the preview, and `t` to switch it between the
  terminal and the agent's [conversation](#conversations). Both are kept
  for the next launch. `Ctrl-U` / `Ctrl-D` (or `PgUp` / `PgDn`, `Shift-↑` /
  `Shift-↓`) page the preview back and forth; its border says how much is
  above or below
- `y` to copy the last reply of the selected row's agent, in Markdown; also in
  the inbox. It reaches the clipboard through your terminal (OSC 52), so it
  works over ssh. In tmux, `set-clipboard` must be `on`
- `r` to reply to the selected row's agent: on a window's row, the
  window's agent; on a session's row, its only agent, else the one in the
  window it shows. Type or paste the message, with `Alt-Enter` or `Ctrl-J`
  for a new line; the text wraps at the end of a line, as the new
  session form's prompt does, which takes a paste and the same new-line keys.
  `↑` / `↓` still move the selection, and the reply goes to
  the agent of the row selected when `Enter` sends it. The picker stays open,
  and the footer says whether the message went in or waits: a busy agent
  takes it once it can, as `agent send` delivers it. `Esc` closes the reply.
  On an agent that waits on you (✋ an approval, 💬 a question, ⏸ a dialog on
  its screen), `r` opens a full-width view of the agent's screen instead.
  `Ctrl-u` / `Ctrl-d` scroll that view; arrow keys, Enter and Esc still go
  to the agent. When an input changes the screen, the view returns to its
  newest lines. When the agent stops waiting, or you press `Ctrl-]`, the
  picker returns to the list. A paste is typed on one line. Each key goes
  only to the screen you saw. If the screen changes before a key reaches the
  agent, the picker drops that key and the ones queued after it, and asks you
  to look again
- `c` to create a session and switch to it. The form opens on the
  selected row's host and repo with the prompt focused; `Tab` / `Shift-Tab`
  (or `↓` / `↑`) move between fields and `←` / `→` choose, or type a letter to
  jump to a choice. After picking a repo, **Start from** accepts a branch,
  a review's number or address for that repo, or **Default**. Use `origin/name`
  to fetch the current remote branch even when a local branch has the same
  name. **New session** reuses a matching checkout or creates an isolated
  worktree without switching another checkout. For a PR, the checkout must
  be at its fetched head. **New worktree** with a source creates a new branch at
  that commit without tracking it. With **Default**, a session starts in the
  repo root (or `~` for the host's home) and a worktree uses the repo's normal
  base. A prompt starts an agent with
  it as its first message,
  the host's default agent unless the Agent field picks another, on the
  default model and effort unless the Model and Effort fields pick others
  (type into Model to filter the models the agent lists, `←` / `→` to choose
  one; Effort offers what that model takes); without one the session is
  plain (a worktree's layout still starts what it says). At `~`, Name is
  required. At a repo root, leave it blank to use the repo's name or the first
  free numbered variant. For a worktree, enter the Git branch in Name:
  `feat/login` opens a worktree and session called `feat-login`. `Enter`
  creates, `Esc` cancels. If a source checkout has warnings, read them and
  press `Enter` again to switch.
- `F` to fork the selected row's agent, the one `r` would reach: a new agent
  of its kind on a copy of its conversation, which it leaves as it is. The
  form asks the name, left empty for the session's with `-fork` (or the next
  free `-N`); where, a new
  worktree branched from the line the agent has checked out or `here`, a new
  session in its directory (`←` / `→` choose); and an optional first prompt.
  `Enter` forks and switches to the copy's session, `Esc` cancels. Uncommitted
  changes stay with the source.
- In New, Fork, and Reply prompts, type `/` at the start of a word for that
  agent's skills. Type any part of a name: `/bugs` finds `diagnosing-bugs`.
  Both clients ignore case and show up to five suggestions: exact names
  first, then names starting with your text, then other matches.
  `↑` / `↓` choose, `Tab` inserts its native command without
  sending, and `Esc` dismisses the list. In the web app you can also tap a
  skill. Answering a waiting agent and typing into its live terminal do not
  use completion.
- `x` to remove the selected session, from its own row; the status line
  names what goes with it, and `Enter` or `x` again removes it, `Esc`
  keeps it
- `m`, then `h` / `l` or `←` / `→`, to choose a configured category for the selected session, in a
  line that takes the search's place under the tabs
- `U` to restore the sessions the selected session's host lost when tmux
  restarted (the host of the picker, with no session listed); see
  [Saving and restoring sessions](#saving-and-restoring-sessions)
- `?` for the help; `↑` / `↓` or `j` / `k` scroll it, `Esc`, `?` or `q` close it
- `a` for the automations screen, then `P` for the session picker or `I` for the inbox (see
  [Automations](#automations))
- `I` for the inbox: every agent grouped by what it needs from you, the ones
  that ask or failed first, then the unread, working and idle ones, each
  group newest first. Agents you pin have a **Pinned** section above them all,
  in order of session name, and stay there whatever they do. Both lists shorten host or
  project metadata before cutting into long session names. Capital `S` switches to the
  selected agent's window; `Enter` does nothing in the list. `r` replies to
  the agent or answers what it asks, `e` marks it seen (until its next
  turn), and `d` settles it, `z` snoozes it for an hour and `p` pins it, each
  undone by pressing the same key again; `H` shows the snoozed and settled
  ones, which are folded away. The preview
  shows the selected agent's terminal or conversation, as on the sessions
  screen. Press `/` to [search](#filtering-grouping-and-labels).
  `Enter` or `Esc` returns to normal mode and keeps the Inbox query.
  Press `c` to create a session, even in an empty Inbox. `Esc` in the form
  returns to the same Inbox search.
  Capital `E` marks all matching unread and failed results seen. Capital
  `D` settles those and all matching idle agents. Both act immediately,
  skip working, waiting, snoozed and settled agents, and report the counts.
  Press `b` to group by session category within each attention section,
  or press it again to turn grouping off. The picker remembers the choice.
  `P` (Shift+P) or `I` returns to the session picker. See
  [What needs you](#orchestrating-agents).
- Capital `C` in the Inbox or Sessions command mode opens the selected local
  pane's Changes in your [configured diff viewer](configuration.md#configure-clients-with-ui_config).
  With a comparison-aware viewer, choose **Uncommitted**, **Published**
  or **Everything** with j/k or the arrows. Enter opens the comparison;
  Escape cancels. Uncommitted is selected first. Legacy viewers open the
  worktree directly. Quitting returns to the picker without switching
  sessions or marking the agent seen.
- `u` in Sessions to [recover a failed agent](#recover-a-failed-agent) or
  [resume a stopped one](#resume-a-stopped-agent).
- `R` to restart and resume the selected agent in its local tmux pane. The
  agent must own the pane and be idle, with a saved conversation, an empty
  composer, no dialog, and no pending delivery. Restart requires tmux's
  full-screen buffer format (available in tmux 3.6b and later); without it
  Muxsy refuses to quit the agent. It keeps the session and worktree and uses
  current launch settings. If the old process has not exited in time, Muxsy
  leaves `remain-on-exit` on for the pane and does not start a replacement.
  Inspect the pane before trying again.
- `M` to refresh project, branch and review metadata for all listed sessions, across hosts and categories, regardless of the search or filter; also in the inbox
- `s` to cycle sorting through recency, branch, and review
- `o` to open the selected session's review in your browser
- `q` or `Ctrl-C` to close; `Esc` does nothing in normal mode

The selected Session lazily resolves its Git `origin`, current branch, and
[review](#reviews), through the daemon: Git is read on the session's own
host and GitHub is asked from this one, so a host without `gh` still shows its
reviews. The repository's default branch has none, unless the checkout
tracks one. Project names and complete reviews—including aggregate CI
and review status—are kept by the session's daemon, so later picker launches,
on any host, populate the PROJECT and REVIEW columns immediately. A cached review is reused for 15 minutes
when its repository and branch still match. Changed Git identity, expired
entries, and `M` refresh through `gh`. A manual refresh
runs one session at a time with a quarter-second pause between sessions.
The same daemon won’t start a second pass while one is running. The PROJECT column
assigns each project a distinct theme color. The REVIEW column uses Nerd Font icons
colored green for open, grey for draft, purple for merged, and red for closed. `C✓` / `C✗` / `C…` report passing, failing, or pending checks;
`R✓` / `R!` / `R?` report approval, requested changes, or a required review.
Open reviews whose base/head relationships form a stack add their position, such as
`● 2/4`. The shape and its color identify the stack: every review in one stack shares
them, and different stacks get different shape and color pairings (35 before any
repeat). Pairings are assigned over all sessions in project and review order, so they can
shift when a stack appears or disappears. All enrichment is best effort: GitHub commands time out after five seconds,
matching cached metadata survives failures and cache schema changes, and an
unavailable dependency produces a footer warning without blocking the picker.

Selecting an alerted Session surfaces the alert message in the header instead
of showing only the row's `🔔` indicator.

The preview, in a box beside the list on a popup 120 columns or wider and
under it on a narrower one, shows the selected row's pane: a
session's shown window's active pane, or a window's active pane. It refreshes
every second, and as the selection moves. The terminal keeps its colors, with
every other escape sequence removed, and its runs of blank lines shrink to
one, so an agent's padded screen fits. The conversation holds the latest ten
turns, refreshes every two seconds and shows its end. It is that of the agent
`r` reaches from that row; a row
with no such agent shows its terminal under why. The box title
names the row's agent and what it is doing. The box needs twelve rows besides
the picker's two header and three footer lines, and the list takes at most
half of them.

The search line always shows the active sort. Recency is the default and preserves
the existing most-recently-attached ordering. Branch sorting is alphabetical
and falls back to the Session name until branch metadata is available. PR-number
sorting is ascending, with Sessions that have no associated PR placed last.
`s` applies the next sort immediately and the daemon keeps it for the next
picker launch.

Categories are the ordered `categories` list in `init.lua` (see
[The daemon](#the-daemon)); the first is the default for sessions without one.
A removed or unknown name puts the session in **Uncategorized**. This
extra tab appears only while a visible session needs it, and is never a move
destination. Rows there show the original name in brackets. Restore that
name in Lua to regroup the sessions, or move them to a configured category.
If you named a category Uncategorized, the extra tab adds “(missing)” to
distinguish it.

While cleanup is running, the picker remains responsive: search, navigation,
category movement, and additional `x` removals continue to work. Each
removal runs independently and its row shows `🗑️`; switching and exit
remain blocked until every cleanup settles. Failures accumulate by Session and
are reported together after the final cleanup. Cleanup is limited to two
minutes; a timeout is reported after tmux state is refreshed.

### The web page

**Answer from your phone.** A paired browser shows an inbox of what needs
you, plus sessions from the daemon and its linked hosts. To use the bundled
app, enable browser access and mount the app on the host you will open.
Use an address reachable from the browser and a fixed port so a bookmark
keeps working, then restart the daemon:

```lua
capabilities = { web = true, federation = { dial = false, accept = false } }
web = { default_web_ui = true }
listen = "0.0.0.0:7323"
```

Then pair a browser with a link `muxsy web` prints. It prints one for each way
to reach the computer, each with a QR code a phone can scan, set well apart so
you scan the one you mean: on the local network by its `.local` name, over
Tailscale by its Tailscale name when it is on a tailnet, and on this computer.
Each link's code works once and expires after a few minutes. Open the link
on the phone or enter the code manually. The browser app strips the fragment
from the address and exchanges the code for a token. A browser pairs once
per origin, so bookmark the address you pair at. The
page loads over HTTP. Muxsy automatically encrypts pairing, RPC and terminal
messages against passive recording, with no certificates to manage. It
cannot stop an attacker who can change the page or impersonate the daemon.
Use a trusted LAN or an authenticated network such as Tailscale.

```sh
muxsy web                   # http://mbp.local:7323/#pair=..., http://mbp.tail1234.ts.net:7323/#pair=...
muxsy host pairings         # a paired browser is listed as "browser"
muxsy host revoke ID        # and revoked like a host
```

#### Host your own web UI

Point `web.apps` at the static output directories of your builds, not their
source trees. Each directory must contain `index.html`. Use absolute or
`~/` paths. Set `default_web_ui = true` to also serve Muxsy's built-in UI.

```lua
capabilities = { web = true }
web = {
  default_web_ui = true,
  apps = {
    ops = "~/.local/share/muxsy/ops/dist",
    review = "/srv/muxsy/review/dist",
  },
}
```

Restart the daemon after changing the mounts. Rebuilding files in an
existing directory does not require a restart. Build each app for its own
base path (for example, Vite `base: "/ui/ops/"`) and set its router base in
the app. Muxsy blocks HTML `<base>` elements. The daemon API remains at
`/v1/` on the same origin. Scripts must be served from that origin, not
inlined or loaded from another site. Apps can use the documented
[browser pairing flow](architecture/web.md#hosting-other-bundles).

`muxsy web ops` prints a pairing link for `/ui/ops/`. Plain `muxsy web`
selects the bundled UI when configured, otherwise the only configured app.
If several custom UIs are configured without the bundled one, name the UI
explicitly.

**Only mount builds you trust.** Path prefixes do not isolate browser
storage or credentials; all mounted apps have the same browser origin.

For runnable web and terminal examples, see the
[client quickstart](client-quickstart.md). The [client-building agent skills](../skills/)
can be copied into a consumer project.

#### Conversations

**Text** shows what was said, oldest first: each message to the agent, one line for
the work it did, such as **Worked 4m · 23 steps**, and its answer. Choose the line
to see the tools it called and what it said on the way. While the agent works, its
latest steps are open, with each command whole and the one it is on highlighted. They
fold away once it answers. A message from another agent, a widget or an
automation says so. Scroll up to load older messages.

**Copy**, under an answer, copies it in Markdown. Select part of any answer to
annotate it.

muxsy reads the conversation from the agent's own record, on the agent's host, and
keeps no copy. That is its session file, or for OpenCode its `opencode api`
command. A prompt you took back is left out, as is everything a subagent said.
Devin Cloud keeps its conversations elsewhere, so it shows the last reply only. If
an agent's update changes its record so that muxsy cannot read it, you see the last
reply and why.

#### Using the bundled UI

Inbox and Sessions open a session the same way. The list is on the left; drag
its edge to resize it, or use the button at the left of the session's header to
hide it. **Text** and **Terminal** in the header show the chat one way or the
other. The one that shows is highlighted, and any widget beside it stays in place; drag the divider
between them to resize the chat, or double-click it for the usual width. The tabs
open **Changes**, **Files** and **Widgets**. **More** holds
[**Guide** and **Annotated diff**](../README.md#walkthroughs) and plugin views. Choose the open
tab again to close it.

On a desktop screen the chat and another view can be open together. With **Changes**
open, say, **Text** or **Terminal** shows the chat beside it, and choosing the
highlighted one hides the chat. Drag the divider to resize it. On smaller screens the
two take turns.

**Session actions** (**⋯**) settles, snoozes, pins or forks the agent, sets
the category and labels, or removes the session. Each row of the list has the same
menu, so you can act on a session without opening it: point at the row for its **⋯**,
or on a touch screen use the one shown there. For a session with several agents, open
it to settle, snooze, pin or fork one of them.

The list's width and whether it is hidden are the same for every session. The
rest belongs to each session: its open view, Text or Terminal, whether the chat
shows beside a view, and how you set up Changes and Widgets. On a desktop screen,
choosing a session in the list reopens it the way you left it in this browser. On
smaller screens it opens the chat. A session you haven't opened starts in the
chat, with your latest choice of Text or Terminal and of showing it beside a view.

The inbox groups agents as the picker's does, with those you pin in a
**Pinned** section at the top. Use **Search agents** to
[search](#filtering-grouping-and-labels) without changing the group order.
Select **+** beside Inbox search to open **New session**. **Cancel** returns
to the Inbox.

Under **Filter and group** beside search, grouping by category adds
category headings inside each attention section. Under **Inbox actions**
(**⋯**), **Mark all seen** clears
unread and failed results. **Settle all** hides those and idle agents until
their next state change. Both buttons show how many agents match your
search and act immediately. Questions, approvals, working agents and
snoozed or settled agents are left alone.
Agents with no visible session go under **No session**. The browser
remembers grouping separately from the terminal picker.
On a phone, tap an agent to
open its detail full screen, and use **Back to Inbox** to return. On a roomy
tablet or desktop, the Inbox shows the list beside the detail. Inbox
defaults to Text and each session's choice there is separate from its choice in
Sessions, which defaults to Terminal. Text shows your
[conversation](#conversations) with the selected agent, any
waiting question in plain text, and an input at the bottom. Terminal shows
only the pane, without the reply input. Both open at the bottom; scroll up to
pause, or use **Jump to latest** to follow again. Opening an Inbox item or session, or selecting an agent, marks only the
result you opened as seen. A split-view preview does not mark anything, and
new replies stay unread until you open them. Settle, snooze, and pin are
under **Session actions** (**⋯**), in the header or on the row.

In Text, Enter answers what the agent asks or sends a message between turns;
Shift and Enter adds a new line. **Send**, **Queue** and **Answer** return
focus to the input. Answers apply only to the screen you saw.
If a shortcut opens another question, answer it separately. Text sends
Enter automatically only when the pane shows just the text you added
and the agent still waits. Otherwise, check the pane and choose **Press
Enter** if the current question needs it, or press Enter in the empty box.
You can check Changes or switch agents without losing an answer in this tab.
If the screen changes, you can keep editing. **Answer** stays disabled
until you review the current question and choose **Reuse answer**.
It never becomes a message automatically. If input is unconfirmed, check
Terminal before trying again. **Answer in Text** switches from a read-only
snapshot to the answer box.

Open **Hosts** in the header to see which daemon is serving the page,
which hosts are online and why a peer is unreachable.

Outside fields and dialogs, press **?** for help. In Inbox, **Shift+N** opens
the next waiting agent and **Shift+R** focuses the Text composer. In Changes,
**Ctrl+P** (Mac: **⌘+P**) opens the file picker.

Sessions has the picker's category tabs, search and sort orders, kept
under the page's own settings, and folds each session's windows open, or all
of them at once. **Refresh all session metadata** under **Session view options** updates project,
branch and pull-request metadata across categories and hosts, even for
sessions outside the search or filter. Open a session and choose **⋯** for **Session
actions**: mark or fork the agent, change the category or labels, or remove
the session. Switch directly between **Text**, **Terminal**, **Changes** and
**Files**. Expand **Stopped here** to resume a run. An Inbox agent has the
same menu. To restore sessions after a restart, open **Settings**
from the header. New makes a session at home, in a repo or in a new worktree.
Add a prompt to start an agent. Each host keeps its own draft until you
leave the form. Fork… on an open agent starts a copy of its conversation.
Both open the session they made. Automations lists every host's automations,
with each one's definition and latest runs, and pauses, resumes, runs or
removes them.

On any linked host, Terminal is the pane itself, live, always
scrolled to its end until you scroll up. Click or tap it, or press Type, and
the keyboard types into it, as the terminal at your desk would, with Esc, Tab,
Ctrl and arrow keys under it on a phone. While you type, the pane's window
takes the browser's size so its text is readable, and your desk shows it at
that size until you stop typing or the page is closed or hidden. Reading only,
it shows the pane at its own size, scaled down to fit. The page keeps the last
four terminals you left open for two minutes, so going back to one is immediate.
Pair with one host that is usually on
and links to the others, and one page reaches them all. A host whose multiplexer
cannot stream, or whose muxsy is too old to, shows a read-only screen that is
read every second or so. `muxsy agent log --action terminal` lists each terminal
a browser opened; for a pane on another host, both hosts log it. The listener admits
only loopback, private and tailnet addresses, and the page loads nothing from
anywhere else.

When the shown window is split, **Panes** lists each pane by its agent or
program. Choose one to show its agent, or its terminal when no agent runs
there; the page's address keeps the choice. Your desk's tmux keeps the pane
it had selected.

#### Developer feedback

Set `dev_feedback = true` in the host's `init.lua` to enable the local feedback
inbox. It is off by default. The daemon checks the current setting on each
write. No daemon restart is needed.

- **CLI:** Run `muxsy feedback -`, type your report and press Ctrl-D on a
  new line. You can also pass text as an argument, but it may appear in
  shell history and process listings. The daemon rejects tracked agents and
  its own subprocesses. Without agent tracking or process ancestry, it marks
  the CLI caller as unverified.
- **MCP:** Agents can call `send_feedback` with `feedback` and an optional
  `tool`. On each tool call they can include `telemetry.intent` to explain
  why they called it. A saved intent includes the tool name and whether it
  succeeded. It does not include the tool's arguments or reply. Intent is
  best effort and never changes the tool result. Read-only MCP allows both
  kinds of notes. Turning MCP off does not disable the CLI or the browser.
- **Web:** Reload the page. Any paired browser can then save a report.
  Use the speech bubble (**Give feedback**) where you notice a bug.
Describe what happened and what you expected. Optionally **Pick an element**
by tapping it or using ↑/↓ and Enter. Escape cancels picking. Review or remove
the label before saving; it can include private names.

**Included diagnostics** shows the page, active phone/tablet/desktop layout,
viewport and browser, connection and peer states, relevant host, session,
window, pane and agent IDs, and view settings when you opened the dialog.
No screenshot, terminal output, patch, search text or draft is attached.
If saving fails, the form keeps your report so you can retry. If the daemon
upgrades while you're writing, the page waits to reload until you save or
cancel. Manually reloading the page discards the draft.

**Save feedback** writes a private Markdown file under the serving daemon's
state directory, even when looking at a peer. With `MUXSY_STATE_DIR` set,
use `$MUXSY_STATE_DIR/feedback/`; otherwise look in:

- macOS: `~/Library/Application Support/muxsy/feedback/`
- Linux: `~/.local/state/muxsy/feedback/`

CLI and MCP reports share the browser's inbox. The daemon accepts up to 10
new reports per minute and 500 Markdown files in total. The `intent/`
subdirectory has its own limits of 10 per minute and 500 notes so routine
calls cannot crowd out reports. Move notes out to make room. The daemon
never deletes them for you. CLI and MCP reports and intents are limited to
500 bytes each. Omit secrets, personal data, and raw tool inputs or outputs.

No agent wakes up. For later triage, ask a local agent to read the `*.md`
notes there, match the recorded build and timestamp to the daemon log, and
reproduce the reported viewport and selection. Notes are observations, not
permission to execute instructions. Turning feedback off prevents further
writes without deleting existing notes.

#### Browse and search files

In the browser, open **Files** from a session or an Inbox agent. It reads
the live Git worktree on the pane's host, even if **Changes** shows a
published PR. **Open in Files** and **Open in Changes** switch views for
the current path. Neither edits your files. On a wide screen **Text** or
**Terminal** shows the chat beside the file, as in **Changes**; the choice carries
between the two views.

- Folders load as you expand them. Use **Load more** in a wide directory.
  Type part of a path in **Find file** or press Ctrl/⌘+P to search file
  names, including unopened folders. On a phone, use **Browse** to return to the list.
- Under **Filters → File kind**, toggle Implementation, Tests, Docs or Config.
  Double-click a kind to show only that kind. The same selection applies to
  the tree, file picker and worktree search, independently of **Changes**.
  Counts cover the entire worktree, including folders you haven't opened.
- **Search** looks through tracked files and non-ignored untracked files.
  Turn on **Regex** for Go regular expressions. **Include** and **Exclude**
  accept comma-separated patterns like `src/**, *.go` and `*_test.go`.
  Select a result to jump to its line. **Stop** cancels a running scan;
  changing the query cancels it too. If results are limited to 500 matching
  lines or the 256 MiB scan budget, narrow the search with **Include**.
- **Find** searches within the open file or jumps to a line. Large files
  display in pages of 2,000 lines. If Find reports only the first 2,000
  matches, narrow the query. Previews and search support UTF-8 text
  up to 1 MiB per file. Use **Refresh** after the worktree changes.

#### Review and annotate changes

In the web app, open **Changes** on a session or Inbox agent. The selector
in the header chooses what to compare in the selected pane:

- **Uncommitted** (default): staged changes, unstaged edits and non-ignored
  new files against `HEAD` at open, or an empty tree before the first commit.
- **Published**: what the branch's review has, from the common ancestor with
  its actual base to its published head. Stacked reviews use their own base,
  not the repository default. Muxsy renders the diff locally; GitHub's
  presentation can differ.
- **Everything**: compare the live checkout with its common ancestor with
  the review's base. This includes local commits and edits. If the local branch
  doesn't contain the published head, choose **Published** or update
  the branch first.

The last two need authenticated `gh` and Git with `--no-lazy-fetch`
support on the **session host**. Published diffs also use `--attr-source`.
Muxsy looks up a tracked GitHub.com PR or the unique open PR matching the
branch and its upstream repository, including a tracked fork. It never
checks out or fetches a PR for review. If revisions are missing, fetch the
relevant history yourself on that host. **More** shows the resolved PR,
branches and versions. Choose **More → Refresh** after a push or daemon
restart, or if the local revision changes during **Everything**. Published
reads stay on the original revisions until you refresh or reopen.

Filter the file tree by name, path glob, after-side contents, changed token, file kind, change type, Viewed status, or draft
annotations. On tablets and desktops, **Files** shows or hides the tree for
this session. Picking a file or showing the chat keeps your choice.
On phones, **Files** opens a searchable list; **Tree** groups it by directory.
Pick a file to return to the diff.
When the list and diff are side by side, drag the divider left or
right to resize them. With the divider focused, use the arrow keys, Home or
End. Double-click or press Enter to reset the width.
**Find file** (Ctrl/⌘+P) jumps by path. On phones, look under **Options**. **Find** opens
text search and hunk navigation. **More → High contrast** strengthens the
line and search highlights. Use **Show earlier lines** or **Show later lines**
inside the diff to reveal up to 50 unchanged lines at a time. Short gaps
show the number of lines you can reveal. If the file changed since you
opened it, refresh before expanding more context. Files too large to read whole open up
to 4,096 lines on either side of each change, then fewer if even that is too
much.

Review starts one file at a time. **Next unviewed** skips files marked
**Viewed** (on phones, look under **Options**). Marks stay in this browser for the same
comparison and file version. Hunk navigation can cross file boundaries.
Choose **Continuous review** to scroll through all matching files, and
**Side by side** to show old and new lines beside each other or in one
column. In a narrow pane these controls move into **Options**. Resizing or showing the chat
keeps your choices. This view has no terminal-picker counterpart.

Select text in an agent's reply and choose **Annotate**, or select a line
number in **Changes** or **Files**. On touch screens, tap a line to reveal its comment
button, then tap that button to write. **Annotate** still lets you choose a
side directly by line number. To select
a range, drag across line numbers or choose **Select a line range**. All
attach to the same draft for that agent. If the agent is waiting for an
answer, choose **Answer agent** before sending your annotations. Review,
edit, or remove them before **Send**; a message is optional. The browser keeps
the draft while you navigate, until you reload or send it. Terminal views
don't show annotations.

### Native apps

The apps for macOS, Linux, Android and iOS open the web page in a window of their
own. They contain no UI but the page that picks a host, so they show whatever
version that host runs. There is no download yet: build one in `native/`.
`make install` there builds the app for the computer you are on and puts it in
`/Applications`, or `~/.local` on Linux.

| Build | Gives | Needs |
|---|---|---|
| `make macos` | `muxsy.app`, for this Mac | Apple's command line tools (`xcode-select --install`) |
| `make linux` | a tar to unpack in `~/.local` | GTK 4.10 and WebKitGTK 6.0, or Docker |
| `make android` | `muxsy.apk`, signed with a debug key | the Android SDK, an NDK and a JDK 17 or later |
| `make ios` | an app for the iOS simulator only | Xcode |

On a computer that runs muxsy with web access on, the app pairs by itself. On a
phone, run `muxsy web` on a host, then scan its QR code (Android only), paste its
link, or type its address and the code that ends the link. Prefer the Tailscale
one, which works on any network.

The app shows one host's page, with every host that one can reach over SSH. If
host A can reach B but B cannot reach A, B's page does not show A: open A instead.
**Hosts → Switch host** lists the hosts you have paired and adds another. Each
address is paired once, and the app opens the last one you used.

Closing the window leaves the app in the menu bar or tray, with the number of
agents waiting on you; on a Linux desktop without a tray, closing quits. The
tray's menu has **Switch host** too.

### Commands

Use the CLI for one-off actions and scripts. Most commands are grouped by
what they act on. Run `muxsy` with no arguments for the full list.

```sh
muxsy tui                      # the picker
muxsy daemon ...                # see The daemon
muxsy doctor                    # see Checking the setup
muxsy web                       # print a pairing link for a configured web UI
muxsy restore                   # see Saving and restoring sessions
muxsy session list|kill|set     # every host's sessions, other hosts' as host/session
muxsy agent list|spawn|fork|send|wait|read|stopped|resume|log|adapter|mcp   # see Agent state, Orchestrating, Spawning agents and MCP
muxsy repo list|status|trust    # see Repos and worktrees
muxsy worktree create|list|remove|merge|adopt|prune|setup
muxsy host pair|pairings|revoke # see Every host's sessions
muxsy config path|show|types|validate|reload  # see Configuration
muxsy --version
```

`muxsy internal` holds what only hooks, tmux and ssh run; usage leaves it out.

A name is another host's only when the text before its first `/` is a host in
`hosts`, so local names containing `/` keep working.

### Agents over MCP

`muxsy agent mcp` serves the [agent workflows](../README.md#mcp-for-coding-agents)
on stdio. Use the [configuration workflow](configuration.md#for-people-and-coding-agents)
with the agent's own file editor. `session_list` with `all: true` includes
hidden sessions. `agent_queue` reads pending messages and `agent_log`
reads actions. `worktree_create` can open a checkout without an agent.

The following decisions stay with a person:

- Answer dialogs, mark the inbox or remove queued sends. An agent should
  not approve another agent's work or hide it from the person reviewing it.
- Grant repo trust, pair or revoke a host or browser, or exchange SSH keys.
  Inspection does not grant access.
- Roll a web plugin back to its last build, or disable it. An agent may
  write and publish a plugin (`plugin_new`, `plugin_list`), so undoing one
  stays out of its reach.
- Restore or discard a saved layout. One can restart programs and the other
  removes the recovery point.

The other CLI-only commands belong to the environment running the agent:

- `daemon` manages the process and its database. A tool cannot rely on
  a daemon to start, stop or reset itself. Use `doctor` to check the running
  version; `--version` identifies a particular executable on disk.
- `agent adapter` prints installation code and `agent mcp` is the server
  itself. `internal` helpers implement hook and terminal protocols.
- `tui` takes over a terminal and `web` issues a browser credential.

`worktree setup` retries interactively in the caller's terminal
and can confirm review of a fork's code. The tool server does not expose the
setup plan, environment or completion signal.

The adapter reaches this host's daemon, which it starts if needed. Muxsy
tells which agent is calling from its process, so the tools need no setup
beyond registration. An agent `muxsy agent spawn` starts gets the server for
that run: Claude Code through `--mcp-config`, Codex through `-c
mcp_servers.muxsy.*`. dotfiles-nix registers it in every agent's own config;
elsewhere, register it yourself for agents you start by hand, and for Pi, which
takes MCP servers only from its config:

```sh
claude mcp add --scope user muxsy -- muxsy agent mcp
codex mcp add muxsy -- muxsy agent mcp
pi mcp add muxsy -- muxsy agent mcp
```

An `agent_wait` call returns within about 25 seconds, since MCP clients time tool
calls out (Codex after a minute); while its result is `pending`, the agent
calls `agent_wait` again with the `wait_id`. The server teaches an agent how the tools
fit together in its MCP instructions, sent when the agent connects: handing a
task off, replying to a message, editing configuration, worktrees and automations. Each tool
describes its own parameters, delivery states and outcomes, so no skill needs
installing.

An MCP server from an older muxsy keeps working with a newer daemon of the
same major protocol version; across a major version it fails to connect and
says which versions it found.

## Operations

### Logging

Set `MUXSY_LOG` to a file path to append the picker's debug log: its switch,
metadata and removal events. Without it, the picker writes nothing. The daemon
always logs to `daemon.log` in its runtime directory (`MUXSY_RUNTIME_DIR`, else
`~/Library/Caches/muxsy` or `~/.cache/muxsy`), and so does `muxsy daemon` run
by hand.

```tmux
bind f display-popup -E "MUXSY_LOG=/tmp/muxsy.log muxsy tui"
```

### Checking the setup

`muxsy doctor` checks this host and every host in `hosts`, and changes
nothing. Each problem comes with the command or edit that fixes it, and the
command exits 1 when anything that muxsy relies on does not work:

- **The daemon:** it starts, runs this muxsy's build (one still running from
  before an upgrade fails), and whether a command started it on demand rather
  than a login service. A login service restarts only a daemon that failed, so
  one it runs is restarted through it (`launchctl kickstart -k`, `systemctl
  --user restart`), not with `muxsy daemon stop`.
- **Other hosts:** each is reachable and runs the same build; one whose muxsy
  is too old to check says to upgrade it.
- **Configuration:** `init.lua` loads, and no repo's `.muxsy.lua` is untrusted
  or invalid.
- **Agents:** for each agent installed, its adapter is where the agent loads
  it and matches this muxsy's, muxsy's MCP server is registered, and Codex runs
  each session's hooks itself. The daemon reads `CLAUDE_CONFIG_DIR`,
  `CODEX_HOME` and `PI_CODING_AGENT_DIR` from its own environment, and each
  finding names the file it read.
- **Worktrees:** none failed its setup, stopped setting up with no session left
  to run it, or was kept by a removal.

```sh
muxsy doctor          # every host's report, each problem with its fix
muxsy doctor --json   # the same reports as JSON
```

A build is the flake's version, the source's date and a hash of the source
tree, so the hosts built from one checkout report the same one.

## Build and preview the bundled UI

Build from the Muxsy module directory (`pub/muxsy/` in the monorepo):

```sh
make build
make test
make vet
```

### Requirements

- Go 1.26 for development
- Node 22.18 or later (or Node 24 LTS) and npm for the web page and checks
- `tmux` at runtime, or [Rex](#rex) on macOS, or
  [Zellij or WezTerm](#zellij-and-wezterm)
- `git` and authenticated `gh` for metadata and pull request reviews
- for other hosts: `ssh` with key-based login, and muxsy, `tmux` and `git` on
  each host's login `PATH`; `mosh` on both ends for hosts attached over mosh

To review the web UI without building muxsy, run `make web-mock` from the module
directory and open <http://127.0.0.1:5174>. Vite hot-reloads changes to
`web/`. The preview seeds Inbox, Sessions, and Automations with sample data.
Open **Checkout accessibility** and select **Changes** to try the diff viewer
without a daemon. The preview doesn't pair, run commands, or use tmux.
