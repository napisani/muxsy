import { Effect, Option, Schedule, Schema } from "effect";
import {
  createContext,
  useEffect,
  useEffectEvent,
  useState,
  type ComponentType,
} from "react";
import {
  Method,
  pluginStatusSchema,
  type PluginStatus,
} from "../api/contracts.ts";
import { mountEffect } from "../hooks/effectTasks.ts";
import { useDaemonStore } from "../hooks/useDaemon.ts";
import type { Plugin } from "./contracts.ts";
import { collect } from "./registry.ts";

const component = Schema.declare<ComponentType<never>>(
  (value): value is ComponentType<never> =>
    value instanceof Function ||
    (Schema.is(Schema.Struct({ $$typeof: Schema.Symbol }))(value) &&
      [
        Symbol.for("react.lazy"),
        Symbol.for("react.memo"),
        Symbol.for("react.forward_ref"),
      ].includes(value.$$typeof)),
);

const partMap = Schema.Record(Schema.String, component);

const definition = Schema.Struct({
  sdk: Schema.Literal(1),
  id: Schema.String,
  view: Schema.optional(
    Schema.Struct({
      title: Schema.String,
      render: component,
      help: Schema.optional(Schema.String),
    }),
  ),
  replaceView: Schema.optional(
    Schema.Struct({ id: Schema.String, render: component }),
  ),
  action: Schema.optional(component),
  selection: Schema.optional(component),
  parts: Schema.optional(partMap),
  replace: Schema.optional(partMap),
});

const check = Schema.decodeUnknownOption(definition, {
  onExcessProperty: "error",
});

const plugin = Schema.declare<Plugin>((value): value is Plugin =>
  Option.isSome(check(value)),
);

const decode = Schema.decodeUnknownOption(
  Schema.Struct({ default: plugin, css: Schema.String }),
);

type Loaded = { plugin: Plugin; css: string; active: string };

type Report = PluginStatus["plugins"][number] & { loaded?: string };

export const PluginReports = createContext<readonly Report[]>([]);

const load = (active: string, attempt: number) =>
  Effect.tryPromise(async () => {
    await import("./runtime.ts");

    // A failed module fetch may be cached for the lifetime of the page.
    const url = "/_plugins/" + active + (attempt ? "?retry=" + attempt : "");

    return { module: decode(await import(url)), retry: false };
  }).pipe(
    Effect.catch((error) =>
      Effect.succeed({
        module: Option.none(),
        retry: error.cause instanceof TypeError,
      }),
    ),
  );

export const reconcile = Effect.fnUntraced(function* (
  bundled: readonly Plugin[],
  status: PluginStatus,
  previous: readonly Loaded[],
  attempt: number,
) {
  const loaded: Loaded[] = [];
  const reports: Report[] = [];
  let retry = false;

  for (const entry of status.plugins) {
    const { id, active } = entry;
    const before = previous.find((item) => item.plugin.id === id);
    let current = before;
    let problem = entry.problem;

    if (!active || entry.disabled) {
      reports.push(entry);
      continue;
    }

    if (before?.active !== active) {
      const { module: next, retry: transient } = yield* load(active, attempt);

      retry ||= transient;

      if (Option.isSome(next) && next.value.default.id === id) {
        current = { active, plugin: next.value.default, css: next.value.css };
      } else {
        problem = "Load failed. Check module exports and SDK.";
      }
    }

    if (current) {
      loaded.push(current);
    }

    reports.push({ ...entry, problem, loaded: current?.active });
  }

  const result = collect([...bundled, ...loaded.map((item) => item.plugin)]);

  if (!result.ok) {
    const kept = previous.filter((item) =>
      status.plugins.some(
        (entry) => !entry.disabled && entry.id === item.plugin.id,
      ),
    );

    return {
      retry,
      loaded: kept,
      registration: collect([...bundled, ...kept.map((item) => item.plugin)]),
      reports: reports.map((entry) => ({
        ...entry,
        problem: result.problem,
        loaded: kept.find((item) => item.plugin.id === entry.id)?.active,
      })),
    };
  }

  return { loaded, reports, retry, registration: result };
});

export function usePlugins(bundled: readonly Plugin[], online: boolean) {
  const store = useDaemonStore();

  const [state, update] = useState(() => ({
    registration: collect(bundled),
    loaded: Array<Loaded>(),
    reports: Array<Report>(),
  }));

  const loaded = useEffectEvent(() => state.loaded);

  useEffect(() => {
    if (!online || new URLSearchParams(location.search).has("safe")) {
      return;
    }

    let key = "";
    let current = loaded();
    let attempt = 0;
    let retryAt = Infinity;

    const poll = Effect.suspend(() =>
      store.call(Method.plugins, {}, pluginStatusSchema, 10_000),
    ).pipe(
      Effect.flatMap((status) => {
        const next = JSON.stringify(status);

        if (key === next && performance.now() < retryAt) {
          return Effect.void;
        }

        if (key !== next) {
          attempt = 0;
        }

        return reconcile(bundled, status, current, attempt).pipe(
          Effect.map((result) => {
            key = next;
            retryAt = result.retry
              ? performance.now() + Math.min(30_000, 2000 * 2 ** attempt)
              : Infinity;
            attempt++;
            current = result.loaded;
            update(result);
          }),
        );
      }),
      Effect.ignore,
    );

    return mountEffect(
      poll.pipe(Effect.repeat(Schedule.spaced(2000)), Effect.asVoid),
    );
  }, [bundled, online, store]);

  return state;
}
