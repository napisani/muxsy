import { Option, Schema } from "effect";
import type { Widget } from "../../api/contracts.ts";

const jsonrpc = Schema.Literal("2.0");

const request = Schema.Union([
  Schema.Struct({
    jsonrpc,
    id: Schema.Literal(0),
    method: Schema.Literal("ui/initialize"),
    params: Schema.Struct({
      protocolVersion: Schema.Literal("2026-01-26"),
      appCapabilities: Schema.Struct({}),
      appInfo: Schema.Struct({ name: Schema.String, version: Schema.String }),
    }),
  }),
  Schema.Struct({
    jsonrpc,
    method: Schema.Literal("ui/notifications/initialized"),
  }),
  Schema.Struct({
    jsonrpc,
    id: Schema.Int,
    method: Schema.Literal("muxsy/state"),
    params: Schema.Struct({
      expected: Schema.Int,
      value: Schema.Record(Schema.String, Schema.Json),
    }),
  }),
  Schema.Struct({
    jsonrpc,
    method: Schema.Literal("muxsy/error"),
    params: Schema.Struct({ error: Schema.String }),
  }),
  Schema.Struct({
    jsonrpc,
    id: Schema.Int,
    method: Schema.Literal("ui/message"),
    params: Schema.Struct({
      role: Schema.Literal("user"),
      content: Schema.Tuple([
        Schema.Struct({ type: Schema.Literal("text"), text: Schema.String }),
      ]),
    }),
  }),
]);

const bounded = Schema.is(Schema.String.check(Schema.isMaxLength(20_000)));

const decode = Schema.decodeUnknownOption(Schema.fromJsonString(request), {
  onExcessProperty: "error",
});

export type WriteState = (
  expected: number,
  value: Widget["state"],
  done: (success: boolean) => void,
) => void;

type FrameHost = {
  write: WriteState;
  /** Queues text for the agent; done says whether it was. */
  send: (text: string, done: (success: boolean) => void) => void;
  report: (error: string) => void;
};

/** Only the port transferred to this document receives snapshots. Never listen on window. */
export function connectFrame(
  port: MessagePort,
  widget: Widget,
  { write, send, report }: FrameHost,
) {
  let stage: "new" | "starting" | "ready" | "closed" = "new";
  let current = widget;
  let pending = false;

  function snapshot(next: Widget) {
    current = next;

    if (stage === "ready") {
      const { data, state, version } = next;

      port.postMessage({
        jsonrpc: "2.0",
        method: "ui/notifications/tool-result",
        params: {
          content: [],
          structuredContent: { data, state, version },
        },
      });
    }
  }

  function answer(id: number, success: boolean) {
    const response = success
      ? { result: {} }
      : { error: { code: -32602, message: "Invalid or stale request" } };

    port.postMessage({ jsonrpc: "2.0", id, ...response });
  }

  port.onmessage = (event: MessageEvent<unknown>) => {
    if (!bounded(event.data) || stage === "closed") {
      return;
    }

    const decoded = decode(event.data);

    if (Option.isNone(decoded)) {
      return;
    }

    const message = decoded.value;

    if (message.method === "ui/initialize" && stage === "new") {
      stage = "starting";
      port.postMessage({
        jsonrpc: "2.0",
        id: 0,
        result: {
          protocolVersion: message.params.protocolVersion,
          hostInfo: { name: "muxsy", version: "1" },
          hostCapabilities: { message: { text: {} } },
          hostContext: {},
        },
      });
    } else if (
      message.method === "ui/notifications/initialized" &&
      stage === "starting"
    ) {
      stage = "ready";
      snapshot(current);
    } else if (message.method === "ui/message" && stage === "ready") {
      const text = message.params.content[0].text;

      if (text.trim().length > 0 && text.length <= 4096) {
        send(text, (success) => answer(message.id, success));
      } else {
        answer(message.id, false);
      }
    } else if (message.method === "muxsy/error") {
      report(message.params.error);
    } else if (message.method === "muxsy/state" && stage === "ready") {
      if (pending || message.params.expected !== current.version) {
        answer(message.id, false);

        return;
      }

      pending = true;
      write(message.params.expected, message.params.value, (success) => {
        pending = false;
        answer(message.id, success);
      });
    }
  };

  return {
    snapshot,
    close: () => {
      stage = "closed";
      port.close();
    },
  };
}
