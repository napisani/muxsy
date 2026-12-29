import { Effect, Schema } from "effect";
import { useState } from "react";
import { LIFECYCLE_TIMEOUT_MS, Method } from "../api/contracts.ts";
import { useRunEffect } from "./effectTasks.ts";
import { useDaemonStore } from "./useDaemon.ts";

const resultSchema = Schema.Struct({
  failed: Schema.Number,
  already_running: Schema.Boolean,
});

/** Looks up project and pull-request metadata again for every session, on every host. */
export function useMetadataRefresh() {
  const store = useDaemonStore();
  const run = useRunEffect();
  const [busy, setBusy] = useState(false);
  const [message, report] = useState("");

  function refresh() {
    setBusy(true);
    report("Refreshing metadata for all sessions…");
    run(
      store
        .call(Method.refreshMetadata, {}, resultSchema, LIFECYCLE_TIMEOUT_MS)
        .pipe(
          Effect.match({
            onSuccess: ({ already_running, failed }) => {
              setBusy(false);

              if (already_running) {
                report("A metadata refresh is already running.");
              } else {
                report(
                  failed
                    ? `Metadata refresh failed for ${failed} session${failed === 1 ? "" : "s"}.`
                    : "Refreshed metadata for all sessions.",
                );
              }
            },
            onFailure: ({ message }) => {
              setBusy(false);
              report(`Could not refresh session metadata: ${message}`);
            },
          }),
        ),
    );
  }

  return { busy, message, refresh };
}
