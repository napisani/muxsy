import { Effect, Option, Result, Schema } from "effect";
import type { Socket } from "effect/socket";
import { terminalMessageSchema } from "./contracts.ts";
import { type HttpProblem, Refused } from "./pairing.ts";
import { daemonSocket, socketProblem } from "./socket.ts";

/** A pane by its multiplexer's ID, which is unique only on its own host. */
export type PaneAddress = { host: string; pane: string };

export type Grid = { cols: number; rows: number };

export type TerminalState =
  | { state: "connecting" }
  | { state: "live" }
  | { state: "reconnecting"; problem: string }
  | { state: "ended"; problem?: string };

export type TerminalEvents = {
  onSize: (cols: number, rows: number) => void;
  onData: (data: Uint8Array) => void;
  onState: (state: TerminalState) => void;
};

const RETRY_MS = [500, 1000, 2000, 5000, 10_000];
const GIVE_UP = 6;

const notice = Schema.decodeUnknownOption(
  Schema.fromJsonString(terminalMessageSchema),
);

const command = Schema.encodeSync(
  Schema.fromJsonString(
    Schema.Union([
      Schema.Struct({
        type: Schema.Literal("fit"),
        cols: Schema.optional(Schema.Int),
        rows: Schema.optional(Schema.Int),
      }),
      Schema.Struct({ type: Schema.Literal("redraw") }),
    ]),
  ),
);

const text = Schema.is(Schema.String);

/** A terminal stream exists only while its xterm view is mounted. */
export class TerminalStream {
  #writer?: {
    write: (
      data: string | Uint8Array,
    ) => Effect.Effect<void, Socket.SocketError>;
  };
  #fitted?: Grid;
  #encoder = new TextEncoder();
  #fiber;

  constructor(
    address: PaneAddress,
    ticket: () => Effect.Effect<string, HttpProblem | Refused>,
    events: TerminalEvents,
  ) {
    this.#fiber = Effect.runFork(this.#observe(address, ticket, events));
  }

  type(data: string): void {
    this.typeBytes(this.#encoder.encode(data));
  }

  typeBytes(data: Uint8Array): void {
    this.#send(data);
  }

  /** Sizes the pane to size, or gives its size back. */
  fit(size?: Grid): void {
    if (!size && !this.#fitted) {
      return;
    }

    this.#fitted = size;
    this.#send(command({ type: "fit", ...size }));
  }

  redraw(): void {
    this.#send(command({ type: "redraw" }));
  }

  close(): void {
    this.#fiber.interruptUnsafe();
  }

  #send(data: Uint8Array | string): void {
    const writer = this.#writer;

    if (writer) {
      Effect.runSync(writer.write(data).pipe(Effect.ignore));
    }
  }

  #observe = Effect.fnUntraced(function* (
    this: TerminalStream,
    { host, pane }: PaneAddress,
    ticket: () => Effect.Effect<string, HttpProblem | Refused>,
    events: TerminalEvents,
  ) {
    let failures = 0;

    while (true) {
      let opened = false;

      const result = yield* Effect.result(
        Effect.scoped(
          Effect.gen({ self: this }, function* () {
            const value = yield* ticket();

            const socket = yield* daemonSocket({
              op: "terminal",
              ticket: value,
              host,
              pane,
            });

            yield* Effect.addFinalizer(() =>
              Effect.sync(() => {
                this.#writer = undefined;
              }),
            );
            this.#writer = socket;
            failures = 0;
            opened = true;

            if (this.#fitted) {
              yield* socket.write(command({ type: "fit", ...this.#fitted }));
            }

            events.onState({ state: "live" });

            while (true) {
              const messages = yield* socket.pull;

              for (const frame of messages) {
                if (!text(frame)) {
                  events.onData(frame);
                  continue;
                }

                const decoded = notice(frame);

                if (Option.isNone(decoded)) {
                  continue;
                }

                if (decoded.value.type === "end") {
                  return decoded.value.reason;
                }

                events.onSize(decoded.value.cols, decoded.value.rows);
              }
            }
          }),
        ),
      );

      if (Result.isSuccess(result)) {
        events.onState({ state: "ended", problem: result.success });

        return;
      }

      const failure = result.failure;

      if (failure instanceof Refused) {
        events.onState({ state: "ended", problem: failure.message });

        return;
      }

      const problem =
        "reason" in failure ? socketProblem(failure) : failure.message;

      // A live stream starts the next reconnect at the first delay.
      if (!opened) {
        failures++;
      }

      if (failures >= GIVE_UP) {
        events.onState({
          state: "ended",
          problem: `Could not open its terminal: ${problem}`,
        });

        return;
      }

      events.onState({ state: "reconnecting", problem });
      yield* Effect.sleep(
        RETRY_MS[Math.min(failures, RETRY_MS.length - 1)] ?? 10_000,
      );
    }
  });
}
