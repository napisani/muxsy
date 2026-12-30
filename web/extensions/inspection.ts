import { Effect, Schedule, Schema } from "effect";
import { useEffect, useState } from "react";
import { Method } from "../api/contracts.ts";
import { mountEffect } from "../hooks/effectTasks.ts";
import { useDaemonStore } from "../hooks/useDaemon.ts";
import type { Report } from "./loader.ts";

function measure(root: HTMLElement) {
  const range = document.createRange();
  range.selectNodeContents(root);
  const box = range.getBoundingClientRect();
  const parent = root.parentElement?.getBoundingClientRect();

  const overflow = Array.from(root.children).some(
    (child) =>
      child.clientWidth > 0 && child.scrollWidth > child.clientWidth + 1,
  );

  const visible =
    !document.hidden &&
    box.width > 0 &&
    box.height > 0 &&
    box.right > 0 &&
    box.bottom > 0 &&
    box.left < innerWidth &&
    box.top < innerHeight;

  return {
    surface: root.dataset.surface,
    width: Math.round(box.width),
    height: Math.round(box.height),
    visible,
    overflow:
      overflow || (parent !== undefined && box.width > parent.width + 1),
    buttons: root.querySelectorAll("button,[role=button]").length,
    links: root.querySelectorAll("a[href]").length,
    inputs: root.querySelectorAll("input:not([type=hidden]),select,textarea")
      .length,
  };
}

function tabID() {
  return Array.from(crypto.getRandomValues(new Uint8Array(12)), (n) =>
    n.toString(16).padStart(2, "0"),
  ).join("");
}

/** Sample mounted contributions, not arbitrary selectors supplied by an agent. */
export function usePluginInspection(
  reports: readonly Report[],
  preview: boolean,
) {
  const store = useDaemonStore();
  const [tab] = useState(tabID);
  useEffect(() => {
    if (!reports.length) {
      return;
    }

    const reported = new Set<string>();

    const sample = Effect.suspend(() => {
      const roots = Array.from(
        document.querySelectorAll<HTMLElement>(
          "[data-muxsy-plugin][data-surface]",
        ),
      );

      return Effect.forEach(
        reports,
        ({ id, loaded, active }) => {
          if (!loaded || loaded !== active) {
            return Effect.void;
          }

          const mounts = roots
            .filter((root) => root.dataset.muxsyPlugin === id)
            .slice(0, 32)
            .map(measure);

          if (mounts.length) {
            reported.add(id);
          } else if (!reported.delete(id)) {
            return Effect.void;
          }

          return store
            .call(
              Method.pluginReport,
              {
                id,
                active,
                loaded,
                layout: {
                  tab,
                  preview,
                  width: innerWidth,
                  height: innerHeight,
                  mounts,
                },
              },
              Schema.Struct({}),
              5000,
            )
            .pipe(Effect.ignore);
        },
        { discard: true, concurrency: 4 },
      );
    });

    return mountEffect(
      sample.pipe(Effect.repeat(Schedule.spaced(3000)), Effect.asVoid),
    );
  }, [store, tab, reports, preview]);
}
