import { Effect } from "effect";
import { useCallback } from "react";
import { useResizable } from "../ResizeHandle/useResizable.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

const SETTING_WIDTH = "chat_width";

/** The chat's width beside a widget or another view: one choice for every session. share is the part of the room it takes before one is made. */
export function useChatWidth(active: boolean, share: number) {
  const { settings } = useDaemon();
  const store = useDaemonStore();
  const run = useRunEffect();
  const saved = Number(settings[SETTING_WIDTH]);

  const limitsOf = useCallback(
    (container: number, rem: number) => {
      const min = Math.min(20 * rem, Math.floor(container / 2));

      return { min, max: container - min, initial: container * share };
    },
    [share],
  );

  return useResizable({
    active,
    limitsOf,
    saved: saved > 0 ? saved : undefined,
    onSettle: (width) =>
      run(
        store
          .setSetting(SETTING_WIDTH, width === undefined ? "" : String(width))
          .pipe(Effect.ignore),
      ),
  });
}
