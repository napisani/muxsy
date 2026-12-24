import http from "node:http";
import os from "node:os";
import path from "node:path";
import { Cause, Effect, Fiber, Queue, Schema, Stream } from "effect";

const environment = Schema.Struct({
  TMUX_PANE: Schema.optional(Schema.String),
  ZELLIJ_SESSION_NAME: Schema.optional(Schema.String),
  ZELLIJ_PANE_ID: Schema.optional(Schema.String),
  REX_BLOCK: Schema.optional(Schema.String),
  WEZTERM_PANE: Schema.optional(Schema.String),
  MUXSY_RUNTIME_DIR: Schema.optional(Schema.String),
  MUXSY_AGENT: Schema.optional(Schema.String),
});

const eventKind = Schema.Literals([
  "session_start", "agent_start", "tool_execution_start", "ui_prompt_start", "ui_prompt_end", "agent_settled", "session_shutdown",
]);

const reportJson = Schema.fromJsonString(Schema.Struct({
  v: Schema.Literal(1),
  agent: Schema.Literal("pi"),
  pane: Schema.NonEmptyString,
  pid: Schema.Int,
  run: Schema.optional(Schema.String),
  transcript: Schema.optional(Schema.String),
  session: Schema.String,
  dir: Schema.optional(Schema.String),
  event: eventKind,
  turn: Schema.optional(Schema.String),
  tool: Schema.optional(Schema.String),
  detail: Schema.optional(Schema.Literals(["aborted", "errored", "ok"])),
}));

type Report = typeof reportJson.Type;

const tool = Schema.decodeUnknownOption(Schema.Struct({ toolName: Schema.optional(Schema.String) }));
const settled = Schema.decodeUnknownOption(Schema.Struct({ aborted: Schema.optional(Schema.Boolean) }));
const ended = Schema.decodeUnknownOption(Schema.Struct({ messages: Schema.Array(Schema.Unknown) }));
const message = Schema.decodeUnknownOption(Schema.Struct({ role: Schema.String, stopReason: Schema.optional(Schema.String) }));

type PiContext = {
  mode?: string;
  cwd?: string;
  sessionManager?: { getSessionId?(): string; getSessionFile?(): string | undefined };
};

type PiEvent = { type: string };

type PiHost = {
  on(event: typeof eventKind.Type | "agent_end", handler: (event: PiEvent, context: PiContext) => void | Promise<void>): void;
};

class ReportUnavailable extends Schema.TaggedError<ReportUnavailable>()("ReportUnavailable", {}) {}

function writeReport(socketPath: string, report: Report) {
  return Schema.encodeEffect(reportJson)(report).pipe(
    Effect.flatMap((body) => Effect.callback<void, ReportUnavailable>((resume) => {
      const request = http.request({
        socketPath,
        path: "/v1/agent",
        method: "POST",
        headers: { "Content-Type": "application/x-ndjson" },
      });

      request.once("error", () => resume(Effect.fail(new ReportUnavailable())));
      request.once("response", (response) => {
        response.once("end", () => resume(Effect.void));
        response.once("error", () => resume(Effect.fail(new ReportUnavailable())));
        response.resume();
      });
      request.end(`${body}\n`);

      return Effect.sync(() => request.destroy());
    })),
    Effect.timeout(1000),
    Effect.ignore,
  );
}

/** The pane as muxsy's api.CallerFrom names a Zellij terminal: Zellij numbers panes within a session. */
function zellijPane(env: typeof environment.Type): string | undefined {
  const { ZELLIJ_SESSION_NAME: session, ZELLIJ_PANE_ID: pane } = env;

  return session && pane && /^[0-9]+$/.test(pane) ? `${session}:terminal_${pane}` : undefined;
}

/** Pi owns registration and awaits only its final report. */
export default function registerMuxsy(pi: PiHost): void {
  const env = Schema.decodeUnknownSync(environment)(process.env);
  const pane = env.TMUX_PANE || zellijPane(env) || env.REX_BLOCK || env.WEZTERM_PANE;

  if (!pane) {
    return;
  }

  const dir = env.MUXSY_RUNTIME_DIR || (process.platform === "darwin"
    ? path.join(os.homedir(), "Library", "Caches", "muxsy")
    : path.join(os.homedir(), ".cache", "muxsy"));

  const socket = path.resolve(dir, "daemon.sock");
  const reports = Effect.runSync(Queue.unbounded<Report, Cause.Done>());
  const sendReports = Stream.fromQueue(reports).pipe(Stream.runForEach((report) => writeReport(socket, report)));
  let worker: Fiber.Fiber<void> | undefined;
  let context: PiContext | undefined;
  let session = "";
  let transcript: string | undefined;
  let turn = 0;
  let lastStop: string | undefined;

  function send(event: Report["event"], data?: Pick<Report, "turn" | "tool" | "detail">) {
    if (context?.mode === "tui" && pane) {
      Queue.offerUnsafe(reports, {
        v: 1, agent: "pi", pane, pid: process.pid, run: env.MUXSY_AGENT,
        transcript, session, dir: context.cwd || undefined, event, ...data,
      });
    }
  }

  pi.on("session_start", (_event, ctx) => {
    context = ctx;

    if (ctx.mode === "tui") {
      worker ??= Effect.runFork(sendReports);
      session = ctx.sessionManager?.getSessionId?.() ?? "";
      transcript = ctx.sessionManager?.getSessionFile?.() || undefined;
      send("session_start");
    }
  });
  pi.on("agent_start", () => {
    turn += 1;
    lastStop = undefined;
    send("agent_start", { turn: String(turn) });
  });
  pi.on("tool_execution_start", (event) => {
    const decoded = tool(event);

    send("tool_execution_start", { turn: String(turn), tool: decoded.valueOrUndefined?.toolName ?? "" });
  });
  pi.on("ui_prompt_start", () => send("ui_prompt_start"));
  pi.on("ui_prompt_end", () => send("ui_prompt_end"));
  pi.on("agent_end", (event) => {
    for (const candidate of ended(event).valueOrUndefined?.messages ?? []) {
      const assistant = message(candidate).valueOrUndefined;

      if (assistant?.role === "assistant" && assistant.stopReason !== undefined) {
        lastStop = assistant.stopReason;
      }
    }
  });
  pi.on("agent_settled", (event) => {
    const detail = settled(event).valueOrUndefined?.aborted ? "aborted" : lastStop === "error" ? "errored" : "ok";

    send("agent_settled", { turn: String(turn), detail });
  });
  pi.on("session_shutdown", () => {
    send("session_shutdown");
    Queue.endUnsafe(reports);
    context = undefined;

    return worker ? Effect.runPromise(Fiber.join(worker)) : undefined;
  });
}
