import {
  Cause,
  Effect,
  Equal,
  Exit,
  Fiber,
  FiberHandle,
  Layer,
  Option,
  Schema,
  Scope,
  Stream,
} from "effect";
import {
  Method,
  subscribeResultSchema,
  uiSettingsSchema,
  type DaemonEvent,
  type Hello,
  type SessionList,
} from "./contracts.ts";
import { eventOrder, type Mirror, synchronizeMirror } from "./mirror.ts";
import {
  Refused,
  browserHttp,
  buyTicket,
  forgetPairing,
  pair,
  readHello,
  savePairing,
  storedPairing,
  type HttpProblem,
} from "./pairing.ts";
import {
  ConnectionProblem,
  RpcSocket,
  type BrowserDecoder,
  type CallProblem,
  type JsonValue,
} from "./rpc.ts";
import { FIRST_RETRY_MS, nextRetryDelay } from "./reconnect-policy.ts";

export type BrowserUpdate =
  | { kind: "unpaired"; refused: boolean }
  | { kind: "connecting" }
  | { kind: "offline"; problem: string }
  | { kind: "connected"; hello: Hello; list: SessionList }
  | { kind: "sessions"; list: SessionList };

type Connection = { rpc: RpcSocket; hello: Hello };

export class PageReplaced extends Schema.TaggedError<PageReplaced>()(
  "PageReplaced",
  {},
) {}

export type BrowserClientOptions = {
  /** Use a key specific to the app. Apps on the same origin trust each other. */
  storageKey: string;
  /** App-specific reads may run before publishing the initial list. */
  prepare?: (connection: Connection & { signal: AbortSignal }) => Promise<void>;
  update: (update: BrowserUpdate) => void;
  /** Live notices such as automation.changed, which don't change the list. */
  onEvent?: (event: DaemonEvent) => void;
};

type Prepare = (
  connection: Connection,
) => Effect.Effect<void, CallProblem | PageReplaced>;

const KEEPALIVE_INTERVAL_MS = 30_000;
const KEEPALIVE_TIMEOUT_MS = 5_000;

function watchConnection(socket: RpcSocket) {
  const probe = Effect.sleep(KEEPALIVE_INTERVAL_MS).pipe(
    Effect.andThen(
      socket.callEffect(
        Method.uiGet,
        { ui: "muxsy-client-health" },
        uiSettingsSchema,
        KEEPALIVE_TIMEOUT_MS,
      ),
    ),
    Effect.forever,
  );

  return Effect.raceFirst(socket.closed(), probe).pipe(
    Effect.flatMap(Effect.fail),
  );
}

/** Connects a paired app to its daemon without retrying writes. */
export class BrowserClient {
  #ready?: RpcSocket;
  #mirror?: Mirror;
  #generation?: string;
  #scope = Scope.makeUnsafe();
  #http = Effect.runSync(Scope.provide(Layer.build(browserHttp), this.#scope));
  #observation = Effect.runSync(Scope.provide(FiberHandle.make(), this.#scope));
  #pairing = Effect.runSync(
    Scope.provide(FiberHandle.make<void, HttpProblem | Refused>(), this.#scope),
  );

  constructor(
    private readonly options: BrowserClientOptions,
    private readonly prepareEffect?: Prepare,
  ) {}

  /** Uses a saved pairing if available. Call stop when the app is done. */
  start(): void {
    Effect.runFork(this.startEffect);
  }

  /** Cancels pending pairing and stops observation without forgetting saved credentials. */
  stop(): void {
    Effect.runFork(this.stopEffect);
  }

  /** Releases the client when the owning page is destroyed. */
  dispose() {
    return Scope.close(this.#scope, Exit.void);
  }

  get stopEffect() {
    return FiberHandle.clear(this.#pairing).pipe(
      Effect.andThen(FiberHandle.clear(this.#observation)),
    );
  }

  get startEffect() {
    const observe = this.#observe().pipe(Effect.provide(this.#http));

    return FiberHandle.run(this.#observation, { onlyIfMissing: true })(
      observe,
    ).pipe(Effect.asVoid);
  }

  /** Accepts a fresh code and starts watching. Superseded attempts have no effect. */
  pairWith(code: string): Promise<void> {
    return Effect.runPromise(this.pairEffect(code));
  }

  pairEffect = Effect.fnUntraced(function* (this: BrowserClient, code: string) {
    const attempt = yield* FiberHandle.run(this.#pairing)(
      Effect.gen({ self: this }, function* () {
        const pairing = yield* pair(code).pipe(Effect.provide(this.#http));

        yield* FiberHandle.clear(this.#observation);
        yield* savePairing(this.options.storageKey, pairing);
        this.#mirror = undefined;
        this.#generation = undefined;
        yield* this.startEffect;
      }),
    );

    yield* Fiber.join(attempt).pipe(
      Effect.catchCauseIf(Cause.hasInterruptsOnly, () => Effect.void),
      Effect.onInterrupt(() => Fiber.interrupt(attempt)),
    );
  });

  call<T>(
    method: string,
    params: JsonValue,
    schema: BrowserDecoder<T>,
    timeoutMs?: number,
  ): Promise<T> {
    return Effect.runPromise(
      this.#connected.pipe(
        Effect.flatMap((rpc) =>
          rpc.callExternal(method, params, schema, timeoutMs),
        ),
      ),
    );
  }

  callEffect<T>(
    method: string,
    params: JsonValue,
    schema: Schema.ConstraintDecoder<T>,
    timeoutMs?: number,
  ) {
    return this.#connected.pipe(
      Effect.flatMap((rpc) =>
        rpc.callEffect(method, params, schema, timeoutMs),
      ),
    );
  }

  get #connected() {
    return Effect.suspend(() =>
      this.#ready
        ? Effect.succeed(this.#ready)
        : Effect.fail(
            new ConnectionProblem({ message: "Not connected to the daemon." }),
          ),
    );
  }

  /** Buys a separate one-use ticket, for example for a terminal stream. */
  ticket(): Promise<string> {
    return Effect.runPromise(this.ticketEffect());
  }

  ticketEffect = Effect.fnUntraced(function* (this: BrowserClient) {
    const pairing = yield* storedPairing(this.options.storageKey);

    if (Option.isNone(pairing)) {
      return yield* new Refused({ message: "this browser is not paired" });
    }

    return yield* buyTicket(pairing.value).pipe(Effect.provide(this.#http));
  });

  #observe = Effect.fnUntraced(function* (this: BrowserClient) {
    const { storageKey, update } = this.options;
    let delay = FIRST_RETRY_MS;

    update({ kind: "connecting" });

    while (true) {
      const pairing = yield* storedPairing(storageKey);

      if (Option.isNone(pairing)) {
        update({ kind: "unpaired", refused: false });

        return;
      }

      const attempt = Effect.gen({ self: this }, function* () {
        const ticket = yield* buyTicket(pairing.value);
        const rpc = yield* RpcSocket.open(ticket);
        const hello = yield* readHello;

        yield* this.#prepare(rpc, hello);
        const mirror = yield* this.#subscribe(rpc);

        yield* Effect.addFinalizer(() =>
          Effect.sync(() => {
            if (this.#ready === rpc) {
              this.#ready = undefined;
            }
          }),
        );
        this.#ready = rpc;
        delay = FIRST_RETRY_MS;
        update({ kind: "connected", hello, list: mirror.list });

        const apply = rpc.events.pipe(
          Stream.runForEach((event) =>
            Effect.gen({ self: this }, function* () {
              const order = eventOrder(mirror.seq, event.seq);

              if (order === "stale") {
                return;
              }

              if (order === "gap") {
                return yield* new ConnectionProblem({
                  message:
                    "Missing session events; reconnecting to resynchronize.",
                });
              }

              if (mirror.apply(event)) {
                update({ kind: "sessions", list: mirror.list });
              }

              this.options.onEvent?.(event);
            }),
          ),
        );

        return yield* Effect.raceFirst(
          watchConnection(rpc),
          apply.pipe(Effect.andThen(Effect.never)),
        );
      });

      const failure = yield* Effect.flip(Effect.scoped(attempt));

      if (failure instanceof PageReplaced) {
        return;
      }

      if (failure instanceof Refused) {
        const saved = yield* storedPairing(storageKey);

        if (
          Option.isSome(saved) &&
          Equal.equals(saved.value.token, pairing.value.token)
        ) {
          yield* forgetPairing(storageKey).pipe(Effect.ignore);
          this.#mirror = undefined;
          this.#generation = undefined;
          update({ kind: "unpaired", refused: true });

          return;
        }
      }

      update({ kind: "offline", problem: failure.message });
      yield* Effect.sleep(delay);
      delay = nextRetryDelay(delay);
    }
  });

  #prepare = Effect.fnUntraced(function* (
    this: BrowserClient,
    rpc: RpcSocket,
    hello: Hello,
  ) {
    if (this.prepareEffect) {
      return yield* this.prepareEffect({ rpc, hello });
    }

    const prepare = this.options.prepare;

    if (prepare) {
      yield* Effect.tryPromise({
        try: (signal) => prepare({ rpc, hello, signal }),
        catch: (cause) =>
          new ConnectionProblem({
            message:
              cause instanceof Error
                ? cause.message
                : "Could not prepare the connection",
          }),
      });
    }
  });

  #subscribe = Effect.fnUntraced(function* (
    this: BrowserClient,
    socket: RpcSocket,
  ) {
    const resume =
      this.#mirror && this.#generation
        ? { after: this.#mirror.seq, generation: this.#generation }
        : {};

    const subscribed = yield* socket.callEffect(
      Method.subscribe,
      resume,
      subscribeResultSchema,
    );

    const mirror = synchronizeMirror(
      this.#mirror,
      this.#generation,
      subscribed,
    );

    if (!mirror) {
      this.#mirror = undefined;
      this.#generation = undefined;

      return yield* new ConnectionProblem({
        message:
          "The daemon did not send a complete session list or event replay.",
      });
    }

    this.#mirror = mirror;
    this.#generation = subscribed.generation;

    return mirror;
  });
}
