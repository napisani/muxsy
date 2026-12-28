import { Effect } from "effect";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useSessionSwitch } from "../../hooks/useSessionLayout.ts";

const SETTING = "session_alongside";

/** Whether the agent's reply shows beside a session's other views. A session not opened before starts with the last choice made in any. */
export function useAlongside(session: string) {
  const { settings } = useDaemon();
  const store = useDaemonStore();
  const run = useRunEffect();

  const [on, set] = useSessionSwitch(
    session,
    SETTING,
    settings[SETTING] === "on",
  );

  return {
    on,
    toggle: () => {
      set(!on);
      run(store.setSetting(SETTING, on ? "" : "on").pipe(Effect.ignore));
    },
  };
}
