/** Handing a draft to the daemon. Once accepted it waits in the agent's queue, not in the message box. */
export type Delivery =
  { state: "idle" | "sending" } | { state: "failed"; problem: string };

export function deliveryBusy(delivery: Delivery): boolean {
  return delivery.state === "sending";
}

export function beginDelivery(
  text: string,
  delivery: Delivery,
): Delivery | undefined {
  return text && !deliveryBusy(delivery) ? { state: "sending" } : undefined;
}
