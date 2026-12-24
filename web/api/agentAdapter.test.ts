import { mkdtempSync, rmSync } from "node:fs";
import http from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Effect, Schema } from "effect";
import { afterEach, expect, it, vi } from "vitest";
import registerMuxsy from "../../internal/agents/pi/muxsy-agent-state.ts";

type Register = Parameters<typeof registerMuxsy>[0]["on"];

type Name = Parameters<Register>[0];

type Handler = Parameters<Register>[1];

function fakePi() {
  const handlers = new Map<Name, Handler>();
  const on: Register = (event, handler) => { handlers.set(event, handler); };

  registerMuxsy({ on });

  return handlers;
}

const decode = Schema.decodeUnknownSync(Schema.fromJsonString(Schema.JsonObject));

afterEach(() => vi.unstubAllEnvs());

it("reports turn events in Pi order and waits for the shutdown report", async () => {
  await Effect.runPromise(Effect.scoped(Effect.gen(function*() {
    const directory = yield* Effect.acquireRelease(
      Effect.sync(() => mkdtempSync(join(tmpdir(), "muxsy-pi-"))),
      (directory) => Effect.sync(() => rmSync(directory, { recursive: true })),
    );

    const reports: Schema.JsonObject[] = [];
    const unix = join(directory, "daemon.sock");

    yield* Effect.acquireRelease(Effect.callback<http.Server>((resume) => {
      const server = http.createServer((request, response) => {
        expect(request.url).toBe("/v1/agent");
        expect(request.method).toBe("POST");
        expect(request.headers["content-type"]).toBe("application/x-ndjson");
        let body = "";

        request.setEncoding("utf8");
        request.on("data", (chunk: string) => { body += chunk; });
        request.on("end", () => {
          expect(body.endsWith("\n")).toBe(true);
          reports.push(decode(body));
          response.end();
        });
      });

      server.once("error", (error) => resume(Effect.die(error)));
      server.listen(unix, () => resume(Effect.succeed(server)));

      return Effect.sync(() => { server.close(); });
    }), (server) => Effect.callback<void>((resume) => { server.close(() => resume(Effect.void)); }));
    vi.stubEnv("MUXSY_RUNTIME_DIR", directory);
    vi.stubEnv("MUXSY_AGENT", "test-launch");
    vi.stubEnv("TMUX_PANE", "%fixture");
    vi.stubEnv("REX_BLOCK", "rex-fixture");
    const pi = fakePi();

    const emit = (event: Name, data: Parameters<Handler>[0]) => pi.get(event)?.(data, {
      mode: "tui", cwd: "/fixture", sessionManager: { getSessionId: () => "s1", getSessionFile: () => "/fixture/s1.jsonl" },
    });

    pi.get("session_start")?.({ type: "session_start" }, { mode: "print" });
    emit("agent_start", { type: "agent_start" });
    emit("session_start", { type: "session_start" });
    emit("agent_start", { type: "agent_start" });
    const tool = { type: "tool_execution_start", toolName: "read" };
    const end = { type: "agent_end", messages: [{ role: "assistant", stopReason: "error" }] };

    emit("tool_execution_start", tool);
    emit("ui_prompt_start", { type: "ui_prompt_start" });
    emit("ui_prompt_end", { type: "ui_prompt_end" });
    emit("agent_end", end);
    emit("agent_settled", { type: "agent_settled" });
    yield* Effect.promise(() => Promise.resolve(emit("session_shutdown", { type: "session_shutdown" })));
    expect(reports.map((event) => event.event)).toEqual([
      "session_start", "agent_start", "tool_execution_start", "ui_prompt_start", "ui_prompt_end", "agent_settled", "session_shutdown",
    ]);
    expect(reports[0]).toMatchObject({ v: 1, agent: "pi", pane: "%fixture", session: "s1", transcript: "/fixture/s1.jsonl", dir: "/fixture", run: "test-launch", pid: process.pid });
    expect(reports[2]).toMatchObject({ turn: "2", tool: "read" });
    expect(reports[5]).toMatchObject({ turn: "2", detail: "errored" });
  })));
});

/** Clears every variable that names the pane Pi runs in. */
function leavePanes() {
  for (const name of ["TMUX_PANE", "ZELLIJ_SESSION_NAME", "ZELLIJ_PANE_ID", "REX_BLOCK", "WEZTERM_PANE"]) {
    vi.stubEnv(name, "");
  }
}

it("registers nothing outside a tmux, Zellij or WezTerm pane or Rex block", () => {
  leavePanes();
  expect(fakePi().size).toBe(0);

  vi.stubEnv("ZELLIJ_SESSION_NAME", "work");
  expect(fakePi().size).toBe(0);
});

it("registers in a Zellij or WezTerm pane", () => {
  leavePanes();
  vi.stubEnv("WEZTERM_PANE", "12");
  expect(fakePi().size).toBeGreaterThan(0);

  leavePanes();
  vi.stubEnv("ZELLIJ_SESSION_NAME", "work");
  vi.stubEnv("ZELLIJ_PANE_ID", "3");
  expect(fakePi().size).toBeGreaterThan(0);
});
