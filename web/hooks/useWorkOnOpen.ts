import { Effect, Schema } from "effect";
import { useEffect, useEffectEvent } from "react";
import { Method, type Session } from "../api/contracts.ts";
import { sessionKey } from "../model/present.ts";
import { mountEffect } from "./effectTasks.ts";
import { useDaemonStore } from "./useDaemon.ts";

/** Asks the daemon to look at the checkout and review of a session a person opens. The answers arrive with the list. */
export function useWorkOnOpen(session: Session) {
  const store = useDaemonStore();

  const look = useEffectEvent(() =>
    mountEffect(
      store
        .call(
          Method.enrichSession,
          {
            host: session.host,
            short_id: session.short_id ?? session.id,
            name: session.name,
          },
          Schema.Unknown,
          60_000,
        )
        .pipe(
          Effect.tapError(({ message }) =>
            Effect.logDebug("Could not look the session up", message),
          ),
          Effect.ignore,
          Effect.asVoid,
        ),
    ),
  );

  const key = sessionKey(session);

  useEffect(() => look(), [key]);
}
