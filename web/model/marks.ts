// What a person can do to an agent's place in the inbox, as the picker's
// inbox keys do it (core.MarkAgent): settle, snooze and pin each undo
// themselves, told from the marks the agent carries; seen covers only what
// the person was shown.
import type { Agent } from "../api/contracts.ts";
import { Attention } from "./lamp.ts";

// SNOOZE_MS is how long a snooze lasts, as the picker's does.
export const SNOOZE_MS = 60 * 60 * 1000;

export type MarkKind = "settle" | "snooze" | "pin";

// MarkParams are agent.mark's params.
export type MarkParams = {
  agent: string;
  action: string;
  until?: string;
  through?: string;
};

// Mark is one mark a person can make now, and its button's words.
export type Mark = { kind: MarkKind; label: string; params: MarkParams };

function settled(attention: NonNullable<Agent["attention"]>): boolean {
  if (!attention.settled_at) {
    return false;
  }

  const returned = Date.parse(attention.returned_at);
  const marked = Date.parse(attention.settled_at);

  if (returned !== marked) {
    return returned < marked;
  }

  // Go sends RFC3339Nano. Date.parse discards everything below a millisecond.
  const fraction = (stamp: string) =>
    (/\.(\d+)/.exec(stamp)?.[1] ?? "").padEnd(9, "0");

  return fraction(attention.returned_at) <= fraction(attention.settled_at);
}

function snoozed(
  attention: NonNullable<Agent["attention"]>,
  now: number,
): boolean {
  return (
    attention.snoozed_until !== undefined &&
    Date.parse(attention.snoozed_until) > now
  );
}

export function seenOnOpen(
  agent: Agent,
  address: string,
): MarkParams | undefined {
  const attention = agent.attention;

  if (
    attention?.returned_at &&
    (attention.status === Attention.unread ||
      (attention.status === Attention.needsYou &&
        attention.reason === "failed"))
  ) {
    return { agent: address, action: "seen", through: attention.returned_at };
  }

  return undefined;
}

export function marksFor(agent: Agent, address: string, now: number): Mark[] {
  const attention = agent.attention;

  if (!attention) {
    return [];
  }

  const marks: Mark[] = [];

  marks.push(
    settled(attention)
      ? {
          kind: "settle",
          label: "Unsettle",
          params: { agent: address, action: "unsettle" },
        }
      : {
          kind: "settle",
          label: "Settle",
          params: { agent: address, action: "settle" },
        },
  );
  marks.push(
    snoozed(attention, now)
      ? {
          kind: "snooze",
          label: "End snooze",
          params: { agent: address, action: "unsnooze" },
        }
      : {
          kind: "snooze",
          label: "Snooze 1h",
          params: {
            agent: address,
            action: "snooze",
            until: new Date(now + SNOOZE_MS).toISOString(),
          },
        },
  );
  marks.push(
    attention.pinned
      ? {
          kind: "pin",
          label: "Unpin",
          params: { agent: address, action: "unpin" },
        }
      : {
          kind: "pin",
          label: "Pin",
          params: { agent: address, action: "pin" },
        },
  );

  return marks;
}
