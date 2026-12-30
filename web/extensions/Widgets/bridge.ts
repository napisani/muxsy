import { Option, Schema } from "effect";
import type { Widget } from "../../api/contracts.ts";

const jsonrpc = Schema.Literal("2.0");

const ranSchema = Schema.Struct({
  call: Schema.String,
  ok: Schema.Boolean,
  value: Schema.optional(Schema.Json),
  error: Schema.optional(Schema.String),
});

/** A frame's answer to code it was handed: what it returned, or what it threw. */
export type Ran = typeof ranSchema.Type;

/** A file a document offers the person: sent as an object, since a Blob is not JSON. */
const offer = Schema.Struct({
  download: Schema.String.check(Schema.isMaxLength(1000)),
  file: Schema.instanceOf(Blob),
});

const decodeOffer = Schema.decodeUnknownOption(offer);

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
    method: Schema.Literal("muxsy/merge"),
    params: Schema.Struct({ patch: Schema.Record(Schema.String, Schema.Json) }),
  }),
  Schema.Struct({
    jsonrpc,
    method: Schema.Literal("muxsy/error"),
    params: Schema.Struct({ error: Schema.String }),
  }),
  Schema.Struct({
    jsonrpc,
    method: Schema.Literal("muxsy/ran"),
    params: ranSchema,
  }),
  Schema.Struct({
    jsonrpc,
    method: Schema.Literal("muxsy/size"),
    params: Schema.Struct({ height: Schema.Int }),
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

// Allow for the envelope around a 1 MiB patch.
const bounded = Schema.is(Schema.String.check(Schema.isMaxLength(1_050_000)));

const decode = Schema.decodeUnknownOption(Schema.fromJsonString(request), {
  onExcessProperty: "error",
});

/**
 * Merges a JSON merge patch into the state; `done` gets the state's version
 * after it, or nothing when it was refused.
 */
export type MergeState = (
  patch: Widget["state"],
  done: (version: number | undefined) => void,
) => void;

type FrameHost = {
  merge: MergeState;
  /** Queues text for the agent; done says whether it was. */
  send: (text: string, done: (success: boolean) => void) => void;
  report: (error: string) => void;
  /** Takes the answer to code handed to the document with `run`. */
  ran: (answer: Ran) => void;
  /** Asks the person whether to save a file the document made; done says whether they did. */
  download: (name: string, file: Blob, done: (saved: boolean) => void) => void;
  /** The document's height in CSS pixels, when it changes. */
  resized: (height: number) => void;
};

/** Only the port transferred to this document receives snapshots. Never listen on window. */
export function connectFrame(
  port: MessagePort,
  widget: Widget,
  { merge, send, report, ran, download, resized }: FrameHost,
) {
  let stage: "new" | "starting" | "ready" | "closed" = "new";
  let current = widget;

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

  /** Answers one request of a document that has finished its handshake. */
  function serve(message: typeof request.Type) {
    switch (message.method) {
      case "ui/message": {
        const text = message.params.content[0].text;

        if (text.trim().length > 0 && text.length <= 4096) {
          send(text, (success) => answer(message.id, success));
        } else {
          answer(message.id, false);
        }

        break;
      }

      case "muxsy/ran": {
        ran(message.params);
        break;
      }

      case "muxsy/merge": {
        merge(message.params.patch, (version) => {
          if (version === undefined) {
            answer(message.id, false);
          } else {
            port.postMessage({
              jsonrpc: "2.0",
              id: message.id,
              result: { version },
            });
          }
        });

        break;
      }

      default:
    }
  }

  port.onmessage = (event: MessageEvent<unknown>) => {
    const offered = decodeOffer(event.data);

    if (Option.isSome(offered) && stage === "ready") {
      download(offered.value.download, offered.value.file, (saved) => {
        port.postMessage({
          jsonrpc: "2.0",
          method: "muxsy/saved",
          params: { saved },
        });
      });

      return;
    }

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
    } else if (message.method === "muxsy/error") {
      report(message.params.error);
    } else if (message.method === "muxsy/size" && stage !== "new") {
      // ResizeObserver can report the only height before the initialize reply arrives.
      resized(message.params.height);
    } else if (stage === "ready") {
      serve(message);
    }
  };

  /** Hands the document code to run; its answer comes through `ran`. */
  function run(call: string, code: string) {
    if (stage === "ready") {
      port.postMessage({
        jsonrpc: "2.0",
        method: "muxsy/run",
        params: { call, code },
      });
    } else {
      ran({ call, ok: false, error: "The frame has not loaded the widget." });
    }
  }

  return {
    snapshot,
    run,
    close: () => {
      stage = "closed";
      port.close();
    },
  };
}
