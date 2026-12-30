# Generative customization: widgets, plugins and a plugin backend

**Status:** Milestones 1–8 implemented through protocol 6.1. See the
[widget guide](../../internal/agentdocs/widgets.md),
[plugin guide](../../internal/agentdocs/plugins.md) and
[backend decision](../adr/0053-plugin-backends-run-in-the-daemon.md).

The decisions below come from a comparison with Pi Roam and bb,
read from their repositories on December 30, 2026. The Go and Lua in this
document is pseudocode.

## Summary

A person should be able to tailor muxsy by asking an agent. Two runtimes
carry that, as [the web extensions spec](web-extensions.md) set out:

- **Session widgets** are the common case. An agent writes an HTML document
  and muxsy shows it in a sandbox.
- **Native plugins** change muxsy itself. They are trusted code.

| Capability | Purpose | Authority |
| --- | --- | --- |
| Widgets | Generate interactive documents on demand | Opaque sandbox; no daemon credentials |
| Widget library | Preserve reusable source separately from live state | User-owned files |
| Plugins | Extend behavior or replace selected presentation | Trusted browser code and daemon-side Lua |
| Authoring tools | Discover, build, inspect and verify | Explicit guides, build reports, measurements and fixture preview |

Use these boundaries for future additions. Prefer another concrete SDK
surface or an existing operation over a new runtime, scheduler, configuration
store or always-running service.

## How protocol 6.1 compares

Compare the shipped HTML feature first, not what arbitrary trusted code could
implement. “Not documented” refers to bb's inline-vis, not to every plugin in
its marketplace. The plugin rows compare the broader extension platforms.

| Capability | muxsy 6.1 | Pi Roam | bb |
| --- | --- | --- | --- |
| Authoring | `widget_open` with HTML and separate JSON data; exact edits by id | Create, write or edit a versioned HTML widget | Inline HTML fence or directive pointing to HTML or Markdown in the workspace or thread storage |
| Placement | At the opening step or below its turn, beside chat, in Widgets, or pinned to Home | A named widget in a place, linked or opened in a pane beside the transcript | In the reply; file previews also open in the sidebar or a tab |
| Sandbox and styling | Opaque origin, HTTPS/WSS, no injected styles or doctype | Opaque origin, HTTPS resources, no injected theme | Opaque origin, remote resources, live theme variables |
| Persistence | Session instance; Home copies include state; library files contain reusable source only | Every HTML version retained, shared state across versions, version navigation | Fences stay with replies; files and adjacent assets can live in the workspace |
| Shared interaction | 1 MiB state, draft mutation over JSON merge patch; click-gated JSON sends and confirmed downloads | 1 MiB state, draft mutation over Chord Delta, ephemeral presence, sends and confirmed downloads | Local scripts; no equivalent shared state, presence or agent-send API documented for inline-vis |
| Agent testing | Reported errors, open frames, execution in a selected frame | Errors, frames and execution, including viewer identity and presence | No equivalent frame testing API documented for inline-vis |
| Limits | 1 MiB HTML, 256 KiB data, 20 prior HTML versions, 1 MiB run result, 4,096-character send | 2 MiB HTML per version, 1 MiB run result, 64 KB send | 5 MiB for a file preview, not a fence limit |
| Trusted UI | Tool cards, fences, answer actions, pages, Home, rows, text completions and attachments, commands, shortcuts, selected view, row and header replacements | Also exposes window chrome, pane layout, settings, mentions and more replaceable components | Also exposes whole composer and list replacements, overlays, content scripts and richer editor controls |
| Backend | Daemon Lua, schema-checked operations, host and Session KV, secrets, HTTP client, signals, MCP tools, instructions, notifications, schedules | TypeScript server and session-worker facets, kinds, stores, roles, tools and prompt contributions | TypeScript server and host APIs, agent tools, storage and databases, RPC, routes, realtime, hooks, services and schedules |
| Authoring and delivery | Guides and tested recipes, SDK types, scaffold, live layout reports, fixture preview, watched local directory, last good build, rollback, disable and browser safe mode | Documentation tools, recipes, scaffold, check and apply, folder/Git/npm sources | Authoring skills, scaffold, SDK test hosts and marketplace |

Sources checked December 30, 2026: Pi Roam's [widget contract](https://github.com/earendil-works/pi/blob/6549fef836a13f6e9e8a073761c809616e5dd19a/apps/roam/plugins/html-widgets/README.md),
[frame bootstrap](https://github.com/earendil-works/pi/blob/6549fef836a13f6e9e8a073761c809616e5dd19a/apps/roam/plugins/html-widgets/frame.ts#L189-L200),
[UI extension points](https://github.com/earendil-works/pi/blob/6549fef836a13f6e9e8a073761c809616e5dd19a/apps/roam/docs/ui-extension-points.md) and
[plugin guide](https://github.com/earendil-works/pi/blob/6549fef836a13f6e9e8a073761c809616e5dd19a/apps/roam/docs/writing-plugins.md); bb's
[inline-vis overview](https://github.com/get-bb/bb/blob/5e65d275f5d2528dc4eae4d23125692ec4908a36/plugins/inline-vis/PLUGIN_OVERVIEW.md),
[inline-vis skill](https://github.com/get-bb/bb/blob/5e65d275f5d2528dc4eae4d23125692ec4908a36/plugins/inline-vis/skills/inline-vis/SKILL.md) and
[plugin authoring references](https://github.com/get-bb/bb/blob/5e65d275f5d2528dc4eae4d23125692ec4908a36/plugins/bb-guide/skills/bb-plugin-authoring/SKILL.md).
For muxsy see the [widget tests](../../e2e/web/extensions_test.go),
[plugin browser tests](../../e2e/web/plugins_test.go) and
[MCP integration test](../../e2e/mcp/plugins_test.go).

## Decisions

1. **Widgets first, plugins next.** Both are in scope.
2. **A widget stays sandboxed.** It gets an opaque origin and no access to
   muxsy, its pairing or its data, as in Pi Roam and bb. Anything that needs
   muxsy's data is a plugin.
3. **A widget may use the network.** Any `https:` resource loads. This
   reverses "no network fetches".
4. **Agents publish plugins directly.** Rollback, disable and safe mode stay
   with a person.
5. **A widget gets no styles from muxsy.** It is a page of its own, shown as
   written, as in Pi Roam. Where Pi Roam and bb differ, muxsy follows Pi
   Roam. The guide teaches an agent to declare `color-scheme: light dark`,
   so the document can respect the browser's color preference.
6. **Widgets gain two placements:** inline in the conversation, and pinned at
   host level.
7. **Plugins gain six surfaces:** conversation rendering, global pages and
   navigation, inbox and session lists, the composer, commands and
   keybindings, and a backend half.
8. **Write new widgets from scratch.** No starter pack. The library is
   user-maintained source under `web.widget_source`, suitable for version
   control. Pinning makes a live copy, not a library entry.
9. **Match Pi Roam's authoring API, not its wire protocol.** Use
   `muxsy.state.change(draft => …)`, `muxsy.state.watch` and `muxsy.data.watch`.
   The frame sends an RFC 7386 merge patch: null deletes a key and arrays
   are replaced whole. There is no whole-state setter or compatibility alias.
10. **Inspect live frames, not cached text.** Use `widget_frames` and
    `widget_run`. No open frame means no live inspection. The interim
    `shown` report is gone; `widget_read` still returns recorded errors.
11. **Use the person's source directories.** Version and distribute them
    outside muxsy. No Git installer, update manager or per-agent skill writes.
    See [ADR 0054](../adr/0054-plugin-authoring-feedback.md) for the preview
    and inspection boundaries and [future features](../future-features.md#generative-customization)
    for work left open.

## Invariants

1. Widget HTML never runs in the paired page, and never holds a credential.
2. A widget's document reaches the browser through the encrypted connection,
   never from a URL of its own.
3. A rejected build keeps the previous selection. A browser that retains an
   earlier view cannot call a different backend generation.
4. A plugin's backend calls what an agent may call over MCP, and no more.
   Trust, pairing, dialog answers, marks and removing a queued message stay
   with a person ([ADR 0013](../adr/0013-agents-have-the-users-rights.md)).
5. A plugin's backend runs on the host it is installed on. It reaches other
   hosts through the same routes a client's call takes
   ([ADR 0006](../adr/0006-calls-run-on-the-owning-host.md)).
6. A secret is resolved in the daemon and never sent to a browser.

## What Noise means for this plan

The page is served over plain HTTP, and every secret, call and terminal byte
travels inside Noise NN on a WebSocket
([ADR 0045](../adr/0045-noise-for-direct-network-connections.md)). Five
consequences follow.

- **Open `https:` for widgets works unchanged.** A page loaded over HTTP may
  load HTTPS resources. A widget's requests go from the browser to the third
  party under ordinary TLS and never pass through the daemon. What a widget
  sends that way leaves muxsy's encrypted channel, which decision 3 accepts.
- **The widget frame is not a secure context**, except on loopback. The page
  is not one either: its Noise handshake runs on a JavaScript library. In a
  widget, `crypto.subtle`, `crypto.randomUUID`, the
  Clipboard API, service workers, the camera and the microphone are missing.
  WebAssembly, workers made from a Blob, canvas, WebGL, `fetch` and WebSockets
  work. The guide for agents must say this. A widget can test
  `isSecureContext` itself.
- **Allow `https:` and `wss:` only, never `http:`.** A dev server on
  `http://localhost` stays unreachable from a widget, as it is in Pi Roam.
  This also keeps widgets working if the page moves to HTTPS later, when
  `http:` requests would be blocked as mixed content.
- **No URL per widget.** Pi Roam serves each widget version from its own
  route. Here such a route would be a plaintext HTTP fetch outside Noise, so
  the document keeps arriving by message on mount (invariant 2). A widget
  therefore has no address a person can open in a tab of its own.
- **A plugin's backend must not serve HTTP routes.** bb gives plugins routes
  on its server. On muxsy's listener they would be plaintext and outside the
  ticket check. A plugin's web half reaches its backend through one daemon
  method inside the encrypted connection instead.

Two existing facts matter more once agents publish plugins:

- Compiled plugin assets are served over HTTP under `/_plugins/`, in the
  clear. A plugin's source must hold no secret, as
  [plugin authoring](../web-plugins.md) already says.
- The page's policy is `connect-src 'self'` and `script-src 'self'`, so a
  plugin's web half cannot call an outside service or load an outside
  script. A plugin that talks to GitHub or Linear needs the backend half to
  make the request. This is why the backend core is ordered early below.

## Milestones

### 1. Brief the agent

Built. [The web page](../architecture/web.md) and the README's Session
widgets section describe the result.

- **Guide.** `docs_list` and `docs_read` over MCP, `docs.list` and
  `docs.read` in the API and `muxsy docs` in the CLI serve the guides embedded
  in `internal/agentdocs`. The index lists sections. A reader can ask for one heading
  or the complete guide. Built-in guides cover widgets, plugins and the
  SDK. Enabled plugins can contribute a README and Markdown topics under `docs/`.
- **No shipped widgets.** Five templates under `muxsy.` IDs were built and
  removed: neither Pi Roam nor bb ships any. An agent writes each new widget.
  The library stays what it was: widgets a person chose to keep, as files
  they version with their configuration. An agent that opens one may give it
  a title of its own.

`e2e/web` opens every example the guide gives and checks that each draws,
acts and reports no error.

### 2. Open the widget, sandbox intact

- **Built:** the frame's policy
  ([ADR 0052](../adr/0052-a-widget-may-use-the-network.md)) is:

  ```text
  sandbox allow-scripts; default-src 'none';
  script-src 'unsafe-inline' 'unsafe-eval' 'wasm-unsafe-eval' https:;
  style-src 'unsafe-inline' https:; img-src data: blob: https:;
  font-src data: https:; media-src data: blob: https:;
  connect-src https: wss:; worker-src blob:;
  form-action 'none'; base-uri 'none'; frame-ancestors 'self'
  ```

- **Built:** state changes by key, in Pi Roam's shape.
  `muxsy.state.change((draft) => …)` runs on a copy and sends the difference
  as a JSON merge patch (RFC 7386), shown at once and taken back when
  refused. `muxsy.state.watch` and `muxsy.data.watch` replaced `onSnapshot`,
  and the whole-state `setState` is gone, with its daemon path. `widget_state`
  merges a patch for an agent. The state limit is 1 MiB. A Session holds up to eight widgets;
  the host's Home has a separate 12 MiB aggregate limit.
- **Built:** `muxsy.send(value)` takes any JSON value and sends it as JSON
  text. The click rule of
  [ADR 0043](../adr/0043-a-click-in-a-widget-sends.md) is unchanged.
- **Built:** the last twenty versions of a widget's HTML are kept, and
  `widget_read` with a `revision` answers the HTML it had.
- **Built:** `muxsy.download(blob, name)` offers a file. The page asks the
  person first, with its name and size, and makes the download itself.
- **Built:** `widget_frames` lists the browser frames that have a widget
  open, and `widget_run` runs an agent's code in one and answers what it
  returned. Each mounted frame holds a `widget.attend` call, which is both
  how the daemon knows the frame is open and how it hands over code. An
  interim `shown` on `widget_read` was removed once these existed.

### 3. Widget placement

Built. Both are browser-only, and the
[client parity checklist](../client-parity.md) says so.

- **Inline.** The opening `widget_open` result identifies the step. Without
  that result the conversation uses the opening timestamp to place the
  widget under its turn. A copy shown beside the chat is not repeated.
- **Pinned.** **Pin to Home** copies a widget to the host's Home page, where
  it outlives its Session in the `pinned_widgets` table
  ([ADR 0024](../adr/0024-state-lives-in-sqlite-behind-repositories.md)). The
  agent identity that made it can inspect, revise and test the pinned copy
  by id. A message from the copy can wake that identity.

### 4. Plugins agents can build

Built.

- **Status.** `plugin_list` answers each plugin's builds, its last build
  problem with file and line, and under `errors` what the running build hit
  in a browser: a failed load, a refused registration, a view that threw. The
  page reports those with `web.plugin_report`.
- **Scaffold.** `plugin_new` and `muxsy plugins new ID TITLE` write a
  plugin's starting files into the trusted directory. A test builds them
  with the daemon's own compiler.
- **Guide.** `docs_read` with `plugins` teaches the loop, the contribution
  fields, what the SDK gives and the rules the build enforces.
- **Trust.** An agent may publish; only a local person selects a build
  ([ADR 0040](../adr/0040-web-plugin-trust.md), as amended).
- **Types.** The page build emits the SDK reference and complete TypeScript
  declarations for `docs_read`. `muxsy plugins types` prints the latter.

### 5. Plugin surfaces

Built. Browser tests install a plugin into the daemon's watched directory.
MCP tests exercise changes while a client stays connected.

| Step | Surface |
| --- | --- |
| 5a | Conversation tool cards with recorded arguments and results, code fences, answer actions |
| 5b | Lua operations, plugin and Session storage, settings, secret references, outbound requests and signals |
| 5c | Global pages, navigation entries and Home tiles |
| 5d | Inbox and Session badges and actions |
| 5e | Composer controls, menus and suggestions |
| 5f | Command palette and plugin shortcuts |
| 5g | Dynamic MCP tools and instructions, event notifications and automation schedules |

### 6. Verify an edit

A paired tab reports bounded geometry and counts for the loaded build.
A second tab can load one plugin against fixture Sessions and operation
results. The same `plugin_list` distinguishes live and preview measurements.
No agent control of a paired tab. Browser automation remains optional.

### 7. Author and discover

The embedded plugin guide includes recipes compiled by the daemon's tests.
Enabled plugins contribute a README and short Markdown guides. Settings
explains the declared schema and gives a Lua example without saving anything.
Widget discovery now separates the index, document and state so larger
documents need not travel together or on each state change.

### 8. Replace presentation and edit drafts

Replace the contents of Inbox or Session rows and Session, turn or Home
headers with access to the original. The host keeps navigation, selection,
drafts and delivery. Synchronous `@` providers, selection edits and explicit
text attachments leave an ordinary message for the person to review.

## The plugin backend

### Where it lives

A plugin directory may hold a backend beside its web entry:

```text
example.reviews/
  plugin.json     {"id":"example.reviews","sdk":1,"entry":"index.ts","backend":"backend.lua"}
  index.ts        the web half, built by the daemon as today
  backend.lua     the backend half, run in the daemon
  README.md       listed by docs_list for agents
```

Either half is optional. One generation holds both, so the contract between
them cannot skew, and rollback and disable act on both.

The backend is trusted code, as the web half is
([ADR 0040](../adr/0040-web-plugin-trust.md)). The runtime bounds handler deadlines and concurrent calls. It does not limit what it may do: `run_command` runs any
command as the user.

### What a plugin registers

Registration happens once, while the file loads. The daemon collects a whole
generation before any of it is live, as the web registry does.

| Registration | What it is | bb | Pi Roam | muxsy before 6.0 |
| --- | --- | --- | --- | --- |
| `operation(name, spec, fn)` | A named call with JSON in and out, checked against a schema. Called by the web half, the CLI and automations | `rpc.register` | a kind's methods | none |
| `tool(name, spec, fn)` | A tool agents get through `muxsy agent mcp` | `agents.registerTool` | `switchedTools` | static tools; the server already announces list changes |
| `on(event, fn)` | React after a moment, without a veto | `events.on`, `hooks.on` | events, gates | `hook.Event`, from init.lua only |
| `schedule(name, when, fn)` | Timed work with a cap, a failure pause and run history | `background.schedule` | a timer opened with `self.open(start, stop)` | the automations engine |
| `instructions(text)` | A short block added to what agents are told | `contributeInstructions` | prompt sections | one static string |
| `dispose(fn)` | Cleanup when the generation is replaced | `onDispose` | the `stop` of `self.open(start, stop)` | none |

### What a plugin is handed

These are the providers. The daemon implements each one and hands the set to
the runtime for one generation of one plugin.

| Handle | Gives the plugin | bb | Pi Roam | muxsy before 6.0 | Implementation |
| --- | --- | --- | --- | --- | --- |
| `id`, `log` | Its identity, and a log shown by `plugin_list` | `pluginId`, `log` | names from `plugin()` | build status only | a bounded log per plugin |
| `settings` | Values a person declares in init.lua under the plugin's id, decoded against a shape the plugin declares | `settings.define` | kind fields, `pi.json` values | `hook.Setting`, `ui_config` | a `plugins` setting keyed by id |
| `secrets` | A value named by reference (`$NAME` or `!command`), resolved in the daemon | secret settings | the vault | none | a resolver |
| `store` | Key and value rows of its own, scoped to the host or to one Session | `storage.kv`, `database` | `store.ts` tables | none | a repository and a migration |
| `muxsy` | Read and act on sessions, agents, sends, worktrees and widgets | `sdk` | sessions and things | `program.Functions`, eight functions | more functions; calls recorded as the plugin's |
| `run_command` | A command on this host | a host entry | machines | exists | reuse |
| `http` | A request to an outside service, made by the daemon | Node's `fetch` | requests from a machine | none | a bounded client |
| `publish` | A passing signal to open pages | `realtime.publish` | events to holders | events for sessions only | a `plugin.signal` event |
| `status` | "Needs configuration", with what to set | `status` | none found | none | a field in `plugin_list` |

`settings` follows [ADR 0044](../adr/0044-declare-settings-and-store-references.md):
a person or an agent edits init.lua, and muxsy never writes it. The web half
reads the same values through the daemon, without the secrets.

`store` rows scoped to a Session are deleted when the Session is removed.
Pi Roam leaves that to each plugin and lists it among its pitfalls.

`publish` carries a signal, not data. The page asks an operation for what
changed.

### Not provided, and why

- **HTTP routes.** Plaintext and outside pairing on this listener.
- **Long-running services.** A Lua call is bounded by a deadline, and a state
  is not kept between calls. Use `schedule` and `on`.
- **A SQL database per plugin.** Key and value rows first. Add tables when a
  plugin needs a query the rows cannot answer.
- **New agents, multiplexers, forges or stores.** Those are Go
  [extension seams](../architecture/seams.md), with contracts a plugin
  cannot meet.
- **What only a person does** (invariant 4).

### The seam in the daemon

[ADR 0053](../adr/0053-plugin-backends-run-in-the-daemon.md) defines the runtime seam. It is narrow on
purpose: a runtime evaluates source against a host, reports what was
registered as data, and calls one named handler with JSON. Routing,
schema checks, audit, limits, scheduling and MCP exposure are the daemon's,
written once for every runtime.

```go
package plugins // internal/plugins

// Host is what one generation of one plugin may reach. Each field is a
// port the daemon implements.
type Host struct {
    ID       ID
    Log      Log
    Settings Settings   // decoded from init.lua
    Secrets  Secrets
    Store    Store      // rows of this plugin only
    Muxsy    Functions  // program.Functions, extended
    Commands command.Runner
    HTTP     Fetcher
    Signals  Publisher
}

// Runtime is the seam: one implementation per language.
type Runtime interface {
    // Load evaluates source against host. It must start no work.
    Load(ctx context.Context, source Source, host Host) (Backend, error)
}

type Backend interface {
    // Registered is what the source declared, as data.
    Registered() Registrations
    // Call runs one handler. caller says who asked: a paired browser,
    // an agent, the scheduler or an event.
    Call(ctx context.Context, kind Kind, name string, in json.RawMessage, caller Caller) (json.RawMessage, error)
    Close() error
}

type Registrations struct {
    Operations   []Operation // name, input and output schemas
    Tools        []Tool      // name, description, input schema
    Events       []string    // notification names
    Schedules    []Schedule  // name and when, as an automation's
    Instructions string
}
```

`Functions` grows from the automations' list rather than starting a second
one. A plugin and an automation program then reach the daemon the same way,
and the daemon calls its own routes for both (`callRoute`).

The runtime is Lua, on `internal/luavm`: the daemon already runs init.lua
and automation programs there, and a JavaScript engine in the daemon would
need a strong reason. Every handle above already has a pattern there: `run_command`, the pooled states, the per-call deadline
and the generated editor types
([ADR 0014](../adr/0014-lua-config-runs-in-the-daemon.md)).

```lua
-- example.reviews/backend.lua
local plugin = ...

plugin.operation("open", {
  input = { type = "object", properties = { repo = { type = "string" } }, required = { "repo" } },
}, function(input, caller)
  local cached = plugin.store.get("open:" .. input.repo)
  if cached then return cached end
  local answer = plugin.http.get("https://api.example.com/reviews?repo=" .. input.repo, {
    headers = { authorization = "Bearer " .. plugin.secrets.get("token") },
  })
  plugin.store.set("open:" .. input.repo, answer.json)
  return answer.json
end)

plugin.tool("review_status", {
  description = "The open reviews of a repo.",
  input = { type = "object", properties = { repo = { type = "string" } } },
}, function(input, caller) --[[ caller.agent is who asked ]] end)

plugin.on("agent.settled", function(ev)
  plugin.publish("changed")
end)

plugin.schedule("refresh", { every = "5m" }, function(occ) end)
```

### Calls, identity and hosts

- **From the page:** `plugin.call {plugin, operation, params}` is a new
  daemon method inside the encrypted connection. The SDK wraps it. It runs on
  the serving host, where the plugin is installed.
- **From an agent:** the MCP server reads `plugin.tools` from its local
  daemon and registers each as `<id with . as __>__<name>`. The handler is
  told which agent called. init.lua can switch a plugin's tools off.
- **From the plugin:** a `muxsy` function is routed as a client's call is,
  so `mac/review` reaches the other host. The audit log and the envelope a
  receiving agent reads name the plugin.
- **Events** are this host's. A plugin installed on one host does not hear
  another host's agents settle; install it there too, or read them with
  `muxsy.agents`.

### Lifecycle and limits

A changed backend is loaded as a candidate. If loading fails, the active
generation keeps serving and `plugin_list` shows the error. If it loads, new calls use the new generation and the old one drains
in-flight calls before running `dispose` and closing. Disable and rollback do the same
without a candidate.

Starting limits, to tune against real plugins: 10 s for an operation or a
tool, an event's own timeout, 256 KiB for a stored value, 1 MiB for a call's
input or output, 8 MiB for an outbound response, and a plugin's schedules
under the automations' cap of 20 runs an hour.

## What changes on record

- [ADR 0053](../adr/0053-plugin-backends-run-in-the-daemon.md) for the plugin backend seam.
- An amendment to [ADR 0040](../adr/0040-web-plugin-trust.md) that agents
  may publish plugins. Widgets on the network are
  [ADR 0052](../adr/0052-a-widget-may-use-the-network.md).
- The MCP instructions and `api.WidgetOpenParams` describe HTTPS access
  inside the sandbox and direct agents to the widget guide.
- A row in [`parity_test.go`](../../cmd/muxsy/parity_test.go) for each new
  method, and a changed one for `web.plugins`.
- `api.Current` and `PROTOCOL`, with [the API reference](../api.md).
- The README's Session widgets section, [the web page](../architecture/web.md),
  [plugin authoring](../web-plugins.md), [seams](../architecture/seams.md),
  [the store](../architecture/store.md), `CONTEXT.md` and the
  [client parity checklist](../client-parity.md).

## Test plan

Follow [Choosing a test](../architecture/testing.md#choosing-a-test).

| Promise | Where it is checked |
| --- | --- |
| A widget on the network still cannot read the page's storage or reach `/v1/` | `e2e/web`, with a real second origin |
| A state change by key from two frames keeps both | the state repository's test, then `e2e/web` with two browser contexts |
| A failed backend load keeps the last generation serving | `internal/plugins/luaplugin` and `e2e/mcp` with a real source directory |
| A plugin's call is recorded as the plugin's, and a person-only method is refused | `e2e/mcp`, checking audit entries and refusal of `agent.mark` |
| A plugin tool appears to an agent and disappears on disable | `e2e/mcp`, with the tools golden file |
| Session-scoped rows go with their Session | the store repository's test |
| A second runtime would pass | `plugintest.Contract`, run against Lua |

## Open questions

- **Types across the two halves.** Pi Roam and bb write both halves in
  TypeScript and share the contract's types. Here the backend is Lua, so an
  operation's schema is the contract. `muxsy plugins types` could write a
  TypeScript type for each declared schema.
- **Schemas for widget data.** A plugin could declare the shape of the widget
  data it renders, checked at `widget_open`. That removes the cost
  [ADR 0047](../adr/0047-a-walkthrough-is-a-widget-that-points-at-lines.md)
  accepted.
- **A broker for widgets.** Letting a widget call the daemon through the
  page, with an agent's reach, would go beyond both Pi Roam and bb. It was
  set aside in favor of matching them.
- **The native apps.** Every frame in a web view can reach the app's bridge
  ([ADR 0050](../adr/0050-native-apps-open-the-daemons-page.md)). The ADR
  says each message carries a token only the page holds. Check that on each
  platform with a widget that loads an outside script.
