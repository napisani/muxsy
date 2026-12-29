import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import http from "node:http";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { Effect, Schema } from "effect";
import { afterEach, expect, it, vi } from "bun:test";
import registerMuxsy from "../../internal/agents/pi/muxsy-agent-state.ts";

type Register = Parameters<typeof registerMuxsy>[0]["on"];

type Name = Parameters<Register>[0];

type Handler = Parameters<Register>[1];

function fakePi(getThinkingLevel = () => "high") {
  const handlers = new Map<Name, Handler>();

  const on: Register = (event, handler) => {
    handlers.set(event, handler);
  };

  registerMuxsy({ on, getThinkingLevel });

  return handlers;
}

const decode = Schema.decodeUnknownSync(
  Schema.fromJsonString(Schema.JsonObject),
);

afterEach(() => vi.unstubAllEnvs());

function stubMuxsy(directory: string, script: string) {
  writeFileSync(join(directory, "muxsy"), `#!/bin/sh\n${script}\n`, {
    mode: 0o700,
  });
  vi.stubEnv("PATH", `${directory}${delimiter}${process.env.PATH ?? ""}`);
}

it("reports turn events in Pi order and waits for the shutdown report", async () => {
  await Effect.runPromise(
    Effect.scoped(
      Effect.gen(function* () {
        const directory = yield* Effect.acquireRelease(
          Effect.sync(() => mkdtempSync(join(tmpdir(), "muxsy-pi-"))),
          (directory) =>
            Effect.sync(() => rmSync(directory, { recursive: true })),
        );

        const reports: Schema.JsonObject[] = [];
        const unix = join(directory, "daemon.sock");

        yield* Effect.acquireRelease(
          Effect.callback<http.Server>((resume) => {
            const server = http.createServer((request, response) => {
              expect(request.url).toBe("/v1/agent");
              expect(request.method).toBe("POST");
              expect(request.headers["content-type"]).toBe(
                "application/x-ndjson",
              );
              let body = "";

              request.setEncoding("utf8");
              request.on("data", (chunk: string) => {
                body += chunk;
              });
              request.on("end", () => {
                expect(body.endsWith("\n")).toBe(true);
                reports.push(decode(body));
                response.end();
              });
            });

            server.once("error", (error) => resume(Effect.die(error)));
            server.listen(unix, () => resume(Effect.succeed(server)));

            return Effect.sync(() => {
              server.close();
            });
          }),
          (server) =>
            Effect.callback<void>((resume) => {
              server.close(() => resume(Effect.void));
            }),
        );
        stubMuxsy(
          directory,
          `
          [ "$*" = 'internal agent-context' ] || exit 2
          printf '%s\\n' "$TEST_AGENT_CONTEXT"
        `,
        );
        vi.stubEnv(
          "TEST_AGENT_CONTEXT",
          JSON.stringify({
            pane: "opaque-pane",
            socket: unix,
            run: "test-launch",
          }),
        );
        let effort = "high";
        const pi = fakePi(() => effort);

        let model = { provider: "provider", id: "first" };

        const emit = (event: Name, data: Parameters<Handler>[0]) =>
          pi.get(event)?.(data, {
            mode: "tui",
            cwd: "/fixture",
            getContextUsage: () => ({ tokens: 1024, contextWindow: 8192 }),
            model,
            sessionManager: {
              getSessionId: () => "s1",
              getSessionFile: () => "/fixture/s1.jsonl",
            },
          });

        pi.get("session_start")?.({ type: "session_start" }, { mode: "print" });
        emit("agent_start", { type: "agent_start" });
        emit("session_start", { type: "session_start" });
        emit("agent_start", { type: "agent_start" });
        const tool = { type: "tool_execution_start", toolName: "read" };

        const end = {
          type: "agent_end",
          messages: [{ role: "assistant", stopReason: "error" }],
        };

        emit("tool_execution_start", tool);
        emit("ui_prompt_start", { type: "ui_prompt_start" });
        emit("ui_prompt_end", { type: "ui_prompt_end" });
        emit("agent_end", end);
        emit("agent_settled", { type: "agent_settled" });
        model = { provider: "other", id: "second" };
        emit("model_select", { type: "model_select" });
        effort = "off";
        emit("thinking_level_select", { type: "thinking_level_select" });

        const response = {
          type: "message_end",
          message: {
            role: "assistant",
            content: "private",
            durationMs: 72,
            usage: { input: 11, output: 8, cacheRead: 2, cacheWrite: 0 },
          },
        };

        const partialUsage = {
          ...response,
          message: { ...response.message, usage: { input: 1 } },
        };

        const fractionalTime = {
          ...response,
          message: { ...response.message, durationMs: 1.5 },
        };

        emit("message_end", response);
        emit("message_end", partialUsage);
        emit("message_end", fractionalTime);
        emit("session_compact", { type: "session_compact" });
        emit("agent_start", { type: "agent_start" });
        emit("message_end", response);
        emit("message_end", fractionalTime);
        emit("agent_settled", { type: "agent_settled" });
        emit("agent_start", { type: "agent_start" });
        emit("message_end", response);
        emit("message_end", partialUsage);
        emit("agent_settled", { type: "agent_settled" });
        yield* Effect.promise(() =>
          Promise.resolve(
            emit("session_shutdown", { type: "session_shutdown" }),
          ),
        );
        expect(reports.map((event) => event.event)).toEqual([
          "session_start",
          "agent_start",
          "tool_execution_start",
          "ui_prompt_start",
          "ui_prompt_end",
          "agent_settled",
          "selection",
          "selection",
          "resources",
          "resources",
          "resources",
          "resources",
          "agent_start",
          "resources",
          "resources",
          "agent_settled",
          "agent_start",
          "resources",
          "resources",
          "agent_settled",
          "session_shutdown",
        ]);
        expect(reports[0]).toMatchObject({
          v: 1,
          agent: "pi",
          pane: "opaque-pane",
          session: "s1",
          transcript: "/fixture/s1.jsonl",
          dir: "/fixture",
          run: "test-launch",
          pid: process.pid,
          selection: { model: "provider/first", effort: "high" },
        });
        expect(reports[6]?.selection).toEqual({
          model: "other/second",
          effort: "high",
        });
        expect(reports[7]?.selection).toEqual({
          model: "other/second",
          effort: "off",
        });
        expect(reports[2]).toMatchObject({ turn: "2", tool: "read" });
        expect(reports[5]).toMatchObject({
          turn: "2",
          detail: "errored",
          resources: { used: 1024, window: 8192 },
        });
        expect(reports[8]?.resources).toEqual({
          request: true,
          duration_ms: 72,
          usage: { input: 11, output: 8, cache_read: 2, cache_write: 0 },
        });
        expect(reports[9]?.resources).toEqual({
          request: true,
          duration_ms: 72,
        });
        expect(reports[10]?.resources).toEqual({
          request: true,
          usage: { input: 11, output: 8, cache_read: 2, cache_write: 0 },
        });
        expect(reports[11]?.resources).toEqual({ compacted: true });
        expect(reports[15]?.resources).toMatchObject({
          turn_usage: { input: 22, output: 16 },
        });
        expect(reports[19]?.resources).toEqual({ used: 1024, window: 8192 });
      }),
    ),
  );
});

it.each(["exit 1", "printf '{}'"])(
  "does not register without a valid Muxsy reporting context (%s)",
  (script) => {
    const directory = mkdtempSync(join(tmpdir(), "muxsy-pi-"));

    try {
      stubMuxsy(directory, script);
      expect(fakePi().size).toBe(0);
    } finally {
      rmSync(directory, { recursive: true });
    }
  },
);
