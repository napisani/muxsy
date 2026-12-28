import { useEffect, useEffectEvent, useState } from "react";
import { Effect, Schema } from "effect";
import {
  Method,
  sessionFileSchema,
  sessionFilesSchema,
  sessionSearchSchema,
} from "../../api/contracts.ts";
import type { FileAnchor } from "../../components/Annotations/annotation.ts";
import type { JsonValue } from "../../api/rpc.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import type { FileKind } from "../../model/source/changeModel.ts";

type Pane = { host: string; session: string; pane: string };

export type Checkout = Pane & { checkout: string; kinds?: readonly FileKind[] };

type Search = {
  query: string;
  regex?: boolean;
  sensitive?: boolean;
  include?: string;
  exclude?: string;
};

type Read<T> = { data: T } | { problem: string };

export function useRoot(pane: Pane, revision: number) {
  return useRead(
    Method.files,
    { ...pane, directory: "" },
    sessionFilesSchema,
    revision,
  );
}

export function useDirectory(
  source: Checkout,
  directory: string,
  offset: number,
) {
  return useRead(
    Method.files,
    { ...source, directory, expected: source.checkout, offset },
    sessionFilesSchema,
  );
}

export function useKindCounts(source: Checkout, enabled: boolean) {
  return useRead(
    Method.files,
    enabled
      ? { ...source, expected: source.checkout, count_kinds: true }
      : null,
    sessionFilesSchema,
  );
}

export function useFindPaths(source: Checkout, find: string | null) {
  return useRead(
    Method.files,
    find === null ? null : { ...source, expected: source.checkout, find },
    sessionFilesSchema,
    0,
    100,
  );
}

export function useFile(
  source: Checkout,
  path: string,
  revision: number,
  jump?: FileAnchor,
) {
  return useRead(
    Method.file,
    { ...source, path },
    sessionFileSchema,
    revision,
    0,
    jump,
  );
}

export function useSearch(
  source: Checkout,
  search: Search | null,
  revision: number,
) {
  const params = search && {
    ...source,
    query: search.query,
    regex: search.regex,
    case_sensitive: search.sensitive,
    include: search.include,
    exclude: search.exclude,
  };

  return useRead(Method.search, params, sessionSearchSchema, revision, 300);
}

function useRead<T>(
  method: string,
  params: Record<string, JsonValue | undefined> | null,
  schema: Schema.ConstraintDecoder<T>,
  revision = 0,
  delay = 0,
  jump?: FileAnchor,
) {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const key = params && JSON.stringify([method, params, revision]);

  const [read, setRead] = useState<{
    key: string;
    jump?: FileAnchor;
    value: Read<T>;
  }>();

  // Recreating a query object during render must not restart a scan. A repeated
  // annotation jump, even to the same lines, must recheck the file on disk.
  const start = useEffectEvent(() => {
    if (!key || !params) {
      return;
    }

    return mountEffect(
      Effect.sleep(delay).pipe(
        Effect.andThen(() => {
          if (method !== Method.search) {
            return store.call(method, params, schema, 20_000);
          }

          // A new scan needs its own Stop control, even if the last query was identical.
          setRead(undefined);

          const search_id = crypto
            .getRandomValues(new Uint32Array(4))
            .join("-");

          const cancel = { host: params.host, search_id };

          return store
            .call(method, { ...params, search_id }, schema, 20_000)
            .pipe(
              Effect.onInterrupt(() =>
                store
                  .call(Method.cancelSearch, cancel, Schema.Struct({}), 20_000)
                  .pipe(Effect.ignore),
              ),
            );
        }),
        Effect.match({
          onSuccess: (data) => setRead({ key, jump, value: { data } }),
          onFailure: ({ message }) =>
            setRead({ key, jump, value: { problem: message } }),
        }),
      ),
    );
  });

  useEffect(() => {
    if (online && key) {
      return start();
    }
  }, [store, online, key, jump]);

  if (read && (read.key !== key || read.jump !== jump)) {
    setRead(undefined);

    return undefined;
  }

  return read?.value;
}
