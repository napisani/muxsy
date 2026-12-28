import type { Agent, Session, Window } from "../../../api/contracts.ts";
import { href } from "../../../app/route.ts";
import { paneProgram, sessionKey } from "../../../model/present.ts";
import styles from "./SessionPanel.module.css";

/** Links to each pane of a split window; choosing one leaves tmux's active pane alone. */
export function PaneSwitcher({
  session,
  window,
  current,
  agents,
}: {
  session: Session;
  window: Window;
  current?: string;
  agents: readonly Agent[];
}) {
  if (window.panes.length < 2) {
    return null;
  }

  const labels = window.panes.map(
    (pane) => paneProgram(session.host, pane, agents) ?? "pane",
  );

  return (
    <nav className={styles.panes} aria-label="Panes">
      <span aria-hidden="true">Panes</span>
      {window.panes.map((pane, index) => {
        const label = labels[index] ?? "pane";

        const named =
          labels.filter((other) => other === label).length > 1
            ? `${label} ${index + 1}`
            : label;

        return (
          <a
            key={pane.id}
            href={href("sessions", sessionKey(session), window.id, pane.id)}
            title={pane.dir}
            aria-current={pane.id === current ? "true" : undefined}
          >
            {pane.dead ? `${named} (exited)` : named}
          </a>
        );
      })}
    </nav>
  );
}
