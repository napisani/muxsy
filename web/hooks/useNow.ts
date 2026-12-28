import { useAtomValue } from "@effect/atom-react";
import { Clock, Schedule, Stream } from "effect";
import { AsyncResult, Atom } from "effect/reactivity";

const clock = (ms: number) =>
  Atom.make(
    Stream.fromEffectSchedule(Clock.currentTimeMillis, Schedule.spaced(ms)),
  );

const time = clock(30_000);
const seconds = clock(1_000);

/** All rows share one clock while mounted. */
export function useNow(precision: "seconds" | "minutes" = "minutes"): number {
  return AsyncResult.getOrElse(
    useAtomValue(precision === "seconds" ? seconds : time),
    () => 0,
  );
}
