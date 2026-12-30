import { Effect } from "effect";
import { useResizable } from "../../components/ResizeHandle/useResizable.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

const SETTING_WIDTH = "chat_width";

const limitsOf = (container: number, rem: number) => {
  const min = Math.min(20 * rem, Math.floor(container / 2));

  return { min, max: container - min, initial: container * 0.4 };
};

/** The chat's width beside a widget: one choice for every session. */
export function useChatWidth(active: boolean) {
  const { settings } = useDaemon();
  const store = useDaemonStore();
  const run = useRunEffect();
  const saved = Number(settings[SETTING_WIDTH]);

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
