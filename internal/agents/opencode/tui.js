import { spawn, spawnSync } from "node:child_process";
import { TextRenderable } from "@opentui/core";
import { createRenderEffect } from "solid-js";

const events = new Map([
  ["session.execution.started", "started"],
  ["session.execution.succeeded", "succeeded"],
  ["session.execution.failed", "failed"],
  ["session.execution.interrupted", "interrupted"],
  ["permission.asked", "approval"],
  ["permission.replied", "answered"],
  ["form.created", "question"],
  ["form.replied", "answered"],
  ["form.cancelled", "answered"],
]);

function hook(payload) {
  return new Promise((done) => {
    const child = spawn("muxsy", ["internal", "agent-event", "opencode"], {
      stdio: ["pipe", "ignore", "ignore"],
      timeout: 2000,
    });
    child.once("error", done);
    child.once("close", done);
    child.stdin.on("error", () => {});
    child.stdin.end(JSON.stringify(payload));
  });
}

function lastReply(messages) {
  for (const message of messages) {
    if (message.type === "user") return "";
    if (message.type !== "assistant") continue;
    if (
      message.error ||
      message.finish === "tool-calls" ||
      !message.time.completed
    )
      return "";
    return message.content
      .filter((part) => part.type === "text")
      .map((part) => part.text)
      .join("\n\n");
  }
  return "";
}

export default {
  id: "muxsy",
  setup({ client, data, ui, renderer }) {
    const context = spawnSync("muxsy", ["internal", "agent-context"], {
      stdio: "ignore",
      // Without an answer muxsy never hears of this run, and a busy machine
      // can take seconds to start a process.
      timeout: 10_000,
    });
    if (context.status !== 0) return;
    const unslot = ui.slot({
      prepend: "prompt.footer",
      render: (input) => {
        const label = new TextRenderable(renderer, { flexShrink: 0 });
        createRenderEffect(() => {
          label.content = `muxsy:${input.sessionID ?? "new"}`;
        });
        return label;
      },
    });
    let pending = Promise.resolve();
    let active;
    let epoch = 0;
    let reply = "";

    function report(type, session, text, busy = false) {
      const selection = ui.model.current();
      const model = selection && `${selection.providerID}/${selection.modelID}`;
      const dir = data.session.get(session)?.location.directory;
      // Bound worst-case JSON escaping within Muxsy's report size limit.
      const payload = {
        type,
        session,
        dir,
        model,
        effort: selection?.variant,
        reply: text?.trim().slice(0, 8192),
        busy,
      };
      pending = pending.then(() => hook(payload)).catch(() => {});
    }

    async function restoreReply(session, version) {
      try {
        const page = await client.message.list(
          { sessionID: session, limit: 32, order: "desc" },
          { signal: AbortSignal.timeout(2000) },
        );
        if (
          epoch === version &&
          active === session &&
          data.session.status(session) === "idle"
        ) {
          report("reply", session, lastReply(page.data));
        }
      } catch {
        // History is optional; it must not delay or suppress turn reports.
      }
    }

    function currentSession() {
      const route = ui.router.current();
      const next =
        route.type === "session" && /^ses_[\w-]+$/.test(route.sessionID)
          ? route.sessionID
          : undefined;
      if (next !== active) {
        if (active) report("detached", active);
        active = next;
        reply = "";
        epoch++;
        if (active) {
          const busy = data.session.status(active) === "running";
          report("ready", active, undefined, busy);
          if (!busy) void restoreReply(active, epoch);
        }
      }
      return active;
    }

    const unlisten = data.listen(({ details: { type, data: event } }) => {
      const name = events.get(type);
      if (
        !name &&
        type !== "session.text.ended" &&
        type !== "session.step.started"
      )
        return;
      const session = currentSession();
      const source =
        type === "form.created" ? event.form.sessionID : event.sessionID;
      if (!session || source !== session) return;
      switch (type) {
        case "session.step.started":
          reply = "";
          break;
        case "session.text.ended":
          reply = reply ? `${reply}\n\n${event.text}` : event.text;
          break;
        case "session.execution.started":
          epoch++;
          reply = "";
          report(name, session);
          break;
        case "session.execution.succeeded":
          epoch++;
          report(name, session, reply);
          break;
        default:
          report(name, session);
      }
    });
    // Opening or leaving a session need not emit an execution event.
    const poll = setInterval(currentSession, 250);
    currentSession();
    return () => {
      epoch++;
      clearInterval(poll);
      unlisten();
      unslot();
      return pending;
    };
  },
};
