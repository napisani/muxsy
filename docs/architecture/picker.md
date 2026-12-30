# The picker

`muxsy tui [inbox|automations|create]` is the session picker, a Bubble Tea program dotfiles opens in a
tmux popup (`prefix f`). It is a client of the local daemon like any other
([ADR 0002](../adr/0002-clients-require-the-daemon.md)): it lists every host's
sessions, switches you to one, and creates, removes, previews and messages
them, all through the API. See [Picker controls](../user-guide.md#picker-controls)
for keybindings.

## Core and view

```mermaid
flowchart LR
  feed["feed: events.subscribe<br/>→ apiclient.Mirror"] --> |"core.Event (list changed)"| model
  subgraph view["internal/ui/picker (Bubble Tea)"]
    model["Model: Update / View"]
  end
  subgraph core["internal/ui/picker/core"]
    c["Core: entries, filter, sort, modes,<br/>actions, operations in flight"]
  end
  model --> |"keys → Keymap → Action"| c
  c --> |"Task (runs anywhere)"| daemon["core.Daemon<br/>(over apiclient)"]
  daemon --> |"typed Event"| model
  model --> |"Apply(event)"| c
```

- **The core** (`internal/ui/picker/core`) is the picker's workflow,
  independent of any terminal library. It decides which entries are listed and
  in what order, which screen shows and which dialog is open over it (so which
  mode keys are read in), and what every action does. It reaches
  the daemon only through its `Daemon` interface, which `daemonAPI` implements
  over `apiclient`, and `coretest` implements in memory for tests.
- **Operations.** A method that starts an operation (switch, removal,
  enrichment, preview, reply, create) records it as in flight and returns a
  `Task`. Running the Task, on any goroutine, does the work and yields a typed
  `Event`. The view hands each event to `Core.Apply` on its own goroutine, then
  runs the `Task` `Core.FollowUp` says the event leads to, if any. Only
  `Apply` and the starting methods change state, so tasks run concurrently
  with each other and with reads.
- **The view** (`internal/ui/picker`) is the Bubble Tea model: it maps keys
  through the core's `Keymap` to named actions in the core's `Mode`, draws the
  core's state with the styles from `theme`, renders replies as markdown off
  the input loop, and keeps what is only drawing: the filters' text, cursors,
  scrolling and the footer's messages.

Automations groups rows by host, with the daemon's own host first. The
picker resolves `local` to the daemon's name for grouping and search.
The cursor tracks a qualified address, not a heading. The selected automation's
history feeds the scaled automation bars or agent-time and token
sparklines, and the Runs list. The picker draws eighth-cell steps with
ntcharts block runes. Both plots inspect one run ID; the newest follows
incoming runs until the user selects an earlier one.

`core/actions.go` declares every action. Keys map to action names per mode:
`insert`, `normal`, `category-chooser`, `facets` (the filter menu, `f`),
`label` (the label prompt, `L`), `create-form`, `fork-form`, `reply`, `answer`, `confirm` and
`help`, and `automations` and `automation-filter` on the automations screen
(`a`), which has its own filter, selection and detail box, and `inbox` and
`inbox-filter` on the inbox (`I`). Over the Sessions list the
picker is in `insert`, typing into the search, where
it opens, or `normal`, where single keys are commands; `Esc` and `/` move
between them, and the dialogs open from `normal` and return to it. Each screen
keeps its own mode when you switch away and back. When dialogs stack, the
first of create form, fork form, help, confirm, category chooser, answer and
reply takes the keys (`Core.Mode`). The fork form (`core/fork.go`, `F`) forks
the agent a reply would reach; it ends as the create form does, switching to
the new session. An `Alt` key neither binds is an `Esc` and that key, which
tmux merges when they come within its escape-time.

The create form (`core/createform.go`) takes one Name. For a worktree it
passes Name as the branch to `worktree.create` and leaves the worktree and
session naming to the daemon. Otherwise Name is the session name. With a
repo selected, **Start from** accepts a branch (local or on `origin`) or a
review's number or address for that repo. **New session** calls
`repo.open` to reuse a matching checkout or make a separate worktree without
switching another checkout. **New worktree** branches off the source tip
without tracking it; the named branch must not already exist. A source
checkout's warnings appear in a confirmation view before switching. The
create flow (`core/createflow.go`) owns the open form and what it has asked
the daemon: each host's repos and agents, and the chosen agent's models. It
takes only the open form's answers, so a form reopened or closed refuses an
earlier one's late answers; the core keeps only its busy rules.

New, Fork, and Reply use the same `Prompt` editor and skill suggestions.
Typing `/` at a word boundary asks `agent.skills` once for that prompt's
recipient. New uses the selected host, agent kind, and repo or home; Fork
and Reply use the original agent's pane. The core ignores superseded lookups
and matches any part of a name without regard to case. It keeps catalog
order within each group (exact, prefix, other) and shows the first five
results across all groups. `Tab`
inserts the native command and a space. Enter still submits the draft.

Sessions uses `core.FailedPanes` to scope the recovery menu to the selected
session or window. Each choice captures the original launch and pane IDs;
a feed update cannot retarget an open menu. `Core.Recover` runs the selected
action as a tracked operation.

## Data in and out

- **The session list.** On open, the picker subscribes to events and keeps an
  `apiclient.Mirror` of the list, so it updates as sessions change on any
  host. The feed retries a lost connection and tells the picker if an
  attempt fails. After reconnecting it publishes the synchronized list,
  whether the daemon sent a new snapshot or resumed by sequence
  number.
- **Window names.** tmux names a window after its active pane's program,
  which for Pi is its runtime, `node`. A window still named that, and a
  pane's program, show the kind of the agent in the pane when the list has
  one (`present.WindowName`, `present.PaneProgram`); a window someone named
  keeps its name. The web page shows them the same way, from one fixture
  (`internal/ui/present/testdata/windows.json`).
- **Its own settings.** Sort order, the category it last showed, quick-jump
  tags, preview toggles, and each list's facet filter and grouping live in the daemon under the client name
  `picker` (`ui.get`/`ui.set`), so they persist from one open to the next.
  On open or reconnect, the picker applies the supported values from
  `ui.config` over its remembered state without saving those values back.
  The configured theme is view-only: it selects both picker styles and the
  reply's Markdown and syntax colors. Changing it discards cached reply renders.
- **Changes.** The local daemon resolves the selected live pane and optional
  agent conversation. With `diff_comparisons` the picker holds the chosen
  session and pane while the comparison menu is open. The daemon uses the
  web resolver at handoff, not the cached PR decoration. The picker checks
  the protocol and both endpoints before lending its terminal to the
  configured command. Legacy commands get the worktree with a literal
  `HEAD` as before. Closing the viewer resumes the same picker.
- **Removal.** When the popup loses its original session, `session.remove`
  returns its resolved local client. Later switches and removals address that
  terminal directly. A successful removal that leaves no search matches clears
  the search.
- **Enrichment.** Selection lazily calls `session.enrich`. `metadata.refresh`
  requests one daemon-wide pass (`session.refresh_metadata`) regardless of
  filter or category. The picker ignores older lazy replies and applies the
  batch by host, session ID and short ID. A local answer overrides unchanged
  snapshot metadata only until the feed reports a change for that session.
  This lets another client's refresh update an open picker or clear an old PR.
- **The preview** reads the selected entry's active pane (`session.preview`)
  every second, or the agent's conversation (`agent.history`, else its last reply and why) every 2 s when the
  reply view is on.
- **Replies.** `agent.reply` (`r`) types a message for the entry's agent
  and follows the send through `agent.send_status` until it is delivered, held
  or failed. A reply stays addressed to the agent the editor opened for;
  a changed target refuses the send. A failed draft comes back only for
  its original recipient.
- **Answers.** `r` on an agent that waits (`awaiting_approval`,
  `awaiting_input`, `blocked`) opens answer mode instead (`core/answer.go`):
  the answer view takes the popup instead of sharing space with the list.
  It wraps the pane's screen (`agent.read` with colors); `Ctrl-u` / `Ctrl-d`
  page through it locally. Keys sent to the agent go through `agent.input`,
  one at a time, each naming the hash the one before it returned; keys
  pressed meanwhile queue. An input that changes the screen returns the
  view to its newest lines. A refused
  key, for a screen that moved on, drops the queue and shows the screen now.
  The box refreshes every second for show only, so a key never names a
  screen the person may not have taken in. Answer mode ends on `Ctrl-]`, on
  any other refusal, and when the list says the agent waits on nothing.
- **The inbox.** `I` lists `core.Inbox()`, `present.Inbox` over the list's
  sessions and agents, kept until the list changes, so it needs no call of its
  own and follows the list's events. It is another list over the same view: its
  selection is the agent's address, and `selectedEntry` answers with an `Entry`
  that names the agent's pane (`Entry.Pane`) as well as its window, so the
  preview box, replies and answers work as on the sessions screen, and go to
  that agent when a split window holds several. The terminal preview of such an
  entry reads the agent's own screen (`agent.read` with colors), not the
  window's active pane. `e`, `d`, `z` and `p` call `agent.mark`
  (`core.MarkAgent`): `seen` through the `returned_at` the row showed, and each
  other key undone by itself, told from the marks the agent carries (`settled_at`,
  `snoozed_until`, `pinned`) rather than the status shown, which a settle can
  cover. `E` and `D` snapshot the matching unread and failed results for seen
  and settle, with idle agents included for settle. They never toggle. Each
  mark carries the row's `returned_at`; up to four run at once and the footer
  reports successes and failures.
  A second mark for an agent is refused until the first answers, and the
  answer carries the agent's new attention, which the core shows at once, ahead
  of the daemon's list change. `S` switches (`core.OpenAgent`); on another host
  it then marks every agent the window shows seen, as the daemon does on its own
  host, since a daemon cannot tell a person from a forwarded call
  ([ADR 0027](../adr/0027-only-a-person-marks-an-agent.md)). Those marks share
  three seconds; one that fails leaves the picker open with a warning
  (`SwitchFinished.Warning`), the client having switched. Snoozed and settled
  agents are folded away until `H`. `c` opens the shared create form over
  the Inbox, even without a selected agent. The Inbox keeps its own query and uses
  the Sessions search line and the same search (`present/search.go`); narrowing the list
  does not change its group order or unfold agents. Grouping by a facet
  (`b`) subdivides each attention section in the facet's order; by category,
  configured order, with agents of no visible session last. Empty assignments
  go under the first category and missing names under Uncategorized, as in
  Sessions. The chooser only offers declared names and closes if the
  configured order changes. An agent from a host
  older than protocol 3.11 has no attention: it is listed by its state and
  cannot be marked.
  Under the list, the preview gets the rows the list leaves: the inbox takes up
  to two thirds (the sessions' list, half). From 120 columns
  (`besideWidth`) the preview sits beside the list instead, at its full
  height, the list taking 45% of the width. The line under the title says how many agents are above and
  below the page, so a long inbox is never taken for the whole of it.
- **Actions.** Switch, create, remove, recategorize and alert-clearing are
  ordinary API calls. A switch to another host goes through that host's
  window ([hosts.md](hosts.md#host-windows)).

## Facets

`core/facets.go` keeps each list's chosen values and grouping, and
`present.Facets` applies the daemon's definitions
([ADR 0046](../adr/0046-facets-filter-and-group-every-list.md)). The tabs are
the category facet's values and the Inbox's sections the state facet's. A mark
or lookup shown before the daemon's next list updates its facet too
(`present.WithFacet`). The category tabs choose first, then the chosen values, then the search. A grouped list draws
each group under a heading, and a row with two values under both, so the
selection is a row and its group.

## Shown the same everywhere

`internal/ui/present` is how every client shows the daemon's facts: an agent's
state as an icon and text, a session's name across hosts, which session shows
an agent's pane (`present.Place`, `present.AgentsIn`: a pane is known by its
host and id together, since tmux pane ids repeat across hosts), recent
ordering, and text made safe for a terminal (`present.Colors` keeps only color
escapes from a captured screen). The picker, the CLI and the MCP server share
it, so they agree.

## Tests

The core is unit tested through `coretest`. The view is tested on rendered
screens with escape sequences stripped. The whole picker is tested end to end
in a real terminal over a real tmux (`e2e/picker`); see
[testing.md](testing.md).
