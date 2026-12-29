import { Effect, Schema } from "effect";
import { Socket } from "effect/socket";
import { PROTOCOL } from "./contracts.ts";
import { initiate, type Message } from "./transport/noise.ts";

export const OPEN_TIMEOUT_MS = 10_000;

export class Refused extends Schema.TaggedError<Refused>()("Refused", {
  message: Schema.String,
}) {}

export class HttpProblem extends Schema.TaggedError<HttpProblem>()(
  "HttpProblem",
  { message: Schema.String },
) {}

const json = Schema.fromJsonString(Schema.Json);
const encode = Schema.encodeSync(json);
const isReply = Schema.is(Schema.Struct({ status: Schema.Int }));

type Request =
  | { op: "pair"; code: string }
  | { op: "ticket"; token: string }
  | { op: "rpc"; ticket: string }
  | { op: "terminal"; ticket: string; host: string; pane: string };

const invalid = () =>
  new HttpProblem({ message: "Invalid encrypted daemon response." });

/** No browser credentials travel in the upgrade or the first (public) Noise flight. */
export const daemonSocket = Effect.fnUntraced(
  function* (request: Request) {
    const url = new URL("/v1/noise", location.href);
    url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
    url.searchParams.set("protocol", PROTOCOL);

    const socket = yield* Socket.fromWebSocket(
      Effect.acquireRelease(
        Effect.try({
          try: () => new WebSocket(url),
          catch: () =>
            new Socket.SocketError({
              reason: new Socket.SocketOpenError({
                kind: "Unknown",
                cause: undefined,
              }),
            }),
        }),
        (ws) => Effect.sync(() => ws.close()),
      ),
      { openTimeout: OPEN_TIMEOUT_MS, disableReconnects: true },
    );

    const reader = yield* socket.reader;
    const writer = yield* socket.writer;

    const exchange = yield* Effect.try({ try: initiate, catch: invalid });

    yield* writer.write(exchange.first);
    const [answer, ...extra] = yield* reader.pull;

    if (extra.length !== 0) {
      return yield* invalid();
    }

    const state = yield* Effect.try({
      try: () => exchange.finish(answer),
      catch: invalid,
    });

    const write = (message: Message) =>
      Effect.try({
        try: () => state.seal(message),
        catch: () =>
          new Socket.SocketError({
            reason: new Socket.SocketWriteError({ cause: undefined }),
          }),
      }).pipe(Effect.flatMap(writer.write), Effect.uninterruptible);

    const read = reader.pull.pipe(
      Effect.flatMap((batch) =>
        Effect.try({
          try: () => batch.map(state.unseal),
          catch: () =>
            new Socket.SocketError({
              reason: new Socket.SocketReadError({ cause: undefined }),
            }),
        }),
      ),
    );

    yield* write(encode(request));
    const [frame, ...queued] = yield* read;

    const reply = yield* Schema.decodeUnknownEffect(json)(frame).pipe(
      Effect.mapError(invalid),
    );

    if (!isReply(reply)) {
      return yield* invalid();
    }

    const { status } = reply;

    if (status === 401 && (request.op === "pair" || request.op === "ticket")) {
      return yield* new Refused({ message: "not paired with this daemon" });
    }

    if (status !== 200) {
      return yield* new HttpProblem({ message: `${request.op}: ${status}` });
    }

    // A terminal's first screen can arrive in the same pull as admission.
    const pull = Effect.suspend(() =>
      queued.length ? Effect.succeed(queued.splice(0)) : read,
    );

    return { reply, pull, write };
  },
  (operation, request) =>
    operation.pipe(
      Effect.mapError((error) =>
        error instanceof Socket.SocketError
          ? new HttpProblem({ message: socketProblem(error) })
          : error,
      ),
      Effect.timeoutOrElse({
        duration: OPEN_TIMEOUT_MS,
        orElse: () =>
          Effect.fail(
            new HttpProblem({ message: `${request.op} got no answer in time` }),
          ),
      }),
    ),
);

export function socketProblem({ reason }: Socket.SocketError): string {
  if (reason instanceof Socket.SocketOpenError) {
    return reason.kind === "Timeout"
      ? "the daemon did not answer in time"
      : "could not reach the daemon";
  }

  return "the connection to the daemon closed";
}
