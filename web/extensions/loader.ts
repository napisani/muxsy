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

const componentMap = Schema.Record(Schema.String, component);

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
  preview: Schema.optional(Schema.Record(Schema.String, Schema.Json)),
  parts: Schema.optional(componentMap),
  replace: Schema.optional(componentMap),
  answer: Schema.optional(component),
  cards: Schema.optional(componentMap),
  fences: Schema.optional(componentMap),
  page: Schema.optional(
    Schema.Struct({
      title: Schema.String,
      render: component,
      nav: Schema.optional(Schema.Boolean),
    }),
  ),
  tile: Schema.optional(component),
  row: Schema.optional(component),
  rowAction: Schema.optional(component),
  suggestions: Schema.optional(component),
  composerMenu: Schema.optional(component),
  composer: Schema.optional(component),
  complete: Schema.optional(Schema.instanceOf(Function)),
  commands: Schema.optional(
    Schema.Array(
      Schema.Struct({
        id: Schema.String,
        title: Schema.String,
        key: Schema.optional(Schema.String),
        run: Schema.instanceOf(Function),
      }),
    ),
  ),
} satisfies Record<keyof Plugin, Schema.Constraint>);

const check = Schema.decodeUnknownOption(definition, {
  onExcessProperty: "error",
});

export function isPlugin(value: unknown): value is Plugin {
  return Option.isSome(check(value));
}

const plugin = Schema.declare<Plugin>(isPlugin);

const decode = Schema.decodeUnknownOption(
  Schema.Struct({ default: plugin, css: Schema.String }),
);

type Loaded = { plugin: Plugin; css: string; active: string };

export type Report = PluginStatus["plugins"][number] & {
  loaded?: string;
  settings?: Schema.JsonObject;
  backend?: NonNullable<PluginStatus["backends"]>[string];
};

export const PluginReports = createContext<readonly Report[]>([]);

/**
 * Tells the daemon what a plugin hit in this browser, for the agent that
 * wrote it. Without a provider, as in a test, it tells nobody.
 */
export const PluginReporter = createContext<
  (id: string, error: string) => void
>(() => undefined);

/** The reporter for the builds `reports` says this browser loaded. */
export function usePluginReporter(reports: readonly Report[]) {
  const store = useDaemonStore();

  return (id: string, error: string) => {
    const active = reports.find((report) => report.id === id)?.loaded;

    if (active) {
      Effect.runFork(
        store
          .call(
            Method.pluginReport,
            { id, active, error: error.slice(0, 900) },
            Schema.Struct({}),
            10_000,
          )
          .pipe(Effect.ignore),
      );
    }
  };
}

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

    reports.push({
      ...entry,
      problem,
      loaded: current?.active,
      settings: status.settings?.[id],
      backend: status.backends?.[id],
    });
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

export function usePlugins(
  bundled: readonly Plugin[],
  online: boolean,
  preview?: string,
) {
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

    const reported = new Set<string>();
    let key = "";
    let current = loaded();
    let attempt = 0;
    let retryAt = Infinity;

    const poll = Effect.suspend(() =>
      store.call(Method.plugins, {}, pluginStatusSchema, 10_000),
    ).pipe(
      Effect.flatMap((all) => {
        const status = preview
          ? {
              ...all,
              plugins: all.plugins.filter((plugin) => plugin.id === preview),
            }
          : all;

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

            // Do not report the daemon's own build errors back to it.
            for (const report of result.reports) {
              const built = status.plugins.find(({ id }) => id === report.id);

              const error =
                report.problem !== built?.problem ? report.problem : "";

              const known = JSON.stringify([
                report.id,
                report.active,
                report.loaded,
                error,
              ]);

              if ((error || report.loaded) && !reported.has(known)) {
                reported.add(known);
                Effect.runFork(
                  store
                    .call(
                      Method.pluginReport,
                      {
                        id: report.id,
                        active: report.active,
                        error,
                        loaded: report.loaded,
                      },
                      Schema.Struct({}),
                      10_000,
                    )
                    .pipe(Effect.ignore),
                );
              }
            }
          }),
        );
      }),
      Effect.ignore,
    );

    return mountEffect(
      poll.pipe(Effect.repeat(Schedule.spaced(2000)), Effect.asVoid),
    );
  }, [bundled, online, store, preview]);

  return state;
}
