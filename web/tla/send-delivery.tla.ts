import {
  beginDelivery,
  deliveryBusy,
  pollableDelivery,
  sentNote,
} from "../model/delivery-state.ts";

type Status =
  | "submitted"
  | "queued"
  | "held"
  | "submitting"
  | "dropped"
  | "unconfirmed";

let status: Status = "queued";

export function reply(value: Status) {
  status = value;
}

export function WaitingForDeliveryCanPollButCannotSendAndUnconfirmedDeliveryStopsPolling(): boolean {
  const waiting = status === "queued" || status === "held" ||
    status === "submitting";

  const delivery = sentNote({ id: "m1", state: status });
  const started = beginDelivery("fixture", { state: "idle" });

  return started?.state === "sending" &&
    beginDelivery("fixture", started) === undefined &&
    deliveryBusy(delivery) === waiting &&
    (pollableDelivery(delivery)?.id === "m1") === waiting &&
    (status !== "unconfirmed" || delivery.state === "failed");
}
