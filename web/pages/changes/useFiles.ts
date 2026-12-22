import { useEffect, useMemo, useState } from "react";
import { Effect, Schema } from "effect";
import { Method, sessionFilesSchema } from "../../api/contracts.ts";
import type { FileAnchor } from "../../components/Annotations/annotation.ts";
import type { JsonValue } from "../../api/rpc.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

export type Checkout = { host: string; session: string; pane: string; checkout: string; kinds?: readonly string[] };

type Read<T> = { data: T } | { problem: string };

export function useFindPaths(source: Checkout | undefined, find: string, enabled: boolean) {
  const params = useMemo(() => source && enabled ? { ...source, expected: source.checkout, find } : null, [source, find, enabled]);

  return useFiles(Method.files, params, sessionFilesSchema, 0, 100);
}

export function useFiles<T>(method: string, params: Record<string, JsonValue | undefined> | null, schema: Schema.ConstraintDecoder<T>, revision: number | FileAnchor, delay = 0) {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const [read, setRead] = useState<{ params: JsonValue; revision: number | FileAnchor; value: Read<T> }>();

  useEffect(() => {
    if (!online || params === null) {
      return;
    }

    return mountEffect(Effect.sleep(delay).pipe(
      Effect.andThen(() => {
        if (method !== Method.search) {
          return store.call(method, params, schema, 20_000);
        }

        const search_id = crypto.getRandomValues(new Uint32Array(4)).join("-");
        const cancel = { host: params.host, search_id };

        return store.call(method, { ...params, search_id }, schema, 20_000).pipe(
          Effect.onInterrupt(() => store.call(Method.cancelSearch, cancel, Schema.Struct({}), 20_000).pipe(Effect.ignore)),
        );
      }),
      Effect.match({
        onSuccess: (data) => setRead({ params, revision, value: { data } }),
        onFailure: ({ message }) => setRead({ params, revision, value: { problem: message } }),
      }),
    ));
  }, [store, online, method, params, schema, revision, delay]);

  return read?.params === params && read.revision === revision ? read.value : undefined;
}
