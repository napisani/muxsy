import { spawnSync } from "node:child_process";
import http from "node:http";
import { Cause, Effect, Fiber, Option, Queue, Schema, Stream } from "effect";

const agentContext = Schema.decodeUnknownOption(
  Schema.fromJsonString(
    Schema.Struct({
      pane: Schema.NonEmptyString,
      socket: Schema.NonEmptyString,
      run: Schema.optional(Schema.String),
    }),
  ),
);

const eventKind = Schema.Literals([
  "session_start",
  "selection",
  "resources",
  "agent_start",
  "tool_execution_start",
  "ui_prompt_start",
  "ui_prompt_end",
  "agent_settled",
  "session_shutdown",
]);

const reportJson = Schema.fromJsonString(
  Schema.Struct({
    v: Schema.Literal(1),
    agent: Schema.Literal("pi"),
    pane: Schema.NonEmptyString,
    pid: Schema.Int,
    run: Schema.optional(Schema.String),
    transcript: Schema.optional(Schema.String),
    session: Schema.String,
    dir: Schema.optional(Schema.String),
    event: eventKind,
    resources: Schema.optional(
      Schema.Struct({
        window: Schema.optional(Schema.Int),
        used: Schema.optional(Schema.Int),
        compacted: Schema.optional(Schema.Boolean),
        request: Schema.optional(Schema.Boolean),
        turn_usage: Schema.optional(
          Schema.Struct({
            input: Schema.Int,
            output: Schema.Int,
          }),
        ),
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
    selection: Schema.optional(
      Schema.Struct({
        model: Schema.optional(Schema.String),
        effort: Schema.optional(Schema.String),
      }),
    ),
    turn: Schema.optional(Schema.String),
    tool: Schema.optional(Schema.String),
    detail: Schema.optional(Schema.Literals(["aborted", "errored", "ok"])),
  }),
);

type Report = typeof reportJson.Type;

const tool = Schema.decodeUnknownOption(
  Schema.Struct({ toolName: Schema.optional(Schema.String) }),
);

const settled = Schema.decodeUnknownOption(
  Schema.Struct({ aborted: Schema.optional(Schema.Boolean) }),
);

const ended = Schema.decodeUnknownOption(
  Schema.Struct({ messages: Schema.Array(Schema.Unknown) }),
);

const message = Schema.decodeUnknownOption(
  Schema.Struct({
    role: Schema.String,
    stopReason: Schema.optional(Schema.String),
  }),
);

const response = Schema.decodeUnknownOption(
  Schema.Struct({
    message: Schema.Struct({
      role: Schema.Literal("assistant"),
      durationMs: Schema.optional(Schema.Unknown),
      usage: Schema.optional(Schema.Unknown),
    }),
  }),
);

const duration = Schema.decodeUnknownOption(Schema.Int);

const tokenUsage = Schema.decodeUnknownOption(
  Schema.Struct({
    input: Schema.Int,
    output: Schema.Int,
    cacheRead: Schema.Int,
    cacheWrite: Schema.Int,
  }),
);

type PiContext = {
  getContextUsage?():
    { tokens: number | null; contextWindow: number } | undefined;
  mode?: string;
  model?: { provider: string; id: string };
  cwd?: string;
  sessionManager?: {
    getSessionId?(): string;
    getSessionFile?(): string | undefined;
  };
};

type PiEvent = { type: string };

type PiHost = {
  getThinkingLevel?(): string;
  on(
    event:
      | Exclude<typeof eventKind.Type, "selection" | "resources">
      | "session_compact"
      | "message_end"
      | "agent_end"
      | "model_select"
      | "thinking_level_select",
    handler: (event: PiEvent, context: PiContext) => void | Promise<void>,
  ): void;
};

class ReportUnavailable extends Schema.TaggedError<ReportUnavailable>()(
  "ReportUnavailable",
  {},
) {}

function writeReport(socketPath: string, report: Report) {
  return Schema.encodeEffect(reportJson)(report).pipe(
    Effect.flatMap((body) =>
      Effect.callback<void, ReportUnavailable>((resume) => {
        const request = http.request({
          socketPath,
          path: "/v1/agent",
          method: "POST",
          headers: { "Content-Type": "application/x-ndjson" },
        });

        request.once("error", () =>
          resume(Effect.fail(new ReportUnavailable())),
        );
        request.once("response", (response) => {
          response.once("end", () => resume(Effect.void));
          response.once("error", () =>
            resume(Effect.fail(new ReportUnavailable())),
          );
          response.resume();
        });
        request.end(`${body}\n`);

        return Effect.sync(() => request.destroy());
      }),
    ),
    Effect.timeout(1000),
    Effect.ignore,
  );
}

function readAgentContext() {
  const result = spawnSync("muxsy", ["internal", "agent-context"], {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "ignore"],
    // Without an answer muxsy never hears of this run, and a busy machine can
    // take seconds to start a process.
    timeout: 10_000,
  });

  return result.status === 0
    ? agentContext(result.stdout).valueOrUndefined
    : undefined;
}

/** Pi owns registration and awaits only its final report. */
export default function registerMuxsy(pi: PiHost): void {
  const caller = readAgentContext();

  if (!caller) {
    return;
  }

  const { pane, socket, run } = caller;
  const reports = Effect.runSync(Queue.unbounded<Report, Cause.Done>());

  const sendReports = Stream.fromQueue(reports).pipe(
    Stream.runForEach((report) => writeReport(socket, report)),
  );

  let worker: Fiber.Fiber<void> | undefined;
  let context: PiContext | undefined;
  let session = "";
  let transcript: string | undefined;
  let turn = 0;
  let lastStop: string | undefined;
  let totals: { input: number; output: number } | undefined;
  let responses = 0;

  function send(
    event: Report["event"],
    data?: Pick<Report, "turn" | "tool" | "detail" | "selection" | "resources">,
  ) {
    if (context?.mode === "tui") {
      Queue.offerUnsafe(reports, {
        v: 1,
        agent: "pi",
        pane,
        pid: process.pid,
        run,
        transcript,
        session,
        dir: context.cwd || undefined,
        event,
        ...data,
      });
    }
  }

  function selection({ model }: PiContext) {
    return {
      model: model ? `${model.provider}/${model.id}` : undefined,
      effort: pi.getThinkingLevel?.(),
    };
  }

  const readContext = Option.liftThrowable((ctx: PiContext) =>
    ctx.getContextUsage?.(),
  );

  function contextSample(ctx: PiContext) {
    const sample = readContext(ctx).valueOrUndefined;

    if (
      !sample ||
      sample.tokens === null ||
      !Number.isSafeInteger(sample.tokens) ||
      !Number.isSafeInteger(sample.contextWindow)
    ) {
      return undefined;
    }

    return { used: sample.tokens, window: sample.contextWindow };
  }

  pi.on("message_end", (event) => {
    const assistant = response(event).valueOrUndefined?.message;

    if (!assistant) {
      return;
    }

    const u = tokenUsage(assistant.usage).valueOrUndefined;

    // Sum at the source: an individual request report may never reach the daemon.
    if (totals) {
      if (
        u &&
        u.input >= 0 &&
        u.output >= 0 &&
        Number.isSafeInteger(totals.input + u.input) &&
        Number.isSafeInteger(totals.output + u.output)
      ) {
        totals.input += u.input;
        totals.output += u.output;
        responses++;
      } else {
        totals = undefined;
      }
    }

    send("resources", {
      resources: {
        request: true,
        duration_ms: duration(assistant.durationMs).valueOrUndefined,
        usage: u
          ? {
              input: u.input,
              output: u.output,
              cache_read: u.cacheRead,
              cache_write: u.cacheWrite,
            }
          : undefined,
      },
    });
  });
  pi.on("session_compact", () => {
    send("resources", { resources: { compacted: true } });
  });

  pi.on("session_start", (_event, ctx) => {
    context = ctx;

    if (ctx.mode === "tui") {
      worker ??= Effect.runFork(sendReports);
      session = ctx.sessionManager?.getSessionId?.() ?? "";
      transcript = ctx.sessionManager?.getSessionFile?.() || undefined;
      send("session_start", {
        selection: selection(ctx),
        resources: contextSample(ctx),
      });
    }
  });

  function reportSelection(_event: PiEvent, ctx: PiContext) {
    send("selection", { selection: selection(ctx) });
  }

  pi.on("model_select", reportSelection);
  pi.on("thinking_level_select", reportSelection);
  pi.on("agent_start", (_event, ctx) => {
    turn += 1;
    lastStop = undefined;
    totals = { input: 0, output: 0 };
    responses = 0;
    send("agent_start", { turn: String(turn), selection: selection(ctx) });
  });
  pi.on("tool_execution_start", (event) => {
    const decoded = tool(event);

    send("tool_execution_start", {
      turn: String(turn),
      tool: decoded.valueOrUndefined?.toolName ?? "",
    });
  });
  pi.on("ui_prompt_start", () => send("ui_prompt_start"));
  pi.on("ui_prompt_end", () => send("ui_prompt_end"));
  pi.on("agent_end", (event) => {
    for (const candidate of ended(event).valueOrUndefined?.messages ?? []) {
      const assistant = message(candidate).valueOrUndefined;

      if (
        assistant?.role === "assistant" &&
        assistant.stopReason !== undefined
      ) {
        lastStop = assistant.stopReason;
      }
    }
  });
  pi.on("agent_settled", (event, ctx) => {
    const detail = settled(event).valueOrUndefined?.aborted
      ? "aborted"
      : lastStop === "error"
        ? "errored"
        : "ok";

    send("agent_settled", {
      turn: String(turn),
      detail,
      resources: {
        ...contextSample(ctx),
        turn_usage: responses ? totals : undefined,
      },
    });
    totals = undefined;
  });
  pi.on("session_shutdown", () => {
    send("session_shutdown");
    Queue.endUnsafe(reports);
    context = undefined;

    return worker ? Effect.runPromise(Fiber.join(worker)) : undefined;
  });
}
