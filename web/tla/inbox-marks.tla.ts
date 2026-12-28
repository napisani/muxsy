import { agent } from "../model/fixtures.ts";
import { marksFor, seenOnOpen } from "../model/marks.ts";

let later = false;
let pinned = false;
let snoozed = false;
let unread = false;

export function mark(
  settledAfterReturn: boolean,
  pin: boolean,
  snooze: boolean,
  newResult: boolean,
) {
  later = settledAfterReturn;
  pinned = pin;
  snoozed = snooze;
  unread = newResult;
}

export function MarksHonorSubmillisecondOrderingAndOnlyAcknowledgeTheShownResult(): boolean {
  const returned = "2026-12-02T11:00:00.123000002Z";

  const shown = agent("a1", {
    attention: {
      status: unread ? "unread" : "working",
      returned_at: returned,
      settled_at: later
        ? "2026-12-02T11:00:00.123000003Z"
        : "2026-12-02T11:00:00.123000001Z",
      pinned,
      snoozed_until: snoozed ? "2026-12-02T13:00:00Z" : "2026-12-02T12:00:00Z",
    },
  });

  const marks = marksFor(shown, "host/a1", Date.parse("2026-12-02T12:00:00Z"));
  const seen = seenOnOpen(shown, "host/a1");

  return (
    marks[0]?.params.action === (later ? "unsettle" : "settle") &&
    marks[1]?.params.action === (snoozed ? "unsnooze" : "snooze") &&
    marks[2]?.params.action === (pinned ? "unpin" : "pin") &&
    (unread
      ? seen?.through === returned && seen.agent === "host/a1"
      : seen === undefined)
  );
}
