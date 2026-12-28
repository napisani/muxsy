import { useRunEffect } from "@muxsy/sdk";
import { Effect, Schema } from "effect";
import { useState } from "react";

const saved = Schema.fromJsonString(
  Schema.Struct({
    step: Schema.Int,
    note: Schema.Int,
    done: Schema.Array(Schema.Int),
  }),
);

export type Progress = typeof saved.Type;

const start: Progress = { step: 0, note: 0, done: [] };

/** The step being read and the steps reviewed, kept in this browser and shared by both walkthrough views. */
export function useProgress(id: string) {
  const key = `muxsy:walkthrough:${id}`;
  const run = useRunEffect();

  const [progress, setProgress] = useState(() =>
    Effect.runSync(
      Effect.try(() => localStorage.getItem(key)).pipe(
        Effect.flatMap(Schema.decodeUnknownEffect(saved)),
        Effect.orElseSucceed(() => start),
      ),
    ),
  );

  function update(change: Partial<Progress>) {
    const next = { ...progress, ...change };

    setProgress(next);
    // The walkthrough still works when browser storage is unavailable.
    run(
      Schema.encodeEffect(saved)(next).pipe(
        Effect.flatMap((text) =>
          Effect.try(() => localStorage.setItem(key, text)),
        ),
        Effect.ignore,
      ),
    );
  }

  return [progress, update] as const;
}
