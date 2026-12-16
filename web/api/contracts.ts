// The daemon's API as the page reads it (docs/api.md). Every message is parsed
// here, at the transport boundary. Enumerations stay strings, so a newer
// daemon's value shows as itself rather than failing the whole list.
import { z } from "zod";

// The page's policy forbids eval, so zod parses without compiling.
z.config({ jitless: true });

// Go writes an empty slice as null.
function list<T extends z.ZodType>(item: T) {
  return z.array(item).nullish().transform((items) => items ?? []);
}

// The protocol this page speaks; the daemon refuses another major version.
export const PROTOCOL = "3.29";

export const LOCAL_HOST = "local";

export const paneSchema = z.object({
  id: z.string(),
  active: z.boolean().optional(),
  dead: z.boolean().optional(),
  dir: z.string().optional(),
  program: z.string().optional(),
});

export const windowSchema = z.object({
  id: z.string(),
  index: z.number(),
  name: z.string(),
  active: z.boolean(),
  panes: list(paneSchema),
});

export const pullRequestSchema = z.object({
  found: z.boolean(),
  number: z.number().optional(),
  title: z.string().optional(),
  url: z.string().optional(),
  state: z.string().optional(),
  draft: z.boolean().optional(),
  checks: z.string().optional(),
  review: z.string().optional(),
  stack_position: z.number().optional(),
  stack_total: z.number().optional(),
  stack_root: z.number().optional(),
});

export const sessionSchema = z.object({
  host: z.string(),
  instance: z.string().optional(),
  short_id: z.string().optional(),
  id: z.string(),
  name: z.string(),
  last_attached: z.string(),
  category: z.string().optional(),
  alert: z.string().optional(),
  metadata: z.object({
    project: z.string().optional(),
    branch: z.string().optional(),
    pull_request: pullRequestSchema,
  }),
  freshness: z.number(),
  hidden: z.boolean().optional(),
  scanned_at: z.string(),
  windows: list(windowSchema),
});

export const attentionSchema = z.object({
  status: z.string(),
  reason: z.string().optional(),
  returned_at: z.string(),
  seen_at: z.string().optional(),
  settled_at: z.string().optional(),
  snoozed_until: z.string().optional(),
  pinned: z.boolean().optional(),
});

export const agentSchema = z.object({
  id: z.string(),
  host: z.string().optional(),
  kind: z.string(),
  session: z.string(),
  pane: z.string(),
  pid: z.number().optional(),
  state: z.string(),
  outcome: z.string().optional(),
  source: z.string(),
  since: z.string(),
  restored: z.boolean().optional(),
  attention: attentionSchema.optional(),
});

export const capabilitiesSchema = z.object({
  automations: z.boolean(),
  restore_snapshots: z.boolean(),
  web: z.boolean(),
  federation_dial: z.boolean(),
  federation_accept: z.boolean(),
  agent_track: z.boolean(),
  agent_send: z.boolean(),
  agent_answer: z.boolean(),
  agent_launch: z.boolean(),
  multiplexer_tools: z.enum(["off", "read-only", "control"]),
  install_mcp: z.boolean(),
  worktrees: z.boolean(),
  review_metadata: z.boolean(),
});

const hostStateSchema = z.object({
  capabilities: capabilitiesSchema.optional(),
  name: z.string(),
  freshness: z.number(),
  scanned_at: z.string(),
  error: z.string().optional(),
});

export const sessionListSchema = z.object({
  all: list(sessionSchema),
  categories: list(z.string()),
  host_states: list(hostStateSchema),
  capabilities: capabilitiesSchema.optional(),
  warnings: list(z.string()),
  agents: list(agentSchema),
});

export const eventSchema = z.object({
  seq: z.number(),
  type: z.string(),
  session: sessionSchema.optional(),
  list: sessionListSchema.optional(),
  host: z.string().optional(),
});

export const subscribeResultSchema = z.object({
  seq: z.number(),
  generation: z.string(),
  list: sessionListSchema.optional(),
  events: list(eventSchema),
});

export const helloSchema = z.object({
  protocol: z.object({ major: z.number(), minor: z.number() }),
  host: z.string(),
  version: z.string().optional(),
  multiplexer: z.string().optional(),
  terminals: z.boolean().optional(),
  capabilities: capabilitiesSchema.optional(),
});

export const readResultSchema = z.object({
  agent: z.string(),
  screen: z.string().optional(),
  screen_hash: z.string().optional(),
  reply: z.string().optional(),
});

export const sendSchema = z.object({
  id: z.string(),
  agent: z.string(),
  state: z.string(),
  reason: z.string().optional(),
});

export const inputResultSchema = z.object({
  agent: z.string(),
  screen: z.string(),
  screen_hash: z.string(),
  changed: z.boolean(),
  state: z.string(),
});

export const markResultSchema = z.object({ agent: agentSchema });

export const removedSchema = z.object({
  failure: z.string().optional(),
  warnings: list(z.string()),
});

export const restoreReportSchema = z.object({
  restored: list(z.string()),
  skipped: list(z.string()),
  started: list(z.unknown()),
  fallbacks: list(z.object({ session: z.string(), window: z.string(), reason: z.string() })),
  failed: list(z.object({ session: z.string(), error: z.string() })),
  warnings: list(z.string()),
});

export const reposSchema = z.object({
  repos: list(z.object({ name: z.string(), root: z.string(), default_line: z.string().optional() })),
});

const tuning = { model: z.string().optional(), effort: z.string().optional() };

export const agentKindsSchema = z.object({
  default: z.string(),
  installed: list(z.string()),
  options: list(z.object({ kind: z.string(), efforts: list(z.string()), ...tuning })),
});

export const agentModelsSchema = z.object({
  models: list(z.object({ id: z.string(), efforts: list(z.string()) })),
});

// madeSchema reads the session a creation call made and any checkout details.
export const madeSchema = z.object({
  id: z.string().optional(),
  session: z.string().optional(),
  warnings: list(z.string()),
  reused: z.boolean().optional(),
  path: z.string().optional(),
  worktree: z.union([z.object({ path: z.string() }), z.string().transform((path) => ({ path }))]).optional(),
}).transform((made) => ({
  session: made.session ?? made.id ?? "",
  warnings: made.warnings,
  reused: made.reused,
  path: made.path ?? made.worktree?.path,
}));

const automationRunSchema = z.object({
  id: z.string(),
  trigger: z.string(),
  started: z.string(),
  ended: z.string().optional(),
  outcome: z.string().optional(),
  reason: z.string().optional(),
  calls: list(z.object({
    fn: z.string(),
    target: z.string().optional(),
    send: z.string().optional(),
    exit: z.number().optional(),
    error: z.string().optional(),
  })),
});

export const automationSchema = z.object({
  address: z.string(),
  host: z.string(),
  name: z.string(),
  source: z.string(),
  creator: z.object({
    kind: z.string(),
    agent: z.string().optional(),
    agent_kind: z.string().optional(),
    session: z.string().optional(),
    pairing: z.string().optional(),
  }),
  schedule: z.object({
    every: z.string().optional(),
    daily: z.string().optional(),
    weekdays: list(z.string()),
    at: z.string().optional(),
  }).optional(),
  event: z.object({ on: z.string(), session: z.string().optional(), kind: z.string().optional(), outcome: z.string().optional() }).optional(),
  run: z.string().optional(),
  prompt: z.string().optional(),
  target: z.object({
    session: z.string().optional(),
    new: z.string().optional(),
    dir: z.string().optional(),
    kind: z.string().optional(),
    worktree: z.string().optional(),
    profile: z.string().optional(),
    ...tuning,
  }).optional(),
  missed: z.string(),
  cap: z.number(),
  timeout: z.string(),
  next_due: z.string().optional(),
  pause: z.string().optional(),
  failures: z.number().optional(),
  last_run: automationRunSchema.optional(),
});

export const automationListSchema = z.object({ automations: list(automationSchema), warnings: list(z.string()) });
export const automationRunsSchema = z.object({ runs: list(automationRunSchema) });
export const automationRunResultSchema = automationRunSchema;

export const sessionPreviewSchema = z.object({ pane: z.string(), screen: z.string() });

const changedFileSchema = z.object({
  path: z.string(),
  previous_path: z.string().optional(),
  status: z.enum(["added", "deleted", "modified", "untracked"]),
  patch: z.string(),
  problem: z.string().optional(),
  deferred: z.boolean().optional(),
});
export const comparisonSchema = z.enum(["worktree", "published", "pr-local"]);
export type Comparison = z.output<typeof comparisonSchema>;
const version = z.string().min(1);
const reviewSchema = z.object({
  handle: z.string().min(1), key: z.string().min(1), comparison: comparisonSchema,
  before: version, after: version.optional(), live: z.boolean(),
  pull: z.object({
    number: z.number().int().positive(), repository: z.string().min(1), head_repository: z.string().min(1),
    base_line: z.string().min(1), head_line: z.string().min(1), base: version, head: version,
  }).optional(),
}).refine((review) => {
  if (review.comparison === "published") {
    return !review.live && review.pull && review.after === review.pull.head;
  }
  return review.live && !review.after && Boolean(review.pull) === (review.comparison === "pr-local");
}, "The response did not identify the requested comparison.");
export const sessionChangesSchema = z.object({
  review: reviewSchema, root: z.string(), files: list(changedFileSchema), unsearched: z.number(), full_context: z.boolean().optional(),
});
export type SessionChanges = z.output<typeof sessionChangesSchema>;
export type ChangedFile = z.output<typeof changedFileSchema>;

export const uiSettingsSchema = z.record(z.string(), z.string()).nullish().transform((settings) => settings ?? {});

export const pairTokenSchema = z.object({ id: z.string(), token: z.string() });
export const ticketSchema = z.object({ ticket: z.string() });

// A terminal stream's text messages (docs/api.md, "Terminals"); its bytes
// travel as binary messages.
export const terminalMessageSchema = z.discriminatedUnion("type", [
  z.object({ type: z.literal("size"), cols: z.number(), rows: z.number() }),
  z.object({ type: z.literal("end"), reason: z.string().optional() }),
]);

export type Pane = z.output<typeof paneSchema>;
export type Window = z.output<typeof windowSchema>;
export type PullRequest = z.output<typeof pullRequestSchema>;
export type Session = z.output<typeof sessionSchema>;
export type Attention = z.output<typeof attentionSchema>;
export type Agent = z.output<typeof agentSchema>;
export type HostState = z.output<typeof hostStateSchema>;
export type SessionList = z.output<typeof sessionListSchema>;
export type DaemonEvent = z.output<typeof eventSchema>;
export type SubscribeResult = z.output<typeof subscribeResultSchema>;
export type Hello = z.output<typeof helloSchema>;
export type ReadResult = z.output<typeof readResultSchema>;
export type Send = z.output<typeof sendSchema>;
export type Repo = z.output<typeof reposSchema>["repos"][number];
export type AgentKinds = z.output<typeof agentKindsSchema>;
export type AgentModel = z.output<typeof agentModelsSchema>["models"][number];

export const agentSkillsSchema = z.object({
  skills: list(z.object({ name: z.string(), description: z.string().optional(), insert: z.string() })),
  listed_at: z.string(),
});

export type AgentSkill = z.output<typeof agentSkillsSchema>["skills"][number];
export type Automation = z.output<typeof automationSchema>;
export type AutomationRun = z.output<typeof automationRunSchema>;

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
  preview: "session.preview",
  changes: "session.changes",
  mark: "agent.mark",
  remove: "session.remove",
  set: "session.set",
  enrich: "session.enrich",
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

// JSON-RPC errors the page tells apart.
export class RpcError extends Error {
  readonly code: number;
  constructor(code: number, message: string) {
    super(message);
    this.name = "RpcError";
    this.code = code;
  }
}
