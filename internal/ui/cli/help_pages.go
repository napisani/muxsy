package cli

import (
	"strings"

	"github.com/napisani/muxsy/api"
)

type helpPage struct {
	syntax, description, arguments, example string
}

const (
	agentArg   = "AGENT  Agent ID (for example a1), qualified with HOST/ on a peer."
	kindArg    = "KIND  Muxsy agent kind, such as pi, antigravity or opencode."
	promptArg  = "PROMPT  Optional first message; - reads standard input."
	sessionArg = "SESSION  Session name or short ID; prefix it with HOST/ for a peer."
	ruleArg    = "NAME  Automation name; prefix it with HOST/ for a peer."
	dirArg     = "DIR  Directory in the repo. Defaults to the current directory locally; specify it for a peer."
	treeArg    = "WORKTREE  Managed worktree name or path."
)

var helpPages = map[string]helpPage{
	"":                        {"COMMAND [ARGS...]", "Muxsy connects sessions, coding agents and worktrees across your linked hosts. Use COMMAND --help to explore a command without running it.", "COMMAND  One of the commands below.", "muxsy agent --help"},
	"agent":                   {"COMMAND", "Inspect, start and communicate with coding agents.", "COMMAND  An agent operation listed below.", "muxsy agent spawn --help"},
	"automation":              {"COMMAND", "Inspect and manage scheduled and event-triggered work on its owning host.", "COMMAND  An automation operation listed below.", "muxsy automation list --json"},
	"config":                  {"COMMAND", "Inspect Muxsy's configuration interface.", "COMMAND  A configuration operation listed below.", "muxsy config types"},
	"daemon":                  {"[COMMAND]", "Run the local daemon in the foreground, or manage its lifecycle. Most clients start it on demand.", "COMMAND  Optional lifecycle operation listed below.", "muxsy daemon ensure --json"},
	"host":                    {"COMMAND", "Pair hosts and inspect or revoke credentials.", "COMMAND  A pairing operation listed below.", "muxsy host pairings"},
	"internal":                {"COMMAND", "Integration helpers used by Muxsy, multiplexer bindings and agent hooks. These are not interactive workflows.", "COMMAND  A helper listed below.", "muxsy internal notify --help"},
	"mesh":                    {"COMMAND", "Check and set up SSH access to the peers in init.lua without a running daemon.", "COMMAND  An SSH setup operation listed below.", "muxsy mesh status"},
	"repo":                    {"COMMAND", "Find repositories and inspect or trust their local configuration.", "COMMAND  A repository operation listed below.", "muxsy repo status ."},
	"session":                 {"COMMAND", "List sessions and change their settings or lifecycle.", "COMMAND  A session operation listed below.", "muxsy session list --all"},
	"worktree":                {"COMMAND", "Create, inspect and manage Git worktrees and their sessions.", "COMMAND  A worktree operation listed below.", "muxsy worktree list"},
	"tui":                     {"[inbox|automations|create]", "Open the terminal client in your multiplexer. Without a view it opens the session picker.", "inbox       Open agents needing attention.\nautomations Browse rules and runs.\ncreate      Open the new-session form without creating anything.", "muxsy tui inbox"},
	"doctor":                  {"[--json]", "Check this host's daemon, agents and configuration and report on paired hosts. A failed check gives a nonzero exit status.", "", "muxsy doctor --json"},
	"docs":                    {"[ID]", "List the guides this Muxsy ships for agents that extend it, or print one as Markdown. Agents read the same guides with docs_list and docs_read.", "ID  A guide from the list, such as widgets. Use --section HEADING before ID for one section.", "muxsy docs widgets"},
	"plugins":                 {"[types | ACTION ID [EXPECTED] | new ID TITLE | call ID OPERATION [JSON]]", "List web plugin builds as JSON, with the errors each hit in a browser, manage a trusted plugin, or start one. types prints the SDK declarations to stdout. Rollback swaps the last two builds without changing source. new writes a plugin's starting files into the plugin directory. Rollback, disable and enable need a local person.", "ACTION  rollback, disable or enable.\nID  Namespaced plugin ID, such as acme.deploys.\nEXPECTED  Active artifact digest. Defaults to the current selection.\nTITLE  With new: what the plugin's view is called.\nOPERATION  With call: run this local backend operation and print its JSON result. It may have side effects.\nJSON  Operation input (default {}).", "muxsy plugins new acme.deploys Deploys\n  muxsy plugins call acme.deploys status\n  muxsy plugins types > muxsy-sdk.d.ts"},
	"widget":                  {"[--templates | --read [--id ID [--revision N]] [--run RUN]]", "Open a sandboxed Session widget from JSON on stdin. Supply title and html or a template ID, and optional data. Include id to update a widget, keeping what you leave out; add revision to refuse if it changed, or edits to replace parts of its HTML. Prints the instance ID and revision. --read lists the Session's widgets instead, or with --id prints one with its source, data, state, errors and kept versions; --revision prints the source an earlier one had. Outside an agent, name a live run: as run in the JSON, or with --run to read.", "", `muxsy widget < vote.json`},
	"feedback":                {"TEXT|-", "Record your feedback in the local feedback inbox if feedback collection is enabled. Do not include secrets.", "TEXT  Up to 500 bytes. Use - for stdin to keep text out of shell history and process listings.", "muxsy feedback -"},
	"restore":                 {"[--layout-only] [--dry-run] [--host HOST] [--json]\n       muxsy restore --discard [--host HOST]", "Rebuild missing sessions from the pinned layout. Only a person can preview, restore or discard it. Normal restore starts allowlisted programs and eligible saved conversations; live sessions are skipped. Discard forgets the pin instead of restoring it.", "", "muxsy restore --layout-only --dry-run"},
	"web":                     {"[--json] [UI]", "Print short-lived browser pairing links. Treat each link as a credential; web access and the requested build must be enabled on this host.", "UI  Hosted build name. Defaults to the root build or the only build; otherwise choose a name.", "muxsy web"},
	"daemon ensure":           {"[--json]", "Start the local daemon if needed and print its connection details.", "", "muxsy daemon ensure --json"},
	"daemon stop":             {"", "Ask the local daemon to drain and exit. A later client can start it again.", "", "muxsy daemon stop"},
	"daemon reset-state":      {"", "Move the state database aside so the next daemon starts empty. Refuses while a daemon is running.", "", "muxsy daemon reset-state"},
	"config path":             {"", "Print the local daemon's init.lua source path, resolving symlinks.", "", "muxsy config path"},
	"config show":             {"", "Print the last loaded settings summary, defaults and reload problems as JSON.", "", "muxsy config show"},
	"config validate":         {"", "Check init.lua on disk without applying it. Invalid Lua or settings exit 1.", "", "muxsy config validate"},
	"config reload":           {"", "Apply init.lua now. An invalid edit exits 1 and leaves the last good configuration in use. Startup settings still require a restart.", "", "muxsy config reload"},
	"config types":            {"", "Write LuaLS type definitions for init.lua and repository .muxsy.lua files to stdout.", "", "muxsy config types > muxsy-types.lua"},
	"session list":            {"[--all] [--filter KEY=VALUE]...", "List visible sessions across hosts in recency order. --filter keeps those matching a facet: host, repo, category, state, kind or a label. Values of one facet are alternatives; different facets must all match.", "", "muxsy session list --filter host=supermicro --filter area=ui"},
	"session kill":            {"[HOST/]SESSION", "Remove a session and the processes running in it, subject to the owner's removal policy.", sessionArg, "muxsy session kill scratch"},
	"session set":             {"SESSION SETTING VALUE", "Change one setting on a session.", sessionArg + "\nSETTING  category, alert, remove-blocked or label.\nVALUE    Use a configured name for category; the fallback tab is not a destination. An empty string clears the setting. A label is key=value, or key= to remove it.", "muxsy session set scratch category PR"},
	"agent list":              {"[options]", "List tracked agents, state, initiator, labels and last reported model and effort. --label and --initiator keep only the agents they name.", "", "muxsy agent list --label job=explore-7 --json"},
	"agent models":            {"[options] KIND", "List models and effort levels available for this agent program on the selected host.", kindArg, "muxsy agent models pi"},
	"agent spawn":             {"[options] KIND [PROMPT|-]", "Start an agent and optionally queue its first message. Choose a new session (--name) or a window in an existing session (--in), not both. For a worktree choose at most one start: --base, --existing, --remote or --pr.", kindArg + "\n" + promptArg, "muxsy agent spawn --name review pi 'Review the current diff'"},
	"agent fork":              {"[options] AGENT [PROMPT|-]", "Start another agent on a copy of the source conversation, in a new worktree by default. The source is not replaced.", agentArg + "\n" + promptArg, "muxsy agent fork --here a1 'Explore an alternative'"},
	"agent stopped":           {"[options]", "List agents with no run that reported in the last 7 days, newest first, at most 50, with who started each and its labels. --label and --initiator keep only the agents they name. Resume one by its ID.", "", "muxsy agent stopped --host supermicro --label job=explore-7"},
	"agent resume":            {"[options] AGENT", "Start a stopped agent again on its conversation: in a new window of its last session, or in a new session of that name when the session is gone. Refuses an agent that already runs.", "AGENT  Durable agent ID (for example g3) from agent stopped or agent list, qualified with HOST/ on a peer.", "muxsy agent resume g3"},
	"agent send":              {"[--wake] [--json] AGENT TEXT|-", "Queue a message for delivery between turns. Use its send ID with agent wait. AGENT may be a durable agent ID such as g3: its running agent gets the message, and a stopped one is refused unless --wake resumes it with the message as its first prompt.", agentArg + "\nTEXT   Message to send; - reads standard input.", "muxsy agent send --wake g3 'Pick up where you left off'"},
	"agent queue":             {"[--json] AGENT", "List the messages an agent has yet to take, oldest first: who sent each, and why it waits.", agentArg, "muxsy agent queue a1"},
	"agent unsend":            {"SEND", "Take a message off its agent's queue. An indeterminate one is dismissed instead: it is not typed again, and messages held behind it are delivered. Refused while Muxsy is typing it, once submitted, and to agents.", "SEND   Send ID from agent send or agent queue.", "muxsy agent unsend m4"},
	"agent wait":              {"[options] SEND\n       muxsy agent wait [options] --turn TURN AGENT", "Wait for a send or provider turn. Exit 0: reached; 3: timed out; 4: needs input; 5: agent exited. Use --timeout 0 for a status check.", "SEND   Send ID from agent send or spawn.\n" + agentArg, "muxsy agent wait --timeout 30s m1"},
	"agent read":              {"[options] AGENT", "Print the agent's screen, or its most recent reply. Screen reads print a screen hash on stderr for guarded input.", agentArg, "muxsy agent read --last-reply a1"},
	"agent input":             {"--screen HASH [--json] AGENT KEY...\n       muxsy agent input --screen HASH [--json] --text TEXT AGENT", "Answer a waiting agent only if its screen still matches the hash from agent read. Supply either keys or text.", agentArg + "\nKEY  Single character or one of: " + strings.Join(api.InputKeys, " ") + ".", "muxsy agent input --screen \"$screen_hash\" a1 Escape"},
	"agent mark":              {"[options] AGENT ACTION", "Change a person's Inbox mark on an agent without sending it a message.", agentArg + "\nACTION  seen, snooze, unsnooze, settle, unsettle, pin or unpin.", "muxsy agent mark --until 1h a1 snooze"},
	"agent log":               {"[options]", "Read the audit log of actions taken through Muxsy.", "", "muxsy agent log --agent a1 --limit 10"},
	"agent adapter":           {"KIND", "Print the provider adapter to stdout for installation. Does not install it.", kindArg, "muxsy agent adapter pi"},
	"agent mcp":               {"", "Serve Muxsy tools to an MCP client over stdin/stdout until the client disconnects. The owning daemon controls which operations are allowed.", "", "muxsy agent mcp"},
	"host pair":               {"[--json] NAME", "Mint a short-lived peer pairing code. Give the code only to the intended peer.", "NAME  Label for this peer credential.", "muxsy host pair buildbox"},
	"host pairings":           {"[--json]", "List issued pairings, including their IDs, labels and kinds.", "", "muxsy host pairings --json"},
	"host revoke":             {"[--json] ID|NAME", "Revoke a pairing and disconnect clients using it.", "ID|NAME  Pairing ID or label from host pairings.", "muxsy host revoke buildbox"},
	"mesh status":             {"[--json] [HOST]", "Check public-key SSH login from here to each configured destination. Never prompts or changes SSH files. Exit 1 if a selected host has no working destination.", "HOST  Optional logical host name from init.lua.", "muxsy mesh status buildbox"},
	"mesh exchange-ssh":       {"[options] HOST\n       muxsy mesh exchange-ssh --all [options]", "Authorize one public key in each direction, with separate confirmations. For one new destination, optionally verify and save its host key to local known_hosts first. Never replaces host keys or verifies reverse login.", "HOST  Logical host name from init.lua. Omit only with --all.\n--destination cannot be combined with --all.", "muxsy mesh exchange-ssh --destination nick@buildbox.local --trust-from 192.0.2.10 buildbox"},
	"repo list":               {"[options]", "List the repositories offered by a host's configuration.", "", "muxsy repo list --json"},
	"repo status":             {"[options] [DIR]", "Show the repository's .muxsy.lua, its trust status and what it configures.", dirArg, "muxsy repo status ."},
	"repo trust":              {"[options] [DIR]", "Review and approve the current contents of a repository's .muxsy.lua. Trust permits Muxsy to run code from that file.", dirArg, "muxsy repo trust ."},
	"worktree create":         {"[options] [NAME]", "Create a worktree and its session. Use at most one of --base, --existing, --remote and --review. Prompt, model and effort require --agent.", "NAME  Worktree line; required unless --review supplies the source.", "muxsy worktree create --base main topic"},
	"worktree list":           {"[options] [REPO]", "List managed worktrees, paths, lines and lifecycle state.", "REPO  Optional repository filter.", "muxsy worktree list --json"},
	"worktree merge":          {"[options] [WORKTREE]", "Merge a managed line into its target. Choose at most one of --merge, --rebase or --squash; squash requires --message. Normally removes the merged worktree.", treeArg + " Defaults to the current worktree locally.", "muxsy worktree merge --keep topic"},
	"worktree remove":         {"[options] WORKTREE", "Remove a managed worktree. --keep-line and --delete-line are mutually exclusive. --force can discard uncommitted changes.", treeArg, "muxsy worktree remove --keep-line topic"},
	"worktree adopt":          {"[options] [DIR]", "Register an existing Git worktree with Muxsy.", dirArg, "muxsy worktree adopt ."},
	"worktree prune":          {"--gone [options] [DIR]", "Remove eligible managed worktrees whose tracked upstream line is gone. The --gone selector is required.", dirArg, "muxsy worktree prune --gone ."},
	"worktree setup":          {"[--files] WORKTREE", "Run a worktree's configured setup commands in this terminal and report completion to the daemon.", treeArg, "muxsy worktree setup --files topic"},
	"automation list":         {"[--json]", "List automation definitions and status across hosts.", "", "muxsy automation list --json"},
	"automation add":          {strings.TrimPrefix(automationAddUsage, "usage: muxsy automation add "), "Register an automation on its owning host. Choose one trigger and either a Lua program or a prompt target. A program runs with the authority granted by that host.", "PROMPT  Message for --session or --new; - reads standard input.", "muxsy automation add --name daily-review --daily 09:00 --session review 'Check the open PRs'"},
	"automation runs":         {"[options] [HOST/]NAME", "Show run history, recorded calls and measured agent time and tokens when available.", ruleArg, "muxsy automation runs --limit 5 daily-review"},
	"automation pause":        {"[--json] [HOST/]NAME", "Pause further runs without removing the rule.", ruleArg, "muxsy automation pause daily-review"},
	"automation resume":       {"[--json] [HOST/]NAME", "Re-enable a paused rule and reset its cap and failure count.", ruleArg, "muxsy automation resume daily-review"},
	"automation run":          {"[--json] [HOST/]NAME", "Request a run now instead of waiting for its schedule. Pause, caps and other admission checks still apply.", ruleArg, "muxsy automation run daily-review"},
	"automation remove":       {"[--json] [HOST/]NAME", "Remove a runtime rule and its runs. Remove configuration-defined rules in init.lua instead.", ruleArg, "muxsy automation remove daily-review"},
	"internal agent-context":  {"", "Print the calling pane and reporting context as JSON without contacting the daemon. Outside a supported pane, exit 1 with no output.", "", "muxsy internal agent-context"},
	"internal agent-event":    {"KIND", "Agent hook: read a provider event from stdin and report it if the daemon is running. Silent outside a supported pane.", "KIND  Agent kind whose adapter reports through this command.", "muxsy internal agent-event claude < hook-event.json"},
	"internal attach-client":  {"--id ID", "Register this process as an attach client and replace it with the multiplexer client chosen by the daemon.", "", "muxsy internal attach-client --id \"$client_id\""},
	"internal host-window":    {"PEER -- COMMAND [ARGS...] [--or FALLBACK...]", "Maintain the attachment in a host window, retrying on disconnect and using the optional fallback on early failure.", "PEER     Display name of the remote host.\nCOMMAND  Attach command and its arguments after the separator.\nFALLBACK  Alternative command after --or.", "muxsy internal host-window buildbox -- ssh -t buildbox tmux attach"},
	"internal worktree-setup": {"PATH -- [COMMAND ARGS...]", "Run pane setup, then replace the helper with COMMAND (a login shell if omitted), even if setup fails.", "PATH     Worktree path.\nCOMMAND  Program and arguments after the separator.", "muxsy internal worktree-setup /work/topic -- nvim"},
	"internal await-worktree": {"PATH -- [COMMAND ARGS...]", "Wait for worktree setup, then replace this process with COMMAND. After a failed setup it keeps waiting for one that succeeds, and offers a shell.", "PATH     Worktree path.\nCOMMAND  Program and arguments after the separator; defaults to a login shell.", "muxsy internal await-worktree /work/topic -- nvim"},
	"internal notify":         {"SOCKET", "Tell the daemon its multiplexer changed. Intended for hooks: exits silently even when the daemon is unavailable.", "SOCKET  Path to this daemon's Unix socket.", "muxsy internal notify \"$daemon_socket\""},
}
