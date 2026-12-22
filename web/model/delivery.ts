import { Effect } from "effect";
import { Method, sendSchema } from "../api/contracts.ts";
import type { WebDaemon } from "../hooks/useDaemon.ts";

import { sentNote } from "./delivery-state.ts";

export { beginDelivery, deliveryBusy, type Delivery, pollableDelivery } from "./delivery-state.ts";

export function sendMessage(store: WebDaemon, address: string, text: string) {
  return store.call(Method.send, { agent: address, text }, sendSchema).pipe(Effect.map(sentNote));
}

export function checkSend(store: WebDaemon, id: string) {
  return store.call(Method.sendStatus, { send: id }, sendSchema).pipe(Effect.map(sentNote));
}
