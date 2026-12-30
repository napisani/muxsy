// The part of an agent's conversation a page holds: its latest turns, and as
// many before them as were scrolled to.
import type { History, Turn } from "../api/contracts.ts";

export type Conversation = {
  turns: readonly Turn[];
  /** Where the turns before these are read from, unless these are the first. */
  older?: string;
};

export const nothingSaid: Conversation = { turns: [] };

function same(a: Turn, b: Turn): boolean {
  return (
    a.id === b.id &&
    a.ended === b.ended &&
    a.step_count === b.step_count &&
    a.answer === b.answer &&
    a.running === b.running &&
    a.outcome === b.outcome &&
    a.from === b.from &&
    detailed(a) === detailed(b)
  );
}

/** Whether a turn was read with what its calls were given and answered. */
function detailed(turn: Turn): boolean {
  return (turn.steps ?? []).some(
    ({ input, output }) => input !== undefined || output !== undefined,
  );
}

/** Takes in the latest page. Turns that did not change stay the same objects, so only new ones are drawn. A page that joins nothing held begins again: too much happened since, or the agent started another conversation. */
export function withLatest(held: Conversation, page: History): Conversation {
  const first = page.turns[0];
  const at = held.turns.findIndex((turn) => turn.id === first?.id);

  if (at < 0) {
    return held.turns.length === 0 && page.turns.length === 0
      ? held
      : { turns: page.turns, older: page.older };
  }

  const known = new Map(held.turns.map((turn) => [turn.id, turn]));

  const latest = page.turns.map((turn) => {
    const before = known.get(turn.id);

    return before && same(before, turn) ? before : turn;
  });

  const unchanged =
    held.turns.length === at + latest.length &&
    latest.every((turn, index) => turn === held.turns[at + index]);

  return unchanged
    ? held
    : { turns: [...held.turns.slice(0, at), ...latest], older: held.older };
}

/** Puts the page read from before in front, unless the conversation has begun again since it was asked for. */
export function withOlder(
  held: Conversation,
  before: string,
  page: History,
): Conversation {
  return held.older === before
    ? { turns: [...page.turns, ...held.turns], older: page.older }
    : held;
}

/** How long a turn took, in its largest unit or two. */
export function took(began: string | undefined, ended: number): string {
  const seconds = Math.round((ended - Date.parse(began ?? "")) / 1000);

  if (Number.isNaN(seconds) || seconds < 1) {
    return "";
  }

  if (seconds < 60) {
    return `${seconds}s`;
  }

  const minutes = Math.floor(seconds / 60);

  return minutes < 60
    ? `${minutes}m`
    : `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
}

/** What the folded line says: how long the agent worked, and in how many steps. */
export function workDone(turn: Turn, now: number): string {
  const time = took(
    turn.began,
    turn.running ? now : Date.parse(turn.ended ?? ""),
  );

  const count = turn.step_count ?? 0;

  return [
    `${turn.running ? "Working" : "Worked"}${time ? ` ${time}` : ""}`,
    count > 0 ? `${count} ${count === 1 ? "step" : "steps"}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

/** A turn's clock time, with its day unless that is today. */
export function saidAt(moment: string | undefined, now: number): string {
  const at = new Date(moment ?? "");

  if (Number.isNaN(at.getTime())) {
    return "";
  }

  const time = at.toLocaleTimeString(undefined, {
    hour: "numeric",
    minute: "2-digit",
  });

  return at.toDateString() === new Date(now).toDateString()
    ? time
    : `${at.toLocaleDateString(undefined, { month: "short", day: "numeric" })}, ${time}`;
}
