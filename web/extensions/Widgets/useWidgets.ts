import { Effect, Schedule } from "effect";
import { useEffect, useState, useRef } from "react";
import {
  Method,
  widgetListSchema,
  type Session,
  type Widget,
} from "../../api/contracts.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import {
  useDaemon,
  useDaemonStore,
  type WebDaemon,
} from "../../hooks/useDaemon.ts";
import { MalformedReply } from "../../api/rpc.ts";

export function useWidgets(session: Session) {
  return useWidgetList(session.host, session.short_id ?? session.id);
}

const page = Effect.fnUntraced(function* (
  store: WebDaemon,
  host: string,
  session: string | undefined,
  since: string | undefined,
  previous: readonly Widget[],
) {
  const method = session ? Method.widgetList : Method.widgetPinned;
  const target = session ? { host, session } : { host };

  const result = yield* store.call(
    method,
    { ...target, index: true, since },
    widgetListSchema,
    10000,
  );

  if (result.generation === since || result.widgets.length > 0) {
    return result;
  }

  const widgets = yield* Effect.forEach(
    result.index,
    (item) => {
      const cached = previous.find(
        (w) => w.id === item.id && w.revision === item.revision,
      );

      if (cached && cached.version === item.version) {
        return Effect.succeed({ ...cached, template: item.template });
      }

      return store
        .call(
          method,
          { ...target, id: item.id, known_revision: cached?.revision },
          widgetListSchema,
          10000,
        )
        .pipe(
          Effect.flatMap((reply) => {
            const widget = reply.widgets.find((w) => w.id === item.id);

            if (!widget) {
              return Effect.fail(
                new MalformedReply({
                  message: "The widget changed. Refreshing…",
                }),
              );
            }

            return Effect.succeed(
              cached && cached.revision === widget.revision
                ? { ...widget, html: cached.html, data: cached.data }
                : widget,
            );
          }),
        );
    },
    { concurrency: 3 },
  );

  return { generation: result.generation, widgets };
});

export function useWidgetList(host: string, session?: string) {
  const store = useDaemonStore();
  const online = useDaemon().connection.state === "live";
  const [items, setItems] = useState<readonly Widget[]>();
  const cache = useRef<readonly Widget[]>([]);
  const [failure, setFailure] = useState("");
  const [revision, reload] = useState(0);
  useEffect(() => {
    if (!online) {
      return;
    }

    let since: string | undefined;

    const read = Effect.suspend(() =>
      page(store, host, session, since, cache.current),
    ).pipe(
      Effect.match({
        onSuccess: ({ generation, widgets }) => {
          if (since !== generation) {
            cache.current = widgets;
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
  }, [store, online, host, session, revision]);

  return {
    items,
    problem: failure || (online ? "" : "Waiting for the daemon…"),
    refresh: () => reload((n) => n + 1),
  };
}
