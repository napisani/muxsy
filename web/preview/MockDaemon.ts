import type { Plugin } from "../extensions/contracts.ts";
import { previewHistory } from "./conversation.ts";
import { Clock, Effect, Schema } from "effect";
import { AtomRef } from "effect/reactivity";
import { HttpProblem } from "../api/pairing.ts";
import {
  ErrorCode,
  Method,
  RpcError,
  comparisonSchema,
  type Agent,
  type SessionList,
} from "../api/contracts.ts";
import type { DaemonSnapshot } from "../api/daemonStore.ts";
import {
  ConnectionProblem,
  MalformedReply,
  type CallProblem,
  type JsonValue,
} from "../api/rpc.ts";
import type { WebDaemon } from "../hooks/useDaemon.ts";
import { Attention } from "../model/lamp.ts";
import { AgentState, asking, qualified } from "../model/present.ts";
import { previewAutomations } from "./automations.ts";
import { previewChanges, previewFiles } from "./changes.ts";
import { fuzzy } from "../model/source/fileNavigation.ts";
import {
  escapeRegex,
  fileKind,
  fileKinds,
} from "../model/source/changeModel.ts";
import { globsMatcher, parseGlobs } from "../model/source/pathGlob.ts";
import { longReply, previewList, previewScreen } from "./data.ts";

function markedStatus(
  agent: Agent,
  marks: NonNullable<Agent["attention"]>,
  now: number,
) {
  if (marks.snoozed_until && Date.parse(marks.snoozed_until) > now) {
    return Attention.snoozed;
  }

  if (asking(agent)) {
    return Attention.needsYou;
  }

  if (marks.returned_at <= (marks.settled_at ?? "")) {
    return Attention.settled;
  }

  if (agent.state === AgentState.working) {
    return Attention.working;
  }

  if (marks.returned_at > (marks.seen_at ?? "")) {
    return marks.reason === "failed" ? Attention.needsYou : Attention.unread;
  }

  return Attention.idle;
}

const historyParams = Schema.Struct({
  agent: Schema.String,
  before: Schema.optional(Schema.String),
});

const addressParams = Schema.Struct({ agent: Schema.String });
const automationParams = Schema.Struct({ automation: Schema.String });
const agentKind = Schema.Literals(["claude", "codex", "pi"]);

const skillTarget = Schema.Union([
  addressParams,
  Schema.Struct({ kind: agentKind }),
]);

const skillPrefixes = { claude: "/", codex: "$", pi: "/skill:" };

const previewSkills = [
  {
    name: "code-simplification",
    description: "Simplify code without changing behavior",
  },
  { name: "diagnosing-bugs", description: "Reproduce a bug and test the fix" },
  { name: "doc-coauthoring", description: "Draft and refine documentation" },
  { name: "review", description: "Review the proposed changes" },
  { name: "review-tests", description: "Look for gaps in test coverage" },
];

const textParams = Schema.Struct({
  ...addressParams.fields,
  text: Schema.String,
});

const answerParams = Schema.Struct({
  ...textParams.fields,
  screen_hash: Schema.String,
});

const markParams = Schema.Struct({
  ...addressParams.fields,
  action: Schema.Literals([
    "seen",
    "settle",
    "unsettle",
    "snooze",
    "unsnooze",
    "pin",
    "unpin",
  ]),
  through: Schema.optional(Schema.String),
  until: Schema.optional(Schema.String),
});

const changeParams = Schema.Struct({
  comparison: Schema.optional(comparisonSchema),
  handle: Schema.optional(comparisonSchema),
  session: Schema.String,
  contains: Schema.optional(Schema.String),
  path: Schema.optional(Schema.String),
  full_context: Schema.optional(Schema.Boolean),
});

const previewSource = Effect.fnUntraced(function* (
  method: string,
  params: JsonValue,
) {
  if (method === Method.cancelSearch) {
    return {};
  }

  if (method === Method.files) {
    const { directory, find, kinds, count_kinds } =
      yield* Schema.decodeUnknownEffect(
        Schema.Struct({
          kinds: Schema.optional(Schema.Array(Schema.String)),
          count_kinds: Schema.optional(Schema.Boolean),
          directory: Schema.optional(Schema.String),
          find: Schema.optional(Schema.String),
        }),
      )(params);

    const paths = [...previewFiles.keys()].filter(
      (path) => !kinds || kinds.includes(fileKind(path)),
    );

    if (count_kinds) {
      const counts = Object.fromEntries(
        fileKinds.map((kind) => [
          kind,
          paths.filter((path) => fileKind(path) === kind).length,
        ]),
      );

      return { checkout: "preview", paths: [], kind_counts: counts };
    }

    if (find !== undefined) {
      return {
        checkout: "preview",
        paths: paths.filter((path) => fuzzy(path, find)),
      };
    }

    const prefix = directory ? directory + "/" : "";
    const entries = paths.filter((path) => path.startsWith(prefix));

    const folders = entries.map((path) =>
      path.indexOf("/", prefix.length) < 0
        ? ""
        : path.slice(0, path.indexOf("/", prefix.length)),
    );

    return {
      checkout: "preview",
      directories: [...new Set(folders.filter(Boolean))],
      paths: entries.filter((_, index) => !folders[index]),
    };
  }

  if (method === Method.file) {
    const { path } = yield* Schema.decodeUnknownEffect(
      Schema.Struct({ path: Schema.String }),
    )(params);

    const text = previewFiles.get(path);

    if (text === undefined) {
      return yield* new RpcError({
        code: ErrorCode.invalidParams,
        message: "File unavailable.",
      });
    }

    return { fingerprint: path, text };
  }

  const search = yield* Schema.decodeUnknownEffect(
    Schema.Struct({
      kinds: Schema.optional(Schema.Array(Schema.String)),
      query: Schema.String,
      include: Schema.String,
      exclude: Schema.String,
      regex: Schema.Boolean,
      case_sensitive: Schema.Boolean,
    }),
  )(params);

  const pattern = yield* Effect.try({
    try: () =>
      new RegExp(
        search.regex ? search.query : escapeRegex(search.query),
        search.case_sensitive ? "" : "i",
      ),
    catch: () =>
      new RpcError({
        code: ErrorCode.invalidParams,
        message: "Invalid search expression.",
      }),
  });

  const include = parseGlobs(search.include);
  const exclude = parseGlobs(search.exclude);

  if (!include.globs || !exclude.globs) {
    return yield* new RpcError({
      code: ErrorCode.invalidParams,
      message: include.error ?? exclude.error ?? "Invalid path glob.",
    });
  }

  const included = globsMatcher(include.globs);

  const excluded = exclude.globs.length
    ? globsMatcher(exclude.globs)
    : undefined;

  const matches = [...previewFiles].flatMap(([path, file]) => {
    if (
      (search.kinds && !search.kinds.includes(fileKind(path))) ||
      !included(path) ||
      excluded?.(path)
    ) {
      return [];
    }

    return file
      .split("\n")
      .flatMap((text, index) =>
        pattern.test(text) ? [{ path, line: index + 1, text }] : [],
      );
  });

  return { matches, skipped: 0, truncated: false };
});

export class MockDaemon implements WebDaemon {
  #state: AtomRef.AtomRef<DaemonSnapshot & { list: SessionList }>;
  #automations;
  #replies = new Map([
    ["checkout", longReply],
    ["search", "The search layout is ready for review."],
    ["studio/docs", "I updated the onboarding guide and verified the links."],
  ]);
  readonly snapshotRef: AtomRef.ReadonlyRef<DaemonSnapshot>;

  readonly #plugin?: Plugin;
  constructor(now: number, list = previewList(now), plugin?: Plugin) {
    this.#plugin = plugin;
    this.#state = AtomRef.make<DaemonSnapshot & { list: SessionList }>({
      connection: { state: "live" },
      list,
      settings: {},
      self: "Mock preview",
      automations: 0,
    });
    this.#automations = previewAutomations(now);
    this.snapshotRef = this.#state;
  }

  setSetting(key: string, value: string) {
    return Effect.sync(() => {
      this.#state.update((state) => ({
        ...state,
        settings: { ...state.settings, [key]: value },
      }));
    });
  }

  pairWith() {
    return Effect.sync(() => {
      this.#state.update((state) => ({
        ...state,
        connection: {
          state: "unpaired",
          problem: "The mock preview does not pair with a daemon.",
        },
      }));
    });
  }

  ticket() {
    return Effect.fail(
      new HttpProblem({
        message: "The mock preview shows terminal snapshots only.",
      }),
    );
  }

  call<T>(
    method: string,
    params: JsonValue,
    schema: Schema.ConstraintDecoder<T>,
  ): Effect.Effect<T, CallProblem> {
    if (method === Method.widgetList || method === Method.widgetPinned) {
      return Schema.decodeUnknownEffect(schema)({
        generation: "preview",
        widgets: [],
      }).pipe(Effect.orDie);
    }

    if (method === Method.queue) {
      return Schema.decodeUnknownEffect(schema)({ sends: [] }).pipe(
        Effect.orDie,
      );
    }

    const request =
      method === Method.cancelSearch ||
      method === Method.files ||
      method === Method.file ||
      method === Method.search
        ? previewSource(method, params)
        : this.#result(method, params);

    return request.pipe(
      Effect.flatMap(Schema.decodeUnknownEffect(schema)),
      Effect.catchTag("SchemaError", () =>
        Effect.fail(
          new MalformedReply({ message: `${method}: invalid preview data` }),
        ),
      ),
    );
  }

  #agent(address: string) {
    const agent = this.#state.value.list.agents.find(
      (entry) => qualified(entry.host, entry.id) === address,
    );

    return agent
      ? Effect.succeed(agent)
      : Effect.fail(
          new ConnectionProblem({
            message: `No preview agent named ${address}.`,
          }),
        );
  }

  #updateAgent(old: Agent, updated: Agent): void {
    this.#state.update((state) => ({
      ...state,
      list: {
        ...state.list,
        agents: state.list.agents.map((entry) =>
          entry === old ? updated : entry,
        ),
      },
    }));
  }

  #history = Effect.fnUntraced(function* (this: MockDaemon, params: JsonValue) {
    const { agent, before } =
      yield* Schema.decodeUnknownEffect(historyParams)(params);

    const { state } = yield* this.#agent(agent);

    return previewHistory(
      agent,
      this.#replies.get(agent) ?? "",
      state === AgentState.working,
      before,
      yield* Clock.currentTimeMillis,
    );
  });

  #input = Effect.fnUntraced(function* (this: MockDaemon, params: JsonValue) {
    const { agent, text, screen_hash } =
      yield* Schema.decodeUnknownEffect(answerParams)(params);

    const current = yield* this.#agent(agent);

    if (!asking(current)) {
      return yield* new RpcError({
        code: ErrorCode.notWaiting,
        message: "The preview agent is not waiting.",
      });
    }

    if (screen_hash !== current.since) {
      return yield* new RpcError({
        code: ErrorCode.screenChanged,
        message: "The preview question changed.",
      });
    }

    const updated = yield* this.#receive(agent, text);

    return {
      agent,
      state: updated.state,
      screen: previewScreen(updated.state),
      screen_hash: updated.since,
      changed: true,
    };
  });

  #sample = Effect.fnUntraced(function* (this: MockDaemon, params: JsonValue) {
    const { plugin, operation } = yield* Schema.decodeUnknownEffect(
      Schema.Struct({ plugin: Schema.String, operation: Schema.String }),
    )(params);

    const samples = this.#plugin?.preview;

    if (
      !samples ||
      this.#plugin?.id !== plugin ||
      !Object.hasOwn(samples, operation)
    ) {
      return yield* new ConnectionProblem({
        message:
          "Add preview." +
          operation +
          " to the plugin's definition to simulate this call.",
      });
    }

    return { result: samples[operation] };
  });

  #result = Effect.fnUntraced(function* (
    this: MockDaemon,
    method: string,
    params: JsonValue,
  ) {
    switch (method) {
      case Method.pluginCall:
        return yield* this.#sample(params);
      case Method.history:
        return yield* this.#history(params);
      case Method.read: {
        const { agent } =
          yield* Schema.decodeUnknownEffect(addressParams)(params);

        const { state, since } = yield* this.#agent(agent);

        return {
          agent,
          reply: this.#replies.get(agent),
          screen: previewScreen(state),
          screen_hash: since,
        };
      }

      case Method.send: {
        const { agent, text } =
          yield* Schema.decodeUnknownEffect(textParams)(params);

        yield* this.#receive(agent, text);

        return { id: "mock-message", agent, state: "submitted" };
      }

      case Method.input:
        return yield* this.#input(params);
      case Method.mark:
        return {
          agent: yield* this.#mark(
            yield* Schema.decodeUnknownEffect(markParams)(params),
          ),
        };
      case Method.refreshMetadata:
        return { failed: 0, already_running: false };
      case Method.preview:
        return {
          pane: "%shell",
          screen:
            "\x1b[36m$ tail -f server.log\x1b[0m\ninfo  Server listening on port 3000\ninfo  GET /health 200 4ms",
        };
      case Method.restore:
        return yield* new RpcError({
          code: ErrorCode.noSnapshot,
          message: "No saved layout in the mock preview.",
        });
      case Method.changes: {
        const { contains, ...input } =
          yield* Schema.decodeUnknownEffect(changeParams)(params);

        const pattern = contains
          ? yield* Effect.try({
              try: () =>
                new RegExp(contains, /[A-Z]/.test(contains) ? "" : "i"),
              catch: () =>
                new RpcError({
                  code: ErrorCode.invalidParams,
                  message: "Invalid search expression.",
                }),
            })
          : undefined;

        return previewChanges(input, pattern);
      }

      case Method.repos:
        return {
          repos: [
            {
              name: "storefront",
              root: "/demo/storefront",
              default_line: "main",
            },
          ],
        };
      case Method.kinds:
        return { default: "claude", installed: agentKind.literals };
      case Method.models:
        return { models: [] };
      case Method.skills: {
        const target = yield* Schema.decodeUnknownEffect(skillTarget)(params);

        const kind =
          "agent" in target
            ? yield* Schema.decodeUnknownEffect(agentKind)(
                (yield* this.#agent(target.agent)).kind,
              )
            : target.kind;

        const prefix = skillPrefixes[kind];

        return {
          skills: previewSkills.map((skill) => ({
            ...skill,
            insert: prefix + skill.name,
          })),
          listed_at: new Date(yield* Clock.currentTimeMillis).toISOString(),
        };
      }

      case Method.automations:
        return {
          automations: this.#automations.map(({ runs, ...automation }) => ({
            ...automation,
            last_run: runs.at(-1),
          })),
          warnings: [],
        };
      case Method.automationRuns: {
        const { automation } =
          yield* Schema.decodeUnknownEffect(automationParams)(params);

        const entry = this.#automations.find(
          (candidate) => candidate.address === automation,
        );

        if (!entry) {
          return yield* new ConnectionProblem({
            message: `No preview automation named ${automation}.`,
          });
        }

        return { runs: entry.runs };
      }

      default:
        return yield* new ConnectionProblem({
          message: `${method} is not simulated in the mock preview.`,
        });
    }
  });

  #receive = Effect.fnUntraced(function* (
    this: MockDaemon,
    address: string,
    text: string,
  ) {
    const agent = yield* this.#agent(address);
    const now = new Date(yield* Clock.currentTimeMillis).toISOString();

    const quoted = text
      .split("\n")
      .map((line) => `    ${line}`)
      .join("\n");

    this.#replies.set(address, `**Mock reply**\n\nReceived:\n\n${quoted}`);

    const updated = {
      ...agent,
      state: AgentState.settled,
      outcome: "ok",
      since: now,
      attention: {
        status: Attention.unread,
        returned_at: now,
        pinned: agent.attention?.pinned,
      },
    };

    this.#updateAgent(agent, updated);

    return updated;
  });

  #mark = Effect.fnUntraced(function* (
    this: MockDaemon,
    { agent: address, action, through, until }: typeof markParams.Type,
  ) {
    const agent = yield* this.#agent(address);
    const now = yield* Clock.currentTimeMillis;

    if (!agent.attention) {
      return yield* new ConnectionProblem({
        message: "This preview agent has no Inbox marks.",
      });
    }

    const attention = { ...agent.attention };

    switch (action) {
      case "seen":
        attention.seen_at = through;
        break;
      case "settle":
        if (through && through !== attention.returned_at) {
          return yield* new ConnectionProblem({
            message: "The agent changed since it was shown.",
          });
        }

        attention.settled_at = new Date(now).toISOString();
        attention.seen_at = attention.settled_at;
        break;
      case "unsettle":
        delete attention.settled_at;
        break;
      case "snooze":
        attention.snoozed_until = until;
        break;
      case "unsnooze":
        delete attention.snoozed_until;
        break;
      case "pin":
        attention.pinned = true;
        break;
      case "unpin":
        attention.pinned = false;
        break;
    }

    attention.status = markedStatus(agent, attention, now);
    const updated = { ...agent, attention };
    this.#updateAgent(agent, updated);

    return updated;
  });
}
