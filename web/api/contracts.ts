// The daemon's API as the page reads it (docs/api.md). Every message is parsed
// here, at the transport boundary. Enumerations stay strings, so a newer
// daemon's value shows as itself rather than failing the whole list.
import { Effect, Schema, SchemaGetter } from "effect";

// Go writes an empty slice as null.
function list<S extends Schema.Constraint>(item: S) {
  return defaultWhenNull(Schema.Array(item), []);
}

function defaultWhenNull<S extends Schema.Constraint>(schema: S, fallback: S["Encoded"]) {
  const normalized = Schema.NullOr(Schema.toEncoded(schema)).pipe(Schema.decodeTo(schema, {
    decode: SchemaGetter.transform((value) => value ?? fallback),
    encode: SchemaGetter.passthrough(),
  }));

  return normalized.pipe(Schema.withDecodingDefault<typeof normalized>(Effect.succeed(fallback)));
}

// The protocol this page speaks; the daemon refuses another major version.
export const PROTOCOL = "3.31";

export const LOCAL_HOST = "local";

const launchFailure = Schema.Struct({
  run: Schema.String,
  kind: Schema.String,
  startup: Schema.optional(Schema.Boolean),
  retry: Schema.optional(Schema.Boolean),
  resend: Schema.optional(Schema.Boolean),
});

export const recoveredSchema = Schema.Struct({
  run: Schema.optional(Schema.String),
  send: Schema.optional(Schema.String),
  warnings: list(Schema.String),
});

export const paneSchema = Schema.Struct({
  id: Schema.String,
  active: Schema.optional(Schema.Boolean),
  dead: Schema.optional(Schema.Boolean),
  failure: Schema.optional(launchFailure),
  dir: Schema.optional(Schema.String),
  program: Schema.optional(Schema.String),
});

export const windowSchema = Schema.Struct({
  id: Schema.String,
  index: Schema.Finite,
  name: Schema.String,
  active: Schema.Boolean,
  panes: list(paneSchema),
});

export const pullRequestSchema = Schema.Struct({
  found: Schema.Boolean,
  number: Schema.optional(Schema.Finite),
  title: Schema.optional(Schema.String),
  url: Schema.optional(Schema.String),
  state: Schema.optional(Schema.String),
  draft: Schema.optional(Schema.Boolean),
  checks: Schema.optional(Schema.String),
  review: Schema.optional(Schema.String),
  stack_position: Schema.optional(Schema.Finite),
  stack_total: Schema.optional(Schema.Finite),
  stack_root: Schema.optional(Schema.Finite),
});

export const sessionSchema = Schema.Struct({
  host: Schema.String,
  instance: Schema.optional(Schema.String),
  short_id: Schema.optional(Schema.String),
  id: Schema.String,
  name: Schema.String,
  last_attached: Schema.String,
  category: Schema.optional(Schema.String),
  alert: Schema.optional(Schema.String),
  metadata: Schema.Struct({
    project: Schema.optional(Schema.String),
    branch: Schema.optional(Schema.String),
    pull_request: pullRequestSchema,
  }),
  freshness: Schema.Finite,
  hidden: Schema.optional(Schema.Boolean),
  scanned_at: Schema.String,
  windows: list(windowSchema),
});

export const attentionSchema = Schema.Struct({
  status: Schema.String,
  reason: Schema.optional(Schema.String),
  returned_at: Schema.String,
  seen_at: Schema.optional(Schema.String),
  settled_at: Schema.optional(Schema.String),
  snoozed_until: Schema.optional(Schema.String),
  pinned: Schema.optional(Schema.Boolean),
});

export const agentSchema = Schema.Struct({
  id: Schema.String,
  host: Schema.optional(Schema.String),
  kind: Schema.String,
  session: Schema.String,
  pane: Schema.String,
  pid: Schema.optional(Schema.Finite),
  state: Schema.String,
  outcome: Schema.optional(Schema.String),
  source: Schema.String,
  since: Schema.String,
  restored: Schema.optional(Schema.Boolean),
  attention: Schema.optional(attentionSchema),
});

export const capabilitiesSchema = Schema.Struct({
  automations: Schema.Boolean,
  restore_snapshots: Schema.Boolean,
  web: Schema.Boolean,
  federation_dial: Schema.Boolean,
  federation_accept: Schema.Boolean,
  agent_track: Schema.Boolean,
  agent_send: Schema.Boolean,
  agent_answer: Schema.Boolean,
  agent_launch: Schema.Boolean,
  multiplexer_tools: Schema.Literals(["off", "read-only", "control"]),
  install_mcp: Schema.Boolean,
  worktrees: Schema.Boolean,
  review_metadata: Schema.Boolean,
});

const hostStateSchema = Schema.Struct({
  capabilities: Schema.optional(capabilitiesSchema),
  name: Schema.String,
  freshness: Schema.Finite,
  scanned_at: Schema.String,
  error: Schema.optional(Schema.String),
});

export const sessionListSchema = Schema.Struct({
  all: list(sessionSchema),
  categories: list(Schema.String),
  host_states: list(hostStateSchema),
  capabilities: Schema.optional(capabilitiesSchema),
  warnings: list(Schema.String),
  agents: list(agentSchema),
});

export const eventSchema = Schema.Struct({
  seq: Schema.Finite,
  type: Schema.String,
  session: Schema.optional(sessionSchema),
  list: Schema.optional(sessionListSchema),
  host: Schema.optional(Schema.String),
});

export const subscribeResultSchema = Schema.Struct({
  seq: Schema.Finite,
  generation: Schema.String,
  list: Schema.optional(sessionListSchema),
  events: list(eventSchema),
});

export const helloSchema = Schema.Struct({
  protocol: Schema.Struct({ major: Schema.Finite, minor: Schema.Finite }),
  host: Schema.String,
  version: Schema.optional(Schema.String),
  multiplexer: Schema.optional(Schema.String),
  terminals: Schema.optional(Schema.Boolean),
  capabilities: Schema.optional(capabilitiesSchema),
});

export const readResultSchema = Schema.Struct({
  agent: Schema.String,
  screen: Schema.optional(Schema.String),
  screen_hash: Schema.optional(Schema.String),
  reply: Schema.optional(Schema.String),
});

export const sendSchema = Schema.Struct({
  id: Schema.String,
  agent: Schema.String,
  state: Schema.String,
  reason: Schema.optional(Schema.String),
});

export const inputResultSchema = Schema.Struct({
  agent: Schema.String,
  screen: Schema.String,
  screen_hash: Schema.String,
  changed: Schema.Boolean,
  state: Schema.String,
});

export const markResultSchema = Schema.Struct({ agent: agentSchema });

export const removedSchema = Schema.Struct({
  failure: Schema.optional(Schema.String),
  warnings: list(Schema.String),
});

export const restoreReportSchema = Schema.Struct({
  restored: list(Schema.String),
  skipped: list(Schema.String),
  started: list(Schema.Unknown),
  fallbacks: list(Schema.Struct({ session: Schema.String, window: Schema.String, reason: Schema.String })),
  failed: list(Schema.Struct({ session: Schema.String, error: Schema.String })),
  warnings: list(Schema.String),
});

export const reposSchema = Schema.Struct({
  repos: list(Schema.Struct({ name: Schema.String, root: Schema.String, default_line: Schema.optional(Schema.String) })),
});

const tuning = { model: Schema.optional(Schema.String), effort: Schema.optional(Schema.String) };

export const agentKindsSchema = Schema.Struct({
  default: Schema.String,
  installed: list(Schema.String),
  options: list(Schema.Struct({ kind: Schema.String, efforts: list(Schema.String), ...tuning })),
});

export const agentModelsSchema = Schema.Struct({
  models: list(Schema.Struct({ id: Schema.String, efforts: list(Schema.String) })),
});

const checkoutSchema = Schema.Struct({ path: Schema.String });

const worktreeSchema = Schema.String.pipe(Schema.decodeTo(checkoutSchema, {
  decode: SchemaGetter.transform((path) => ({ path })),
  encode: SchemaGetter.transform(({ path }) => path),
}));

const createdSchema = Schema.Struct({
  id: Schema.optional(Schema.String),
  session: Schema.optional(Schema.String),
  warnings: list(Schema.String),
  reused: Schema.optional(Schema.Boolean),
  path: Schema.optional(Schema.String),
  worktree: Schema.optional(Schema.Union([checkoutSchema, worktreeSchema])),
});

/** Normalizes creation replies from both session and worktree methods. */
export const madeSchema = createdSchema.pipe(Schema.decodeTo(Schema.Struct({
  session: Schema.String,
  warnings: Schema.Array(Schema.String),
  reused: Schema.UndefinedOr(Schema.Boolean),
  path: Schema.UndefinedOr(Schema.String),
}), {
  decode: SchemaGetter.transform((made) => ({
    session: made.session ?? made.id ?? "",
    warnings: made.warnings,
    reused: made.reused,
    path: made.path ?? made.worktree?.path,
  })),
  encode: SchemaGetter.passthrough(),
}));

const automationRunSchema = Schema.Struct({
  id: Schema.String,
  trigger: Schema.String,
  started: Schema.String,
  ended: Schema.optional(Schema.String),
  outcome: Schema.optional(Schema.String),
  reason: Schema.optional(Schema.String),
  calls: list(Schema.Struct({
    fn: Schema.String,
    target: Schema.optional(Schema.String),
    send: Schema.optional(Schema.String),
    exit: Schema.optional(Schema.Finite),
    error: Schema.optional(Schema.String),
  })),
});

export const automationSchema = Schema.Struct({
  address: Schema.String,
  host: Schema.String,
  name: Schema.String,
  source: Schema.String,
  creator: Schema.Struct({
    kind: Schema.String,
    agent: Schema.optional(Schema.String),
    agent_kind: Schema.optional(Schema.String),
    session: Schema.optional(Schema.String),
    pairing: Schema.optional(Schema.String),
  }),
  schedule: Schema.optional(Schema.Struct({
    every: Schema.optional(Schema.String),
    daily: Schema.optional(Schema.String),
    weekdays: list(Schema.String),
    at: Schema.optional(Schema.String),
  })),
  event: Schema.optional(Schema.Struct({ on: Schema.String, session: Schema.optional(Schema.String), kind: Schema.optional(Schema.String), outcome: Schema.optional(Schema.String) })),
  run: Schema.optional(Schema.String),
  prompt: Schema.optional(Schema.String),
  target: Schema.optional(Schema.Struct({
    session: Schema.optional(Schema.String),
    new: Schema.optional(Schema.String),
    dir: Schema.optional(Schema.String),
    kind: Schema.optional(Schema.String),
    worktree: Schema.optional(Schema.String),
    profile: Schema.optional(Schema.String),
    ...tuning,
  })),
  missed: Schema.String,
  cap: Schema.Finite,
  timeout: Schema.String,
  next_due: Schema.optional(Schema.String),
  pause: Schema.optional(Schema.String),
  failures: Schema.optional(Schema.Finite),
  last_run: Schema.optional(automationRunSchema),
});

export const automationListSchema = Schema.Struct({ automations: list(automationSchema), warnings: list(Schema.String) });
export const automationRunsSchema = Schema.Struct({ runs: list(automationRunSchema) });
export const automationRunResultSchema = automationRunSchema;

export const sessionPreviewSchema = Schema.Struct({ pane: Schema.String, screen: Schema.String });

const changedFileSchema = Schema.Struct({
  path: Schema.String,
  previous_path: Schema.optional(Schema.String),
  status: Schema.Literals(["added", "deleted", "modified", "untracked"]),
  patch: Schema.String,
  problem: Schema.optional(Schema.String),
  deferred: Schema.optional(Schema.Boolean),
});

export const comparisonSchema = Schema.Literals(["worktree", "published", "pr-local"]);

export type Comparison = typeof comparisonSchema.Type;

const version = Schema.NonEmptyString;

const reviewSchema = Schema.Struct({
  handle: Schema.NonEmptyString, key: Schema.NonEmptyString, comparison: comparisonSchema,
  before: version, after: Schema.optional(version), live: Schema.Boolean,
  pull: Schema.optional(Schema.Struct({
    number: Schema.Int.check(Schema.isGreaterThan(0)), repository: Schema.NonEmptyString, head_repository: Schema.NonEmptyString,
    base_line: Schema.NonEmptyString, head_line: Schema.NonEmptyString, base: version, head: version,
  })),
}).check(Schema.makeFilter((review) => {
  if (review.comparison === "published") {
    return !review.live && review.pull !== undefined && review.after === review.pull.head;
  }

  return review.live && !review.after && Boolean(review.pull) === (review.comparison === "pr-local");
}, { message: "The response did not identify the requested comparison." }));

export const sessionChangesSchema = Schema.Struct({
  review: reviewSchema, root: Schema.String, files: list(changedFileSchema), unsearched: Schema.Finite, full_context: Schema.optional(Schema.Boolean),
});

export type SessionChanges = typeof sessionChangesSchema.Type;

export type ChangedFile = typeof changedFileSchema.Type;

export const uiSettingsSchema = defaultWhenNull(Schema.Record(Schema.String, Schema.String), {});

export const pairTokenSchema = Schema.Struct({ id: Schema.String, token: Schema.RedactedFromValue(Schema.String) });
export const ticketSchema = Schema.Struct({ ticket: Schema.String });

// A terminal stream's text messages (docs/api.md, "Terminals"); its bytes
// travel as binary messages.
export const terminalMessageSchema = Schema.Union([
  Schema.Struct({ type: Schema.Literal("size"), cols: Schema.Finite, rows: Schema.Finite }),
  Schema.Struct({ type: Schema.Literal("end"), reason: Schema.optional(Schema.String) }),
]);

export type Pane = typeof paneSchema.Type;

export type Window = typeof windowSchema.Type;

export type PullRequest = typeof pullRequestSchema.Type;

export type Session = typeof sessionSchema.Type;

export type Attention = typeof attentionSchema.Type;

export type Agent = typeof agentSchema.Type;

export type HostState = typeof hostStateSchema.Type;

export type SessionList = typeof sessionListSchema.Type;

export type DaemonEvent = typeof eventSchema.Type;

export type SubscribeResult = typeof subscribeResultSchema.Type;

export type Hello = typeof helloSchema.Type;

export type ReadResult = typeof readResultSchema.Type;

export type Send = typeof sendSchema.Type;

export type Repo = (typeof reposSchema.Type)["repos"][number];

export type AgentKinds = typeof agentKindsSchema.Type;

export type AgentModel = (typeof agentModelsSchema.Type)["models"][number];

export const agentSkillsSchema = Schema.Struct({
  skills: list(Schema.Struct({ name: Schema.String, description: Schema.optional(Schema.String), insert: Schema.String })),
  listed_at: Schema.String,
});

export type AgentSkill = (typeof agentSkillsSchema.Type)["skills"][number];

export type Automation = typeof automationSchema.Type;

export type AutomationRun = typeof automationRunSchema.Type;

// The API's method and event names this page uses.
export const Method = {
  subscribe: "events.subscribe",
  event: "events.event",
  uiConfig: "ui.config",
  uiGet: "ui.get",
  uiSet: "ui.set",
  read: "agent.read",
  send: "agent.send",
  sendStatus: "agent.send_status",
  input: "agent.input",
  recover: "session.recover",
  preview: "session.preview",
  changes: "session.changes",
  mark: "agent.mark",
  remove: "session.remove",
  set: "session.set",
  refreshMetadata: "session.refresh_metadata",
  restore: "restore.run",
  repos: "repo.list",
  kinds: "agent.kinds",
  models: "agent.models",
  skills: "agent.skills",
  create: "session.create",
  spawn: "agent.spawn",
  worktree: "worktree.create",
  openRepo: "repo.open",
  fork: "agent.fork",
  automations: "automation.list",
  automationSet: "automation.set",
  automationRun: "automation.run",
  automationRemove: "automation.remove",
  automationRuns: "automation.runs",
} as const;

// WORKTREE_TIMEOUT_MS bounds a call that checks out a worktree and starts an
// agent in it (api.WorktreeTimeout).
export const WORKTREE_TIMEOUT_MS = 30 * 60 * 1000;

// LIFECYCLE_TIMEOUT_MS bounds a call that runs hooks or starts agents, as the
// daemon bounds it (api.LifecycleTimeout).
export const LIFECYCLE_TIMEOUT_MS = 15 * 60 * 1000;

// The daemon's error codes the page acts on.
export const ErrorCode = { invalidParams: -32602, untrusted: 1012, configAutomation: 1018, notWaiting: 1019, screenChanged: 1020, noSnapshot: 1022, disabled: 1023, forbidden: 1024 } as const;

export const Event = {
  sessionAdded: "session.added",
  sessionChanged: "session.changed",
  sessionRemoved: "session.removed",
  listChanged: "list.changed",
  hostChanged: "host.changed",
  hostRemoved: "host.removed",
  automationChanged: "automation.changed",
} as const;

// Freshness of a Session row or a Host's link.
export const Freshness = { live: 0, stored: 1, stale: 2 } as const;

/** Daemon errors retain their numeric wire codes for callers that recover. */
export class RpcError extends Schema.TaggedError<RpcError>()("RpcError", {
  code: Schema.Finite,
  message: Schema.String,
}) {}
