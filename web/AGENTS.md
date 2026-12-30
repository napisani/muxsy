# muxsy web

The browser client. It reaches the daemon only through the API in
`../docs/api.md`, as the picker does; a client that needs more means a new API
method. Read `../docs/architecture/web.md` for how it connects, and
`../PRODUCT.md` with the surface brief in `../.impeccable/surfaces/` before
changing how it looks. For layout, navigation, scrolling, or terminal UI
changes, read [Responsive web guidelines](../docs/architecture/responsive-web.md).

Organize by reuse, as labrat does:
- `app/` holds app-wide chrome and routing, `api/` the transport (parse every
  message there with the Effect Schema contracts in `contracts.ts`), and `styles/` the
  global tokens (`theme.css`) and document defaults (`base.css`).
- `components/` holds pure components reused across pages, `hooks/` hooks
  reused across pages or components, `model/` pure logic two pages share, and
  `pages/<page>/` one view with the pieces only it uses.
- A piece one page uses stays beside it. A component with a companion file (its
  stylesheet or a scoped hook) gets a directory named for it, such as
  `components/Lamp/` or `pages/inbox/InboxRow/`.
- Promote a piece to `components/`, `hooks/` or `model/` only when a second
  page needs it.

Run `bun install --frozen-lockfile` here and read `node_modules/effect/AGENTS.md` in full before
writing Effect code. Keep RPC, cancellation and recovery in Effect. Read shared
reactive state through `@effect/atom-react`, and scope view work at the React
boundary using `hooks/effectTasks.ts`. Leave rendering and view-only state in
React. The standalone client uses the same transport through `api/client.ts`.

Every stylesheet but the two in `styles/` is a CSS module beside its component.
Use the semantic tokens in `theme.css`; never a new literal color in a module.
Padding, margins and gaps take a `--space-*` step, not a pixel value; a 1px
hairline and a drawn glyph's own offsets are the exceptions.
The picker's rules this page ports (inbox order, filter, sort, the event
mirror) stay in step with their Go originals: each is tested against a fixture
the Go test reads too (see `../docs/architecture/web.md`), so change both
sides and the fixture together.

Change lint rules in the shared catalog, `../../lint/rules.yaml`, then run
`bun --cwd pub/lint run sync` from the monorepo root; `tools/oxlint` and
`.oxlintrc.json` are generated. Consult `../.agents/skills/` (`frontend-design`,
`responsive-design`, `vercel-react-best-practices`, `web-design-guidelines`)
when changing React or UI behavior.

Choose between `bun test` examples, fast-check properties, and browser E2Es using
[Choosing a test](../docs/architecture/testing.md#choosing-a-test).

Run `make web-check` from `pub/muxsy` (web and Pi adapter checks and builds), or
`bun run dev` here with Go on PATH and the daemon listening on `MUXSY_DAEMON`
(default `http://127.0.0.1:7323`). For UI feedback without a daemon or a build,
run `make web-mock` from `pub/muxsy`; Bun serves the app with `preview/` data
at `http://127.0.0.1:5174`. In either dev mode, refresh the browser after edits.
