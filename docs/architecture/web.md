# The web page

`web/` is muxsy's browser client: the inbox and sessions of every host, built
mobile first ([ADR 0029](../adr/0029-the-browser-client-is-served-by-the-daemon-and-pairs-like-a-host.md)).
Bun builds it into `internal/webui/dist`, which the binary embeds and the
daemon serves on its network listener. Its conventions are in
[`web/AGENTS.md`](../../web/AGENTS.md); its look is in `PRODUCT.md` and the
surface brief under `.impeccable/`.

Bun builds the separate ESM artifacts: the browser client, the session
board, and the embedded Pi adapter for Node 22. Those builds only write
their own output files; the board's HTML and CSS are copied by Make.

A serving daemon with `web.plugin_source` watches the operator's trusted
source tree. [Native web plugins](../web-plugins.md) are immutable modules
built in the daemon by esbuild ([ADR 0042](../adr/0042-the-daemon-builds-plugins-itself.md)),
not executable files read from that tree. Plugin sources use ESM imports, not
CommonJS `require()` calls. An ambiguous star re-export fails the build even
if no module imports the name. Plugin builds target the production page
regardless of the daemon's environment. CSS builds bundle local references and
reject `:import(...)` and `@value`, which esbuild does not resolve. The daemon
also checks the emitted module before publishing it: the browser does not
resolve plugin imports.
Only the local operator can change selection through `web.plugins`; paired
browsers read status and reconcile the registry while live. A new registry
keeps the tab's draft owner. A render boundary resets with its contribution.
If the source root becomes unreadable, the daemon retains its selections
and logs the outage and recovery once each.

Session and Home readers poll for a generation and compact index. An id's
revision identifies its HTML and data; its version identifies the shared
state. Fetch changed entries individually, reusing the document when only
state changed. A vanished id restarts discovery. This bounds each transfer
independently of the number of 1 MiB documents in the Session.

The owning daemon caches each active widget under the OS temporary directory,
keyed by daemon socket and user. It checks the multiplexer boot and Session
identity before reuse. Widget writes fail until the cache is ready for a
live multiplexer. Adding to the library exports source only to `web.widget_source`
(default: the state directory's `widgets/`). The picker switches between
the Session's widgets. The separate Widget library opens on demand. Adding a
widget to a Session reuses its existing copy or starts one with fresh state.
A fresh copy must match the digest in the dialog. If the source changed,
the dialog reloads and the person chooses again.
Removing it from the Session deletes only that cached copy. Library removal
checks both files against the listed digest, detaches live copies and deletes
only the source and manifest, leaving any other files alone.

`AgentPanel` holds one `Chat`, Text or Terminal. `WidgetBeside` keeps the newest widget mounted beside the agent when switching
between Text and Terminal. Below desktop size it shows a link instead. Both
hide when `widgets_hidden` holds that revision.
The library never loads a native module or changes the widget's sandbox.

The Widgets toolbar groups selection, library access and widget actions.
Narrow panes wrap the controls to keep full-size touch targets. The view polls the owning daemon by generation while mounted.
Each
instance revision gets a fresh opaque sandbox and a private MessagePort.
Only a fixed bootstrap is served over HTTP, with its own restrictive CSP;
the document arrives on mount, never in a URL or a same-origin HTML asset.
The parent enforces `frame-src 'self'` on frame navigation. The frame's
policy lets it load and call any `https:` or `wss:` origin and names neither
`'self'` nor `http:`, so it reaches the web but not this daemon
([ADR 0052](../adr/0052-a-widget-may-use-the-network.md)). Don't put
credentials in widget input or state.
The injected helper handles the MCP Apps initialize, initialized, tool-result
and message subset, plus muxsy/merge: `muxsy.state.change` runs on a copy of
the state and sends the difference as a JSON merge patch, which the frame
shows at once and takes back if the daemon refuses it. The bootstrap writes the
document as it was given: muxsy adds no styles and no doctype, as Pi Roam
adds none, so a widget brings its own look.
Agents learn all of this from the widget guide in `internal/agentdocs`, which
the daemon embeds and serves as `docs.list` and `docs.read`, so the guide
matches the frame the same binary serves. This is not a
general MCP Apps host. `ui/message` queues a Send to the agent shown with the
widget; the bootstrap allows one for each trusted click or key press ([ADR 0043](../adr/0043-a-click-in-a-widget-sends.md)).
`muxsy/error` carries what the document hit to `widget.report`.
Each mounted frame holds a `widget.attend` call, which is how the daemon
knows the frame is open (`widget.frames`) and how it hands the frame an
agent's code (`widget.run`). The page passes the code to the document as
`muxsy/run` and its answer back as `widget.answer`. The daemon's `frameSet` holds
the open frames and the calls waiting on them, and settles each call once: by an
answer, by its frame going, or by its limit.
`WidgetBeside` polls once for both placements. It passes the remaining
widgets to `widgetTurns`, which places each at the recorded opening tool
call, falling back to the turn given by `opened`. Such a frame
follows its document's height, which the bootstrap reports as `muxsy/size`.
A document offers a file by posting a Blob, which the page saves only after
the person says so. The Home page lists the host's pinned widgets
(`widget.pinned`), which the daemon keeps in its database.
See [Session widgets](../../README.md#session-widgets).

The browser bundles Inter for menus, labels and prose and JetBrains Mono
for code, diffs and terminal output. Both ship as Latin WOFF2 subsets;
system fonts cover other scripts and an installed Meslo Nerd Font can
supply terminal icons. The live terminal starts in the fallback font and
measures its cells again when JetBrains Mono loads, without reconnecting
its pane stream.

## Reaching the daemon

Browser admission is opt-in with `capabilities.web = true`. It neither
needs nor enables inbound federation. Browser and peer credentials have
different purposes even when they share the listener. The separate
`web.default_web_ui = true` setting mounts the embedded build at `/`. Client layout
and preferences are not daemon policy.

```mermaid
sequenceDiagram
  participant CLI as muxsy web
  participant D as daemon
  participant B as browser
  CLI->>D: pair.create {label: browser}
  CLI-->>B: http://ADDRESS/#pair=CODE
  B->>D: GET / (the page)
  B->>D: Noise WebSocket: pair {code}
  D-->>B: {id, token}, kept in localStorage
  B->>D: Noise WebSocket: ticket {token}
  D-->>B: {ticket}
  B->>D: Noise WebSocket: rpc {ticket}
  D-->>B: {status: 200}
  B->>D: ui.config web, ui.get web, events.subscribe
  D-->>B: the list, then events.event notifications
```

- Each socket performs a fresh Noise NN handshake before sending any secrets.
  `api/transport/noise.ts` handles binary records; `api/socket.ts` owns the
  scoped handshake and encrypted opening message. A terminal spends a
  separate ticket with its pane inside that message. See
  [the wire format](../api.md#direct-network-transport-40).
- `api/client.ts` is the React-free browser module used by the bundled page
  and the static session board. `BrowserClient` owns pairing, ticket exchange,
  subscription replay and bounded reconnects. The transport parses incoming
  messages with Effect Schema in `contracts.ts` and applies events with
  `mirror.ts` as `apiclient.Mirror` does. The connection scope owns its HTTP
  exchanges, socket, pending replies, event stream and health probe. A full
  event buffer closes the socket so replay starts at the last applied event.
  `DaemonStore` reads preferences and publishes the page's snapshot through
  an Effect atom. It reloads the page after an upgrade. React scopes polling
  and other view requests to the selected resource, interrupting obsolete
  work instead of accepting late results.
- A reconnect to a daemon of another version reloads the page: the page is
  built into the daemon, so an upgraded daemon serves a newer one. An open
  feedback editor defers that reload until Save or Cancel. The socket
  reconnects normally so the report can still be submitted.
- A refused ticket forgets the token and shows the pairing page. A socket that
  does not open, or a call not answered, within its deadline closes the
  socket. The client also probes the open socket every 30 seconds with a
  read-only call. If the probe has no reply within five seconds, the client
  reconnects without waiting for the old socket's close handshake.
- `muxsy web` prints a link, with a QR code, for each way to reach the
  computer: its `.local` name on the local network when that resolves to one
  of its addresses, its Tailscale name from a reverse lookup on a tailnet, each
  else the address, and loopback. Each link carries its own code, since a code
  pairs once and a browser pairs per name. The page is still HTTP:
  trust the network to deliver the real client and daemon. Passive recording
  cannot reveal the credentials, RPC messages or terminal bytes.

## Hosting other bundles

[ADR 0034](../adr/0034-the-daemon-hosts-trusted-browser-builds-at-named-paths.md)
adds named static builds from `web.apps`. Muxsy mounts a build at
`/ui/<name>/` and serves its `index.html` for client-side routes. The build
owns its asset prefix and router base. Set both in the build or app;
the content security policy blocks HTML `<base>` elements and permits only
same-origin external scripts. A mount does not change `/v1/` or its
authentication. The daemon reports each mount's name and entry path in
`Hello.web_apps`; `muxsy web <name>` adds `#pair=CODE` to that entry path.

A custom app should use the shared browser client to exchange the fragment,
buy tickets and open encrypted RPC sockets. See the [wire contract](../api.md).
Builds share a browser origin and trust level, including access to
origin-wide storage. An app can read its configuration with `ui.config`
using its own client ID. Muxsy serves only files in each build's directory,
not files outside it reached through a symlink. The [client quickstart](../client-quickstart.md)
walks through mounting and pairing a runnable example that uses no bundled UI code.

## In a native app

The apps in `native/` open this page in a web view
([ADR 0050](../adr/0050-native-apps-open-the-daemons-page.md)).
`app/native.ts` takes the app's name and token out of the fragment before the
pairing code is read, sets `data-native` on the document for styles, and sends the
app its messages: the count of waiting agents, a link to open outside, and a
return to the app's start page. In a browser it does nothing. The token stays in
`sessionStorage`, so a reload after an upgrade keeps it.

## Live terminals

Where a host says `terminals`, in the hello for this one and in its link state
for another, the Terminal view of its agents, and a session's screen where no
agent runs, are the pane live
([ADR 0030](../adr/0030-a-browser-streams-its-own-hosts-panes-live.md),
[ADR 0048](../adr/0048-a-daemon-passes-on-its-peers-terminals.md)): an
xterm.js terminal (`components/Terminal/`) in a chunk of its own that loads
when one opens. `api/terminal.ts` owns a separate socket and ticket sequence
for one pane. It reopens the socket when it drops and gives up after
six failed opens. A `PaneTerminal` holds the stream and its xterm grid, and
outlives the view: `recentTerminals.ts` keeps the last four hidden ones for two
minutes, still fed, so showing one again opens nothing. The
request names the pane's host, and the serving daemon
[passes a linked host's stream on](hosts.md#terminals-on-another-host). The
panes of a host that cannot stream stay polled.
The pane is drawn at its own size with the font scaled to fit, from 13px down
to 7px, then scrolling sideways, and pinned to its end until the person scrolls
up. On a grid taller than the frame, wheel scrolling reveals the rest
of the grid before scrolling xterm history. A program tracking the mouse
while typing retains its own wheel handling. Keys go to the pane only once the person clicks or taps the terminal, or
presses Type, which focuses it within the tap so a phone opens its keyboard.
While they type, the pane is fitted to the panel at 13px (12px on a phone) and
fitted again when the panel resizes; stopping, leaving, or hiding the page gives
the size back, since a suspended phone keeps its connection.
A phone then gets Esc, Tab, a sticky Ctrl and arrows that follow the program's cursor
key mode. The terminal swallows the queries a program asks its terminal, whose
answers the pane's own terminal gives. Its styles are inline elements, so the
page's policy allows inline styles; scripts stay its own.

## What it ports from the picker

The page decides how facts look, as every client does, with the picker's rules
so the two agree: the inbox's sections and order (`pages/inbox/inbox.ts`, from
`present.Inbox`), an agent's state in words and the session showing its pane
(`model/present.ts`), the category tabs, filter and sort orders
(`pages/sessions/sessions.ts`, from the picker's core), and a screen's colors,
of which only SGR is drawn (`model/screen.ts`, as `present.Colors`). The
inbox order and filter, session and automation filtering and sorting, the
skill suggestions, mirror, agents' state icons and inbox marks each have a fixture both clients
read:
`internal/ui/present/testdata/inbox.json`,
`internal/ui/picker/core/testdata/order.json`,
`internal/ui/picker/core/testdata/automations.json`,
`internal/ui/picker/core/testdata/skills.json`,
`api/apiclient/testdata/mirror.json`, `internal/ui/present/testdata/icons.json`,
`internal/ui/picker/core/testdata/marks.json`,
`internal/ui/present/testdata/windows.json` (windows and programs named for
their agent) and `internal/ui/picker/core/testdata/createform.json` (the new
session form's fields, default names and requests). Change a rule on both sides together. It leaves out quick-jump tags.

## Layout

Rows lead with the agent's state. `stateIcon` and `statusIcons` follow the
picker's fixture (`internal/ui/present/testdata/icons.json`); the browser
draws the corresponding SVG with a text label. Opening a session or Inbox item or choosing an agent acknowledges only
the displayed unread or failed result. `useSeenOnOpen` sends `agent.mark`
through its exact `returned_at` on navigation, not on previews or subsequent
list updates.

An open session has one header, `SessionHeader`, whatever its list and
whichever view shows: the list toggle, state, name
and facts, the chat's toggle (Text or Terminal), the view tabs and menus. The chat
is no tab, since on a desktop screen it shows beside any of them: with a view open,
the toggle shows the chat or hides it, and the open tab closes its view. Long names stay on
one line, with the full name in the heading and its title.
Guide, Annotated diff and what plugins add share **More**, so the row does not
grow with them. **Session actions** is the one menu of a session, in the header and
on its row (`ListRow`'s `actions`), in Inbox and Sessions alike: the agent's marks and fork, then the session's
category and labels, then its removal. Settle, snooze for an hour and pin
each undo themselves. Each is a row saying what it does; a phone keeps the
three on one row of buttons. A row shows its button over its end when it is pointed
at or focused, or always where nothing hovers, and mounts the menu only while it is
open. A row whose session runs several agents leaves out the agent's part, since it
could not say which. `WorkChip` holds the review and the work only the checkout has, and
has room of its own, since other facts are cut short on a narrow pane. It opens
a popover, a sheet on a phone. Opening a session calls `session.enrich`, whose
answers come back in the list. The header fits its pane, not the window: one row from 72rem, else
the tabs take a second. **Stopped here** opens a bounded list of previous runs
without displacing the active pane.

`model/choices.ts` declares everything a person sets about how the client looks:
its key, what it starts as, how it is written, and who shares it. One for the
whole client is a browser setting the daemon keeps. One for each session is in
browser storage, for the 200 sessions changed last. One that is both is each
session's own, and a session not opened before starts with the last made in any.
`useChoice` reads and sets a choice without its caller knowing which. A plugin's
own choices are a session's, through `useSessionChoice`.

`SessionHeader` records an opened session's view, mode and
the chat beside it as it shows them, so a choice made in one session never
changes another. `useResume` turns the recorded view into the row's link on a
desktop screen. Rows elsewhere, and links to a waiting agent, open the chat.

`ListToolbar` and `ListRow` draw both lists: a search box, **New session** and an
options menu above rows of the same shape. Sessions adds category tabs, and
its options hold the sort order, every session's windows and a metadata
refresh for all sessions.
The Inbox’s **+** link opens the shared New session form. Its route carries
an explicit selection’s host and a return address for Cancel. While the form is
open, each host has its own in-memory answers. Switching hosts reloads the
choices; a missing checkout never falls back to the home directory.
Inbox actions holds **Mark all seen** and **Settle all**.
Both snapshot the filtered rows and issue up to four `agent.mark` calls at a
time, with the same eligibility fixture as the picker. A failed mark does
not cancel the others.
Removing a session asks for a confirm. Restore is on **Settings** (`#/settings`),
reachable from the header even with no session rows. Sessions unfolds
every session's windows at once. Sessions' New opens the picker's create form
(`#/new`, rules in `pages/new/createForm.ts` from `core.CreateForm`), with a
single Name for the session or worktree. An open agent's Fork… opens its fork
form (`#/fork/<agent>`); each form opens the session it
made once the list holds it (`useOpenWhenListed`). Automations (`#/automations`)
groups automations by host, putting the daemon named in the handshake first.
Both clients resolve `local` to that name for grouping and search. They sort
hosts and jobs by code point, independent of locale, and keep the original
addresses for actions.
The selected address keys the detail and its history request. The lazy-loaded
Recharts plots and the Runs list share the same history, refreshed on
`automation.changed`. The list shows newest first; bars read oldest first.
A single range control selects a run across the time and token plots.
Both clients use the same zero, midpoint and rounded ceiling for each
metric. Without agent measurements, the chart shows program duration.

The Text view's reply box sends on Enter, and
Shift and Enter starts a new line, as pi's editor does. New, Fork, and Reply
share `PromptInput`. `/` at the caret looks up the selected agent's skills
on the target host. As in the picker, matches ignore case and rank exact
names before prefixes and other substrings, then stop at five suggestions.
Tab or tapping a suggestion replaces only that token.
A waiting agent's answer box uses the same input without completion.
The fragment names the view and what is
open in it, each part one encoded segment (`#/inbox/supermicro%2Fa3`,
`#/sessions/local%2Fs4/%4012` for a session's window), so back closes it.
Sessions is a tree: a disclosure leads a session's row and folds its windows,
each of which opens on its own agent or screen; the category tabs, filter and
sort stick to the top while the rows scroll. Inbox and Sessions both use
`ListFilter` and the same fuzzy matcher (`model/search.ts`, mirroring
`present/search.go`): names match loosely, and facts such as the branch or a label only
when they contain the query. In Sessions, rows found by name come before
rows found only by a fact, so Enter in the picker opens what was named; otherwise filters keep
each list's order. Inbox category grouping
subdivides the attention sections without changing their priority and is
remembered in the browser client's settings. Sessions and Inbox group
unknown category references under Uncategorized after declared categories.
Session actions show the original value but offer only configured destinations.
Names are drawn without the
private-use characters only a Nerd Font has (`displayName`). Inbox and Sessions share labelled program glyphs,
project and branch text, and review, check and verdict marks. A row's first
line is its name and age alone, so no mark shortens the name; the project,
branch and marks share a second line, which only rows with extra information
need. An Inbox row leaves out the state its section and lamp already give,
unless the turn failed. Inbox links and actions use the
same visible Session as the row, even when a hidden Session shares its pane.
A session whose host is
offline says when it was last seen. The header keeps agent counts beside the navigation
when they fit. **Hosts** shows how many are online and opens a list of names
and link states. It marks the daemon serving the page, shows peer errors,
and reports peer status as unknown while disconnected.
Inbox, Sessions and Automations follow the [responsive web
guidelines](responsive-web.md) through `Split`. At 50rem wide and 32rem tall it
puts the list beside what is open, with a handle that drags or takes the arrow
keys. The list's width and whether it is hidden are browser settings
(`list_width`, `list_hidden`) that hold for every list. The same handle sets the
chat's width beside a widget or another view (`chat_width`). Changes, Files and
plugin views open inside the same frame, and take the list's space below 75rem.
On smaller windows Inbox and the source views fill the page, with a way back,
and a session rises as a `Sheet`. Focusing the default agent's composer selects
that agent in the URL so rotation keeps the same detail mounted. The Inbox
restores list scroll and focus when returning from compact detail. The app's
tabs move from the bottom into the header at 768px and hide during full-screen
detail.
The app shell fits the visible viewport when a software keyboard shrinks it
without resizing the layout viewport. Inbox and Changes give scrolling to
their content panes, not to `main` or the document.

### Failed panes

Sessions keeps recovery controls separate from live agent actions.
`LaunchRecovery` uses the pane's failure flags and sends the chosen action
and launch identity to the owning host. A dead active pane uses screen
preview instead of a writable terminal.

## An open agent

The status line and Session actions open the same run details in Inbox
and Sessions. Both use native popovers anchored to their triggers, styled
as bottom sheets on compact screens. The summary and details read the
selected agent from the list mirror. Only open panels need the seconds
clock. Opening them doesn't change the route or remount the conversation.

Each session keeps its Text/Terminal choice. A session not opened before starts
with the last one made: `inbox_view` in Inbox (Text by default), separate from
`view` in Sessions (Terminal by default). The modes are mutually
exclusive in both views. Text shows the conversation
(`Conversation`, from `agent.history`) and keeps the composer below
the output scroller. It reads the latest page every 2 s while the agent works and
every 10 s at rest, joins it to what it holds by turn ID and redraws only turns
that changed. Older pages load as they are scrolled to, and `useSteadyScroll`
keeps the reading place. Turns stay shown while the agent works on the next, and
`WorkingNote` says that it does until its record has that turn. The latest steps of a
turn under way stay open until the agent says something after them; `agent.history`
sends recent steps whole, with their line breaks. A conversation that cannot be read shows the last
reply (`agent.read` with `last_reply`) under the reason. Submit focuses the input within the gesture, not on a
later receipt. The same textarea edits separate answer and message drafts.
While the agent waits, the full visible pane appears
as plain text below the conversation, without interpreting prompts or menus.
Terminal streams the pane when the host supports it or polls a colored
screen; it mounts neither the text output nor the composer.

Both modes start at the bottom. Scrolling up pauses following; **Jump to
latest** returns to the bottom and resumes it. In Text, an answer goes
through `agent.input` against the hash of the pane snapshot.
A menu shortcut can advance to another question without leaving the waiting
state. Enter follows automatically only when the agent still waits and the
only visible change is the insertion of the answer. Otherwise the user can
press Enter explicitly on the returned screen. Both paths guard Enter
with that screen's hash and never replay the text.
Answer drafts live above the routes in memory, separate
from messages and annotations. A draft belongs to one agent run, waiting
state, timestamp and screen hash. A screen change requires explicit reuse.
The input receipt survives a switch to the message composer. If typing or
Enter fails, keep the text for review. A screen change gates submission,
not local editing. Editing alone never confirms reuse. Never retry it automatically or
convert it to an `agent.send` when the agent stops waiting.

## Developer feedback

On connect the bundled page checks `hello.dev_feedback`. The button is in the
header, or inside a compact detail or sheet when the header is unavailable.
Views contribute explicit diagnostics to the active report, including the
actual selected agent even when it is an implicit preview. The button freezes
them and the viewport before opening the editor. The editor stays above a
new detail sheet when the viewport narrows. Retries reuse the same ID for
the same trimmed message and selected element. Inbox, Changes and Files use the
50rem × 32rem and 75rem × 32rem queries; the other views use the shell's
768px split for tablet. The optional picker intercepts selection without
activating the underlying control.

`ui.feedback` checks the browser pairing and live Lua opt-in on every write.
The serving daemon publishes a complete note by linking a temporary file in
its private feedback directory. It checks for an identical report before
enforcing the rate and inbox limits. The receipt records the receiving
daemon's build separately from the build seen when the report was opened.
It never forwards a report to a selected
peer, sends it to an agent or serves inbox contents to the browser.

## Source workspace

Inbox and Sessions pass a source target (qualified Session, Pane and optional
originating run) to both links. The lazy `app/SourceWorkspace.tsx` resolves the
target, Back link and recipient once for Files and Changes. A link from Inbox
never switches to another run in the same pane. Drafts live above navigation;
a lost or read-only recipient leaves annotated messages available to copy.

Switching readers hides the visited sibling with React Activity. This keeps
its local state and releases its effects. `hooks/source/` binds typed reads
to the existing daemon connection. Files owns its paged directory tree and
live search; Changes owns its comparison handle and in-memory tree. They
share controls in `components/Source/` and parsing in `model/source/`.
Selection accepts line points directly. Only the default rows use `rowEvents.ts`
to map gutter markup to those points. The active panel handles Find file
and supplies its list width when a feedback report opens.

## Plugin surfaces

The registry also collects tool cards, fence renderers, answer actions,
pages, navigation, Home tiles, badges and actions for list rows, composer
controls, menus and suggestions, and palette commands with optional keys.
`extensions/Mount.tsx` isolates contributions. `usePluginBackend` binds
operations to the browser's loaded generation. A `plugin.signal` event
prompts a fresh read rather than transporting state. The web build emits
the SDK guide and declarations along with the runtime export list.
See [backend lifecycle](../adr/0053-plugin-backends-run-in-the-daemon.md).

The five host-owned parts are Session and Inbox row contents, the Session
header's identity, a conversation turn's heading and Home's heading.
`HostPart` passes the model and original renderer to one replacement.
The host still owns the enclosing link, actions, delivery and lifecycle.
`PromptInput` shares keyboard navigation between slash skills and synchronous
plugin completions for @ tokens. Only the ordinary editable message draft
carries attached context.

`extensions/inspection.ts` measures contribution boundaries every three
seconds. Only paired browsers submit samples over the existing RPC; the
daemon returns them to agents and local people, not other tabs. Settings
shows backend configuration guidance, never a settings writer. For a
preview, `App` loads the selected user plugin with the bundled registry.
`PluginPreview` supplies a `MockDaemon` to the workspace, below the live
loader and reporter. Missing operation fixtures fail locally. See
[ADR 0054](../adr/0054-plugin-authoring-feedback.md).

## Registered source views

The regular build includes Files, Changes and the two walkthrough views via
`plugins/bundled.ts`. The unbundled build refuses imports from any of them. The page build writes
`sdk-exports.json` from the emitted SDK module's runtime exports in both modes.
Both use the same SDK and registry as [native additions](../web-plugins.md)
([ADR 0040](../adr/0040-web-plugin-trust.md)). Each exports a declarative SDK 1
definition. Namespaced IDs identify views; `muxsy.files`
and `muxsy.changes` retain their short fragments. Other views use
`#/extension/<session>/<pane>/<run-or-empty>/<id>[/<comparison>]`. The workspace supplies
a bound target and a composer. **Text** or **Terminal**, in the header, shows the
chat beside any of them on a desktop screen: the same `Chat` as the agent's own
page, in the session's choice of Text or Terminal (`ChatAlongside`). Its
widgets go under their turns, except beside the Widgets view, which shows them.
There is one message box: Text has its own, and the workspace shows one below the
view otherwise. Both are `MessageBox`, which decides whether the agent can be
written to. An `AnnotationWorkspace` inside another for the same agent leaves the
draft's notes to the outer one.
`wide` tells a view whether it has room for a list and two columns of code.

`extensions/contracts.ts` defines the public props. A plugin imports only
`@muxsy/sdk`, React, Effect and its own modules. The registry rejects duplicate
IDs, unsupported SDK versions, invalid part owners and competing replacements
before publishing. Parts use the owner's ID, local name and SDK contract;
`Original` bypasses the registry. A failed replacement falls back to the
default. Action components mount in the target menu or annotation editor.
Keep work in React effects scoped to the mount; never send from a selection
action. The editor and draft outlive the contributed button.

`web/examples/review-tools/` is a separate consumer, not installed by default.
It replaces just the Changes tree, proposes annotation text and shows two
embedded readers without navigating away. `extensions/registry.test.tsx`
mounts it with the real bundled definitions. `make test-web-plugins`
builds the unbundled client into a separate directory and embeds it in the
sandbox binary. The browser suite installs both readers from source and
exercises its Files, Changes and annotations journeys. A separate test
opens an empty host, installs Files, then Changes, then review-tools with
an unsent draft and annotation in the same tab.

## Walkthroughs

`plugins/walkthrough/` holds two views, Guide (`muxsy.guide`) and Annotated diff
(`muxsy.annotated-diff`), over one `Shell`. It finds the Session's widgets whose
data is a walkthrough and opens the comparison each names. Annotated diff mounts
Changes' own review, the `muxsy.changes/review` part, with a `guide`: the steps
above its files, notes under their lines, the overview ahead of the first file
and a bar that moves between notes. So it has every control Changes has, and
shares its modes, open file and Viewed marks. Unlike Files and Changes, they share a directory, so
neither can be installed on its own.

```text
agent → widget.open → widget data → useWidgets() → Shell → Guide | Annotated diff
                                    useChanges() ↗
```

A walkthrough is a widget's data, and only these views know its format
([ADR 0047](../adr/0047-a-walkthrough-is-a-widget-that-points-at-lines.md)).
`walkthrough.ts` decodes it and finds each note's quoted lines in the live diff. A
note follows its lines to the one place they moved to, or says that they are not
in the diff; it never points at a guess. Data that does not decode is shown with
what is wrong, and so, in its place, is a drawing that would leave something out
(`drawing.ts`). The walkthrough chosen is kept for the session, as the chosen
widget is (`useChosenWidget`).

**Ask for walkthrough** queues a Send with the pane's agent and reports what the
queue does with it. The Send holds the whole format (`request.ts`), so an agent
needs no skill. The [`muxsy-walkthrough`](../../skills/muxsy-walkthrough/SKILL.md)
skill works alone too, so both carry the writing rules. A test decodes the examples in
each and holds the rules to the same words.

The step being read and the steps reviewed are kept in browser storage by widget
revision and shared by both views. A review goes to a note when `guide.spot` is a
new object, and in continuous review holds it in place while files above it load,
until the reader scrolls.

## Changes

`useReview` (`plugins/changes/useReview.ts`) decides which files show and which is
being read. A link, a pick, an annotation, a guide, a hunk past the end of a file
and scrolling can each move the reader, and what each ends is settled there.
`Review` lays it out, `Reader` draws a file or the stream, and `ReviewToolbar`
its controls.

An agent or pane's **Changes** link opens a web-only review at
`#/changes/<session>/<pane>`. The owning daemon resolves the pane directory
and opens one comparison. The header selector defaults to Uncommitted;
The other comparisons append `/<agent-or-empty>/published` or `/<agent-or-empty>/everything`
to the pane route. Routes carry the choice, never a read handle or raw
revision. Reopening resolves fresh versions. A response must identify
the requested mode or echo the requested handle.
The browser uses the returned handle for
deferred patches, context and content searches, never a root or revision.
A reconnect keeps the open comparison; an expired handle needs Refresh.
Refresh opens a new comparison against the latest base. Replies to the old
handle cannot replace its files. Live reads include staged, unstaged and
non-ignored untracked changes. Published reads use only the pinned versions.

A compact window alternates between a searchable file list (with an optional
tree) and the diff, including in continuous review. Wider layouts start with
the tree beside the diff. Only **Files** toggles that sidebar. Compact navigation
doesn't change the sidebar choice when resizing.

The pane width sets the default (split with room, unified otherwise), not
which modes are available. Narrow panes put the split and continuous controls
in **More**; compact windows also put **Find file** there. Explicit mode choices
stay with the session when the window resizes or the chat opens beside it.

Each file gets one row with a change mark, a file-kind icon, and a checkmark
if viewed. The row names those states for screen readers and keeps a full-size
tap target on touch screens. Select a file or use the centered controls below
the diff to move through the filtered list and mark files viewed. The controls stay
in place while the patch scrolls. Viewed marks are stored in this browser by
host, stable comparison key and patch fingerprint. Content search runs
on the owning daemon. Large reviews keep their file lists and load deferred
patches when selected. The diff folds unchanged lines inline. Expanding
past a preview boundary requests full context for that file on the same
handle. The browser checks the blob identities, paths and changed lines
before revealing more text. `useFileReading` owns that whole read for one
file: the deferred patch, the full-context request (also made when an
Annotation jump's lines are outside the excerpt), the match check, and the
loading and problem notes; `Patch` only draws what it returns. Viewed marks
and hunk navigation still use the original patch. Changed token and Hide viewed only check patches
already included in the list response; they don't scan deferred diffs.
Checked filter options include their files. The diff colors supported file
formats with Shiki's Kanagawa Dragon theme, loaded only when reading source. Each
hunk is colored separately on both sides so a change in one side's syntax
does not affect the other. Unsupported or oversized patches stay readable
as plain text; highlighting never changes annotation line numbers or text.

## Files

**Files** is a sibling of **Changes**, under `#/files/<session>/<pane>`.
The optional agent, return comparison, encoded relative path and line live
in the fragment. The comparison only selects where to return: Files always
reads the live worktree. React Activity keeps visited sibling views mounted
but stops their effects while hidden. The tree fetches immediate children
on expansion, retains loaded pages until refresh and mounts just the visible
rows plus an overscan margin. Both the picker and the path filter query the
owning host, including unopened directories. File kind filters are shared by
the tree, picker and search. Opening Filters requests whole-worktree totals
once per refresh; path classification shares a fixture with the Go daemon.
Content queries are debounced;
stopping, replacing or leaving a running search interrupts its Effect and
sends the search ID back to the owning daemon for cancellation.

Both views share file rows, the resizable split, code markup, Shiki,
find controls and gutter interactions. Files uses one numbered sequence,
without patch parsing, diff folds or viewed marks. It renders 2,000 lines
at a time and searches the full returned text. Find reports when navigation
is limited to the first 2,000 matches.

## Annotations

In Text, selecting any part of the rendered reply offers **Annotate** beside
the selection. The waiting-question preview is not part of the reply.
In Changes for an agent's pane, click or tap a diff line to annotate it.
On touch screens and narrow windows, tapping a line reveals a comment
button in the gutter without changing the row height. **Annotate** enables
direct line-number selection on both sides.
The line-number buttons still work by keyboard and let you pick an explicit
side. Clicking unchanged code in unified view uses the worktree side unless
you are extending a range on the before side. Published comparisons use
the published head for unchanged lines. A range stays on one side of one diff
hunk. On narrow screens the editor is a bottom sheet and the draft opens
above the composer. With room, the draft sits beside the source.

Text, file and diff annotations and the message compose one draft per agent in the
current browser tab. The draft survives navigation and Text/Terminal
switches and re-pairing in the same tab, but not reloads. Terminal has no
annotation UI. A source link
shows the selected text or diff lines again if they still match. Diff links
and note counts also require the same comparison key, even if identical
lines occur in a new comparison. The draft keeps the original excerpt.

File source links re-read the selected path and highlight a range only
when the checkout, content fingerprint and excerpt still agree. The draft
retains the original excerpt even when the path is gone. The outgoing
message names the path and live worktree range, not the checkout identity.

Diff annotations retain the original before/after range and use the old
path for the before side of a rename. Send includes the range and PR
provenance without the daemon handle. It appends the excerpts and annotations to one ordinary `agent.send`
message. The draft clears once the
daemon has queued it, and the message then shows above the box from
`agent.queue`, with whatever else waits for that agent. `model/messageQueue.ts`
reads the queue each second for agents on screen and those with messages
waiting. Taking a message back restores its annotations. If the agent leaves
before it goes, the pane's source views show the whole message as undelivered,
without sending it to a replacement agent. If the session still exists, the return link opens it directly.
Text answers still go through the existing answer flow without attachments.
Changes doesn't offer an answer box or send annotations while the agent
waits for an answer.

## Local UI preview

Run `make web-mock` from `pub/muxsy` for a daemon-free preview at
`http://127.0.0.1:5174`. Bun serves the HTML and CSS Modules directly with HMR
off. Refresh the browser after editing CSS or TSX; refreshing resets in-memory
UI state.

For regular development, run `bun run dev` in `pub/muxsy/web` with Go on PATH,
and open the printed loopback URL. The dev-only Go reverse proxy forwards
only `GET /v1/hello` and `GET /v1/noise`, plus HTTP assets under `/_plugins/` and at
`/widget-frame.html`, to `MUXSY_DAEMON` (default `http://127.0.0.1:7323`). The
original Host and Origin reach the daemon, which admits or refuses WebSocket
connections. Both modes require the Host from the printed URL. The Bun frontend
listens on a private local socket, so it cannot bypass that check.

Mock mode disables the daemon proxy and supplies the React app with the
in-memory store in `web/preview/`. It seeds Inbox, Sessions and Automations,
including automation definitions and run history. The Checkout accessibility
session also has sample Changes. The preview simulates marks and
messages, and uses terminal snapshots rather than streams. Automation
controls do not run or change anything in the preview. Reload to reset.
The production page loads the same store lazily for a paired plugin preview
only. Unlike `make web-mock`, that tab gets its plugin build and reports
diagnostics through a live daemon connection. Its sample data and draft
queue reset when the selected build changes.

## Toolchain

The web package owns a frozen Bun install for browser, board and Pi adapter
builds. Nix unpacks integrity-pinned archives from that same lock without
running dependency scripts. After changing the lock, run `bun run nix:deps`
from `web/` to refresh the Nix inputs.

The bundled Pi adapter still targets Node and runs inside Pi. `make web-check`
imports the generated adapter under Node, and the end-to-end Pi fake runs on
Node 24 to load extensions as Pi does. Neither the source build nor the Go
daemon's in-process plugin compiler needs Node.

## Tests

Pure rules are unit tests beside them (`bun run test`). What a person does on the
page is tested end to end in `e2e/web`, in Playwright's Chromium against a
real daemon, tmux server and fake agents
([testing](testing.md)); a behaviour the picker shares is tested on both.
