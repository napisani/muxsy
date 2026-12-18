import { useAtomValue } from "@effect/atom-react";
import { Clock, Schedule, Stream } from "effect";
import { AsyncResult, Atom } from "effect/reactivity";

const time = Atom.make(Stream.fromEffectSchedule(Clock.currentTimeMillis, Schedule.spaced(30_000)));

/** All rows share one clock while mounted. */
export function useNow(): number {
  return AsyncResult.getOrElse(useAtomValue(time), () => 0);
}
