import { Effect, Option, Redacted, Schema } from "effect";
import { FetchHttpClient, HttpClient, HttpClientRequest } from "effect/http";
import { PROTOCOL, helloSchema, pairTokenSchema, ticketSchema } from "./contracts.ts";

export const browserHttp = FetchHttpClient.layer;

const credentialsJson = Schema.fromJsonString(pairTokenSchema);
const pairingRequest = Schema.Struct({ code: Schema.String });
const json = Schema.fromJsonString(Schema.Json);

type Pairing = typeof pairTokenSchema.Type;

/** Takes the one-time code out of the current pairing link and browser history. */
export function takePairCode(replacementHash = ""): string | undefined {
  if (!location.hash.startsWith("#pair=")) {
    return undefined;
  }

  const code = new URLSearchParams(location.hash.slice(1)).get("pair") || undefined;

  history.replaceState(null, "", `${location.pathname}${location.search}${replacementHash}`);

  return code;
}

export class Refused extends Schema.TaggedError<Refused>()("Refused", { message: Schema.String }) {}

export class HttpProblem extends Schema.TaggedError<HttpProblem>()("HttpProblem", { message: Schema.String }) {}

export const storedPairing = Effect.fnUntraced(function*(key: string) {
  const stored = yield* Effect.try({
    try: () => localStorage.getItem(key),
    catch: () => new HttpProblem({ message: "Browser storage is unavailable." }),
  }).pipe(Effect.orElseSucceed(() => null));

  return Option.flatMap(Option.fromNullishOr(stored), Schema.decodeUnknownOption(credentialsJson));
});

export const savePairing = Effect.fnUntraced(function*(key: string, pairing: Pairing) {
  const value = yield* Schema.encodeEffect(credentialsJson)(pairing).pipe(
    Effect.mapError(() => new HttpProblem({ message: "Invalid pairing credentials." })),
  );

  yield* Effect.try({
    try: () => localStorage.setItem(key, value),
    catch: () => new HttpProblem({ message: "Could not save pairing in browser storage." }),
  });
});

export function forgetPairing(key: string) {
  return Effect.try({
    try: () => localStorage.removeItem(key),
    catch: () => new HttpProblem({ message: "Could not remove pairing from browser storage." }),
  });
}

export const FETCH_TIMEOUT_MS = 10_000;

const request = Effect.fnUntraced(function*<A>(
  pathname: string,
  schema: Schema.ConstraintDecoder<A>,
  body?: Schema.Json,
  token?: Redacted.Redacted<string>,
) {
  const url = new URL(pathname, location.origin);

  const req = body === undefined ? HttpClientRequest.get(url) : HttpClientRequest.post(url).pipe(
    HttpClientRequest.setHeader("Muxsy-Protocol", PROTOCOL),
    HttpClientRequest.bodyText(Schema.encodeSync(json)(body), "application/json"),
  );

  const authenticated = token ? HttpClientRequest.bearerToken(req, Redacted.value(token)) : req;

  const client = HttpClient.withScope(yield* HttpClient.HttpClient);

  const response = yield* client.execute(authenticated).pipe(
    Effect.mapError(() => new HttpProblem({ message: `${pathname}: could not reach the daemon` })),
  );

  if (response.status === 401 && body !== undefined) {
    return yield* new Refused({ message: "not paired with this daemon" });
  }

  if (response.status < 200 || response.status >= 300) {
    return yield* new HttpProblem({ message: `${pathname}: ${response.status}` });
  }

  const text = yield* response.text.pipe(
    Effect.mapError(() => new HttpProblem({ message: `${pathname}: could not read the daemon's response` })),
  );

  return yield* Schema.decodeUnknownEffect(Schema.fromJsonString(schema))(text).pipe(
    Effect.mapError(() => new HttpProblem({ message: `${pathname}: invalid response from the daemon` })),
  );
}, (operation, pathname) => operation.pipe(
  Effect.scoped,
  Effect.provideService(HttpClient.TracerPropagationEnabled, false),
  Effect.timeoutOrElse({
    duration: FETCH_TIMEOUT_MS,
    orElse: () => Effect.fail(new HttpProblem({ message: `${pathname} got no answer in time` })),
  }),
));

/** Exchanges a one-time code for credentials without storing them. */
export const pair = Effect.fnUntraced(function*(code: string) {
  const body = yield* Schema.encodeEffect(pairingRequest)({ code: code.trim() }).pipe(
    Effect.mapError(() => new HttpProblem({ message: "Invalid pairing code." })),
  );

  return yield* request("/v1/pair", pairTokenSchema, body);
});

export const buyTicket = (pairing: Pairing) => request("/v1/ticket", ticketSchema, {}, pairing.token).pipe(
  Effect.map((response) => response.ticket),
);

export const readHello = request("/v1/hello", helloSchema);
