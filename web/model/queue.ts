import type { Send } from "../api/contracts.ts";

export type Queued = {
  /** Who sent it, or nothing for a message typed here. */
  source?: string;
  /** Why it has not gone, or how far it got. */
  status: string;
  problem: boolean;
  /** None of it has reached the agent, so it can still be taken back. */
  removable: boolean;
  /** A person wrote it, so it can go back into the message box. */
  editable: boolean;
  /** It may have arrived; a person can stop it holding what's behind it. */
  dismissible?: boolean;
};

/** Who sent a message, or nothing for one a person typed. */
export function senderName({
  from,
  via,
  automation,
}: Pick<Send, "from" | "via" | "automation">): string | undefined {
  if (from) {
    return `Agent ${from}`;
  }

  return automation ? `Automation ${automation}` : via;
}

export function describeQueued(send: Send): Queued {
  const { state, reason, from, automation, dismissible } = send;
  const source = senderName(send);
  const editable = !from && !automation;

  switch (state) {
    case "queued":
    case "held":
      return {
        source,
        status: `Waiting${reason ? `: ${reason}` : ""}`,
        problem: false,
        removable: true,
        editable,
      };
    case "submitting":
      return {
        source,
        status: "Sending…",
        problem: false,
        removable: false,
        editable: false,
      };
    case "dropped":
      return {
        source,
        status: `Not sent${reason ? `: ${reason}` : ""}`,
        problem: true,
        removable: true,
        editable: false,
      };
    default:
      return {
        source,
        status: dismissible
          ? "This may not have arrived. Check the agent, then dismiss it to deliver what's waiting."
          : "This may not have arrived. Check the agent before sending it again.",
        problem: true,
        removable: false,
        editable: false,
        dismissible,
      };
  }
}
