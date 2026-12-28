import { Effect } from "effect";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

const SETTING_HIDDEN = "list_hidden";
const SETTING_WIDTH = "list_width";

/** The list beside what is open: one choice for Inbox, Sessions and every view inside a session. */
export function useListPane() {
  const { settings } = useDaemon();
  const store = useDaemonStore();
  const run = useRunEffect();

  const save = (key: string, value: string) =>
    run(store.setSetting(key, value).pipe(Effect.ignore));

  const hidden = settings[SETTING_HIDDEN] === "on";
  const width = Number(settings[SETTING_WIDTH]);

  return {
    hidden,
    toggle: () => save(SETTING_HIDDEN, hidden ? "" : "on"),
    width: width > 0 ? width : undefined,
    resize: (next: number | undefined) =>
      save(SETTING_WIDTH, next === undefined ? "" : String(next)),
  };
}
