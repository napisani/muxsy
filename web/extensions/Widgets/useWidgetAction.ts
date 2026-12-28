import { Effect } from "effect";
import { useState } from "react";
import type { CallProblem } from "../../api/rpc.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";

export function useWidgetAction(onFailure?: () => void) {
  const run = useRunEffect();
  const [busy, setBusy] = useState(false);
  const [problem, report] = useState("");

  function perform<A>(
    action: Effect.Effect<A, CallProblem>,
    done?: (result: A) => void,
  ) {
    setBusy(true);
    report("");
    run(
      action.pipe(
        Effect.match({
          onSuccess: (result) => {
            setBusy(false);
            done?.(result);
          },
          onFailure: ({ message }) => {
            setBusy(false);
            report(message);
            onFailure?.();
          },
        }),
      ),
    );
  }

  return { busy, problem, perform };
}
