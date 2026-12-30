import { createContext, use } from "react";
import type { HostParts, Parts, Plugin } from "./contracts.ts";

const hostParts = {
  "muxsy.sessions/row": true,
  "muxsy.inbox/row": true,
  "muxsy.session/header": true,
  "muxsy.conversation/header": true,
  "muxsy.home/header": true,
} satisfies Record<keyof HostParts, true>;

const partNames = {
  ...hostParts,
  "muxsy.changes/review": true,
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
  /** The component that draws each fenced language, by the one plugin that claimed it. */
  fences: ReadonlyMap<string, { plugin: string; render: Fence }>;
  /** The component that draws each tool's calls, by the one plugin that claimed it. */
  cards: ReadonlyMap<string, { plugin: string; render: Card }>;
};

type Fence = NonNullable<Plugin["fences"]>[string];

type Card = NonNullable<Plugin["cards"]>[string];

export type Registration =
  { ok: true; registry: Registry } | { ok: false; problem: string };

function invalidPart(plugin: Plugin, replace: Registry["replace"]) {
  return (
    Object.keys(plugin.parts ?? {}).some(
      (name) =>
        Object.hasOwn(hostParts, name) ||
        !Object.hasOwn(partNames, name) ||
        !name.startsWith(plugin.id + "/"),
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
  const fences = new Map<string, { plugin: string; render: Fence }>();
  const cards = new Map<string, { plugin: string; render: Card }>();
  const commands = new Set<string>();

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

    for (const [language, render] of Object.entries(plugin.fences ?? {})) {
      if (fences.has(language)) {
        return {
          ok: false,
          problem: `Two plugins draw ${language} code blocks.`,
        };
      }

      fences.set(language, { plugin: plugin.id, render });
    }

    for (const [tool, render] of Object.entries(plugin.cards ?? {})) {
      if (cards.has(tool)) {
        return { ok: false, problem: `Two plugins draw calls of ${tool}.` };
      }

      cards.set(tool, { plugin: plugin.id, render });
    }

    for (const { id } of plugin.commands ?? []) {
      if (!id.startsWith(plugin.id + ".") || commands.has(id)) {
        return {
          ok: false,
          problem: `Command ${id} must be unique and start with ${plugin.id}.`,
        };
      }

      commands.add(id);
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
    registry: { plugins, views, replacements, parts, replace, fences, cards },
  };
}

export const RegistryContext = createContext<Registry>({
  plugins: [],
  views: new Map(),
  replacements: new Map(),
  parts: {},
  replace: {},
  fences: new Map(),
  cards: new Map(),
});

export function useRegistry() {
  return use(RegistryContext);
}

export function useViewAvailable(id: string) {
  return useRegistry().views.has(id);
}
