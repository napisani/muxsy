# muxsy

A per-host daemon and session picker that helps a developer find, organize,
switch, and safely remove their interactive work, and follow their coding
agents, on every Host.

## Language

**Session**:
A tmux session on one Host, represented by its stable tmux session ID and a
display name. Sessions named `_muxsy_...` are the daemon's own and are never
listed.
_Avoid_: workspace, target

**Host**:
A machine running a muxsy daemon: `local`, or another machine named in
`init.lua`'s `hosts`, whose daemon this one links to over SSH. Every feature
asks a Session's Host's daemon to do its host-side work.
_Avoid_: machine, server, remote (as a noun)

**Multiplexer**:
The terminal multiplexer a Host runs, reached through the `mux` seam: a small
required floor (snapshot of the Topology, spawn, close, paste, submit, capture, view, preview,
process) plus optional groups declared in its Caps. tmux, Rex, Zellij and
WezTerm implement it; init.lua's `multiplexer` picks a Host's, tmux unless it
names another. One Backend speaks to one multiplexer server; muxsy watches
tmux's default server, the user's Rex server, the Zellij sessions in its
socket directory or the WezTerm that `wezterm cli` reaches, and another would
be a second Backend with its own instance id. Another Host's Sessions open only from a Host of the same
multiplexer.
_Avoid_: tmux, Rex, Zellij or WezTerm (outside their `internal/mux` packages), backend (as a domain noun)

**Terminal stream**:
One pane streamed live to the browser client, which types into it: the
Multiplexer's optional `Terminals` group, served over Noise for a
pairing's ticket. It is no client of the Multiplexer; it resizes the pane's
window only while the person types into it.
_Avoid_: attach (a Terminal stream is not a client), console

**Short ID**:
The id a host's daemon mints for a Session and keeps in its database. It
survives renames and daemon restarts, not a tmux server restart; with the Host
it is the Session's address, `host/short-id`, and a name works as an alias.
_Avoid_: handle, alias (for the id itself)

**Session Ref**:
The Host name and tmux session ID that together identify a Session; tmux IDs are
unique only within one Host.
_Avoid_: session key

**Host Window**:
A hidden local Session, one per other Host and local client, whose pane runs
`muxsy internal attach-client` on that Host: a tmux client of its server, which that
Host's daemon switches between its Sessions. Switching to another Host's
Session moves that client, then the local client to the Host Window.
_Avoid_: proxy, nested session

**Viewer**:
A Host Window as the Host it shows sees it: a registered tmux client, found by
the pid its attach registered. Before a Session a Viewer shows is removed, or
once it dies, the Viewer is parked on the Host's landing Session.
_Avoid_: remote client

**Session Snapshot**:
A daemon's interpretation of its own Host's sessions at one instant, including
visibility (decided by `session.listing` Hooks), recency order and configured
category membership. Each Session carries its Windows and their Panes.
_Avoid_: window list, raw snapshot

**Departure**:
A Session or Pane that was there and has left. One read of the Topology that
lacks it does not make one: the daemon reads again first, and only then forgets
its Short ID, its settings, its Agent and its Widgets.
_Avoid_: missing, stale (for something that has left)

**Session List**:
What the API serves: every Host's Sessions, how fresh each other Host's rows
are, the configured categories and every Agent, in no particular order.
Clients present it.
_Avoid_: snapshot (for the API's view)

**API**:
The contract between a daemon and its Clients: JSON-RPC methods, events and
their types, in the `api` package and [docs/api.md](docs/api.md), versioned
`major.minor`. The daemon's own types become the API's at one boundary, so
nothing else of the daemon reaches a Client.
_Avoid_: protocol (for the Go types)

**Client**:
A program that uses a daemon only through the API: the picker, the CLI
commands and the MCP server, each under `internal/ui`, and the web page in
`web/`, which a browser pairs to reach. A Client decides how
facts look: agent states as icons, Session order, quick-jump tags.
_Avoid_: frontend, UI (for one program)

**UI Settings**:
What a Client keeps in its daemon's database under its own name, which the
daemon stores without reading: the picker's Sort Order, the Category it last
showed and its quick-jump tags.
_Avoid_: preferences, picker settings (on the daemon side)

**Category**:
One configured, ordered grouping for a Session. An unset assignment belongs
to the first Category. An unknown assignment keeps its name and appears
under Uncategorized, a fallback view rather than an assignable Category.
_Avoid_: tag, folder

**Facet**:
A key a list is filtered and grouped by: host, repo, category, state, agent
kind, or any label. A row has none, one or several values of each
([ADR 0046](docs/adr/0046-facets-filter-and-group-every-list.md)).
_Avoid_: dimension, attribute, enumerable

**Label**:
A `key=value` tag on a Session, which a person or agent edits, or on an agent,
fixed when it starts. Each label key is a Facet.
_Avoid_: tag

**Session Metadata**:
The project identity, Line, Review and Work discovered for a Session. It is best-effort, may be temporarily stale when its
external sources are unavailable, and never gates core picker behavior. The
Enrichers produce it, apart from Work.
_Avoid_: project cache

**Enricher**:
Something that adds data to a Session that the raw tmux row lacks, looked up
lazily and named for what it adds. The built-ins are `project` (project name
and branch, from the checkout's Git state, read on the Session's Host) and
`review` (the Review, asked of its Forge by the daemon the Client called, so a
Host that cannot reach the Forge still shows Reviews). Each has, per Session, a state (unknown, absent, present, stale or
failed). Its answer writes only the data it owns, so Enrichers merge
independently and one failing leaves another's data alone. Enrichers of one
lookup share a `Once`, so the Git state is read once. The daemon runs them and
answers with the Session's Metadata, every answer applied. Derivations over
several rows, such as Stack slots, are not Enrichers.
_Avoid_: provider, plugin, hydrator

**Sort Order**:
The picker's ordering within each Category after filtering by Category, kept
in its UI Settings. It is one of recency, branch, or Review; recency puts
the most recently attached Session first.
_Avoid_: ranking, priority

**Removal**:
The tracked lifecycle that safely hands the invoking tmux client away, runs the
`session.removing` Hooks (which can cancel it), removes the Session, runs the
`session.removed` Hooks; Viewers showing it are parked first. With no configuration it
only kills the Session. A Session owner can block it with an explicit reason. PR
association and Category do not determine eligibility.
_Avoid_: kill, cleanup

**Lifecycle**:
The operations that act on a Session, with the Hooks that run around them.
Creation and Removal are in it; the daemon first checks that the caller's row
still names the live Session.
_Avoid_: manager, service

**Window**, **Pane**:
The windows of a Session (a tab, in most multiplexers) and the panes of a
Window, each with the facts the Topology carries: a Pane's directory, program
and place, a Window's size and layout. An Agent is known by the Pane it runs
in.

**Topology**:
One reading of a Host's multiplexer: its Sessions, their Windows and their
Panes, as `mux.Topology`. Each multiplexer's adapter builds it in whatever
way its commands allow; nothing else groups panes. It carries no setting of
muxsy's: those are kept by the daemon and joined to it in the Session Snapshot.
_Avoid_: rows, pane list

**Saved Layout**:
A Host's Sessions as the daemon last saw them stand still or confirmed a
Removal: each Session's name, Category and removal block, its Windows, and
each Window's Panes as a tree of splits with a directory, a program name and
the Agent in each Pane. It
holds no multiplexer id. The running multiplexer's is the `current` layout; the one
pinned when it restarted is `previous`.
_Avoid_: snapshot (the Session Snapshot is the list of Sessions), backup

**Restore**:
Rebuilding the Sessions of the pinned Saved Layout on a Host, on request:
`muxsy restore`. A Session whose name is live is skipped; every Pane is a shell
in its saved directory unless its program is in `restore.programs`, which
starts again (an Agent resumes on its conversation) or has its command typed.
_Avoid_: recover, resurrect

**Forge**:
Where a repository's Reviews live, such as GitHub. It says which remotes it
hosts and what it calls things. Only its own package knows which one it is.
_Avoid_: provider, GitHub (outside `internal/forge/github`)

**Review**:
Where others read a Line's work: a pull request, a merge request, or what its
Forge calls one. It has an ID, a label (`#42`), a noun, a state, a base, a
verdict and checks, each left out when the Forge does not have it.
_Avoid_: PR, pull request (except as an example, or as a Forge's noun)

**Work**:
What a Session's checkout holds that others may not have: edited files, commits
no remote has, and how far the Line is behind its Base. The Session's own daemon
reads it when an Agent's turn ends there or a person opens the Session. The first
two are the work **only on this machine**.
_Avoid_: dirty, git status

**Base**:
The Line that a Session's Line will join: its Review's, else the default one.
_Avoid_: target, trunk

**Stack**:
The Reviews of one project that share a root, drawn with one shape and
color. The core assigns each Stack a slot; the View maps slots to shapes and the
Theme's colors.

**Core**:
The picker's workflow, independent of any View: which Sessions are listed in
what order, their quick-jump tags, and every operation on them, each a call to
the daemon through the API. It imports no terminal UI library.
_Avoid_: model, controller

**View**:
Something that reads the Core, invokes its Actions and folds its Events back in.
The popup list is the only View.

**Entry**:
One row of the picker's list: a Session, or one of its Windows listed under it
while the Session is unfolded. A Session of one Window never unfolds.
_Avoid_: item, node

**Preview**:
What the selected Entry's active Pane shows: its screen, read through
`session.preview` on the Session's own Host, or its Agent's last reply, read
through `agent.read`.
_Avoid_: peek, snapshot (the Session Snapshot is the list of Sessions)

**Action**:
A named user operation (`session.remove`, `category.next`, ...). Keys map to
Action names; the Core runs them.
_Avoid_: command, handler

**Core Event**:
A typed value the picker's Core yields when an operation it started finishes,
such as `RemovalFinished`. Not an init.lua Event, nor an API event (the
numbered changes `events.subscribe` streams).

**Theme**:
A name and a Palette of semantic color roles from which the View's styles are
derived. Catppuccin Mocha is the built-in theme.

**Config**:
The user's `init.lua`, evaluated by the daemon's Engine. It registers Hooks
for Events and assigns Settings; with no file the daemon uses its defaults.
The Engine knows no Event or Setting by name: the code that owns each one
declares it.
_Avoid_: plugin

**Event**:
A named moment in muxsy that Hooks react to (`session.listing`,
`session.creating`, `session.created`, `session.removing`, `session.removed`,
`agent.settled`, `agent.asked`, `agent.exited`, ...),
declared by the code it happens in. A present-participle one runs before its
moment and reads its Hooks' answers: any Hook returning false vetoes it. A
past-participle one reports that the moment happened and ignores answers.
_Avoid_: lifecycle event, policy, query

**Hook**:
A Lua function attached to an Event with `on(event, fn, options)`. Hooks of an
Event that reads answers always block, in registration order; others may run
in the background. Each has a timeout, and a failure warns, or vetoes with
`on_error = "cancel"`.

**Veto**:
A Hook's `false` (with an optional reason) for an Event that reads answers: it
hides a listed Session, or cancels a creation or removal. The Hooks after it
do not run.

**Agent**:
A coding agent (Pi, Claude Code, Codex or Devin) running in a Pane, known from the
reports of its adapter, or from its screen for one that reports nothing, with
an id such as `a3`. A Pane has at most one: the
outermost agent process in it. Each is one run of an Agent Identity.

**Agent Identity**:
One conversation of one Program on its Host, with an id such as `g3`, that
every Agent reporting that conversation belongs to. It outlives them: one no
Agent runs is stopped, and resuming it starts a new Agent on the
conversation, in the Session its last one ran in. A person's pin, its
Initiator and its Labels carry over.
_Avoid_: thread, session (a multiplexer's)

**Initiator**:
Who started an Agent Identity's first run: a person, another agent by its
identity, an Automation, or a peer Host. Found from the calling process,
never from what a call says.
_Avoid_: parent, owner

**Label**:
A `key=value` tag on an Agent Identity, set when it is spawned or forked.
An agent that starts another passes its Labels on.
_Avoid_: tag, group

**Selector**:
A set of Agents named by ids, Labels and Initiator, each field narrowing the
set.

**Failed Launch**:
A managed agent process that exited unsuccessfully and left its Pane for
inspection. Recovery replaces or dismisses that process, not a failed turn
of a running Agent.

**Attention**:
What an Agent needs from a person: a status (needs you, unread, working, idle,
snoozed or settled), why, and the Marks set on it. Derived by the daemon from
the Agent's record and the time, never stored, and carried on the Agent in the
list.
_Avoid_: notification, inbox item

**Mark**:
A time a person sets on an Agent: when they saw it, settled it or snoozed it,
until when, and whether it is pinned. It goes with the Agent's record, and only
a person sets one, never an Agent or a command muxsy runs.

**Inbox**:
The Agents of the list: the pinned ones, then the rest grouped by their
Attention and ordered by when they last returned (`present.Inbox`). A view, not a stored record:
an Agent is in it while it runs.

**Program**:
An agent program muxsy knows (Claude Code, Codex, Devin, Devin Cloud, Pi),
named by its Kind.
Each is one package implementing small interfaces: how its reports fold into
state, how its prompt reads, where its last reply is, and its adapter. Only
the registry names them.
_Avoid_: agent type, provider

**Skill**:
A named workflow an agent program can invoke from a prompt. Muxsy's skill
catalog lists workflows found on the Host for the prompt's working directory
and gives each one's native invocation text.
_Avoid_: slash command (not every Skill uses a slash)

**Spawn**:
Starting an Agent: its Program's command in a new Session or a window of one,
in a directory or a Worktree (a new one gets the Agent in its Layout's agent
pane), with an optional first prompt that waits as a Send until the Agent's
prompt shows.

**Fork**:
A Spawn on a copy of an Agent's conversation, of the same kind, on its Host:
in a new Worktree branched from the line the Agent has checked out, or in a
new Session in its directory. The Agent and its conversation stay as they
were; uncommitted changes stay in its checkout.
_Avoid_: clone, duplicate

**Repo**:
A source-controlled codebase with a main checkout on one Host, named by its
`.muxsy.lua` or its directory, and managed by that Host's daemon. Any
directory of it, or of its Worktrees, names it; nothing registers it, though
`init.lua`'s `repos` names the ones a client offers. Git is the only source control muxsy drives, all of
it through `internal/vcs`.
_Avoid_: project (the Enricher's name for the same thing), repository

**Repo File**:
`.muxsy.lua` at a Repo's root: its worktree directory, base, files, setup,
teardown, merge settings, profiles and `prepare_layout`. Read only while its
content hashes to what the user trusted.

**Worktree**:
Another working copy of a Repo in a directory of its own, on a Line; with Git,
a git worktree. Made (by muxsy), adopted (made elsewhere, now muxsy's) or
supplied (by a `worktree.creating` hook, never touched). Creating, setting up,
ready, setup failed, merging, removing or kept. Removed with its last Session
when it has no changes.
_Avoid_: checkout (for the additional copy), workspace

**Line**:
The named line of work a Worktree has checked out: a Git branch.
_Avoid_: branch, outside `internal/vcs/git`

**Layout**:
A Worktree Session's windows and panes, as `prepare_layout` answers them: the
Repo File's, else `init.lua`'s, else one pane for the agent.

**Send**:
A message queued for an Agent, with an id such as `m4`, moving through queued,
held, submitting and on to submitted, indeterminate or dropped. A person can
remove one until muxsy begins typing it. Never typed twice. An indeterminate Send, or one a stopped daemon left submitting, holds
later Sends to the same Agent until it has begun and ended a turn since.
_Avoid_: delivery, message (for the record)

**Turn**:
A prompt and what came of it: the Steps the Agent took and its answer. Turns make
up a Conversation, which the Agent's program keeps and muxsy only reads.
_Avoid_: exchange, message (for the whole)

**Step**:
One tool the Agent called in a Turn, or something it said on the way.
_Avoid_: action, tool call (for what it said)

**Queue**:
An Agent's Sends that have yet to reach it, oldest first, whoever sent them: a
person typing, a Widget, a plugin, another Agent or an Automation.

**Comparison**:
The two sides of a review in one checkout. A worktree comparison holds
the checked-out version fixed and compares it to the live files. A pinned
comparison holds both versions fixed. The comparison key identifies those
sides across opens. A handle lets a client read one open comparison on
the owning Host until it expires. A diff shows what changed between the sides.
**Uncommitted** is the worktree comparison. **Published** holds the fork point
and the Review's pushed head fixed. **Everything** uses the local revision's fork point with the published base and a live
checkout that contains the pushed head.

**Native web plugin**:
Trusted code selected by the Host serving the web page. The web half runs
in paired browsers; the optional Lua backend runs on that Host. A generation
selects both halves together. A source
revision identifies the files used for a build. An artifact identifies the
compiled bytes. A paired browser can keep a working registration when loading
the selected artifact fails.

**Widget**:
A sandboxed HTML document and JSON data in a Session. Its owning Host shares
instance state across paired browsers for the life of that Session, including
across daemon restarts, unless a person removes it. The Widget library on a
Host holds reusable titles and HTML. Adding a Widget from the library starts
with fresh data and state unless that Session already has a copy. A person's click in a Widget can queue a
Send to the Agent shown with it. That Send names the Widget, so any Agent in the
Session can answer by updating it.

**Home**:
The page of a Host's pinned Widgets. A person pins a Widget from its actions,
which copies it out of its Session: the copy keeps its HTML, data and state
and the Agent identity that made it, and stays until the person unpins it.
A message from the copy can wake that identity, which can revise the copy.
_Avoid_: dashboard

**Walkthrough**:
An agent's explanation of one Comparison, in steps. Each step has notes on the
lines that decide it, and may have drawings. It is the data of a Widget. The
Guide reads it step by step; the Annotated diff shows its notes on the lines. A
note follows its lines when they move and says so when they change.
_Avoid_: tour, review

**Annotation**:
A note in the web client's draft for an Agent, anchored to selected reply
text, lines in a live worktree file, or lines on one side of a diff.
The note and its excerpt go with the
next Send, never with terminal Input.

**Blocked**:
An Agent its screen shows waiting on something no report named, as a
plugin's dialog: a turn whose screen stood still for ten seconds, or a dialog
between turns, until the screen moves by itself, the dialog is gone or it
reports. With awaiting approval and awaiting input, one of the asking states.

**Input**:
Keys or text a person types into an asking Agent's pane to answer it, each
naming by hash the screen its sender last saw, and refused on any other.
Only a person gives one, never an Agent or a command muxsy runs.
_Avoid_: answer (for the record), reply (that is a Send)

**Envelope**:
The wrapping of a Send from one Agent to another: who sent it, the sender's
text fenced off, and that the answer goes in the receiver's reply.

**Wait**:
A request held by the daemon until an Agent's turn ends, asks something, exits
or passes its deadline; kept in the database so it outlives a restart.

**Agent Event**:
One of three Events about an Agent, each told once after it happens:
`agent.settled` (a turn ended, with its outcome), `agent.asked` (it waits on
an approval, a question or a dialog, as Blocked; once per block) and
`agent.exited`. Hooks and Automations hear the
same ones, each naming its Cause.

**Pairing**:
A Host allowed to use this daemon over the network, holding one full-control
token, of which the daemon keeps only the hash. Revoking it closes its
connections.

**Automation**:
A trigger and what it does, run only by the daemon of the Host it names: a
schedule or an Agent Event of that Host, then a Program or a prompt for a
Session's Agent. Defined in `init.lua` or added through the API; addressed
`host/name`.
_Avoid_: job, task, cron, watcher

**Occurrence**:
One time an Automation is due: a scheduled time, an Agent Event, or a manual
run. None acts while the previous Run is still going or its prompt is still
queued.

**Run**:
An Occurrence passed through the policy and what came of it: done, skipped,
failed or interrupted, with each muxsy function its Program called.

**Automation Program**:
The Lua function an Automation runs, `function(occ, muxsy)`, which reaches
muxsy only through the `muxsy.*` allow-list. One in `init.lua` runs beside
its helpers; one added at runtime runs alone in a fresh state. Not the same
as an agent Program.

**Cause**:
The Automation whose prompt started an Agent's turn, carried by its Send and
by the Events of that turn, so the turn never triggers that Automation.

**Audit Log**:
The `audit` table, the record of every action an Agent took through muxsy, and of
every Input, a person's too, keeping the keys named but not the characters
typed.

**Feedback inbox**:
Private Markdown notes on the Host that receives them. `dev_feedback`
enables reports from a person or Agent and optional MCP tool intent.
Intent notes have a separate limit so tools cannot fill the report inbox.

**Setting**:
A plain value `init.lua` assigns (`categories`, `poll_interval`, `hosts`,
`listen`, `agents`, `default_agent`, `restore`, `repos`, `automations`, `capabilities`), decoded when the file loads into the Go type its owner declares,
strictly: a wrong type, a missing key or an unknown key is an error naming
its path.
_Avoid_: option, config key

**Capability**:
A facility the daemon enables on its own host. It is distinct from the
methods the binary implements and what a caller is allowed to do.
