# A programmable muxsy web client

## Summary

**Status:** Implemented. This document records the design; the examples below
are pseudocode. See [plugin authoring](../web-plugins.md), [Session widgets](../../README.md#session-widgets)
and [the web architecture](../architecture/web.md) for the shipped interfaces.
Run `make test-web-plugins` in muxsy for the independent-install acceptance test.

**Acceptance test:** omit both bundled plugins, install their independently built
versions into the same running muxsy, and run the existing Files, Changes and
annotation journeys. Then install a third plugin that adds a selection action,
replaces just the Changes tree and embeds two independent readers. No private
imports, special registration path, muxsy rebuild or loss of the original draft.

## Context / current state

[The web client](../architecture/web.md) is one paired Client. It presents facts
from the [daemon API](../api.md). Today Files and Changes are sibling routes,
not a general dock. On a wide screen either can show the Agent's reply alongside.
A developer can mount a different trusted browser build with `web.apps`, but
cannot extend the bundled client that way. Those builds share its origin and
credentials ([ADR 0034](../adr/0034-the-daemon-hosts-trusted-browser-builds-at-named-paths.md)).

A person might ask an Agent for two buttons once, keep a query-plan viewer for
every Session, or build a review tool that annotates the existing diff. The first
should leave no installed code. The second should not require trusting a plugin.
The third should not require forking muxsy.

## Goals

- Let people and Agents author, inspect, revise and diagnose extensions while
  muxsy runs. Support a panel beside the Agent and a full page. A phone must
  have a usable route back to the same Agent.
- Make Files and Changes reusable as complete views, headless behavior and
  individual UI parts. Allow both additions and replacements inside them.
- Keep reusable source readable, reviewable and suitable for version control.
  Watch a configured trusted source directory, publish successful builds
  automatically and make rollback easy. No per-revision approval.

## Non-goals

No marketplace, conversion of every page up front, new agent harness, arbitrary
server runtime, or picker plugin framework. No migration of another product's
workflows. A widget is not a way to answer a terminal dialog. No automatic
installation from a checkout, Agent reply or peer. No promise that every private
React prop becomes public. The shipped APIs and configuration are documented separately.

## Invariants

1. Runtime and lifetime are independent. Saving copies a definition, not the
   instance's data, recipient, credentials, state or privileges.
2. The serving Host selects trusted web code. The Host owning a Session resolves
   its Pane, checkout, comparison and actions under its own policy. A peer can
   supply facts without getting to install browser code.
3. A Session, a Pane, an Agent run and an Agent identity are distinct. Moving
   focus, replacing a run or reusing a Pane never retargets an existing draft
   or queued message. A widget sends to the Agent shown with it when it is clicked
   ([ADR 0043](../adr/0043-a-click-in-a-widget-sends.md)). No automatic wake, terminal Input, approval or Mark.
4. A comparison key identifies versions; its handle authorizes follow-up reads
   for an open comparison. A route holds neither a handle nor a raw revision.
   Files always reads the live checkout, even when returning to Published PR.
5. Only the serving Host's trusted plugin directory auto-publishes native code.
   A failed build preserves the running version. Widget HTML never executes
   in the paired page.

## Design constraints

Keep React, Effect, Effect Schema, CSS modules, the shared browser connection
and the existing [responsive rules](../architecture/responsive-web.md). Keep
`AnnotationDrafts` above pairing and navigation. Preserve browser Back, feedback,
keyboard and touch behavior, deferred reads and the embedded offline build.
Keep existing picker parity; document web-only interactions. `ui.config` carries
presentation data, not secrets, executable source or approval records.

A native plugin in the paired page is **fully trusted**. A narrow SDK, a manifest
and a React error boundary are not a sandbox. Write access to the watched
plugin directory is code execution in paired browsers. Keep untrusted templates
and project checkouts outside that directory.
See [ADR 0013](../adr/0013-agents-have-the-users-rights.md) and
[ADR 0033](../adr/0033-capabilities-are-enforced-by-the-host-that-acts.md).

## Alternatives considered

| Option and interface | Execution, failures and test seam | Tradeoff |
| --- | --- | --- |
| 1. Frames only: `open(document, input) → Frame` | Decode a document and input, mount an isolated frame, validate messages, discard its channel on close. Test denied messages and a closed frame in a real browser. | Cheap one-offs and clean separation. A custom tree must rebuild the surrounding review or wait for a new host command. Cannot meet the reference test. |
| 2. Page slots around the current application: `register(PageId, Component) → dispose` | Approve a bundle, load it into a registry and mount it from the shell. Reject duplicate pages, isolate render failures and release subscriptions on unmount. Test an installed page and fallback. | Easiest native integration. Files still depends on Changes; authors must recreate navigation, selection and draft checks or import private modules. |
| 3. Plugin-owned composition: `activate(Registrar) → contributions` plus isolated widgets | Validate before import. Collect a candidate set, validate and publish it together. The view owner supplies typed parts and actions. Test the same built-ins as external packages and cancel work at the mount. | More work on contracts, lifecycle and compatibility. Callers reuse real behavior without copying checks. Changes to a feature stay with its owner. |

All options keep daemon authorization and Send receipts. Frames have no install
transaction for one-offs. Both native options need revision checks, recovery and
an activation log. Only option 3 makes replacing a part as testable as opening a page.

## Recommendation

Choose option 3. Take named additions, replaceable parts and the separate widget
runtime from [Pi Roam](https://github.com/earendil-works/pi/blob/main/apps/roam/docs/ui-extension-points.md)
([widgets](https://github.com/earendil-works/pi/blob/main/apps/roam/plugins/html-widgets/README.md));
use [bb's plugin SDK](https://github.com/get-bb/bb/tree/main/packages/plugin-sdk)
as a reference for reusing host UI and tooling. Derive the actual public surface
from running muxsy features, not a catalog of possible slots.

## Prerequisites: refactor the current client first

Do these as separate, behavior-preserving changes. The first two are worth doing
**even without plugins**. Do the last two as the second consumer needs them.

| Order | Current coupling and concrete edit | Exit condition |
| --- | --- | --- |
| 1. Pass a source destination, not a Changes URL | `InboxPage` and `SessionPanel` build a Changes href. `SourceLinks` parses it to make Files. `route-fragment.ts` puts a source Pane in `Route.window`, but a Sessions Pane in `Route.pane`. Introduce a source-specific destination at the fragment boundary. Pass it through `AgentPanel` and `SessionActions`; format both links directly. Keep `routeOf`/`sourceHref` compatible for existing anchors. | Each link works independently. A peer address, literal path, line, optional originating run and return comparison round-trip. Missing segments and unknown comparisons keep their current recovery UI. |
| 2. Give both readers a neutral parent | `App.Page` lazy-loads `ChangesPage` for both routes. Its `SourceViews`, `ChangesComposer`, `RecoverDrafts` and default export resolve the recipient, Back link and shared lifetime. Extract pure resolution and a lazy `SourceWorkspace` parent. Move those responsibilities, **not** the draft store or review state. Render Files and Changes as siblings. | Neither feature imports or mounts the other. Preserve the parent key (Session, Pane, originating run), visited view state, `Activity` cleanup, alongside choice, waiting-agent link and copy-only recovery. |
| 3. Separate data reads from the controls that trigger them | `Files`, `Explorer` and `SourceFile` select RPC names, params and decoders at each call. `useFiles` relies on object identity and owns search interruption. Give callers typed operations with stable request identity. Keep `useChanges` and `useFileReading` distinct: only review reads retain an open handle and verify expanded patches. Pass the relevant jump into the reader rather than reaching into a global draft when embedded. | Two readers can request the same path in different checkouts. A superseded search cancels only its own scan. Reconnect does not reopen a comparison. |
| 4. Make shared readers independently mountable | `Explorer` imports `FileRow` from `FileSelector`; `Files` imports its `FilterGroup`. `FilePicker` always calls `useFindPaths`, even for an in-memory list. Extract shared rows, picker presentation, split, code lines, selection and their styles by actual use. Keep the paged live tree and the in-memory diff tree separate. | Render two readers without duplicate IDs, crossed selection, shortcuts or diagnostics. Pure picker presentation needs no daemon provider. |

For step 4, `changes-files` and `worktree-files` are used by `FileSplit`, toolbar
ARIA controls **and** `app/Feedback/capture.ts`. Generate IDs per instance and
report width from the active instance's ref at capture time. `FeedbackDetails`
currently merges registered details; avoid competing writes from embedded views.
Keep `usePageKeys`' typing/dialog/terminal exclusions; dispatch Ctrl/⌘+P only to
the focused reader. `useCodeLines` locates rows through CSS classes and gutter
attributes. Keep that DOM convention private to the default row; publish selection
callbacks, not a requirement to reproduce its markup.

**Stop here before introducing a loader.** No general router rewrite, universal
query hook, new global store, blanket CSS move or daemon changes. Use the existing
`WebDaemon`/`MockDaemon` seam. The next proof is static registration of two
independent views and one real override, before designing packaging.

## Proposed design

| Runtime | Session use | Reuse and execution |
| --- | --- | --- |
| Widget | An Agent supplies a document and JSON input. A yes/no choice can disappear with the Session. | Save a template to the configured library; open it in any Session with fresh input and state. It still runs in an opaque-origin frame. |
| Native plugin | A person can try a local build in a particular context. | Install versioned source and independently built assets. The same plugin can contribute actions, panels, full pages, additions and replacements. Visibility is not a trust restriction. |

The web host owns pairing, navigation, placement, focus, theme, lifecycle,
draft delivery, recovery and registry resolution. Feature modules own their
models, parts, defaults and supported customization points. Shared readers can
be embedded without opening a route. Use a host-supplied React runtime and
shared context identities. Export the page's daemon connection, live state and
drafts to trusted plugins ([ADR 0041](../adr/0041-plugins-get-the-pages-own-access.md)).
Never pass them to a widget.

## Domain model and types

TypeScript pseudocode. Names below are proposals, not existing wire names.
`Brand` denotes a value constructed by a boundary decoder. Existing `Session`,
`Agent`, `SessionList`, `Comparison`, `FilePage`, `SessionChanges`, `FileChange`,
`FileReading`, anchors and `Draft` keep their current meanings.

```ts
type SessionAddress = Brand<string, 'qualified-session'>
type RunAddress = Brand<string, 'qualified-run'>
type PaneId = Brand<string, 'pane'>
type RelativePath = Brand<string, 'checkout-relative'>
type LineNumber = Brand<number, 'one-based-line'>
type Target = { session: SessionAddress; pane: PaneId; fromAgent?: RunAddress }
type Destination = Target & { comparison: Comparison } & (
  | { view: 'changes'; path?: RelativePath }
  | { view: 'files'; path?: RelativePath; line?: LineNumber }
)
type Recipient = { kind: 'none' } | { kind: 'readOnly' | 'asking' | 'send'; run: RunAddress; agent: Agent }
type Recovery = readonly [RunAddress, Draft][]
type Resolved =
  | { kind: 'loading' }
  | { kind: 'unavailable'; recovery: Recovery }
  | { kind: 'unknownComparison'; worktreeHref: string }
  | { kind: 'ready'; at: Destination; session: Session; back: string;
      recipient: Recipient; recovery: Recovery }

function resolveSource(route: Route, list: SessionList | undefined, drafts: Drafts['drafts']): Resolved
function sourceLink(at: Destination): string
```

The fragment adapter handles omitted worktree mode, percent decoding, invalid
segments and legacy links. Keep its existing accepted inputs in the refactor;
normalize unused line hints at the adapter. Resolve against current facts, not
route assertions. Keep readable source separate from eligibility to Send: a
missing live Agent does not by itself make a checkout unreadable.

```ts
type ExtensionId = Brand<string, 'namespaced-extension'>
type InstanceId = Brand<string, 'instance'>
type Revision = Brand<string, 'immutable-content-id'>
type Placement = 'side' | 'page'
type Spec = { id: ExtensionId; title: string; placements: readonly [Placement, ...Placement[]] } & (
  | { kind: 'widget'; document: RelativePath; inputSchema: JsonValue }
  | { kind: 'plugin'; sdk: string; entry: RelativePath }
)
type Definition = { spec: Spec; revision: Revision }
type WidgetSource = { kind: 'inline'; document: string } | { kind: 'library'; id: ExtensionId; revision: Revision }
type Widget = { id: InstanceId; target: Target; owner: RunAddress; source: WidgetSource;
  revision: Revision; input: JsonValue; state: JsonObject; stateVersion: number }
type Candidate = { id: ExtensionId; source: Revision; artifact: Revision; sdk: string }
type Active = { kind: 'disabled' } | { kind: 'enabled'; build: Candidate }
type Mount = { id: InstanceId; placement: Placement; visibility: 'visible' | 'hidden';
  focused: boolean; signal: AbortSignal }
```

An instance revision changes on edits, not state writes. Keep candidate and
active records separate so bad edits cannot take down the running build.
Source trees are canonical for saved definitions; compiled artifact bytes are
immutable snapshots, never served from a watched working directory.

## Types, interfaces and APIs

### Source reads and composition

```ts
type Live = { target: Target; checkout: FilePage['checkout'] }
type FileText = typeof sessionFileSchema.Type
type Hits = typeof sessionSearchSchema.Type
type PageQuery =
  | { kind: 'directory'; directory: string; offset?: number; kinds?: readonly FileKind[] }
  | { kind: 'find'; find: string; offset?: number; kinds?: readonly FileKind[] }
  | { kind: 'counts' }
type Search = { query: string; regex: boolean; caseSensitive: boolean;
  include: string; exclude: string; kinds?: readonly FileKind[] }
type OpenReview = { target: Target; review: SessionChanges['review']; root: string }
type FollowUp = { kind: 'search'; contains: string } | { kind: 'patch'; path: RelativePath; fullContext: boolean }
type Read<A> = Effect.Effect<A, CallProblem | SourceChanged>
interface SourceReads {
  root(target: Target): Read<FilePage>
  list(live: Live, query: PageQuery): Read<FilePage>
  file(live: Live, path: RelativePath): Read<FileText>
  search(live: Live, query: Search): Read<Hits>
  open(target: Target, mode: Comparison): Read<SessionChanges>
  more(open: OpenReview, query: FollowUp): Read<SessionChanges>
}
```

This is a responsibility map for the existing hooks, not a second RPC client.
Keep implementations with their feature; bind params, schema, timeout, request
keys and cancellation there. Map `ConnectionProblem`, `MalformedReply` and
`RpcError` at the UI edge. `SourceChanged` means a reply failed the identity
check; offer Refresh. A validated controller supplies models plus commands:

```ts
type Selection = FileAnchor | DiffAnchor
type SelectionAction = { selection: Selection; addNote(body: string): void }
type TreeModel = { files: readonly FileChange[]; current?: RelativePath;
  viewed: Viewed; notes: ReadonlyMap<string, number>; pick(path: RelativePath): void }
type ReaderModel = { reading: FileReading; select(first: LinePoint, last: LinePoint): void }
type ViewRef = { owner: ExtensionId; name: string }
type OpenView = { view: ViewRef; placement: Placement; target?: Target }
type ViewContext = { mount: Mount; navigate(to: Destination): void;
  open(to: OpenView): Result<InstanceId, 'unavailable' | 'unsupported'> } & (
  | { kind: 'global' } | { kind: 'pane'; target: Target; recipient: Recipient }
)
type Component<P> = React.ComponentType<P>
type Slot<P> = { owner: ExtensionId; name: string; version: number; props: Contract<P> }
type Part<P> = Slot<P> & { Default: Component<P> }
type ViewSpec = { name: string; title: string; placements: Spec['placements']; render: Component<ViewContext> }
interface Registrar {
  view(spec: ViewSpec): void
  action(spec: { name: string; title: string; at: 'session' | 'agent';
    run(ctx: ViewContext): Effect.Effect<void, ActionFailure> }): void
  add<P>(slot: Slot<P>, name: string, render: Component<P>): void
  replace<P>(part: Part<P>, render: Component<P & { Original: Component<P> }>): void
}
interface Plugin { activate(register: Registrar): void }
```

`Contract<P>` is a typed token from the owner's public contract, resolved by
owner/name/version, not JS object identity. No function props cross the wire.
For example, Changes publishes `tree: Part<TreeModel>`, `reader: Part<ReaderModel>`
and `selectionActions: Slot<SelectionAction>`; Files publishes a paged explorer
part, a live text reader and selection actions. Publish complete views and
headless hooks alongside them. A page replacement uses the same typed part
mechanism at the view root. Replacing a tree must not assume responsibility for
review validity, drafts or delivery. `Original` renders the default directly,
without recursively resolving the replacement.

Keep the stable Files and Changes fragments as aliases for their registered
views. Resolve other views by a namespaced `ViewRef`, not a path to executable
code. The shell maps a requested placement to available space and owns Back.
An embedded reader's selection must not change the outer URL. Today
`useAnnotationDraft` exposes a jump only when its href equals `location.hash`.
Keep that rule for routed views; pass a jump explicitly to the selected embedded
instance after checking the run and source. Do not broadcast it to every reader
showing the same path. An embedded note still links to a canonical source route.

Collect synchronously into a fresh set per build. Reject duplicate IDs, incompatible
contracts and ambiguous replacements before publishing. Keep other contributions
when one fails to render; fall back to the original for a replacement. Mounted
work starts only in a view scope. Hide pauses effects, focus gates shortcuts,
close or unload cancels and unregisters. Preserve tab-owned drafts. An unmounted
plugin must not leave handlers that act on a subsequent target.

### Authoring and runtime boundaries

Proposed logical operations, **not** a commitment to transport, command spelling
or a new dependency. `Result<A,E>` below describes an outcome, not a new library.

```ts
type Failure = 'invalid' | 'unsupported' | 'conflict' | 'unavailable' |
  'denied' | 'buildFailed' | 'loadFailed' | 'storageFailed'
type ActionFailure = Failure | CallProblem
type Diagnostic = { id: ExtensionId | InstanceId; revision: Revision;
  phase: 'validate' | 'build' | 'load' | 'render' | 'dispose'; summary: string }
type Edit = { instance: InstanceId; expected: Revision; document: string }

type Authoring = {
  catalog: [void, readonly Definition[]]
  describe: [ExtensionId, { definition: Definition; docs: string; contributions: readonly string[] }]
  open: [{ target: Target; source: WidgetSource; input: JsonValue; placement: Placement }, Widget]
  read: [InstanceId, Widget]
  revise: [Edit, Widget]
  saveTemplate: [{ instance: InstanceId; expected: Revision; spec: Extract<Spec, {kind:'widget'}> }, Definition]
  check: [ExtensionId, Candidate]
  diagnostics: [ExtensionId | InstanceId, readonly Diagnostic[]]
}
type Operator = { rollback: [{ id: ExtensionId; expected: Active }, Active]; disable: [{ id: ExtensionId; expected: Active }, Active] }
type FrameRequest =
  | { kind: 'ready' }
  | { kind: 'state'; expected: number; value: JsonObject }
  | { kind: 'respond'; value: JsonValue }
type FrameReply = { kind: 'snapshot'; input: JsonValue; state: JsonObject; version: number; placement: Placement }
  | { kind: 'offered' } | { kind: 'error'; code: Failure }
```

Each operation maps `[decoded input, success]` to success or a typed failure.
A response is offered to the person in host UI, not proof of consent. Bind the
recipient and instance at mount, never from a frame message.

## Seams, boundaries, adapters and implementations

| Owner | Input → output | Does not own |
| --- | --- | --- |
| Web shell / fragment adapter | Hash + Session List → resolved destination, mount, layout and navigation | Review data or plugin internals |
| Files / Changes | Typed target → scoped reads → reusable models, actions and views | Pairing, installation or Send retries |
| Browser transport | Existing `WebDaemon.call` + `web/api/contracts.ts` decoders → typed replies | Feature presentation |
| Library / loader | Unknown manifest + source snapshot → validated definition → compiled artifact → registry generation | Running build scripts to discover metadata |
| Widget host | Isolated document + bound message channel → decoded requests → state or proposed reply | Raw RPC, cookies, pairing credentials, terminal access |
| Owning daemon | Existing methods and authority → checkout facts, Send and status | UI placement or plugin React state |

Use Effect Schema at browser boundaries, derive types from codecs and reject
unknown executable manifest fields and unsupported versions. Validate relative
entries within their source root, including symlinks. Decode messages with
bounded payloads, exact source/channel binding and current revision. Never serve
widget documents as ordinary same-origin executable pages. Default-deny network
access for generated documents; do not relax the main page's script policy.

Persistence projection: saved source = manifest + declared files; installation =
`{id, active, previous, source, artifact}` with revision references;
instance state = `Widget` scoped to its owner and Session, never part of library
export. The physical store and retention are open below. No migration for the
prerequisites. If daemon persistence is needed, use [store repositories](../architecture/store.md)
and the next forward-only migration, not UI settings or direct SQL in handlers.

## Call stacks and data flow

### Current / old flow

```text
InboxPage | SessionPanel → href('changes', …) → SourceLinks → parse again for Files
hash → useRoute → App.Page → lazy ChangesPage → SourceViews → Activity × siblings
  Changes → useChanges → useFileReading → Patch
  Files → useFiles → Explorer | Search | SourceFile
  both → AnnotationWorkspace → AnnotationDrafts → delivery → agent.send[_status]
```

### Proposed / new flow

```text
1. Inbox | Sessions → Target → sourceLink → hash → routeOf → resolveSource
   → SourceWorkspace → mounted view (static first, registry later) → Back or sibling
   → retain visited state for same target; reset on target change, not placement change
   Plugin view → OpenView → registry lookup → resolve target if present → render
   in side or page mount. Action → bind current context → run under mount scope
   → typed failure or targeted navigation. Never use a later selection as input.

2. Files → root → session.files(directory='') → sessionFilesSchema → Live
   → list(expected=checkout) | session.file(checkout,path) | session.search(checkout,…)
   → WebDaemon → browser RPC → owning Host → decoded page | text | hits → reader
   Changes → open(mode) → session.changes → sessionChangesSchema → verify mode
   → more(handle,path | contains) → verify handle → useFileReading → reader
   → validate full context against root, path, patch identity and changed lines
   → keep canonical preview for viewed state; never replace it with mismatched data

3. Selection → feature constructs and checks anchor → optional contributed action
   → host draft for exact run → person presses Send → annotatedMessage → existing
   delivery → agent.send → Send ID → agent.send_status → confirmed clear or recovery
   Source jump → resolve target → reread → validate checkout/fingerprint/excerpt or
   comparison/side/range/excerpt → highlight or keep original excerpt with warning

4. Agent via CLI/MCP → open(inline | saved) → validate target/input → bind caller
   → instance on owning Host → browser opens side/page → isolated frame ready
   → snapshot → state(expected) → compare and update → new snapshot
   → respond → host shows value and recipient → person chooses Send → flow 3
   revise(expected) → publish new document revision → revoke old channel → remount
   saveTemplate(expected) → export source + input contract only → library catalog
   next open → new instance, target and empty state; close Session → retire one-offs

5. Trusted source directory changes → validate manifest and SDK → build in the daemon
   → immutable source + artifact IDs → automatically publish successful build
   → notify clients → import → collect → validate → swap
   → dispose displaced mounts; restore compatible routes, preserve host drafts
   disable → withdraw registrations; rollback → restore previous build without
   overwriting source or republishing the same broken edit
```

### Failure flow

Missing target or disabled plugin → unavailable view with Back and recoverable
text. Missing optional sibling → omit its launch action, not the entire reader.
Unknown comparison → explicit Worktree link. Expired handle → Refresh, not an
implicit new base. Unsupported SDK, invalid path or failed check → candidate
rejected before activation. Never run plugin install scripts as part of inspection.
A failed client import/setup keeps the last working registry and reports the
mismatch with the selected build. Provide startup without user plugins, outside
plugin control. A registry swap cannot undo arbitrary trusted JS side effects.

### Retry / cancellation / idempotency flow

- Scope reads to target, query, revision and mount. Stop, hide, replacement and
  unmount interrupt work; `session.cancel_search` takes the original Host and
  scan ID. Ignore stale completions. Reconnect preserves the review until Refresh.
- Keep the existing draft and poll a known pending Send. Never retry an unclear
  Send or turn a response into Input. Reject stale channels and stale state or
  source writes; re-read before retry. Do not replay a lost create blindly.
- Stage immutable bytes before committing a reference. Check the candidate and
  expected active version atomically; applying the already active bytes is a
  no-op. A different concurrent update conflicts. On reconnect reconcile with
  the selected generation. Registry publication is per browser, not a distributed
  transaction. Rollback does not revert user data or overwrite working files.

### Observability flow

Show the author a revision-scoped diagnostic (phase, safe summary, affected ID)
and the operator selected vs loaded versions. Record actor, target, revision and
outcome for activation and mutations at the authority handling them. Keep existing
Send audit and feedback opt-in. Never log tokens, document source, selections,
file contents, widget values or drafts. Treat frame errors as untrusted text.

## Files to add / change / delete

Paths relative to `pub/muxsy/`. New names below are proposed.

| Stage | Files | Responsibility |
| --- | --- | --- |
| 1 | `web/app/route-fragment.ts`, `route.ts`, new `web/app/sourceTarget.ts`; `web/pages/inbox/InboxPage.tsx`, `web/pages/sessions/SessionPanel/{SessionPanel,SessionActions}.tsx`, `web/components/{AgentPanel/AgentPanel,SourceLinks}.tsx` | Source destination, formatting, resolution and callers |
| 2 | `web/app/App.tsx`, new `web/app/SourceWorkspace.tsx`, `web/pages/changes/{ChangesPage,Files,ReplyAside}.tsx`, `alongside.ts` | Lazy parent, navigation, activity, composer and recovery; retain `web/components/Annotations/Drafts.tsx` as owner |
| 3 | `web/pages/changes/{useFiles,useChanges,useFileReading}.ts`, `{Explorer,Files,SourceFile}.tsx` | Typed reads, interruption and stale guards; reuse `web/api/{contracts,rpc,daemonStore}.ts` |
| 4 | `web/pages/changes/{FileSelector,FilePicker,FileSplit,CodeLines,useCodeLines,Patch}.tsx`, `ChangesPage.module.css`, new `web/components/Source/`, `web/app/Feedback/{Feedback.tsx,capture.ts}`, `web/hooks/usePageKeys.ts`, `web/components/Annotations/draftContext.ts` | Separate shared presentation, controls, styles, focus and measurements |
| Composition | New `web/extensions/{contracts,registry}.ts`, `web/extensions/Mount.tsx`, `web/plugins/{files,changes}/`; `web/app/AppShell.tsx` and its CSS, route adapter and `web/app/HelpButton.tsx` | Register first-party views, publish parts, scope navigation, help and layout. Move feature-private modules with owners; update `web/preview/MockDaemon.ts` and `web/tla/` imports where moved. |
| Runtime | Proposed `web/extensions/{loader.ts,Widgets/Widgets.tsx}`, `web/pages/settings/`, `internal/webui/` | Automatic activation, recovery, isolated frames and serving policy. Compiler, library location and management transport await decisions below. |
| If new daemon calls are required | `api/`, `api/apiclient/`, `internal/daemon/{routes,wire}.go`, `internal/ui/{cli,mcp}/`, `cmd/muxsy/parity_test.go`, `docs/api.md`, browser codecs and MCP goldens | Define DTOs, ownership, permission and parity before adding methods. Bump `api.Current` for protocol changes. No proposed authoring operation is exposed automatically. |

No upfront deletions. Retire private page entrypoints only after both packages
pass the independent-install test. On shipping, document the extension seam and
ADR, update `CONTEXT.md`, web architecture, configuration, authoring and client
parity docs, and remove the roadmap entry. Keep proposed behavior out of current
API docs until then.

## RGR TDD test plan

Follow [Choosing a test](../architecture/testing.md#choosing-a-test). For each
row, use an existing assertion if it already detects the fault. For a gap, first
show one failing behavior, make that case pass, then simplify before the next.
A behavior-preserving move starts green; verify its protection with a targeted
fault rather than requiring a production regression.

| Slice / red observation | Minimal green → refactor and evidence |
| --- | --- |
| 1. A Files link cannot be produced without parsing Changes, or loses the originating run on a peer | Add the destination formatter; extend `web/app/route.test.ts` for direct links and malformed input. Preserve `web/tla/route-fragment.tla.ts` properties. |
| 2. Returning from Files loses Published PR, alongside choice or the draft; a replacement run gets the old message | Extract resolution and parent. Cover missing/asking/replaced recipients in `web/app/sourceTarget.test.ts`; reuse `e2e/web/{files,changes,annotations}_test.go`, especially `TestWebExploresLiveFilesAndSendsOneDraft` and `TestWebKeepsAnAnnotationWhenTheQueuedSendLosesItsAgent`. |
| 3. Replacing one search cancels another; an old patch wins after Refresh | Move one operation at a time. Extend `useFiles.test.tsx` and `useFileReading.test.tsx` with overlapping targets, interruption and mismatches. Keep `TestWebReviewRequiresRefreshAfterDaemonRestart` green. |
| 4. Two mounted readers share a control, shortcut, selection or width | Render two consumers in `web/components/Source/Readers.test.tsx`; verify focus, resize, feedback and compact Back with `e2e/web/{feedback,mobile,files}_test.go`. |
| 5. Adding a selection action or replacing only the tree requires modifying Changes | Static test plugin via `web/extensions/registry.test.tsx`; verify Original, whole-view replacement, duplicate refusal, fallback, unload and missing sibling. Check imports from a separately built consumer. |
| 6. A widget can reach paired storage, an obsolete frame can respond, or a saved template carries Session data | `e2e/web/extensions_test.go` with real origins, two Sessions, malformed messages, closed frame, stale edit and fresh reopen. |
| 7. A failed edit breaks the running UI or a rollback is immediately undone | Real temporary source and artifact directories; exercise changed bytes, incompatible version, concurrent edits, restart, client load failure, disable and rollback. Check safe diagnostics and unchanged working files. Use `sqlitetest.Open` only if daemon persistence is chosen. |
| 8. First-party privilege remains | Run the Summary acceptance test against the real embedded build in the sandbox. Exercise keyboard and phone layouts, continuous diff, live search, stale anchors, queued Sends, and operation without either plugin. |

Run `make -C pub/muxsy web-check` and the affected sandbox browser tests. For
daemon changes also run `make check FILTER=muxsy` and `make test-e2e FILTER=muxsy`
from the repository root. Review verification coverage before changing tracked
routing, delivery or pairing behavior.

## Risks and open questions

- **Packaging:** the daemon builds a Git-friendly directory of trusted
  source with SDK dependencies only. Keep React, JSX and Effect identities
  shared. No package lifecycle scripts or per-edit approval; reversion must
  work outside the extensible UI.
- **Widget lifetime:** share active instances through temporary storage on
  the owning host across daemon restarts, not Session removal or reboot.
  Only explicit Save exports the definition to the configured library.
  The Session picker switches between active instances or opens a saved
  copy with empty input, bound only to the displayed run if one exists.
  Agents can supply JSON input via CLI or MCP.
- **Protocol:** accept HTML and data directly. Expose a small `muxsy` helper
  over [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview)
  messages for initialization, data and proposed replies, with versioned
  shared state specific to muxsy. This is not a general MCP App host: no
  external server discovery or second-origin sandbox proxy.
- **Backend:** prove the reference plugins with existing calls first. Evaluate
  named Lua operations only when a concrete workflow needs new Host behavior.
  Define argument validation, execution Host, cancellation, audit and approval
  before exposing one. An Automation's manual run is not a general plugin RPC.
