# muxsy

![muxsy logo](./logo.jpg)

## Agent awareness and orchestration for your multiplexer

Keep the sessions you already use. Your multiplexer keeps programs alive
when you detach, but a running pane can still be blocked on a question or
approval. Muxsy tells you what your agents are doing and lets you hand off
work when they're ready.

## What Muxsy is

A [headless daemon](docs/architecture/overview.md) runs per user on each
host. It watches the multiplexer, gets turn and dialog reports from agent
adapters, and serves a [public API](docs/api.md) over a private Unix socket.
The daemon keeps tracking agents and running configured automations
without a UI open.

The [clients](docs/user-guide.md#clients) are optional: a bundled web UI for
phone or desktop, [native apps](docs/user-guide.md#native-apps) around it, a
terminal picker, a CLI for scripts, and an MCP adapter for agents. You can also build your own web or terminal client on the API.

## What Muxsy does

### Agent awareness and orchestration

See which coding agents are working, finished, or waiting for a person. The
[API](docs/api.md) can launch or fork an agent, queue a prompt, wait for its
turn, and read its reply. Use the same operations from a script without
scraping the terminal.

```bash
muxsy agent list
muxsy agent send review "Check the implementation for regressions."
muxsy agent wait SEND_ID          # Use the ID printed by send.
muxsy agent read --last-reply review
```

This example assumes a session named `review` with one tracked agent.
If the turn needs input or approval, let a person answer before continuing.
See [agent setup](docs/user-guide.md#agent-state) for Pi, Claude Code, Codex,
Devin, Google Antigravity CLI (`agy`) and OpenCode 2.x.

### Layout snapshots and restore

On a backend where Muxsy manages snapshots, it records sessions, categories,
window splits, and working directories. Removing a session through Muxsy
updates the saved layout immediately so the session stays closed after a
reboot. Preview what can come back before restoring it:

```bash
muxsy restore --dry-run
muxsy restore --layout-only  # rebuild splits and directories with shells only
muxsy restore
```

Configured agent conversations can resume. Arbitrary running processes
cannot. See [layout restore](docs/architecture/restore.md) for backend
support and what gets restarted.

### Automations

Queue a prompt or run a short Lua program on a schedule or an agent event.
This `init.lua` example asks the agent in `review` to check the changes
after the agent in `implementation` finishes successfully. Both sessions
are on the host that runs the rule.

```lua
automations = {
  ["review-implementation"] = {
    host = muxsy_host,
    event = { on = "agent.settled", session = "implementation", outcome = "ok" },
    target = { session = "review" },
    prompt = "Review the implementation changes.",
  },
}
```

![Terminal Automations page showing the selected event-triggered review rule and a scheduled status check.](docs/images/picker-automations.webp)

Use ← and → in the picker or browser to inspect recent runs. When muxsy
can match the automation's prompts to completed agent turns, it shows
agent time separately from program duration. Pi also reports input and
output tokens. See [Automations](docs/user-guide.md#automations).

An agent with permission to create automation rules can use
`automation_add` over MCP. This example adds a separate recurring status
check; it does not modify the Lua rule:

```json
{
  "automation": {
    "name": "status-check",
    "schedule": { "every": "30m" },
    "target": { "session": "test-suite" },
    "prompt": "Report what remains."
  }
}
```

### MCP for coding agents

Run the optional adapter with `muxsy agent mcp` as a stdio MCP server. It
gives an agent access to Muxsy without requiring it to write a client:

| Action | Tools |
| --- | --- |
| Find sessions and agents | `session_list`, `agent_list`, `agent_kinds`, `agent_models`, `agent_skills` |
| Check the setup | `doctor`, `mesh_status`, `host_pairings`, `agent_queue`, `agent_log` |
| Edit settings with your normal file editor | `config_show`, `config_types`, `config_validate`, `config_reload` |
| Find repos and prepare checkouts | `repo_list`, `repo_status`, `worktree_create`, `worktree_adopt`, `worktree_prune` |
| Start work and collect a result | `agent_spawn`, `agent_fork`, `agent_send`, `agent_send_status`, `agent_wait`, `agent_read` |
| Organize sessions and checkouts | `session_set`, `session_kill`, `worktree_list`, `worktree_merge`, `worktree_remove` |
| Find and resume conversations | `agent_stopped`, `agent_resume` |
| Learn to extend Muxsy | `docs_list`, `docs_read` |
| Change the page with a web plugin | `plugin_new`, `plugin_list` |
| Show interactive content | `widget_templates`, `widget_open`, `widget_read`, `widget_state`, `widget_frames`, `widget_run` |
| Schedule and inspect follow-ups | `automation_list`, `automation_add`, `automation_pause`, `automation_resume`, `automation_run`, `automation_runs`, `automation_remove` |

A coordinator can find a worker, send it a check, wait, and read its last
reply. The host can make MCP read-only or turn it off. Tools cannot answer
approval dialogs, grant trust, restore sessions or discard a saved layout
on a person's behalf. See [agent workflows and exceptions](docs/user-guide.md#agents-over-mcp).

#### Local feedback (opt-in)

Enable developer feedback in `init.lua` with one setting:

```lua
dev_feedback = true
```

The daemon reloads the setting without a restart. Agents can then call
`send_feedback` and include an optional `telemetry.intent` on any muxsy
MCP tool call. To submit your own feedback, run:

```sh
muxsy feedback -
```

Type your report and press Ctrl-D on a new line. You can also pass text as
an argument, but that can expose it in shell history and process listings.

CLI and MCP reports go to the same [private Markdown inbox](docs/user-guide.md#developer-feedback)
as web reports. Tool intents go in its `intent/` subdirectory. Nothing goes
to an external service. CLI and MCP reports and intents are limited to 500
bytes each. Leave out credentials, personal data, and raw tool arguments or results.

### Sessions across hosts over SSH

Daemons connect directly to their configured peers over SSH. Each peer
shares its own session and agent state and handles requests for the work
it owns. There is no central server.

```mermaid
flowchart LR
  Picker["Picker on laptop"] -->|Local API| Laptop["Laptop daemon"]
  Laptop <-->|SSH tunnel| Build["Build host daemon"]
  Laptop <-->|SSH tunnel| Lab["Lab host daemon"]
  Build <-->|SSH tunnel| Lab
```

For example, the laptop receives sessions from the build host through its
direct link, and a request for a build session is forwarded to that host.
Each link needs its own configured peer and permission to connect. A daemon
does not relay one peer's state to another. See the
[host setup guide](docs/user-guide.md#every-hosts-sessions).

Use `muxsy mesh status` to check SSH login across configured aliases.
`muxsy mesh exchange-ssh HOST` installs approved login keys in both directions
without needing a running daemon. For a new SSH name, it can also
[verify and save the server's host key](docs/user-guide.md#set-up-ssh-login-between-peers).

![Picker listing local implementation and review sessions alongside three buildbox sessions.](docs/images/picker-federated.webp)

*Local and buildbox sessions in one picker. The selected build-logs row previews a pane on the build host.*

### Optional responsive web UI

Use the same web UI on the daemon's machine or a paired device. The desktop
view keeps the list and details side by side; the phone view gives the
selected item the full screen.

- See what's waiting in the inbox, read agent replies, and answer questions.
  Use **Inbox actions** (**⋯**) beside search to mark all matching results seen
  or settle them across hosts.
- Browse sessions and use a live terminal for a pane on any linked host.
- Browse and search the live worktree in **Files**. Include lines from
  unchanged files in the same agent draft as diff and reply annotations.
- Review and annotate uncommitted changes, what a pull request has, or that with
  local work. Inspect, pause, or run automations.

Enable the bundled UI in `init.lua`, then restart the daemon:

```lua
capabilities = { web = true }
web = { default_web_ui = true }
```

```bash
muxsy web                  # Print the pairing link and QR code.
muxsy host pairings        # List active pairings.
```

For another device, configure a [reachable, trusted listener](docs/user-guide.md#the-web-page)
before pairing. Use loopback for local-only access. Muxsy automatically
encrypts pairing and session traffic against passive sniffing. The HTTP
page does not authenticate the host; [use a trusted network](SECURITY.md).
For the 4.0 upgrade, update all daemons and custom clients together and
reload browser tabs. Existing typed pairings still work.

Developers can opt in to [Give feedback](docs/user-guide.md#developer-feedback)
with `dev_feedback = true` in `init.lua`. Reports stay on the serving host.

![Desktop Inbox showing the waiting review agent next to the search agent's last reply.](docs/images/web-inbox-desktop.webp)

*Desktop: keep the queue in view while reading a completed reply.*

<img alt="Phone Inbox with Needs you and Unread groups and navigation at the bottom." src="docs/images/web-inbox-phone.webp" width="420">

*Phone: spot the agent waiting on you, then tap its row to open the detail.*

### Optional terminal picker

Run the bundled picker inside your multiplexer:

```bash
muxsy tui              # session picker
muxsy tui inbox        # or: automations, create
```

- Search by session name, host, quick-jump tag, project, branch, label or PR.
  Preview a pane before pressing Enter to switch.
- Press Esc for command mode, then `I` for the inbox or `a` for automations.
- Press `c` in command mode to create a session in a directory or worktree,
  with an optional agent and first prompt.
- Press `C` in command mode or the inbox to review a local pane. A
  [comparison-aware viewer](docs/configuration.md#configure-clients-with-ui_config)
  can open Uncommitted, Published or Everything.
- In the inbox, press `E` to mark matching unread and failed results seen
  or `D` to settle them along with matching idle agents.
- If a managed tmux agent exits with an error, its pane stays open. In
  Sessions, press `u` or use the web controls to retry, open a shell or
  dismiss the pane. Retry sends nothing unless you explicitly choose to
  send a [confirmed unsent prompt](docs/user-guide.md#recover-a-failed-agent).
- A stopped agent keeps its ID (`g3`): [resume it](docs/user-guide.md#resume-a-stopped-agent)
  on its conversation with `muxsy agent resume`, `u` in the picker or
  Resume in the web Inbox.
- `muxsy agent list`, the picker preview, the web agent header and MCP
  `agent_list` show the last reported model and reasoning effort when
  known, observed turn times and native resource samples. [Refresh the
  adapters](docs/user-guide.md#agent-state) after upgrading.
- Every agent records who started it, and can carry `--label KEY=VALUE`
  tags its own spawns inherit, so `muxsy agent list --label job=x` or
  `--initiator g4` finds a job's agents. `muxsy agent send --wake g3` resumes
  a stopped agent with a message. See
  [Spawning agents](docs/user-guide.md#spawning-agents).
- Reply or answer an agent from the picker. Press `?` for key help.
- The picker and its Markdown preview use Kanagawa Dragon by default. Choose
  another [picker theme](docs/configuration.md#configure-clients-with-ui_config) in Lua.

![Terminal picker Inbox with a waiting checkout agent and its pane preview.](docs/images/picker-inbox.webp)

*The terminal inbox shows what is waiting and lets you inspect the pane before answering.*

![Terminal New session form selecting a repository, a new worktree, a branch name, and an agent prompt.](docs/images/picker-create.webp)

*Create flow: start a review agent in its own worktree and give it a first prompt.*

### Git worktree management

Coding agents can manage Git worktrees through [MCP](#mcp-for-coding-agents).
A coordinator can use `agent_spawn` to give a worker its own worktree and
session, then check its status with `worktree_list`. When host policy allows
it, `worktree_merge` and `worktree_remove` handle integration and cleanup.
Muxsy runs only trusted repo setup, and each worker can edit its checkout
without touching the coordinator's working files.

You can create the same isolated checkout yourself from a repository:

```bash
muxsy worktree create review-checkout
muxsy worktree list
```

### Lua configuration and lifecycle hooks

Use [Lua configuration](docs/configuration.md) for host policy, client
preferences, and repo rules. `muxsy config path` prints the file to edit.
Check it with `muxsy config validate`. Muxsy picks up saves automatically;
`muxsy config reload` checks immediately and `muxsy config show` reports
the last good settings. Removing a category preserves the stored name and
puts its sessions in an Uncategorized tab until reassigned or restored.

A lifecycle hook can keep temporary sessions
out of the picker without closing them:

```lua
on("session.listing", function(ev)
  return not ev.session.name:match("^scratch%-")
end)
```

Use `muxsy session list --all` to include hidden sessions.

### Bring your own UI

Build a standalone terminal client or a custom web UI against the
[public API](docs/api.md). Copy the
[`muxsy-build-tui`](skills/muxsy-build-tui/SKILL.md) or
[`muxsy-build-web-ui`](skills/muxsy-build-web-ui/SKILL.md) skill into your
coding agent's project skills directory. The
[client quickstart](docs/client-quickstart.md) links both runnable examples.

Package a web UI as a static directory with an `index.html` and its
JavaScript and CSS assets. Build asset and router paths for the app's
mount, such as `/ui/ops/`. The shared browser module handles pairing and
reconnects. Copy the built directory to the daemon host; Muxsy serves it
without a separate web server. For example:

```lua
capabilities = { web = true }
web = { apps = { ops = "~/muxsy-ui/ops/dist" } }
```

Restart the daemon and run `muxsy web ops` to pair at `/ui/ops/`. The
bundled web UI is not required. Mount only builds you trust: apps on the
same browser origin can access the same pairing storage.

### Native web plugins

Only configure a source directory you trust. **Anyone who can write there
can run code in paired browsers and commands as the daemon user.** The serving daemon watches it and
automatically publishes successful edits. A failed compile leaves the last
build available. See [plugin setup and authoring](docs/web-plugins.md).
An agent can write one for you: it starts a plugin with `plugin_new`, edits
its files, and reads each build and what it hit in your browser with
`plugin_list`. Run `muxsy plugins` to inspect builds, `muxsy plugins rollback example.demo`
to revert, or `muxsy plugins disable example.demo` to withdraw one without
editing source. Open `/?safe=1#/settings` to skip web contributions in that
browser; this does not stop backend work.

Use **Settings → Web plugins → Preview with sample data** to test with
fixture Sessions in a paired tab. An agent can check recent layout sizes
and control counts with `plugin_list`, not read or control the tab. Preview
is not staging: edits still publish. Settings also shows declared settings
and an example for your own `init.lua`.

Plugins can draw tool cards, render code fences, add actions to answers,
replace row and header contents, offer @ completions and text attachments, add pages and Home tiles, and register
commands with shortcuts (Command/Control-K). A Lua backend can store data,
call services, offer MCP tools and respond to events or schedules.
Run `muxsy docs plugins` for examples, `muxsy plugins types` for the SDK's
TypeScript declarations, or `muxsy plugins call example.demo status` to try
the scaffold's operation.

### Session widgets

Run `muxsy widget < vote.json` from a tracked agent, or supply the exact
`run` as a local person. The widget appears beside the agent's chat, or as a
link where there is no room, until you hide it. **Widgets** shows it full size. For
example, an agent can pass this JSON directly to `widget_open`:

```json
{
  "title": "Release vote",
  "data": { "question": "Ship today?" },
  "html": "<p></p><button onclick=\"muxsy.state.change((draft) => { draft.vote = 'yes' })\">Yes</button><button onclick=\"muxsy.send('Ship it')\">Ship it</button><script>const draw = () => document.querySelector('p').textContent = muxsy.data.value?.question + ' ' + (muxsy.state.value?.vote ?? ''); muxsy.data.watch(draw); muxsy.state.watch(draw)</script>"
}
```

Return the printed `id` with a new title, HTML or data to revise it; what you
leave out stays. Add `revision` to refuse if it changed since, or `edits`
(`[{"old": …, "new": …}]`) to replace parts of the HTML. The document runs in a
script-only sandbox. It may load and call anything over `https:`, such as a
charting library from a CDN, but never the daemon, a plain `http:` server or
the page around it ([ADR 0052](docs/adr/0052-a-widget-may-use-the-network.md)).
Whatever a widget holds can therefore leave your network, so keep credentials
out of its data and state. Muxsy adds no styles to it: a widget is a page of
its own, shown as written. One that declares `color-scheme: light dark`
follows the page around it, which is dark.

Agents learn to write one from the [widget guide](internal/agentdocs/widgets.md),
which the daemon serves to them as `docs_read` and to you as
`muxsy docs widgets`. It covers the `muxsy` object, how to style a widget, the
limits and working examples.

`muxsy widget --read` lists a Session's widgets, and `--read --id ID` shows
one with the errors it hit and the earlier versions kept of its HTML, the
last twenty; `--revision N` prints the HTML one of them had. An agent tests
its own work with `widget_frames`, which lists the browser frames that have a
widget open, and `widget_run`, which runs its code in one of them and answers
what the code returned.

On a wide screen the newest widget sits beside the chat. Elsewhere, and for
older widgets, each appears at the tool call that opened it, or below the
turn if the record lacks that call. `muxsy.download(blob, name)` offers you a file a
widget built: the page asks first, with its name and size.

**Pin to Home**, in a widget's actions, keeps a copy on the **Home** page
after its Session closes, in the daemon's database. It keeps its state, and
a message can wake the agent identity that made it. That agent can revise
the copy and its state. **Unpin** removes it. Home holds up to 24 widgets
and 12 MiB in total.

`muxsy.send(text)` queues a message for the agent shown with the widget, as if
you had typed it. A value that is not text, such as a form's answers, is sent
as JSON. It works only right after a click or key press, once for each.
The agent is told which widget it came from, so it can answer there.

`muxsy.state.change((draft) => …)` changes a copy of the state and sends what
changed, so two browsers that tick different items both keep their tick.
`muxsy.state.watch` and `muxsy.data.watch` follow the state and the agent's
data. An agent changes the state with `widget_state`. State is a JSON object
of up to 1 MiB shared by browsers. Active widgets live in private
temporary storage on the owning host. They survive a muxsy daemon restart
but expire when the Session closes, the multiplexer restarts or the host
reboots.

The **Widgets** picker switches between widgets in this Session only.
**Widget actions** → **Remove from session** discards that copy and its state.
Hiding a widget from chat just dismisses it until the next revision.

**Add to library** makes a widget reusable on this host. It writes a named
folder with `widget.json` (title) and `index.html` (self-contained source).
Keep private values in `data`, not in the HTML. Input, state and recipient
stay in this Session.
By default the library is `widgets/` under the daemon state directory.
To track definitions in Git, set `web.widget_source` to a separate directory
from [trusted plugins](docs/web-plugins.md) and restart the daemon.

```lua
web = {
  default_web_ui = true,
  widget_source = "~/my-config/widgets",
  plugin_source = "~/my-config/plugins",
}
```

**Add from library** opens the **Widget library** without changing the Session.
Choose **Add to session** to start a fresh copy, or **Open** to return to a
copy already here. If the files changed before you added the widget, the
library refreshes and asks you to choose again. An agent opening the same library widget fills the empty
copy. **Remove from library** deletes the two files and removes the folder
if empty. Other files and widgets already in Sessions stay intact. Use Git
for history and recovery. Library and removal actions are local to the host.
To supply data, agents can use `muxsy widget --templates` or `widget_templates`
to find the folder ID, then pass `{"template":"ID","data":{}}`, with a `title`
of their own if they like. Muxsy ships no widgets of its own: an agent
writes each new one, and the library holds the ones you chose to keep. A
Session can hold eight widgets.

### Walkthroughs

An agent can walk you through its changes. In a session, open **More**, then
**Guide**, and choose **Ask for walkthrough**. Say what to cover, or leave it
empty for the current changes. **Guide** reads the walkthrough step by step with
the code each note is about; **Annotated diff** shows the same notes on the diff,
with every control **Changes** has, such as **Continuous review**.
Your place and the steps you mark reviewed carry between them. If the code moves,
a note follows it. If the noted lines change, the note says so.

An agent needs nothing installed: the request tells it how to write a walkthrough
and publish it as a [widget](#session-widgets). The optional
[`muxsy-walkthrough`](skills/muxsy-walkthrough/SKILL.md) skill also covers asking
for one in chat, and how to write a good one. A walkthrough lasts as long as its
session and counts toward the session's eight widgets.

### Message queue

Messages to an agent wait in one queue, whether typed, sent from a widget or
plugin, or sent by another agent or an automation. It shows above the message
box while anything waits. **Edit** takes your own message back into the box; **×**
removes any message not yet being typed. `muxsy agent queue AGENT` and
`muxsy agent unsend SEND` do the same in a terminal.

## Get started

Run `muxsy --help` to browse commands, then `muxsy agent --help` or
`muxsy agent spawn --help` to see options and examples. Help works offline.

1. **Install Muxsy.** Use Nix, or download the source and build it. The
   project does not publish standalone release binaries.

   ```sh
   nix profile install github:napisani/muxsy
   ```

   If you manage your system with a NixOS or nix-darwin flake, add this
   input to your `flake.nix` instead:

   ```nix
   inputs.muxsy.url = "github:napisani/muxsy";
   ```

   Add this inline module to your host's `modules` list inside `outputs`.
   The example assumes you capture the flake inputs as `inputs`, as in
   `outputs = inputs@{ self, ... }: ...`.

   ```nix
   ({ pkgs, ... }: {
     environment.systemPackages = [
       inputs.muxsy.packages.${pkgs.stdenv.hostPlatform.system}.default
     ];
   })
   ```

   Rebuild and switch as usual. This installs the binary without registering
   a daemon service.

   To build from source, use Go 1.26 and Bun 1.5 or later. Make sure Go's
   binary install directory is on your `PATH`.

   ```sh
   git clone https://github.com/napisani/muxsy.git
   cd muxsy
   make install
   ```

   After changing Go dependencies, run `make update-vendor-hash` with Go and
   Nix on your path to refresh `vendorHash` in `flake.nix`.

2. **Use your multiplexer.** Check the [backend setup guide](docs/configuration.md#multiplexer)
   to select a supported backend. To customize Muxsy, create
   `~/.config/muxsy/init.lua` or add to your existing file. Use
   `$XDG_CONFIG_HOME/muxsy/init.lua` if `XDG_CONFIG_HOME` is set, or the
   file named by `MUXSY_CONFIG` if you already use an override.

   ```lua
   categories = { "Active", "Review", "Parked" }
   ```

   The file is optional. This example leaves web access and incoming peer
   connections off. If a daemon is already running, restart it after
   changing the multiplexer.

3. **Check your sessions.** With your multiplexer running:

   ```sh
   muxsy session list
   muxsy doctor
   ```

   The first command starts the daemon if needed. To track a coding agent,
   [install its adapter](docs/user-guide.md#agent-state) and run it in a
   pane. Use `muxsy agent list` to check its state. Run `muxsy tui` in
   your multiplexer to try the terminal picker.

## Go further

- [Configuration and lifecycle hooks](docs/configuration.md): per-host
  policy, client settings, hooks, repo settings, and automation examples.
- [User guide](docs/user-guide.md): agent commands, linked hosts, session
  recovery, worktrees, and the optional clients.
- [Client quickstart](docs/client-quickstart.md) and [builder skills](skills/):
  build your own browser UI or terminal picker.
- [Architecture](docs/architecture/overview.md) and [API reference](docs/api.md):
  how the daemon and clients work.
- [Security](SECURITY.md): pairing grants and how to report a vulnerability.

## License

Muxsy is released under the [MIT License](LICENSE). The web UI bundles
[Inter](web/public/font-licenses/inter.txt) and
[JetBrains Mono](web/public/font-licenses/jetbrains-mono.txt) under the SIL Open Font License 1.1.
