# Last N turns: verified checkout comparisons

## Summary

**Deferred design. No recording or Last N selection ships with this spec.**
Show the net checkout change across the latest N completed executions of one
conversation on its owning host. If turn 9 is missing from 8, 9, 10, explain
why Last 3 is unavailable. Never substitute 7, 8, 10 or compare against today’s
files. A valid two-object diff alone cannot prove which executions it covers.

## Context / current state

[Changes](../api.md) opens worktree, Published PR and PR + local comparisons.
The host selects endpoints; the VCS reads them. The [agent tracker](../architecture/agents.md)
serves attention, delivery and waits. Its counters, recent endings and best-effort
reports are not a durable execution log. An Agent's process can run many turns.

[T3 Code's run service](https://github.com/pingdotgg/t3code/blob/4486ca2462680419078d820f6ca87bab9561d630/apps/server/src/orchestration-v2/RunExecutionService.ts#L987-L1005)
queues capture before later starts on its thread. Its [panel](https://github.com/pingdotgg/t3code/blob/4486ca2462680419078d820f6ca87bab9561d630/apps/web/src/components/DiffPanel.tsx#L565-L598)
requests adjacent checkpoints for a selected turn, not a general Last N selector.
Muxsy cannot serialize direct terminal input by ordering its own daemon work.

## Goals and non-goals

- Web Changes and the local picker select the same verified range. A turn remains
  useful without a repository, a snapshot or a diff. Start with Pi conformance,
  not a Pi-specific domain model.
- Do not infer authorship, support rollback, parse Vantage state, reconstruct
  missing images, change prompt delivery, or require new methods on every
  `agents.Program` or `vcs.VCS` implementation.

## Invariants and design constraints

A turn is one top-level execution from actual start through settlement. Tools,
pauses, steering and nested work are not new turns. Count failed, aborted and
no-op executions. A queued message cancelled before execution creates none.
A new execution of a retry gets a new ID; a repeated report does not. A fork
has its own lineage. Unknown endings, overlapping writers, unproven transitions
and changes of checkout or capture scope break continuity.

Isolated local-model probes found no certified adapter:

| Adapter tested | Evidence and remaining risk |
|---|---|
| Pi 1.10.0 | Awaited callbacks held ordinary edits. One queued follow-up made two edits under one start/settlement. A detached child wrote after settlement. `agent_start` is a low-level event; retries may precede final `agent_settled`. |
| Claude Code 2.1.346 | Queued submissions shared a prompt ID and Stop. No Stop observed on interruption. |
| Codex 0.177.3 | Tab-queued work had distinct IDs; steering reused one. No Stop observed on interruption. |

Neither a prompt ID nor a PID identifies an execution. An independent journal
can reveal transport loss, but not a callback the runtime never emitted.

## Alternatives considered

| Flow and contract | Consequence |
|---|---|
| `Tracker.Changes() -> recent endings -> diff(previous, latest)` | No new runtime integration, but a lost newest execution is invisible. Replaying tracker events cannot restore missing bytes. Reject. |
| `submit(prompt) -> orchestrator.enqueue(run) -> await baseline -> execute -> queue capture` | T3 can order retries and starts in a durable queue it controls. Muxsy would need to own every launch and submission, including direct terminal input. Reject for existing agents. |
| `adapter.boundary(event) -> journal -> timed capture`; `open(n) -> challenge -> history -> verify -> pinned diff` | More adapter and storage work. Separates transport loss from capture failure and can refuse unsafe paths. Test each version independently. |

## Recommendation

Prove the third option without reading checkout bytes first. In a disposable
home and checkout, compare a Pi-side journal with a separate harness trace of
model requests, writes and completions. Drop an entire run's daemon reports,
including the newest run. Stop at unsupported if the trace and journal can
silently disagree. Do not enable capture just because the transport test passes.

## Proposed design: domain model and types

TypeScript notation describes proposed Go contracts, not an implementation.
IDs are opaque host-owned values. Sequence numbers are positive and monotonic
within a generation; never order by clocks.

```ts
type Stream = { lineage: LineageID; generation: GenerationID }
type TurnID = Stream & { sequence: PositiveInt }
type Outcome = 'ok' | 'errored' | 'aborted'
type Boundary = { id: TurnID } & (
  | { phase: 'start' }
  | { phase: 'end'; outcome: Outcome }
)
type Turn = { id: TurnID } & (
  | { state: 'running' | 'unknown' }
  | { state: 'ended'; outcome: Outcome }
)
type Gap = 'unsupported' | 'stale' | 'missing-execution' | 'ambiguous'
  | 'overlap' | 'checkout-changed' | 'excluded' | 'timeout' | 'quota'
  | 'missing-image' | 'purged' | 'insufficient-history'
type Unavailable = { reason: Gap; at?: TurnID; side?: 'before' | 'after' }
type Result<T> = { ok: T } | { unavailable: Unavailable }
type Image = { checkout: CheckoutID; scope: ScopeID; version: PrivateVersion }
type Evidence = { turn: TurnID; side: 'before' | 'after' } & (
  | { state: 'pending'; attempt: AttemptID; deadline: Deadline }
  | { state: 'ready'; image: Image }
  | { state: 'gap'; reason: Gap }
)
```

Persist boundary facts independently of optional evidence. Store one immutable
fact per `(lineage, generation, sequence, phase)` and one evidence row per
`(turn, side)` in host SQLite. Project `start -> running -> ended`; conflicting
facts, an unpaired end or an unproven restart leave an explicit gap. Keep
observed timestamps for diagnosis only. Purging files must not erase a turn.

## Types, interfaces and APIs

```ts
type Position = Stream & { nonce: Nonce; latest: number; state: 'idle' | 'busy' }
type Witness = {
  challenge(ctx: Context, run: LiveRun, nonce: Nonce): Result<Position>
  replay(ctx: Context, stream: Stream, through: number): Result<Boundary[]>
}
type History = {
  record(event: Boundary): Result<Turn>
  lastEnded(position: Position, n: PositiveInt): Result<Turn[]>
}
type Capture = {
  take(ctx: Context, checkout: CheckoutID, scope: ScopeID): Result<Image>
  open(ctx: Context, before: Image, after: Image): Result<PrivateReader>
  purge(ctx: Context, scope: ScopeID): Result<void>
}
type TurnOpen = { host?: string; session: string; pane: string; agent: string;
                  comparison: 'turns'; count: PositiveInt }
type TurnReview = { key: string; handle: string; comparison: 'turns'; live: false;
                    first: TurnID; last: TurnID; count: PositiveInt }
```

Extend `session.changes` opens with `TurnOpen` and project `TurnReview` alongside
existing files. Validate a bounded integer count, exact run, session and pane;
reject handles mixed with selection, roots, revisions and command input. Gate
new fields on a new protocol minor at both ends. A peer without support must
reject, not ignore them. Map invalid input to invalid params, unsupported
capabilities to unsupported, other gaps to a typed unavailable reason with a
safe explanation. Follow-ups use the original handle and query only.

## Seams, boundaries, adapters and implementations

- The session host authorizes each request and resolves the exact live Agent,
  checkout and conversation. A paired client cannot pick a journal or store path.
  Bind the adapter connection to that process and lineage. A nonce prevents a
  stale reply; it is not authentication. A process change needs proven handoff
  or an explicit discontinuity. No unverified joins across generations.
- `internal/turns` owns order and lifecycle. Optional adapters normalize native
  evidence; the capture coordinator owns deadlines and links to images. Neither
  the tracker nor clients decide review eligibility. `internal/comparison` does.
- The VCS supplies a private reader for pinned objects. Keep storage, scratch
  indexes and locks outside the repository, accessible only to the owning user.
  Never write user objects, refs, index or stash. Do not expose private object
  directories to arbitrary viewers or resolve missing content from the checkout.

## Call stacks and data flow

### Current flow

```text
Pi event -> muxsy-agent-state.ts -> asynchronous /v1/agent -> tracker
Changes -> session.changes -> changesPane -> resolveReview -> Review.Read
picker  -> session.diff_context -> local person check -> viewer endpoints
```

### Proposed flow

```text
certified runtime boundary -> adapter assigns or recovers TurnID
  -> durable agent-side append before attempting delivery
  -> bounded host report -> authenticate -> validate Boundary -> History.record
  -> if eligible: reserve (turn, side, attempt) -> take private image
  -> publish immutable bytes -> commit receipt if live -> acknowledge
  -> release runtime before first possible edit / before next execution

web or picker -> validate TurnOpen -> route to session host -> authorize
  -> challenge live witness -> reconcile replay with persisted facts
  -> lastEnded(position, n) -> check all N pairs and intervening boundaries
  -> recheck position and ownership; reject if either moved during selection
  -> open(first.before, last.after) -> pinned reader -> Review.Read -> files
```

For 8, 9, 10, read **before 8 to after 10** once, not three concatenated
patches. Verify every image is available and belongs to the same checkout and
scope. Compare each after image with the next fresh before image. A mismatch
means an intervening edit. Equal bytes alone do not prove no execution was
missed. Require independent order and safe writer boundaries too.

Bind the review key to lineage, selected turn IDs, capture scope and versions.
Reuse handle authorization, search, inline context, viewed marks and draft
provenance. Expiry requires explicit Refresh. Keep `session.diff_context`
local-person-only; until a viewer can consume a restricted private reader,
return unsupported rather than hand it ordinary Git endpoints.

### Failure, retry, cancellation and idempotency

- Bound startup, locking, persistence and acknowledgement together. On timeout
  let the agent continue, invalidate the attempt and record a gap. Require proof
  of an on-time acknowledgement on both sides. A late success, lost receipt or
  replayed event cannot repair a missing capture. Keep attention reporting alive.
- Record identical retries once. Apply conflicting or out-of-order reports only
  after reconciliation with the authoritative sequence. If Pi says 10 and the
  daemon saw 9, recover metadata only. An unreachable witness, unknown latest
  position or insufficient history cannot prove Last N. Never silently shorten N.
- Publish files before committing ready evidence. On crash, expire pending
  attempts, reclaim orphaned bytes, and reject dangling rows. Coordinate reads
  with purge; invalidate handles, remove retained content and verify reclamation.
  Dropping a Git ref or SQLite row alone is not byte erasure.

### Storage, rollout and observability

Prewarm the private store outside the prompt path. In a 10k-file experiment,
cold capture took about 6.4 s; warm p95 was 281 ms for one edit and 1.3 s for
1,000 rewrites. A one-second hook cannot assume success. Enumerate eligible
paths from the source checkout, including tracked ignored files and respecting
local excludes. Apply explicit exclusions first. Reject unsupported sparse,
nested, symlink-race and concurrent-writer cases rather than silently omit data.

Default-on in supported repositories is a future goal **only after** version
certification, opt-out, exclusions, retention, quota, purge and latency tests.
Expose adapter/version, scope eligibility, last confirmed sequence, reason
counts, capture latency and retained bytes in host diagnostics. Do not log
prompts, patches, file paths, journal secrets or raw adapter payloads.

## Files to add / change / delete

| Proposed location | Responsibility |
|---|---|
| `internal/agents/pi/`, `e2e/conformance/` | Isolated witness experiment and native timing trace; no Vantage dependency. |
| `internal/turns/`, `internal/store/sqlite/` | Lifecycle, reconciliation, schema migration, crash and replay tests. No backfill from tracker counters. |
| `internal/vcs/git/`, `internal/config/` | Private capture and reads, scope policy, preparation, retention and purge. |
| `internal/comparison/`, `internal/daemon/{changes,reviews,wire}.go` | Eligibility, capture coordination, ownership and result projection. |
| `api/{changes,protocol}.go`, `web/api/contracts.ts`, `docs/api.md` | Versioned selection, validation, provenance and failures. |
| `web/pages/changes/`, `internal/ui/picker/`, `e2e/{web,picker}/` | Selection, refusal explanations, draft safety and client parity. |

No existing comparison or tracker path needs deletion.

## Red-green-refactor test plan

For each row, demonstrate the failure first, implement the minimum behavior,
then simplify behind the passing test before starting the next row.

1. Drop the newest complete execution and an interior one in the isolated Pi
   harness. Add durable sequence and live challenge. Repeat with a withheld
   callback, stale nonce, reload, fork, queued prompts, steering, abort, retry
   and detached child. Refuse uncertifiable paths. No checkout capture yet.
2. Restart SQLite between boundaries; replay duplicate and conflicting events.
   Recover exact identities or explicit gaps. Test unknown endings without a repo.
3. In disposable real Git repos, capture dirty and untracked files, time out a
   write, race a symlink, exceed quota, crash and purge. Assert user refs, index
   and object visibility stay unchanged and private bytes are reclaimed.
4. Select three executions including failure and no-op. Remove the middle image,
   change checkout, inject an intervening edit, then cancel out two edits. Expect
   specific refusals or the exact net diff, including a valid empty result.
5. Exercise old peers, wrong host/run, invalid counts, restart, revoked access,
   expired images and stale drafts through the daemon and both clients. Verify
   diagnostics reveal no contents. Measure cold and warm tails before rollout.

## Risks and open questions

- Which Pi runtime signal independently proves a whole execution occurred when
  its callbacks are absent? Can any supported tool set rule out late child writes?
- What authenticated transport and restart handoff prove freshness? Which private
  viewer interface can preserve isolation without modifying the user's checkout?
- Set the count cap, hook budget, supported scope, opt-out and exclusion rules,
  retention, byte quotas and purge guarantees from measurements and policy review.
  None is a shipping default.
