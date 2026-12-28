import { Effect } from "effect";
import { useEffect, useState } from "react";
import {
  Method,
  sessionChangesSchema,
  type Comparison,
  type Session,
  type SessionChanges,
} from "../../api/contracts.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

export type Load =
  | { kind: "pending" }
  | { kind: "ready"; data: SessionChanges; refreshing?: boolean }
  | { kind: "failed"; problem: string };

export type ChangesSource = { session: Session; pane: string };

type ChangesQuery = ChangesSource &
  (
    | { revision: number; comparison: Comparison; handle?: never }
    | { handle: string; revision?: number; comparison?: never }
  ) & {
    contains?: string;
    enabled?: boolean;
    path?: string;
    fullContext?: boolean;
  };

export function useChanges({
  session,
  pane,
  contains = "",
  handle,
  comparison,
  revision = 0,
  enabled = true,
  path,
  fullContext = false,
}: ChangesQuery): Load {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const host = session.host;
  const id = session.short_id ?? session.id;

  const key = JSON.stringify([
    host,
    id,
    pane,
    handle,
    comparison,
    contains,
    path,
    fullContext,
  ]);

  const [read, setRead] = useState<{
    key: string;
    revision: number;
    load: Load;
  }>();

  // A reconnect must not silently replace an open review after a daemon restart.
  const opened =
    !handle &&
    read?.key === key &&
    read.revision === revision &&
    read.load.kind === "ready";

  useEffect(() => {
    if (!online || !enabled || opened) {
      return;
    }

    const selection = handle ? { handle } : { comparison };

    const read = store.call(
      Method.changes,
      {
        host,
        session: id,
        pane,
        ...selection,
        contains: contains || undefined,
        path,
        full_context: fullContext || undefined,
      },
      sessionChangesSchema,
      20_000,
    );

    return mountEffect(
      Effect.sleep(contains ? 250 : 0).pipe(
        Effect.andThen(read),
        Effect.match({
          onSuccess: (data) => {
            const matches = handle
              ? data.review.handle === handle
              : data.review.comparison === comparison;

            const load: Load = matches
              ? { kind: "ready", data }
              : {
                  kind: "failed",
                  problem:
                    "The comparison changed. Refresh to open a new review.",
                };

            setRead({ key, revision, load });
          },
          onFailure: ({ message }) =>
            setRead({
              key,
              revision,
              load: { kind: "failed", problem: message },
            }),
        }),
      ),
    );
  }, [
    online,
    enabled,
    opened,
    host,
    id,
    pane,
    handle,
    comparison,
    contains,
    path,
    fullContext,
    key,
    revision,
    store,
  ]);

  if (read?.key !== key) {
    return { kind: "pending" };
  }

  if (read.revision === revision) {
    return read.load;
  }

  return read.load.kind === "ready"
    ? { ...read.load, refreshing: true }
    : { kind: "pending" };
}
