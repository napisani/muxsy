import { Effect, Option, Redacted, Schema } from "effect";
import { FetchHttpClient, HttpClient, HttpClientRequest } from "effect/http";
import { helloSchema, pairTokenSchema, ticketSchema } from "./contracts.ts";
import { daemonSocket, HttpProblem } from "./socket.ts";

export { HttpProblem, Refused } from "./socket.ts";

export const browserHttp = FetchHttpClient.layer;
const credentialsJson = Schema.fromJsonString(pairTokenSchema);

type Pairing = typeof pairTokenSchema.Type;

/** Takes the one-time code out of the current pairing link and browser history. */
export function takePairCode(replacementHash = ""): string | undefined {
  if (!location.hash.startsWith("#pair=")) {
    return undefined;
  }

  const code =
    new URLSearchParams(location.hash.slice(1)).get("pair") || undefined;

  history.replaceState(
    null,
    "",
    `${location.pathname}${location.search}${replacementHash}`,
  );

  return code;
}

export const storedPairing = Effect.fnUntraced(function* (key: string) {
  const stored = yield* Effect.try({
    try: () => localStorage.getItem(key),
    catch: () =>
      new HttpProblem({ message: "Browser storage is unavailable." }),
  }).pipe(Effect.orElseSucceed(() => null));

  return Option.flatMap(
    Option.fromNullishOr(stored),
    Schema.decodeUnknownOption(credentialsJson),
  );
});

export const savePairing = Effect.fnUntraced(function* (
  key: string,
  pairing: Pairing,
) {
  const value = yield* Schema.encodeEffect(credentialsJson)(pairing).pipe(
    Effect.mapError(
      () => new HttpProblem({ message: "Invalid pairing credentials." }),
    ),
  );

  yield* Effect.try({
    try: () => localStorage.setItem(key, value),
    catch: () =>
      new HttpProblem({
        message: "Could not save pairing in browser storage.",
      }),
  });
});

export function forgetPairing(key: string) {
  return Effect.try({
    try: () => localStorage.removeItem(key),
    catch: () =>
      new HttpProblem({
        message: "Could not remove pairing from browser storage.",
      }),
  });
}

export const FETCH_TIMEOUT_MS = 10_000;

export const readHello = Effect.gen(function* () {
  const pathname = "/v1/hello";
  const client = HttpClient.withScope(yield* HttpClient.HttpClient);

  const response = yield* client
    .execute(HttpClientRequest.get(new URL(pathname, location.origin)))
    .pipe(
      Effect.mapError(
        () =>
          new HttpProblem({
            message: `${pathname}: could not reach the daemon`,
          }),
      ),
    );

  if (response.status < 200 || response.status >= 300) {
    return yield* new HttpProblem({
      message: `${pathname}: ${response.status}`,
    });
  }

  const text = yield* response.text.pipe(
    Effect.mapError(
      () =>
        new HttpProblem({
          message: `${pathname}: could not read the daemon's response`,
        }),
    ),
  );

  return yield* Schema.decodeUnknownEffect(Schema.fromJsonString(helloSchema))(
    text,
  ).pipe(
    Effect.mapError(
      () =>
        new HttpProblem({
          message: `${pathname}: invalid response from the daemon`,
        }),
    ),
  );
}).pipe(
  Effect.scoped,
  Effect.provideService(HttpClient.TracerPropagationEnabled, false),
  Effect.timeoutOrElse({
    duration: FETCH_TIMEOUT_MS,
    orElse: () =>
      Effect.fail(
        new HttpProblem({ message: "/v1/hello got no answer in time" }),
      ),
  }),
);

const invalid = () =>
  new HttpProblem({ message: "Invalid credentials from the daemon." });

/** Exchanges a one-time code for credentials without storing them. */
export const pair = Effect.fnUntraced(function* (code: string) {
  const { reply } = yield* daemonSocket({ op: "pair", code: code.trim() });

  return yield* Schema.decodeUnknownEffect(pairTokenSchema)(reply).pipe(
    Effect.mapError(invalid),
  );
}, Effect.scoped);

export const buyTicket = Effect.fnUntraced(function* (pairing: Pairing) {
  const { reply } = yield* daemonSocket({
    op: "ticket",
    token: Redacted.value(pairing.token),
  });

  const value = yield* Schema.decodeUnknownEffect(ticketSchema)(reply).pipe(
    Effect.mapError(invalid),
  );

  return value.ticket;
}, Effect.scoped);
