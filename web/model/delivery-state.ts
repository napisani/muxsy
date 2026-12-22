import type { Send } from "../api/contracts.ts";

export type Delivery =
  | { state: "idle" | "sending" }
  | { state: "pending"; id: string; note: string }
  | { state: "done"; note: string }
  | { state: "failed"; problem: string };

export function deliveryBusy(delivery: Delivery): boolean {
  return delivery.state === "sending" || delivery.state === "pending";
}

export function sentNote({ id, state, reason }: Send): Delivery {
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

export function beginDelivery(text: string, delivery: Delivery): Delivery | undefined {
  return text && !deliveryBusy(delivery) ? { state: "sending" } : undefined;
}

export function pollableDelivery(delivery: Delivery) {
  return delivery.state === "pending" ? delivery : undefined;
}
