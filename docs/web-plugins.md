# Native web plugins

A plugin has **all the authority of the paired page**, including access to
the pairing. A Lua backend can **run commands as the daemon user**.
Browser safe mode does not stop backend work. Keep the trusted source root separate from checkouts, shared
folders, templates and generated HTML. Never put secrets in the source:
like the web UI, compiled assets are served by the web listener. For
untrusted content use [Session widgets](../README.md#session-widgets).

## Set up the serving host

The daemon builds plugins itself, so there is nothing else to install. Make
the directory, add it to the host's `init.lua` (preserve your other settings)
and restart the daemon once. You do not need a restart or approval for each edit.

```lua
capabilities = { web = true }
web = { default_web_ui = true, plugin_source = "~/.config/muxsy/plugins" }
```

## Make a plugin

`muxsy plugins new example.demo Demo` starts a view and a Lua backend.
Try `muxsy plugins call example.demo status`. An agent does the same with
`plugin_new`. For a web-only plugin, use the files below instead. Agents read
[their own guide](../internal/agentdocs/plugins.md) with `docs_read`. An
agent may write and publish a plugin; rolling one back or disabling it stays
with you ([ADR 0040](adr/0040-web-plugin-trust.md)).

Create `example.demo/plugin.json` in that directory:

```json
{"id":"example.demo","sdk":1,"entry":"index.ts"}
```

In `example.demo/index.ts`:

```ts
import type { Plugin } from "@muxsy/sdk";
import { Demo } from "./Demo.tsx";

export default {
  id: "example.demo", sdk: 1,
  view: { title: "Demo", render: Demo },
} satisfies Plugin;
```

In `example.demo/Demo.tsx`:

```tsx
import type { ViewProps } from "@muxsy/sdk";

export function Demo({ session }: ViewProps) {
  return <p>Reading {session.name}</p>;
}
```

Open the Session and choose **More → Demo**. It opens in the session's own
frame, where **Text** or **Terminal** shows the chat beside any view
on a wide screen. The `wide` prop says whether there is room for a list and two
columns of code. Add a selection action, replace a part with access to its original,
or use two readers together as in [review-tools](../web/examples/review-tools/).
The `muxsy.changes/review` part is the whole of Changes under its heading; pass a
`guide` to lead a reader through it with your own steps and notes.
The [SDK](../web/extensions/sdk.ts) and [contracts](../web/extensions/contracts.ts)
define the interfaces. Add an editor path alias for `@muxsy/sdk` to that
SDK to typecheck locally. The daemon does not check types.

## Verify a change

In **Settings → Web plugins**, compare the selected and loaded digests.
Open **Preview with sample data** to try that plugin with fixture Sessions,
agents and files. This is the same application, not an unpublished staging
area. Saves still update live tabs and the backend. A preview operation uses
the plugin's `preview` map and fails if the operation is missing. The tab
still uses the real pairing to load the build and report diagnostics.

Navigate to the plugin surface and run `muxsy plugins` (agents: `plugin_list`).
Compare `layouts` at phone and desktop widths. Look for a visible mount,
reasonable dimensions and expected controls. Overflow can be intentional.
Measurements expire after 15 seconds. A missing report or a loaded digest
alone says nothing about appearance. The report contains geometry and counts,
not screenshots or content. Error reports are separate: don't throw secrets.
No Playwright, Chromium installation or source checkout is needed.

Run `muxsy docs --section Recipes plugins` for two complete examples.
Use `replace` with `Original` to wrap a row or header, not a new router.
The host link still owns each row. Composer `complete` providers answer
`@` tokens; selection edits and contextual attachments are visible plain
text, not hidden instructions or automatic sends.

## Read and act

A plugin can do what the page can, without a change to muxsy:

- `useDaemon()` is live state: sessions, agents, settings and the connection.
- `useDaemonStore().call(method, params, schema)` makes any [daemon call](api.md)
  a paired browser may make. `Method` and the reply schemas are exported too.
- `useAnnotationDrafts()` reads and edits the message to each agent. Its
  `post(address, text, { via: "My plugin" })` queues one without touching the
  person's draft, and `useQueue(address)` follows what waits. Post from a click
  whose label says what it sends.
- `useWidgets(session)` follows the Session's [widgets](../README.md#session-widgets).
  An agent can hand a plugin structured input in a widget's `data`. Decode it.
- `useSessionChoice(sessionKey(session), "example.demo.tab")` and
  `useSessionSwitch` keep a choice for each session in this browser, so the view
  reopens as it was left.

Start calls in an event or a mounted effect, with `useRunEffect` or `mountEffect`:

```tsx
import { Effect } from "effect";
import { Method, sessionPreviewSchema, useDaemonStore, useRunEffect, type ViewProps } from "@muxsy/sdk";

export function Peek({ session, target }: ViewProps) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const params = { host: session.host, session: session.short_id ?? session.id, pane: target.pane };

  return <button onClick={() => run(store.call(Method.preview, params, sessionPreviewSchema).pipe(
    Effect.match({ onSuccess: ({ screen }) => console.log(screen), onFailure: ({ message }) => console.log(message) }),
  ))}>Peek</button>;
}
```

These follow muxsy's own contracts, so typecheck your plugins after upgrading
it. Only a new place in the page to put something needs a change to muxsy.

## Extend the page or run a backend

The [plugin guide](../internal/agentdocs/plugins.md) lists all contribution
fields and shows a Lua operation, tool, event and schedule. Read it with
`muxsy docs plugins`. Use `muxsy docs sdk` for this build's exports and
`muxsy plugins types > muxsy.d.ts` outside the watched directory to get the
complete declarations. Include the file in a TypeScript project with React
and Effect types. The daemon compiles TypeScript; it does not typecheck it.

Add `"backend":"backend.lua"` to the manifest to load Lua. For a backend
only, omit `entry`. The two halves share a generation. Pass the plugin id
to `usePluginBackend` to call operations on the serving daemon over the
encrypted connection. If your page cannot load an update and keeps the
previous view, its calls to a newer backend will fail. Check `muxsy plugins`
for the active build, browser reports, configuration problems and backend
logs. [ADR 0053](adr/0053-plugin-backends-run-in-the-daemon.md) explains
the trust and lifecycle rules.

## Package rules

Use a flat directory per namespaced ID. Import local .ts, .tsx and
self-contained .module.css files with explicit extensions. CSS modules support
local `@import` and `composes` references, but not `:import(...)` or `@value`.
Only react, react/jsx-runtime, effect and @muxsy/sdk are shared from the page; importing
anything else, or a name this muxsy's SDK lacks, fails the build. Use ESM
imports instead of CommonJS `require()` calls, even for local files. A dynamic
import is allowed if it bundles completely, such as `import("./helper.ts")`.
If two `export *` statements re-export different bindings under the same name,
the build fails even if nobody imports that name. Use an explicit named
re-export to choose the binding. The compiler substitutes `"production"` for
`process.env.NODE_ENV`, `false` for `import.meta.env.DEV`, and `true` for
`import.meta.env.PROD`. Other `import.meta` expressions are not supported.
The daemon rejects imports the browser would still have to resolve and keeps
the last good build selected on failure. No install hooks, nested source directories,
symlinks or package scripts. Use a separate Git repository rooted above the
plugin directories. Hidden files, `*.test.*`, README.md and the optional
`docs/` directory are excluded from builds. For an enabled plugin,
`muxsy docs ID` reads its current README, and `muxsy docs ID/topic` reads
`docs/topic.md`. See [guide limits](../internal/agentdocs/plugins.md#plugin-documentation).
Keep
plugins under 128 files and 2 MiB each. Do not start work at import time. Scope
effects to mounts and return cleanup functions; an error boundary cannot undo
arbitrary script effects.

## Install the reference packages

The standard build ships Files, Changes, Guide and Annotated diff. To test or
deploy without them, run `cd web && bun run build --mode unbundled`, then
build muxsy from its root with `go build -tags=muxsy_unbundled ./cmd/muxsy`.
After starting that daemon with the configuration above, copy these packages
from the muxsy source root into the trusted directory:

```sh
plugins="$HOME/.config/muxsy/plugins"
cp -R web/plugins/files "$plugins/muxsy.files"
cp -R web/plugins/changes "$plugins/muxsy.changes"
cp -R web/examples/review-tools "$plugins/example.review-tools"
```

Guide and Annotated diff share one directory and come only with the standard
build. On a standard build, copy only review-tools. The package directory must
match the ID in plugin.json. Use `make test-web-plugins` for the automated
version in private sandboxes. It leaves the regular embedded build alone.
`make e2e` runs this suite alongside the standard browser tests.

## Inspect and recover

The daemon checks the directory every second and builds what changed. A
failed build waits for the next edit. If a selected backend times out
loading, the watcher retries it once after two seconds. Earlier builds can
keep serving only under unchanged configuration. `muxsy plugins` prints JSON, with
what each running build hit in a paired browser under `errors`: a module
that failed to load, a refused registration, a view that threw. Settings
shows selected vs loaded builds, and the file and line of a build error.
Build or validation failures keep the last artifact;
a module that fails to import or register leaves the browser's last working
registration in place. Roll back such an edit even if the old view still
works in your current tab. Open `/?safe=1#/settings` to bypass user modules.

```sh
muxsy plugins rollback example.demo
muxsy plugins disable example.demo
muxsy plugins enable example.demo
```

These local commands accept the expected active digest as a final argument.
A stale expectation fails. Rollback swaps the selected and previous builds
without rewriting source. The same source stays rolled back across daemon
restarts. A new edit builds again. Disable keeps the saved selection but
withdraws it until enabled. Removing a plugin directory withdraws its views.
If the entire source root disappears or becomes unreadable, the watcher
keeps the current selections and logs `plugin.source_unavailable` once.
It retries every second and logs `plugin.source_recovered` when it can
read the directory again.
Artifacts and selection records live under `web-plugins/` in the daemon's
private state directory, separate from the source.
