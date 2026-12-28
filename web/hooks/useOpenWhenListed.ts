import { Effect } from "effect";
import { useEffect, useState } from "react";
import { href } from "../app/route.ts";
import { sessionKey } from "../model/present.ts";
import { mountEffect } from "./effectTasks.ts";
import { useDaemonStore } from "./useDaemon.ts";

const LISTED_WAIT_MS = 10_000;

export type Made = { host: string; id: string };

/** Waits for the mirror because creation can answer before its event arrives. */
export function useOpenWhenListed(): (made: Made) => void {
  const { snapshotRef } = useDaemonStore();
  const [wanted, setWanted] = useState<Made>();

  useEffect(() => {
    if (!wanted) {
      return;
    }

    const listed = Effect.callback<string>((resume) => {
      const check = () => {
        const found = snapshotRef.value.list?.all.find(
          (session) => session.host === wanted.host && session.id === wanted.id,
        );

        if (found) {
          unsubscribe();
          resume(Effect.succeed(href("sessions", sessionKey(found))));
        }
      };

      const unsubscribe = snapshotRef.subscribe(check);

      check();

      return Effect.sync(unsubscribe);
    });

    return mountEffect(
      listed.pipe(
        Effect.timeoutOrElse({
          duration: LISTED_WAIT_MS,
          orElse: () => Effect.succeed(href("sessions")),
        }),
        Effect.map((where) => location.replace(where)),
      ),
    );
  }, [snapshotRef, wanted]);

  return setWanted;
}
