import { beginDelivery, deliveryBusy } from "../model/delivery-state.ts";
import { describeQueued } from "../model/queue.ts";

type Status =
  "submitted" | "queued" | "held" | "submitting" | "dropped" | "unconfirmed";

let status: Status = "queued";

export function reply(value: Status) {
  status = value;
}

export function OnlyAMessageNoneOfWhichWasTypedCanBeTakenBack(): boolean {
  const untyped =
    status === "queued" || status === "held" || status === "dropped";

  const waiting = status === "queued" || status === "held";
  const queued = describeQueued({ id: "m1", agent: "a1", state: status });
  const started = beginDelivery("fixture", { state: "idle" });

  return (
    queued.removable === untyped &&
    queued.editable === waiting &&
    started !== undefined &&
    deliveryBusy(started) &&
    beginDelivery("fixture", started) === undefined
  );
}
