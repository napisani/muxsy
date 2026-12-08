import { Method, sendSchema } from "../api/contracts.ts";
import type { WebDaemon } from "../hooks/useDaemon.ts";

export type Delivery = { state: "idle" | "sending" } | { state: "done"; note: string } | { state: "failed"; problem: string };

function sentNote(state: string, reason: string | undefined): Delivery {
  switch (state) {
    case "submitted":
      return { state: "done", note: "Sent." };
    case "queued":
    case "held":
    case "submitting":
      return { state: "done", note: "It takes your message once it can." };
    case "dropped":
      return { state: "failed", problem: `Not sent: ${reason ?? "the daemon dropped it"}.` };
  }
  return { state: "done", note: "It may not have gone in; look at its screen." };
}

export async function sendMessage(store: WebDaemon, address: string, text: string): Promise<Delivery> {
  const result = await store.call(Method.send, { agent: address, text }, sendSchema);
  return sentNote(result.state, result.reason);
}
