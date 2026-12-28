# Native web plugins

A plugin has **all the authority of the paired page**, including access to
the pairing. Keep the trusted source root separate from checkouts, shared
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
frame, where **Session alongside** shows the agent's last reply beside any view
on a wide screen. The `wide` prop says whether there is room for a list and two
columns of code. Add a selection action, replace a part with access to its original,
or use two readers together as in [review-tools](../web/examples/review-tools/).
The [SDK](../web/extensions/sdk.ts) and [contracts](../web/extensions/contracts.ts)
define the interfaces. Add an editor path alias for `@muxsy/sdk` to that
SDK to typecheck locally. The daemon does not check types.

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
the last good build selected on failure. No install hooks, nested directories,
symlinks or package scripts. Use a separate Git repository rooted above the
plugin directories. Hidden files, `*.test.*` and README.md are ignored. Keep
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
failed build waits for the next edit. `muxsy plugins` prints JSON. Settings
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
