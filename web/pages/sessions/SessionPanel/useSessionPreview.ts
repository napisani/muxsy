import { Effect } from "effect";
import {
  LOCAL_HOST,
  Method,
  sessionPreviewSchema,
  type Session,
} from "../../../api/contracts.ts";
import { useDaemonStore } from "../../../hooks/useDaemon.ts";
import { usePoll, type Polled } from "../../../hooks/usePoll.ts";
import { parseScreen, tidy, type Line } from "../../../model/screen.ts";

const REFRESH_MS = 1500;

// useSessionPreview reads pane, else the active pane of window, or of the
// window session shows, where no agent runs.
export function useSessionPreview(
  session: Session,
  window: string | undefined,
  pane: string | undefined,
  active: boolean,
): Polled<Line[]> {
  const store = useDaemonStore();
  const host = session.host === LOCAL_HOST ? undefined : session.host;

  return usePoll(
    `preview ${session.host}/${session.id}/${window ?? ""}/${pane ?? ""}`,
    () =>
      store
        .call(
          Method.preview,
          { host, session: session.id, window, pane },
          sessionPreviewSchema,
        )
        .pipe(Effect.map((preview) => tidy(parseScreen(preview.screen)))),
    REFRESH_MS,
    active,
  );
}
