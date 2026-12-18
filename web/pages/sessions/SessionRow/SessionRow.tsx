import { Freshness, LOCAL_HOST, type Agent, type Session } from "../../../api/contracts.ts";
import { Icon } from "../../../components/Icon/Icon.tsx";
import { StatusIcons } from "../../../components/StateIcon/StateIcon.tsx";
import { useNow } from "../../../hooks/useNow.ts";
import { ago, agentsIn, displayName, paneProgram, sessionKey, stateText, statusIcons, stateWord, windowName } from "../../../model/present.ts";
import { href } from "../../../app/route.ts";
import { PrMarks } from "../PrMarks/PrMarks.tsx";
import styles from "./SessionRow.module.css";

// detail is the row's second line: where the session is (another host, its
// project and branch), how many windows, and what its agents are doing. The
// name has the first line to itself, so it is cut off as late as it can be.
function detail(session: Session, agents: readonly Agent[], now: number): string {
  const parts: string[] = [];

  if (session.freshness !== Freshness.live) {
    const seen = ago(session.scanned_at, now);
    parts.push(seen ? `${session.host} offline · last seen ${seen} ago` : `${session.host} offline`);
  } else if (session.host !== LOCAL_HOST) {
    parts.push(session.host);
  }

  if (session.windows.some((window) => window.panes.some((pane) => pane.failure))) {
    parts.push("Agent exited · recover");
  }

  for (const known of [session.metadata.project, session.metadata.branch]) {
    if (known) {
      parts.push(known);
    }
  }

  if (session.windows.length > 1) {
    parts.push(`${session.windows.length} windows`);
  }

  for (const agent of agents) {
    parts.push(`${agent.kind} ${stateWord(agent)}`);
  }

  if (session.alert) {
    parts.push(session.alert);
  }

  if (parts.length === 0) {
    // A plain session says what runs in it and where.
    const shown = session.windows.find((window) => window.active) ?? session.windows[0];
    const pane = shown?.panes.find((candidate) => candidate.active) ?? shown?.panes[0];
    parts.push(...[pane ? paneProgram(session.host, pane, agents) : undefined, pane?.dir?.replace(/^\/(Users|home)\/[^/]+/, "~")].filter((part): part is string => Boolean(part)));
  }

  return parts.join(" · ");
}

export function SessionRow({ session, agents, unfolded, selected, window: openWindow, onToggleWindows }: {
  session: Session;
  agents: readonly Agent[];
  unfolded: boolean;
  // selected is whether the session is open; window, which of its windows.
  selected: boolean;
  window?: string;
  onToggleWindows: () => void;
}) {
  const own = agentsIn(session.host, session.windows, agents);
  const pr = session.metadata.pull_request;
  const now = useNow();
  const said = detail(session, own, now);
  const windows = `windows-${session.host}-${session.short_id ?? session.id}`;
  const key = sessionKey(session);
  const name = displayName(session.name);

  return (
    <li className={[styles.row, selected && !openWindow && styles.selected].filter(Boolean).join(" ")}>
      <div className={styles.head}>
        {session.windows.length > 1
          ? (
            <button type="button" className={styles.fold} aria-expanded={unfolded} aria-controls={windows} onClick={onToggleWindows}>
              <span className={unfolded ? styles.chevronOpen : styles.chevron}><Icon name="chevron" size="sm" /></span>
              <span className="visually-hidden">{unfolded ? "Hide" : "Show"} the {session.windows.length} windows of {name}</span>
            </button>
          )
          : null}
        <a className={styles.link} href={href("sessions", key)} aria-current={selected && !openWindow ? "true" : undefined}>
          <StatusIcons icons={statusIcons(session.host, session.windows, agents)} label={own.map((agent) => stateText(agent)).join(", ")} />
          <span className={styles.name} title={name}>{name}</span>
          <span className={styles.meta}>{pr.found && pr.number ? <PrMarks pr={pr} /> : null}</span>
          <span className={styles.detail} title={said}>{said}</span>
        </a>
      </div>
      {unfolded
        ? (
          <ul id={windows} className={styles.windows} aria-label={`Windows of ${name}`}>
            {session.windows.map((window) => {
              const active = window.panes.find((pane) => pane.active) ?? window.panes[0];
              const current = selected && openWindow === window.id;

              return (
                <li key={window.id} className={current ? `${styles.window} ${styles.selected}` : styles.window}>
                  <a className={styles.windowLink} href={href("sessions", key, window.id)} aria-current={current ? "true" : undefined}>
                    <StatusIcons icons={statusIcons(session.host, [window], agents)} label={agentsIn(session.host, [window], agents).map((agent) => stateText(agent)).join(", ")} />
                    <span className={styles.windowName}>
                      {windowName(session.host, window, agents)}
                      {active?.program ? <small>{paneProgram(session.host, active, agents)}</small> : null}
                    </span>
                    {window.active ? <span className={styles.shown} title="The window the session shows in its terminal">shown</span> : null}
                  </a>
                </li>
              );
            })}
          </ul>
        )
        : null}
    </li>
  );
}
