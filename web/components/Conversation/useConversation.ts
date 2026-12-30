import { Effect, Schedule } from "effect";
import { useEffect, useEffectEvent, useState } from "react";
import { historySchema, Method, type Agent } from "../../api/contracts.ts";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useRegistry } from "../../extensions/registry.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import {
  nothingSaid,
  withLatest,
  withOlder,
  type Conversation,
} from "../../model/conversation.ts";
import { AgentState } from "../../model/present.ts";

// A turn under way is worth looking at often. At rest, only a record written
// after its report, or a turn typed elsewhere, is still to come.
const WORKING_MS = 2000;
const RESTING_MS = 10_000;

type Read = {
  state: "loading" | "ready" | "unavailable";
  /** Why there is no conversation to show, or why the one shown is behind. */
  problem?: string;
  /** How many reads in a row failed. */
  failures: number;
  conversation: Conversation;
};

/** What was read stays shown through a read that fails, as one of a record being written can. */
function failed(held: Read, problem: string): Read {
  return {
    ...held,
    state: held.state === "ready" ? "ready" : "unavailable",
    problem,
    failures: held.failures + 1,
  };
}

/** Reads an agent's conversation and follows it. Mount it anew for another agent. */
export function useConversation(address: string, agent: Agent) {
  const store = useDaemonStore();
  const run = useRunEffect();
  // What a call was given and answered is only for a plugin's card.
  const detail = useRegistry().cards.size > 0;
  const [asking, setAsking] = useState(false);

  const [read, setRead] = useState<Read>({
    state: "loading",
    failures: 0,
    conversation: nothingSaid,
  });

  const latest = useEffectEvent(() =>
    store.call(Method.history, { agent: address, detail }, historySchema).pipe(
      Effect.match({
        onSuccess: (page) =>
          setRead((held) =>
            page.problem
              ? failed(held, page.problem)
              : {
                  state: "ready",
                  failures: 0,
                  conversation: withLatest(held.conversation, page),
                },
          ),
        onFailure: ({ message }) => setRead((held) => failed(held, message)),
      }),
    ),
  );

  const pause = agent.state === AgentState.working ? WORKING_MS : RESTING_MS;

  useEffect(
    () =>
      mountEffect(
        Effect.suspend(latest).pipe(
          Effect.repeat(Schedule.spaced(pause)),
          Effect.asVoid,
        ),
      ),
    [agent.since, pause, detail],
  );

  const { older } = read.conversation;

  function readOlder() {
    if (!older || asking) {
      return;
    }

    setAsking(true);
    run(
      store
        .call(
          Method.history,
          { agent: address, before: older, detail },
          historySchema,
        )
        .pipe(
          Effect.match({
            onSuccess: (page) => {
              setAsking(false);
              setRead((held) => ({
                ...held,
                conversation: withOlder(held.conversation, older, page),
              }));
            },
            onFailure: () => setAsking(false),
          }),
        ),
    );
  }

  return { ...read, asking, readOlder };
}
