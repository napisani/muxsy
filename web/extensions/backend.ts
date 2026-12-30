import { Effect, Schema } from "effect";
import { use, useCallback } from "react";
import { Method } from "../api/contracts.ts";
import { useDaemon, useDaemonStore } from "../hooks/useDaemon.ts";
import { PluginReports } from "./loader.ts";

/** Calls stay on the serving host and must match the build this page loaded. */
export function usePluginBackend(id: string) {
  const store = useDaemonStore();
  const signal = useDaemon().pluginSignals?.[id];
  const report = use(PluginReports).find((entry) => entry.id === id);
  const generation = report?.loaded;

  const call = useCallback(
    <T>(operation: string, params: Schema.Json, result: Schema.Decoder<T>) =>
      store
        .call(
          Method.pluginCall,
          { plugin: id, generation, operation, params },
          Schema.Struct({ result }),
          70000,
        )
        .pipe(Effect.map((answer) => answer.result)),
    [generation, id, store],
  );

  return { call, signal, settings: report?.settings };
}
