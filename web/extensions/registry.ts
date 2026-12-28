import { createContext, use } from "react";
import type { Parts, Plugin } from "./contracts.ts";

const partNames = {
  "muxsy.changes/tree": true,
  "muxsy.changes/reader": true,
  "muxsy.files/explorer": true,
  "muxsy.files/reader": true,
} satisfies Record<keyof Parts, true>;

type Registry = {
  plugins: readonly Plugin[];
  views: ReadonlyMap<string, NonNullable<Plugin["view"]>>;
  replacements: ReadonlyMap<
    string,
    NonNullable<Plugin["replaceView"]>["render"]
  >;
  parts: NonNullable<Plugin["parts"]>;
  replace: NonNullable<Plugin["replace"]>;
};

export type Registration =
  { ok: true; registry: Registry } | { ok: false; problem: string };

function invalidPart(plugin: Plugin, replace: Registry["replace"]) {
  return (
    Object.keys(plugin.parts ?? {}).some(
      (name) =>
        !Object.hasOwn(partNames, name) || !name.startsWith(plugin.id + "/"),
    ) ||
    Object.keys(plugin.replace ?? {}).some(
      (name) => !Object.hasOwn(partNames, name) || Object.hasOwn(replace, name),
    )
  );
}

/** Collect a whole generation before making any of its components visible. */
export function collect(plugins: readonly Plugin[]): Registration {
  const ids = new Set<string>();
  const views = new Map<string, NonNullable<Plugin["view"]>>();

  const replacements = new Map<
    string,
    NonNullable<Plugin["replaceView"]>["render"]
  >();

  const parts: Registry["parts"] = {};
  const replace: Registry["replace"] = {};

  for (const plugin of plugins) {
    if (
      plugin.sdk !== 1 ||
      !/^[a-z][a-z0-9-]*(?:\.[a-z][a-z0-9-]*)+$/.test(plugin.id) ||
      ids.has(plugin.id)
    ) {
      return {
        ok: false,
        problem: "Invalid or duplicate plugin ID or incompatible SDK.",
      };
    }

    if (
      invalidPart(plugin, replace) ||
      (plugin.replaceView && replacements.has(plugin.replaceView.id))
    ) {
      return {
        ok: false,
        problem: "Unknown part, invalid owner or conflicting replacement.",
      };
    }

    ids.add(plugin.id);
    Object.assign(parts, plugin.parts);
    Object.assign(replace, plugin.replace);

    if (plugin.view) {
      views.set(plugin.id, plugin.view);
    }

    if (plugin.replaceView) {
      replacements.set(plugin.replaceView.id, plugin.replaceView.render);
    }
  }

  return {
    ok: true,
    registry: { plugins, views, replacements, parts, replace },
  };
}

export const RegistryContext = createContext<Registry>({
  plugins: [],
  views: new Map(),
  replacements: new Map(),
  parts: {},
  replace: {},
});

export function useRegistry() {
  return use(RegistryContext);
}

export function useViewAvailable(id: string) {
  return useRegistry().views.has(id);
}
