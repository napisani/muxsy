import { Effect } from "effect";
import { Method, sendSchema, type Send } from "../api/contracts.ts";
import type { WebDaemon } from "../hooks/useDaemon.ts";

export type Delivery =
  | { state: "idle" | "sending" }
  | { state: "pending"; id: string; note: string }
  | { state: "done"; note: string }
  | { state: "failed"; problem: string };

export function deliveryBusy(delivery: Delivery): boolean {
  return delivery.state === "sending" || delivery.state === "pending";
}

function sentNote({ id, state, reason }: Send): Delivery {
  switch (state) {
    case "submitted":
      return { state: "done", note: `Sent (${id}).` };
    case "queued":
    case "held":
    case "submitting":
      return { state: "pending", id, note: `Waiting for delivery (${id})${reason ? `: ${reason}` : ""}.` };
    case "dropped":
      return { state: "failed", problem: `Not sent: ${reason ?? "the daemon dropped it"}.` };
    default:
      return { state: "failed", problem: `Delivery unconfirmed (${id}). Check the agent before sending again.` };
  }
}

export function sendMessage(store: WebDaemon, address: string, text: string) {
  return store.call(Method.send, { agent: address, text }, sendSchema).pipe(Effect.map(sentNote));
}

export function checkSend(store: WebDaemon, id: string) {
  return store.call(Method.sendStatus, { send: id }, sendSchema).pipe(Effect.map(sentNote));
}
