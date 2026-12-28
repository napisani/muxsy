import {
  Deferred,
  Effect,
  Option,
  Queue,
  Schema,
  Stream,
  type StandardSchema,
} from "effect";
import { ReplySlots } from "./reply-slots.ts";
import {
  Method,
  RpcError,
  eventSchema,
  type DaemonEvent,
} from "./contracts.ts";
import { daemonSocket, socketProblem } from "./socket.ts";

export { OPEN_TIMEOUT_MS } from "./socket.ts";

export type JsonValue =
  | null
  | boolean
  | number
  | string
  | readonly JsonValue[]
  | { readonly [key: string]: JsonValue | undefined };

const messageJson = Schema.fromJsonString(
  Schema.Struct({
    id: Schema.optional(Schema.NullOr(Schema.Finite)),
    method: Schema.optional(Schema.String),
    params: Schema.optional(Schema.Unknown),
    result: Schema.optional(Schema.Json),
    error: Schema.optional(
      Schema.Struct({ code: Schema.Finite, message: Schema.String }),
    ),
  }),
);

const paramsSchema: Schema.Codec<JsonValue> = Schema.suspend(() =>
  Schema.Union([
    Schema.Null,
    Schema.Boolean,
    Schema.Finite,
    Schema.String,
    Schema.Array(paramsSchema),
    Schema.Record(Schema.String, Schema.UndefinedOr(paramsSchema)),
  ]),
);

const requestJson = Schema.fromJsonString(
  Schema.Struct({
    jsonrpc: Schema.Literal("2.0"),
    id: Schema.Int,
    method: Schema.String,
    params: paramsSchema,
  }),
);

type Message = typeof messageJson.Type;

export class ConnectionProblem extends Schema.TaggedError<ConnectionProblem>()(
  "ConnectionProblem",
  { message: Schema.String },
) {}

export class MalformedReply extends Schema.TaggedError<MalformedReply>()(
  "MalformedReply",
  { message: Schema.String },
) {}

export type CallProblem = ConnectionProblem | MalformedReply | RpcError;

/** Standalone clients may supply a decoder from their own schema library. */
export type BrowserDecoder<T> =
  Schema.ConstraintDecoder<T> | StandardSchema.StandardSchemaV1<unknown, T>;

type DecodeReply<T> = (result: Schema.Json) => Effect.Effect<T, MalformedReply>;

export const CALL_TIMEOUT_MS = 20_000;
const closedMessage = "the connection to the daemon closed";

/** One socket and the replies that are still being waited on. */
export class RpcSocket {
  #pending = new ReplySlots<Deferred.Deferred<Message>>();
  #closed = Deferred.makeUnsafe<ConnectionProblem>();
  readonly events;

  private constructor(
    private readonly write: (
      data: string,
    ) => Effect.Effect<void, ConnectionProblem>,
    private readonly notices: Queue.Queue<DaemonEvent>,
  ) {
    this.events = Stream.fromQueue(notices);
  }

  static readonly open = Effect.fnUntraced(function* (ticket: string) {
    const socket = yield* daemonSocket({ op: "rpc", ticket });

    // A burst may follow the subscription reply before the mirror is ready.
    const notices = yield* Effect.acquireRelease(
      Queue.dropping<DaemonEvent>(1024),
      Queue.shutdown,
    );

    const rpc = new RpcSocket(
      (data) =>
        socket
          .write(data)
          .pipe(
            Effect.mapError(
              (error) =>
                new ConnectionProblem({ message: socketProblem(error) }),
            ),
          ),
      notices,
    );

    yield* socket.pull.pipe(
      Effect.tap((messages) =>
        Effect.sync(() => {
          for (const msg of messages) {
            if (Schema.is(Schema.String)(msg)) {
              rpc.#receive(msg);
            }
          }
        }),
      ),
      Effect.forever,
      Effect.catch((error) =>
        Deferred.succeed(
          rpc.#closed,
          new ConnectionProblem({ message: socketProblem(error) }),
        ),
      ),
      Effect.ensuring(
        Deferred.succeed(
          rpc.#closed,
          new ConnectionProblem({ message: closedMessage }),
        ),
      ),
      Effect.forkScoped,
    );

    return rpc;
  });

  closed() {
    return Deferred.await(this.#closed);
  }

  /** Reads a client's opaque Lua block without interpreting its fields. */
  uiConfig(ui: string): Promise<Schema.JsonObject> {
    return Effect.runPromise(
      this.callEffect(Method.uiConfig, { ui }, Schema.JsonObject),
    );
  }

  /** Promise edge for standalone page clients. The app uses callEffect. */
  call<T>(
    method: string,
    params: JsonValue,
    schema: BrowserDecoder<T>,
    timeoutMs?: number,
  ): Promise<T> {
    return Effect.runPromise(
      this.callExternal(method, params, schema, timeoutMs),
    );
  }

  callExternal<T>(
    method: string,
    params: JsonValue,
    schema: BrowserDecoder<T>,
    timeoutMs?: number,
  ) {
    if (!("~standard" in schema)) {
      return this.callEffect(method, params, schema, timeoutMs);
    }

    const validator = schema["~standard"];

    const decode: DecodeReply<T> = (value) =>
      Effect.tryPromise({
        try: () => Promise.resolve(validator.validate(value)),
        catch: () => unreadableReply(method),
      }).pipe(
        Effect.flatMap((parsed) =>
          parsed.issues
            ? Effect.fail(unreadableReply(method))
            : Effect.succeed(parsed.value),
        ),
      );

    return this.#call(method, params, decode, timeoutMs);
  }

  callEffect<T>(
    method: string,
    params: JsonValue,
    schema: Schema.ConstraintDecoder<T>,
    timeoutMs?: number,
  ) {
    const decode = Schema.decodeUnknownEffect(schema);

    return this.#call(
      method,
      params,
      (value) =>
        decode(value).pipe(Effect.mapError(() => unreadableReply(method))),
      timeoutMs,
    );
  }

  #call = Effect.fnUntraced(function* <T>(
    this: RpcSocket,
    method: string,
    params: JsonValue,
    decode: DecodeReply<T>,
    timeoutMs = CALL_TIMEOUT_MS,
  ) {
    const stopped = yield* Deferred.poll(this.#closed);

    if (Option.isSome(stopped)) {
      return yield* Effect.flatMap(stopped.value, Effect.fail);
    }

    const id = this.#pending.nextId();

    const request = yield* Schema.encodeEffect(requestJson)({
      jsonrpc: "2.0",
      id,
      method,
      params,
    }).pipe(
      Effect.mapError(
        () =>
          new MalformedReply({
            message: `${method} could not encode its request`,
          }),
      ),
    );

    const reply = yield* Deferred.make<Message>();

    const waiting = Effect.gen({ self: this }, function* () {
      this.#pending.wait(id, reply);
      yield* this.write(request);

      return yield* Deferred.await(reply);
    }).pipe(Effect.ensuring(Effect.sync(() => this.#pending.take(id))));

    const message = yield* Effect.raceFirst(
      waiting,
      this.closed().pipe(Effect.flatMap(Effect.fail)),
    ).pipe(
      Effect.timeoutOrElse({
        duration: timeoutMs,
        orElse: () =>
          Effect.gen({ self: this }, function* () {
            const error = new ConnectionProblem({
              message: `${method} got no answer in time`,
            });

            yield* Deferred.succeed(this.#closed, error);

            return yield* error;
          }),
      }),
    );

    if (message.error) {
      return yield* new RpcError(message.error);
    }

    return yield* decode(message.result ?? null);
  });

  #receive(data: string): void {
    if (Deferred.isDoneUnsafe(this.#closed)) {
      return;
    }

    const parsed = Schema.decodeUnknownOption(messageJson)(data);

    if (Option.isNone(parsed)) {
      return;
    }

    const message = parsed.value;

    if (message.method === Method.event) {
      const event = Schema.decodeUnknownOption(eventSchema)(message.params);

      if (
        Option.isSome(event) &&
        !Queue.offerUnsafe(this.notices, event.value)
      ) {
        Deferred.doneUnsafe(
          this.#closed,
          Effect.succeed(
            new ConnectionProblem({
              message: "Too many pending daemon events",
            }),
          ),
        );
      }

      return;
    }

    const pending = this.#pending.take(message.id);

    if (pending) {
      Deferred.doneUnsafe(pending, Effect.succeed(message));
    }
  }
}

function unreadableReply(method: string) {
  return new MalformedReply({
    message: `${method} answered in a shape this page does not read`,
  });
}
