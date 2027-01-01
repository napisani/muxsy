// The daemon's API as the page reads it (docs/api.md). Every message is parsed
// here, at the transport boundary. Enumerations stay strings, so a newer
// daemon's value shows as itself rather than failing the whole list.
import { Effect, Schema, SchemaGetter } from "effect";

// Go writes an empty slice as null.
function list<S extends Schema.Constraint>(item: S) {
  return defaultWhenNull(Schema.Array(item), []);
}

function defaultWhenNull<S extends Schema.Constraint>(
  schema: S,
  fallback: S["Encoded"],
) {
  const normalized = Schema.NullOr(Schema.toEncoded(schema)).pipe(
    Schema.decodeTo(schema, {
      decode: SchemaGetter.transform((value) => value ?? fallback),
      encode: SchemaGetter.passthrough(),
    }),
  );

  return normalized.pipe(
    Schema.withDecodingDefault<typeof normalized>(Effect.succeed(fallback)),
  );
}

// The protocol this page speaks; the daemon refuses another major version.
export const PROTOCOL = "6.2";

export const pluginStatusSchema = Schema.Struct({
  backends: Schema.optional(
    Schema.Record(
      Schema.String,
      Schema.Struct({
        needs: Schema.optional(Schema.String),
        problem: Schema.optional(Schema.String),
        generation: Schema.optional(Schema.String),
        settings_schema: Schema.optional(Schema.JsonObject),
      }),
    ),
  ),
  settings: Schema.optional(Schema.Record(Schema.String, Schema.JsonObject)),
  plugins: Schema.Array(
    Schema.Struct({
      id: Schema.String,
      source: Schema.String,
      active: Schema.String.check(Schema.isPattern(/^(?:[a-f0-9]{64})?$/)),
      previous: Schema.String,
      disabled: Schema.Boolean,
      problem: Schema.String,
    }),
  ),
  errors: Schema.optional(
    Schema.Record(Schema.String, Schema.Array(Schema.String)),
  ),
});

export type PluginStatus = typeof pluginStatusSchema.Type;

const widgetSchema = Schema.Struct({
  id: Schema.String,
  revision: Schema.Int,
  title: Schema.String,
  html: Schema.String,
  run: Schema.String,
  pane: Schema.String,
  data: Schema.Json,
  version: Schema.Int,
  state: Schema.Record(Schema.String, Schema.Json),
  updated: Schema.optional(Schema.String),
  opened: Schema.optional(Schema.String),
  template: Schema.optional(Schema.String),
  identity: Schema.optional(Schema.String),
});

export type Widget = typeof widgetSchema.Type;

export const widgetListSchema = Schema.Struct({
  index: list(
    Schema.Struct({
      id: Schema.String,
      revision: Schema.Int,
      version: Schema.Int,
      template: Schema.optional(Schema.String),
    }),
  ),
  generation: Schema.String,
  widgets: list(widgetSchema),
});

export const widgetTemplateSchema = Schema.Struct({
  template: Schema.String,
  title: Schema.String,
});

export const widgetTemplatesSchema = Schema.Struct({
  templates: Schema.Array(
    Schema.Struct({ ...widgetTemplateSchema.fields, digest: Schema.String }),
  ),
});

export const widgetStateSchema = Schema.Struct({ version: Schema.Int });

/** What a frame is asked to do: nothing, or run code and answer the call. */
export const widgetAttentionSchema = Schema.Struct({
  call: Schema.optional(Schema.String),
  code: Schema.optional(Schema.String),
});

export const widgetRefSchema = Schema.Struct({
  id: Schema.String,
  revision: Schema.Int,
});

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

const reviewLinkSchema = Schema.Struct({
  label: Schema.String,
  url: Schema.optional(Schema.String),
});

/** Where others read a session's line: a pull request, or what its host calls one. */
const lineReviewSchema = Schema.Struct({
  id: Schema.String,
  label: Schema.String,
  noun: Schema.optional(Schema.String),
  title: Schema.optional(Schema.String),
  url: Schema.optional(Schema.String),
  state: Schema.optional(Schema.String),
  base: Schema.optional(Schema.String),
  verdict: Schema.optional(Schema.String),
  checks: Schema.optional(Schema.String),
  /** The checks that failed, by name. */
  failing: Schema.optional(Schema.Array(Schema.String)),
  /** How many of the reviewers' comments are open. */
  comments: Schema.optional(Schema.Finite),
  stack: Schema.optional(
    Schema.Struct({
      position: Schema.Finite,
      total: Schema.Finite,
      root: Schema.String,
      below: Schema.optional(reviewLinkSchema),
      above: Schema.optional(reviewLinkSchema),
    }),
  ),
});

/** What a session's checkout holds that others may not have. A count left out is none or not known. */
const workSchema = Schema.Struct({
  base: Schema.optional(Schema.String),
  uncommitted: Schema.optional(Schema.Finite),
  ahead: Schema.optional(Schema.Finite),
  behind: Schema.optional(Schema.Finite),
});

const facetValuesSchema = Schema.Record(
  Schema.String,
  Schema.Array(Schema.String),
);

/** A built-in facet's definition; a key none names is a label (4.2). */
export const facetSchema = Schema.Struct({
  key: Schema.String,
  title: Schema.String,
  values: Schema.optional(Schema.Array(Schema.String)),
  default: Schema.optional(Schema.String),
  other: Schema.optional(Schema.String),
  none: Schema.optional(Schema.String),
  names: Schema.optional(Schema.Record(Schema.String, Schema.String)),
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
  labels: Schema.optional(Schema.Record(Schema.String, Schema.String)),
  facets: Schema.optional(facetValuesSchema),
  metadata: Schema.Struct({
    project: Schema.optional(Schema.String),
    line: Schema.optional(Schema.String),
    review: Schema.optional(lineReviewSchema),
    work: Schema.optional(workSchema),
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

/** Who started an agent (3.39): a person, an agent identity, an automation or a peer host. */
export const initiatorSchema = Schema.Struct({
  kind: Schema.String,
  id: Schema.optional(Schema.String),
});

export const agentSchema = Schema.Struct({
  id: Schema.String,
  /** The durable agent (g3) this run belongs to, once its conversation is known (3.38). */
  identity: Schema.optional(Schema.String),
  initiator: Schema.optional(initiatorSchema),
  labels: Schema.optional(Schema.Record(Schema.String, Schema.String)),
  facets: Schema.optional(facetValuesSchema),
  host: Schema.optional(Schema.String),
  kind: Schema.String,
  session: Schema.String,
  pane: Schema.String,
  pid: Schema.optional(Schema.Finite),
  state: Schema.String,
  outcome: Schema.optional(Schema.String),
  source: Schema.String,
  since: Schema.String,
  model: Schema.optional(Schema.String),
  effort: Schema.optional(Schema.String),
  selection_since: Schema.optional(Schema.String),
  features: Schema.optional(
    Schema.Struct({
      model: Schema.optional(Schema.Boolean),
      effort: Schema.optional(Schema.Boolean),
      context: Schema.optional(Schema.Boolean),
      usage: Schema.optional(Schema.Boolean),
      duration: Schema.optional(Schema.Boolean),
      compaction: Schema.optional(Schema.Boolean),
      failure: Schema.optional(Schema.Boolean),
      conversation_tuning: Schema.optional(Schema.Boolean),
    }),
  ),
  resources: Schema.optional(
    Schema.Struct({
      context: Schema.optional(
        Schema.Struct({
          at: Schema.String,
          used: Schema.Int,
          window: Schema.Int,
        }),
      ),
      request: Schema.optional(
        Schema.Struct({
          at: Schema.String,
          duration_ms: Schema.optional(Schema.Int),
          usage: Schema.optional(
            Schema.Struct({
              input: Schema.Int,
              output: Schema.Int,
              cache_read: Schema.Int,
              cache_write: Schema.Int,
            }),
          ),
        }),
      ),
      compacted_at: Schema.optional(Schema.String),
      failure: Schema.optional(Schema.String),
    }),
  ),
  activity: Schema.optional(
    Schema.Struct({
      turn_started: Schema.optional(Schema.String),
      last_started: Schema.optional(Schema.String),
      last_ended: Schema.optional(Schema.String),
      last_tool: Schema.optional(Schema.String),
      tool_at: Schema.optional(Schema.String),
      last_activity: Schema.optional(Schema.String),
      queued_since: Schema.optional(Schema.String),
    }),
  ),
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
  terminals: Schema.optional(Schema.Boolean),
});

export const sessionListSchema = Schema.Struct({
  all: list(sessionSchema),
  categories: list(Schema.String),
  facets: list(facetSchema),
  host_states: list(hostStateSchema),
  capabilities: Schema.optional(capabilitiesSchema),
  warnings: list(Schema.String),
  agents: list(agentSchema),
});

export const eventSchema = Schema.Struct({
  plugin: Schema.optional(Schema.String),
  signal: Schema.optional(Schema.String),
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
  dev_feedback: Schema.optional(Schema.Boolean),
  capabilities: Schema.optional(capabilitiesSchema),
});

export const readResultSchema = Schema.Struct({
  agent: Schema.String,
  screen: Schema.optional(Schema.String),
  screen_hash: Schema.optional(Schema.String),
  reply: Schema.optional(Schema.String),
});

/** A prompt and what came of it, as the agent's own record has it. */
const turnSchema = Schema.Struct({
  id: Schema.String,
  prompt: Schema.String,
  from: Schema.optional(Schema.String),
  via: Schema.optional(Schema.String),
  widget: Schema.optional(Schema.String),
  automation: Schema.optional(Schema.String),
  /** The latest of step_count steps. One without a tool is something said on the way. */
  steps: Schema.optional(
    Schema.Array(
      Schema.Struct({
        tool: Schema.optional(Schema.String),
        text: Schema.optional(Schema.String),
        input: Schema.optional(Schema.Json),
        call: Schema.optional(Schema.String),
        widget: Schema.optional(Schema.String),
        output: Schema.optional(Schema.String),
      }),
    ),
  ),
  step_count: Schema.optional(Schema.Finite),
  answer: Schema.optional(Schema.String),
  cut: Schema.optional(Schema.Boolean),
  running: Schema.optional(Schema.Boolean),
  outcome: Schema.optional(Schema.String),
  began: Schema.optional(Schema.String),
  ended: Schema.optional(Schema.String),
});

export const historySchema = Schema.Struct({
  agent: Schema.String,
  turns: Schema.Array(turnSchema),
  older: Schema.optional(Schema.String),
  /** Why there is no conversation to show. */
  problem: Schema.optional(Schema.String),
});

export const sendSchema = Schema.Struct({
  created: Schema.optional(Schema.String),
  id: Schema.String,
  agent: Schema.String,
  state: Schema.String,
  reason: Schema.optional(Schema.String),
  from: Schema.optional(Schema.String),
  message: Schema.optional(Schema.String),
  via: Schema.optional(Schema.String),
  widget: Schema.optional(Schema.String),
  pane: Schema.optional(Schema.String),
  automation: Schema.optional(Schema.String),
  dismissible: Schema.optional(Schema.Boolean),
});

export const queueSchema = Schema.Struct({ sends: list(sendSchema) });

export const inputResultSchema = Schema.Struct({
  agent: Schema.String,
  screen: Schema.String,
  screen_hash: Schema.String,
  changed: Schema.Boolean,
  state: Schema.String,
});

export const markResultSchema = Schema.Struct({ agent: agentSchema });

/** An agent with no run, which agent.resume starts again (3.38). */
export const stoppedAgentSchema = Schema.Struct({
  id: Schema.String,
  host: Schema.optional(Schema.String),
  kind: Schema.String,
  dir: Schema.optional(Schema.String),
  session: Schema.optional(Schema.String),
  session_name: Schema.optional(Schema.String),
  seen: Schema.String,
  initiator: Schema.optional(initiatorSchema),
  labels: Schema.optional(Schema.Record(Schema.String, Schema.String)),
});

export const stoppedSchema = Schema.Struct({
  agents: Schema.Array(stoppedAgentSchema),
});

export type StoppedAgent = typeof stoppedAgentSchema.Type;

export const removedSchema = Schema.Struct({
  failure: Schema.optional(Schema.String),
  warnings: list(Schema.String),
});

export const restoreReportSchema = Schema.Struct({
  restored: list(Schema.String),
  skipped: list(Schema.String),
  started: list(Schema.Unknown),
  fallbacks: list(
    Schema.Struct({
      session: Schema.String,
      window: Schema.String,
      reason: Schema.String,
    }),
  ),
  failed: list(Schema.Struct({ session: Schema.String, error: Schema.String })),
  warnings: list(Schema.String),
});

export const reposSchema = Schema.Struct({
  repos: list(
    Schema.Struct({
      name: Schema.String,
      root: Schema.String,
      default_line: Schema.optional(Schema.String),
      /** What its review host calls a review; without one none can be checked out. */
      review_noun: Schema.optional(Schema.String),
    }),
  ),
});

const tuning = {
  model: Schema.optional(Schema.String),
  effort: Schema.optional(Schema.String),
};

export const agentKindsSchema = Schema.Struct({
  default: Schema.String,
  installed: list(Schema.String),
  options: list(
    Schema.Struct({
      kind: Schema.String,
      fixed_model: Schema.optional(Schema.Boolean),
      efforts: list(Schema.String),
      ...tuning,
    }),
  ),
});

export const agentModelsSchema = Schema.Struct({
  models: list(
    Schema.Struct({ id: Schema.String, efforts: list(Schema.String) }),
  ),
});

const checkoutSchema = Schema.Struct({ path: Schema.String });

const worktreeSchema = Schema.String.pipe(
  Schema.decodeTo(checkoutSchema, {
    decode: SchemaGetter.transform((path) => ({ path })),
    encode: SchemaGetter.transform(({ path }) => path),
  }),
);

const createdSchema = Schema.Struct({
  id: Schema.optional(Schema.String),
  session: Schema.optional(Schema.String),
  warnings: list(Schema.String),
  reused: Schema.optional(Schema.Boolean),
  path: Schema.optional(Schema.String),
  worktree: Schema.optional(Schema.Union([checkoutSchema, worktreeSchema])),
});

/** Normalizes creation replies from both session and worktree methods. */
export const madeSchema = createdSchema.pipe(
  Schema.decodeTo(
    Schema.Struct({
      session: Schema.String,
      warnings: Schema.Array(Schema.String),
      reused: Schema.UndefinedOr(Schema.Boolean),
      path: Schema.UndefinedOr(Schema.String),
    }),
    {
      decode: SchemaGetter.transform((made) => ({
        session: made.session ?? made.id ?? "",
        warnings: made.warnings,
        reused: made.reused,
        path: made.path ?? made.worktree?.path,
      })),
      encode: SchemaGetter.passthrough(),
    },
  ),
);

const automationRunSchema = Schema.Struct({
  expect: Schema.optional(Schema.String),
  revision: Schema.optional(Schema.String),
  agent_work: Schema.optional(
    Schema.Struct({
      duration_ms: Schema.Finite,
      tokens: Schema.optional(
        Schema.Struct({
          input: Schema.Finite,
          output: Schema.Finite,
        }),
      ),
    }),
  ),
  id: Schema.String,
  trigger: Schema.String,
  started: Schema.String,
  ended: Schema.optional(Schema.String),
  outcome: Schema.optional(Schema.String),
  reason: Schema.optional(Schema.String),
  calls: list(
    Schema.Struct({
      fn: Schema.String,
      work: Schema.optional(
        Schema.Struct({
          phase: Schema.String,
          agent: Schema.optional(Schema.String),
          observed_wait: Schema.optional(Schema.Boolean),
          started: Schema.optional(Schema.String),
          ended: Schema.optional(Schema.String),
        }),
      ),
      report: Schema.optional(
        Schema.Struct({
          send: Schema.String,
          state: Schema.String,
          summary: Schema.String,
          ref: Schema.optional(Schema.String),
          agent: Schema.String,
          at: Schema.String,
        }),
      ),
      target: Schema.optional(Schema.String),
      send: Schema.optional(Schema.String),
      exit: Schema.optional(Schema.Finite),
      error: Schema.optional(Schema.String),
    }),
  ),
});

const authorSchema = Schema.Struct({
  kind: Schema.String,
  agent: Schema.optional(Schema.String),
  host: Schema.optional(Schema.String),
  agent_kind: Schema.optional(Schema.String),
  session: Schema.optional(Schema.String),
  pairing: Schema.optional(Schema.String),
});

export const automationSchema = Schema.Struct({
  address: Schema.String,
  host: Schema.String,
  name: Schema.String,
  source: Schema.String,
  creator: authorSchema,
  editor: Schema.optional(authorSchema),
  time_zone: Schema.optional(Schema.String),
  setup_notes: Schema.optional(Schema.Array(Schema.String)),
  expect: Schema.optional(Schema.String),
  revision: Schema.optional(Schema.String),
  schedule: Schema.optional(
    Schema.Struct({
      every: Schema.optional(Schema.String),
      daily: Schema.optional(Schema.String),
      weekdays: list(Schema.String),
      at: Schema.optional(Schema.String),
    }),
  ),
  event: Schema.optional(
    Schema.Struct({
      on: Schema.String,
      session: Schema.optional(Schema.String),
      kind: Schema.optional(Schema.String),
      outcome: Schema.optional(Schema.String),
    }),
  ),
  run: Schema.optional(Schema.String),
  prompt: Schema.optional(Schema.String),
  target: Schema.optional(
    Schema.Struct({
      session: Schema.optional(Schema.String),
      new: Schema.optional(Schema.String),
      dir: Schema.optional(Schema.String),
      kind: Schema.optional(Schema.String),
      worktree: Schema.optional(Schema.String),
      profile: Schema.optional(Schema.String),
      ...tuning,
      continue_conversation: Schema.optional(Schema.Boolean),
    }),
  ),
  missed: Schema.String,
  cap: Schema.Finite,
  timeout: Schema.String,
  close_after: Schema.optional(Schema.String),
  next_due: Schema.optional(Schema.String),
  pause: Schema.optional(Schema.String),
  failures: Schema.optional(Schema.Finite),
  last_run: Schema.optional(automationRunSchema),
});

export const automationListSchema = Schema.Struct({
  automations: list(automationSchema),
  warnings: list(Schema.String),
});

export const automationRunsSchema = Schema.Struct({
  work_overflow: Schema.optional(Schema.Boolean),
  runs: list(automationRunSchema),
});

export const automationRunResultSchema = automationRunSchema;

export const sessionPreviewSchema = Schema.Struct({
  pane: Schema.String,
  screen: Schema.String,
});

const changedFileSchema = Schema.Struct({
  path: Schema.String,
  previous_path: Schema.optional(Schema.String),
  status: Schema.Literals(["added", "deleted", "modified", "untracked"]),
  patch: Schema.String,
  problem: Schema.optional(Schema.String),
  deferred: Schema.optional(Schema.Boolean),
});

export const comparisonSchema = Schema.Literals([
  "worktree",
  "published",
  "everything",
]);

export type Comparison = typeof comparisonSchema.Type;

const version = Schema.NonEmptyString;

const reviewSchema = Schema.Struct({
  handle: Schema.NonEmptyString,
  key: Schema.NonEmptyString,
  comparison: comparisonSchema,
  before: version,
  after: Schema.optional(version),
  live: Schema.Boolean,
  published: Schema.optional(
    Schema.Struct({
      id: Schema.NonEmptyString,
      label: Schema.NonEmptyString,
      noun: Schema.String,
      repository: Schema.NonEmptyString,
      head_repository: Schema.NonEmptyString,
      base_line: Schema.NonEmptyString,
      head_line: Schema.NonEmptyString,
      base: version,
      head: version,
    }),
  ),
}).check(
  Schema.makeFilter(
    (review) => {
      if (review.comparison === "published") {
        return (
          !review.live &&
          review.published !== undefined &&
          review.after === review.published.head
        );
      }

      return (
        review.live &&
        !review.after &&
        Boolean(review.published) === (review.comparison === "everything")
      );
    },
    { message: "The response did not identify the requested comparison." },
  ),
);

export const sessionFilesSchema = Schema.Struct({
  checkout: Schema.String,
  paths: Schema.Array(Schema.String),
  directories: Schema.optional(Schema.Array(Schema.String)),
  next: Schema.optional(Schema.Int),
  kind_counts: Schema.optional(Schema.Record(Schema.String, Schema.Int)),
});

export type FilePage = typeof sessionFilesSchema.Type;

export const sessionFileSchema = Schema.Struct({
  text: Schema.String,
  fingerprint: Schema.String,
});

export const sessionSearchSchema = Schema.Struct({
  matches: Schema.Array(
    Schema.Struct({
      path: Schema.String,
      line: Schema.Int,
      text: Schema.String,
    }),
  ),
  skipped: Schema.Int,
  truncated: Schema.Boolean,
});

export const sessionChangesSchema = Schema.Struct({
  review: reviewSchema,
  root: Schema.String,
  files: list(changedFileSchema),
  unsearched: Schema.Finite,
  full_context: Schema.optional(Schema.Boolean),
});

export type SessionChanges = typeof sessionChangesSchema.Type;

export type ChangedFile = typeof changedFileSchema.Type;

export const uiSettingsSchema = defaultWhenNull(
  Schema.Record(Schema.String, Schema.String),
  {},
);

export const pairTokenSchema = Schema.Struct({
  id: Schema.String,
  token: Schema.RedactedFromValue(Schema.String),
});

export const ticketSchema = Schema.Struct({ ticket: Schema.String });

// A terminal stream's text messages (docs/api.md, "Terminals"); its bytes
// travel as binary messages.
export const terminalMessageSchema = Schema.Union([
  Schema.Struct({
    type: Schema.Literal("size"),
    cols: Schema.Finite,
    rows: Schema.Finite,
  }),
  Schema.Struct({
    type: Schema.Literal("end"),
    reason: Schema.optional(Schema.String),
  }),
]);

export type Pane = typeof paneSchema.Type;

export type Window = typeof windowSchema.Type;

export type Work = typeof workSchema.Type;

export type LineReview = typeof lineReviewSchema.Type;

export type Facet = typeof facetSchema.Type;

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

export type Turn = typeof turnSchema.Type;

export type History = typeof historySchema.Type;

export type Repo = (typeof reposSchema.Type)["repos"][number];

export type AgentKinds = typeof agentKindsSchema.Type;

export type AgentModel = (typeof agentModelsSchema.Type)["models"][number];

export const agentSkillsSchema = Schema.Struct({
  skills: list(
    Schema.Struct({
      name: Schema.String,
      description: Schema.optional(Schema.String),
      insert: Schema.String,
    }),
  ),
  listed_at: Schema.String,
});

export type AgentSkill = (typeof agentSkillsSchema.Type)["skills"][number];

export type Automation = typeof automationSchema.Type;

export type AutomationRun = typeof automationRunSchema.Type;

export {
  LIFECYCLE_TIMEOUT_MS,
  LOCAL_HOST,
  Method,
  WORKTREE_TIMEOUT_MS,
} from "./rpc-methods.ts";

// The daemon's error codes the page acts on.
export const ErrorCode = {
  invalidParams: -32602,
  untrusted: 1012,
  configAutomation: 1018,
  notWaiting: 1019,
  screenChanged: 1020,
  noSnapshot: 1022,
  disabled: 1023,
  forbidden: 1024,
} as const;

export { Event } from "./event-names.ts";

// Freshness of a Session row or a Host's link.
export const Freshness = { live: 0, stored: 1, stale: 2 } as const;

/** Daemon errors retain their numeric wire codes for callers that recover. */
export class RpcError extends Schema.TaggedError<RpcError>()("RpcError", {
  code: Schema.Finite,
  message: Schema.String,
}) {}
