import { Effect } from "effect";
import { useEffect, useEffectEvent } from "react";
import { Method, markResultSchema, type Agent } from "../api/contracts.ts";
import { seenOnOpen } from "../model/marks.ts";
import { qualified } from "../model/present.ts";
import { mountEffect } from "./effectTasks.ts";
import { useDaemonStore } from "./useDaemon.ts";

export function useSeenOnOpen(
  opening: string | undefined,
  agent: Agent | undefined,
) {
  const store = useDaemonStore();

  // Only navigation acknowledges a result, never a live update to the open panel.
  const acknowledge = useEffectEvent(() => {
    const mark = agent && seenOnOpen(agent, qualified(agent.host, agent.id));

    if (mark) {
      return mountEffect(
        store.call(Method.mark, mark, markResultSchema).pipe(
          Effect.tapError(({ message }) =>
            Effect.logWarning("Could not mark the opened result seen", message),
          ),
          Effect.ignore,
          Effect.asVoid,
        ),
      );
    }

    return undefined;
  });

  useEffect(() => (opening ? acknowledge() : undefined), [opening]);
}
