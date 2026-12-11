// muxsy agent state for Pi: reports this Pi's turns to the muxsy daemon of
// the tmux server it runs in. Print the current copy with `muxsy agent adapter
// pi`. It does nothing outside tmux, outside Pi's terminal UI, or with no
// daemon.

import http from "node:http";
import os from "node:os";
import path from "node:path";

const EVENT_VERSION = 1;

// The daemon's socket, found as `muxsy` finds it.
function socketPath(): string {
  const dir = process.env.MUXSY_RUNTIME_DIR ||
    (process.platform === "darwin"
      ? path.join(os.homedir(), "Library", "Caches", "muxsy")
      : path.join(os.homedir(), ".cache", "muxsy"));
  return path.resolve(dir, "daemon.sock");
}

// This Pi's session file goes with every report, so a restarted daemon
// learns it again.
let transcript = "";

// Reports never hold Pi up: each is one short request, dropped on failure.
// The promise settles when it is answered or given up on.
function report(event: Record<string, unknown>): Promise<void> {
  const body = JSON.stringify({
    v: EVENT_VERSION, agent: "pi", pane: pane(), pid: process.pid, run: process.env.MUXSY_AGENT,
    transcript: transcript || undefined, ...event,
  }) + "\n";
  return new Promise((resolve) => {
    const request = http.request({
      socketPath: socketPath(),
      path: "/v1/agent",
      method: "POST",
      headers: { "Content-Type": "application/x-ndjson" },
      timeout: 1000,
    });
    request.on("error", () => resolve());
    request.on("timeout", () => {
      request.destroy();
      resolve();
    });
    request.on("response", (response) => {
      response.resume();
      resolve();
    });
    request.end(body);
  });
}

// pane is where Pi runs: its tmux pane, else its Rex terminal's block. tmux
// comes first, as it may run inside Rex.
function pane(): string | undefined {
  return process.env.TMUX_PANE || process.env.REX_BLOCK || undefined;
}

export default function (pi: any) {
  if (!pane()) return;

  // Only the terminal UI runs in the pane; print, json and rpc modes are Pi
  // processes other tools start, such as subagents.
  let active = false;
  let session = "";
  let dir = "";
  let run = 0;
  let lastStop = "";

  // Reports go out one at a time, so the daemon reads them in Pi's order.
  let queue: Promise<void> = Promise.resolve();
  const send = (event: string, extra: Record<string, unknown> = {}): Promise<void> => {
    if (!active) return queue;
    const line = { session, dir: dir || undefined, event, ...extra };
    queue = queue.then(() => report(line));
    return queue;
  };

  // Only shutdown's report is awaited, so it goes out before Pi exits; the
  // others never hold Pi up.
  pi.on("session_start", (_event: any, ctx: any) => {
    active = ctx?.mode === "tui";
    session = ctx?.sessionManager?.getSessionId?.() ?? "";
    dir = ctx?.cwd ?? "";
    transcript = ctx?.sessionManager?.getSessionFile?.() ?? "";
    void send("session_start");
  });
  pi.on("agent_start", () => {
    run += 1;
    lastStop = "";
    void send("agent_start", { turn: String(run) });
  });
  pi.on("tool_execution_start", (event: any) => {
    void send("tool_execution_start", { turn: String(run), tool: event?.toolName ?? "" });
  });
  pi.on("ui_prompt_start", () => {
    void send("ui_prompt_start");
  });
  pi.on("ui_prompt_end", () => {
    void send("ui_prompt_end");
  });
  pi.on("agent_end", (event: any) => {
    const messages = Array.isArray(event?.messages) ? event.messages : [];
    for (const message of messages) {
      if (message?.role === "assistant" && typeof message.stopReason === "string") lastStop = message.stopReason;
    }
  });
  pi.on("agent_settled", (event: any) => {
    const outcome = event?.aborted ? "aborted" : lastStop === "error" ? "errored" : "ok";
    void send("agent_settled", { turn: String(run), detail: outcome });
  });
  pi.on("session_shutdown", () => send("session_shutdown"));
}
