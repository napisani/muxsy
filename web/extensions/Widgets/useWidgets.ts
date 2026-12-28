import { Effect, Schedule } from "effect";
import { useEffect, useState } from "react";
import {
  Method,
  widgetListSchema,
  type Session,
  type Widget,
} from "../../api/contracts.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

/** Follows a Session's active widgets while mounted. `items` stays undefined until the first read. */
export function useWidgets(session: Session) {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const { host } = session;
  const key = session.short_id ?? session.id;
  const [items, setItems] = useState<readonly Widget[]>();
  const [failure, setFailure] = useState("");
  const [revision, reload] = useState(0);

  useEffect(() => {
    if (!online) {
      return;
    }

    let since: string | undefined;

    const read = Effect.suspend(() =>
      store.call(
        Method.widgetList,
        { host, session: key, since },
        widgetListSchema,
        10_000,
      ),
    ).pipe(
      Effect.match({
        onSuccess: ({ generation, widgets }) => {
          if (since !== generation) {
            setItems(widgets);
            since = generation;
          }

          setFailure("");
        },
        onFailure: ({ message }) => {
          setFailure(message);
          since = undefined;
        },
      }),
    );

    return mountEffect(
      read.pipe(Effect.repeat(Schedule.spaced(1200)), Effect.asVoid),
    );
  }, [store, online, host, key, revision]);

  return {
    items,
    problem: failure || (online ? "" : "Waiting for the daemon…"),
    refresh: () => reload((n) => n + 1),
  };
}
