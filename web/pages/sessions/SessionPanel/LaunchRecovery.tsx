import { Effect } from "effect";
import { useState } from "react";
import {
  LIFECYCLE_TIMEOUT_MS,
  Method,
  recoveredSchema,
  type Session,
  type Window,
} from "../../../api/contracts.ts";
import { close } from "../../../app/route.ts";
import { useDaemonStore } from "../../../hooks/useDaemon.ts";
import { useRunEffect } from "../../../hooks/effectTasks.ts";
import styles from "./SessionPanel.module.css";

export function LaunchRecovery({
  session,
  window,
}: {
  session: Session;
  window?: Window;
}) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [confirm, setConfirm] = useState("");

  const panes = (window ? [window] : session.windows)
    .flatMap((tab) => tab.panes)
    .filter((pane) => pane.dead && pane.failure);

  const last =
    session.windows.length === 1 && session.windows[0]?.panes.length === 1;

  function act(
    pane: string,
    launch: string,
    action: "retry" | "shell" | "dismiss",
    resend = false,
  ) {
    setBusy(true);
    setConfirm("");
    setNotice("Recovering pane…");

    const params = {
      host: session.host,
      session: session.short_id,
      pane,
      run: launch,
      action,
      resend,
      last: action === "dismiss" && last,
    };

    run(
      store
        .call(Method.recover, params, recoveredSchema, LIFECYCLE_TIMEOUT_MS)
        .pipe(
          Effect.match({
            onFailure: ({ message }) => {
              setBusy(false);
              setNotice(`Could not recover the pane: ${message}`);
            },
            onSuccess: (result) => {
              setBusy(false);
              setNotice(result.warnings.join(" "));

              if (action === "dismiss" && last) {
                close("sessions");
              }
            },
          }),
        ),
    );
  }

  if (!panes.length && !notice) {
    return null;
  }

  return (
    <div className={styles.recovery}>
      {panes.map(
        ({ id, failure }) =>
          failure && (
            <div
              className={styles.recoverRow}
              key={failure.run}
              role="group"
              aria-label={`Recover ${failure.kind} in ${id}`}
            >
              <strong>
                {failure.kind}{" "}
                {failure.startup ? "exited before reporting ready" : "exited"} ·{" "}
                {id}
              </strong>
              {confirm === failure.run ? (
                <>
                  <span>
                    {last ? "Remove this session?" : "Close this pane?"}
                  </span>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => act(id, failure.run, "dismiss")}
                  >
                    Confirm dismissal
                  </button>
                  <button type="button" onClick={() => setConfirm("")}>
                    Keep
                  </button>
                </>
              ) : (
                <>
                  {failure.retry && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => act(id, failure.run, "retry")}
                    >
                      Retry without sending
                    </button>
                  )}
                  {failure.retry && failure.resend && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => act(id, failure.run, "retry", true)}
                    >
                      Retry and send unsent prompt
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => act(id, failure.run, "shell")}
                  >
                    Open shell
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setConfirm(failure.run)}
                  >
                    Dismiss…
                  </button>
                </>
              )}
            </div>
          ),
      )}
      {notice && <p role="status">{notice}</p>}
    </div>
  );
}
