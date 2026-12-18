import { Effect } from "effect";
import { Socket } from "effect/socket";
import { PROTOCOL } from "./contracts.ts";

export const OPEN_TIMEOUT_MS = 10_000;

/** Each caller owns one upgraded connection and its single-use ticket. */
export const daemonSocket = Effect.fnUntraced(function*(pathname: string, ticket: string, pane?: string) {
  const url = new URL(pathname, location.href);

  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  url.searchParams.set("ticket", ticket);
  url.searchParams.set("protocol", PROTOCOL);

  if (pane !== undefined) {
    url.searchParams.set("pane", pane);
  }

  return yield* Socket.fromWebSocket(Effect.acquireRelease(
    Effect.try({
      try: () => new WebSocket(url),
      catch: () => new Socket.SocketError({ reason: new Socket.SocketOpenError({ kind: "Unknown", cause: undefined }) }),
    }),
    (socket) => Effect.sync(() => socket.close()),
  ), { openTimeout: OPEN_TIMEOUT_MS, disableReconnects: true });
});

export function socketProblem({ reason }: Socket.SocketError): string {
  if (reason instanceof Socket.SocketOpenError) {
    return reason.kind === "Timeout" ? "the daemon did not answer in time" : "could not reach the daemon";
  }

  if (reason instanceof Socket.SocketCloseError && reason.closeReason) {
    return reason.closeReason;
  }

  return "the connection to the daemon closed";
}
