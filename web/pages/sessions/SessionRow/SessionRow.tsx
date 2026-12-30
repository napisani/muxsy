import { RowActions, RowMarks } from "../../../extensions/Mount.tsx";
import {
  Freshness,
  LOCAL_HOST,
  type Agent,
  type Session,
} from "../../../api/contracts.ts";
import { Icon } from "../../../components/Icon/Icon.tsx";
import { ListRow } from "../../../components/ListRow/ListRow.tsx";
import {
  AgentGlyph,
  StatusIcons,
} from "../../../components/StateIcon/StateIcon.tsx";
import { useNow } from "../../../hooks/useNow.ts";
import {
  AgentState,
  ago,
  agentsIn,
  displayName,
  paneProgram,
  projectBranch,
  sessionKey,
  stateText,
  statusIcons,
  windowName,
} from "../../../model/present.ts";
import { close, href } from "../../../app/route.ts";
import { SessionActions } from "../SessionPanel/SessionActions.tsx";
import styles from "./SessionRow.module.css";

function detail(
  session: Session,
  agents: readonly Agent[],
  now: number,
): string {
  const parts: string[] = [];

  if (session.freshness !== Freshness.live) {
    const seen = ago(session.scanned_at, now);
    parts.push(
      seen
        ? `${session.host} offline · last seen ${seen} ago`
        : `${session.host} offline`,
    );
  } else if (session.host !== LOCAL_HOST) {
    parts.push(session.host);
  }

  if (
    session.windows.some((window) => window.panes.some((pane) => pane.failure))
  ) {
    parts.push("Agent exited · recover");
  }

  const project = projectBranch(session);

  if (project) {
    parts.push(project);
  }

  if (session.windows.length > 1) {
    parts.push(`${session.windows.length} windows`);
  }

  if (session.alert) {
    parts.push(session.alert);
  }

  if (parts.length === 0 && agents.length === 0) {
    // A plain session says what runs in it and where.
    const shown =
      session.windows.find((window) => window.active) ?? session.windows[0];

    const pane =
      shown?.panes.find((candidate) => candidate.active) ?? shown?.panes[0];

    parts.push(
      ...[
        pane ? paneProgram(session.host, pane, agents) : undefined,
        pane?.dir?.replace(/^\/(Users|home)\/[^/]+/, "~"),
      ].filter((part): part is string => Boolean(part)),
    );
  }

  return parts.join(" · ");
}

export function SessionRow({
  session,
  missingCategory,
  to,
  agents,
  unfolded,
  selected,
  window: openWindow,
  onToggleWindows,
}: {
  session: Session;
  missingCategory?: string;
  /** Where the row leads. */
  to: string;
  agents: readonly Agent[];
  unfolded: boolean;
  // selected is whether the session is open; window, which of its windows.
  selected: boolean;
  window?: string;
  onToggleWindows: () => void;
}) {
  const own = agentsIn(session.host, session.windows, agents);
  const running = own.filter((agent) => agent.state !== AgentState.exited);
  // A mark on one of several would not say which.
  const only = running.length === 1 ? running[0] : undefined;
  const now = useNow();
  const said = detail(session, own, now);
  const windows = `windows-${session.host}-${session.short_id ?? session.id}`;
  const key = sessionKey(session);

  const name =
    displayName(session.name) +
    (missingCategory ? ` [${missingCategory}]` : "");

  const fold =
    session.windows.length > 1 ? (
      <button
        type="button"
        className={styles.fold}
        aria-expanded={unfolded}
        aria-controls={windows}
        onClick={onToggleWindows}
      >
        <span className={unfolded ? styles.chevronOpen : styles.chevron}>
          <Icon name="chevron" size="sm" />
        </span>
        <span className="visually-hidden">
          {unfolded ? "Hide" : "Show"} the {session.windows.length} windows of{" "}
          {name}
        </span>
      </button>
    ) : null;

  return (
    <ListRow
      session={session}
      href={to}
      selected={selected && !openWindow}
      name={name}
      after={<RowMarks session={session} />}
      review={session.metadata.review}
      detail={said}
      fold={fold}
      actions={
        <>
          <SessionActions
            session={session}
            agent={only}
            row={name}
            onRemoved={() => {
              if (selected) {
                close("sessions");
              }
            }}
          />
          <RowActions session={session} />
        </>
      }
      icon={
        <StatusIcons
          icons={statusIcons(session.host, session.windows, agents)}
          label={own.map((agent) => stateText(agent)).join(", ")}
        />
      }
      glyphs={Array.from(new Set(own.map((agent) => agent.kind)), (kind) => (
        <AgentGlyph key={kind} kind={kind} />
      ))}
    >
      {unfolded ? (
        <ul
          id={windows}
          className={styles.windows}
          aria-label={`Windows of ${name}`}
        >
          {session.windows.map((window) => {
            const active =
              window.panes.find((pane) => pane.active) ?? window.panes[0];

            const current = selected && openWindow === window.id;

            return (
              <li
                key={window.id}
                className={
                  current
                    ? `${styles.window} ${styles.selected}`
                    : styles.window
                }
              >
                <a
                  className={styles.windowLink}
                  href={href("sessions", key, window.id)}
                  aria-current={current ? "true" : undefined}
                >
                  <StatusIcons
                    icons={statusIcons(session.host, [window], agents)}
                    label={agentsIn(session.host, [window], agents)
                      .map((agent) => stateText(agent))
                      .join(", ")}
                  />
                  <span className={styles.windowName}>
                    {windowName(session.host, window, agents)}
                    {active?.program ? (
                      <small>{paneProgram(session.host, active, agents)}</small>
                    ) : null}
                  </span>
                  {window.active ? (
                    <span
                      className={styles.shown}
                      title="The window the session shows in its terminal"
                    >
                      shown
                    </span>
                  ) : null}
                </a>
              </li>
            );
          })}
        </ul>
      ) : null}
    </ListRow>
  );
}
