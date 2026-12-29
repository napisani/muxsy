import { registerHooks } from "node:module";

registerHooks({
  resolve(specifier, context, next) {
    if (specifier === "@opentui/core") {
      return {
        url: "data:text/javascript,export class TextRenderable {}",
        shortCircuit: true,
      };
    }
    if (specifier === "solid-js") {
      return {
        url: "data:text/javascript,export const createRenderEffect = (run) => { globalThis.renderLabel = run; run(); };",
        shortCircuit: true,
      };
    }
    return next(specifier, context);
  },
});
const { default: plugin } = await import("./adapter.mjs");

let receive;
let claim;
let route = { type: "session", sessionID: "ses_test" };
const emit = (type, data = { sessionID: "ses_test" }) =>
  receive({ details: { type, data } });
const data = {
  listen: (handler) => {
    receive = handler;
    return () => {};
  },
  session: {
    status: () => "idle",
    get: () => ({ location: { directory: "/checkout/selected-worktree" } }),
  },
};
const ui = {
  router: { current: () => route },
  model: {
    current: () => ({ providerID: "test", modelID: "demo", variant: "high" }),
  },
  slot: (slot) => {
    claim = slot;
    return () => {};
  },
};
const client = {
  message: {
    list: async () => ({
      data: [
        {
          type: "assistant",
          time: { completed: 1 },
          content: [{ type: "text", text: "native reply" }],
        },
      ],
    }),
  },
};
const host = { client, data, ui };
process.env.REPORTING_CONTEXT = "unavailable";
plugin.setup(host);
if (receive) throw new Error("plugin subscribed without a reporting context");
process.env.REPORTING_CONTEXT = "available";
const cleanup = plugin.setup(host);
const slot = { sessionID: "ses_test" };
const label = claim.render(slot);
if (label.content !== "muxsy:ses_test")
  throw new Error("missing session label");
slot.sessionID = "ses_other";
renderLabel();
if (label.content !== "muxsy:ses_other")
  throw new Error("label kept the old session");

emit("session.execution.started", { sessionID: "ses_other" });
emit("session.execution.started");
emit("permission.asked");
emit("permission.replied");
emit("form.created", { form: { sessionID: "ses_other" } });
emit("form.created", { form: { sessionID: "ses_test" } });
emit("form.replied");
emit("session.text.ended", {
  sessionID: "ses_test",
  text: "intermediate text",
});
emit("session.step.started");
emit("session.text.ended", {
  sessionID: "ses_other",
  text: "another session's reply",
});
emit("session.text.ended", { sessionID: "ses_test", text: "final answer" });
emit("session.execution.succeeded");
emit("session.execution.started");
emit("session.execution.failed");
emit("session.execution.started");
emit("session.execution.interrupted");
route = { type: "home" };
emit("session.execution.started", { sessionID: "ses_other" });
route = { type: "session", sessionID: "ses_test" };
emit("session.text.ended", { sessionID: "ses_other", text: "ignore" });
await Promise.resolve();
await cleanup();
