import { useEffect, type ReactNode } from "react";
import type { Agent, Session } from "../../api/contracts.ts";
import { HostPart } from "../../extensions/Mount.tsx";
import { FeedbackButton } from "../../app/Feedback/Feedback.tsx";
import { useRoute, type SourceTarget } from "../../app/route.ts";
import { rememberLayout } from "../../hooks/useSessionLayout.ts";
import { DESKTOP, TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import type {
  AgentViewMode,
  useAgentView,
} from "../AgentPanel/useAgentView.ts";
import { Icon } from "../Icon/Icon.tsx";
import { SourceLinks } from "../SourceLinks.tsx";
import { LIST_ID } from "../Split/Split.tsx";
import { useListPane } from "../Split/useListPane.ts";
import { AgentStatus } from "../AgentDetails/AgentDetails.tsx";
import { AgentState, sessionKey } from "../../model/present.ts";
import { WorkChip } from "../WorkChip/WorkChip.tsx";
import styles from "./SessionHeader.module.css";
import { useAlongside } from "./useAlongside.ts";

export type Next = { href: string; name: string; kind: string };

type Props = {
  /** Its state and what runs in it. */
  icons: ReactNode;
  name: string;
  /** Its status and facts, on one line. */
  children: ReactNode;
  /** Its review and work are a chip that the other facts never crowd out. */
  session?: Session;
  notices?: ReactNode;
  agent?: Agent;
  address?: string;
  view: ReturnType<typeof useAgentView>;
  /** The view open in place of the chat. */
  section?: string;
  /** Where the chat is. */
  chat: string;
  source?: SourceTarget;
  /** Whether the person opened it, rather than the list showing its first. */
  opened: boolean;
  /** Inbox: the way back to its list, and the next agent waiting. */
  inbox?: { back?: string; next?: Next };
  /** The session's menu. */
  actions?: ReactNode;
};

/** Keeps what an opened session shows, so a choice made in another session leaves this one as it was. */
function Remember({
  session,
  view,
  section,
}: {
  session: string;
  view: Props["view"];
  section?: string;
}) {
  const route = useRoute();
  const { on } = useAlongside(session);
  const { key, mode } = view;

  useEffect(() => {
    rememberLayout(session, {
      section: section ? location.hash : "",
      [key]: mode,
      session_alongside: on ? "on" : "off",
    });
  }, [session, section, route, key, mode, on]);

  return null;
}

/** The one header of an open session: Inbox and Sessions show it over the chat and over every other view. */
export function SessionHeader({
  icons,
  name,
  children,
  session,
  notices,
  agent,
  address,
  view,
  section,
  chat,
  source,
  opened,
  inbox,
  actions,
}: Props) {
  const roomy = useMediaQuery(TABLET);
  const desktop = useMediaQuery(DESKTOP);

  return (
    <header className={styles.header}>
      {source && opened ? (
        <Remember session={source.session} view={view} section={section} />
      ) : null}
      <div className={styles.identity}>
        {desktop || (roomy && !section) ? <ListToggle /> : null}
        {!roomy && inbox?.back ? (
          <a
            className={styles.icon}
            href={inbox.back}
            aria-label="Back to Inbox"
            title="Back to Inbox"
          >
            <span className={styles.back}>
              <Icon name="chevron" />
            </span>
          </a>
        ) : null}
        {icons}
        <HostPart
          name="muxsy.session/header"
          original={Title}
          model={{ name, agent, address, session, source, children }}
        />
      </div>
      <nav className={styles.tabs} aria-label="Session views">
        <ChatToggle
          agent={agent}
          view={view}
          section={section}
          chat={chat}
          session={source?.session}
        />
        <SourceLinks source={source} current={section} chat={chat} />
      </nav>
      <div className={styles.actions}>
        {inbox?.next ? <NextWaiting next={inbox.next} /> : null}
        {actions}
        {!roomy && inbox ? <FeedbackButton /> : null}
      </div>
      {notices}
    </header>
  );
}

/** Shows the chat as text or as its terminal. It is no tab: with room, another view stays open beside it, and pressing the one that shows hides it. */
function ChatToggle({
  agent,
  view,
  section,
  chat,
  session,
}: Pick<Props, "agent" | "view" | "section" | "chat"> & { session?: string }) {
  const desktop = useMediaQuery(DESKTOP);
  const { on, show } = useAlongside(session);

  const fits =
    desktop &&
    session !== undefined &&
    agent !== undefined &&
    agent.state !== AgentState.exited;

  const shown = !section || (fits && on);

  function press(mode: AgentViewMode) {
    if (section && shown && view.mode === mode) {
      show(false);

      return;
    }

    view.select(mode);

    if (section && fits) {
      show(true);
    } else if (section) {
      location.assign(chat);
    }
  }

  const modes: [AgentViewMode, string][] = agent
    ? [
        ["text", "Text"],
        ["terminal", "Terminal"],
      ]
    : [["terminal", "Terminal"]];

  return (
    <div className={styles.mode} role="group" aria-label="Chat">
      {modes.map(([mode, label]) => {
        const pressed = shown && (!agent || view.mode === mode);

        return (
          <button
            key={mode}
            type="button"
            aria-pressed={pressed}
            title={section && pressed ? "Hide the chat" : undefined}
            onClick={() => press(mode)}
          >
            {label}
          </button>
        );
      })}
    </div>
  );
}

/** Its name, then facts that give way before the name and the chip do. */
function Title({
  name,
  children,
  session,
  agent,
  address,
  source,
}: Pick<
  Props,
  "name" | "children" | "session" | "agent" | "address" | "source"
>) {
  return (
    <div className={styles.title}>
      <h2 title={name}>{name}</h2>
      <div className={styles.facts}>
        {agent && <AgentStatus key={address} agent={agent} />}
        {children}
      </div>
      {session ? (
        <WorkChip
          key={sessionKey(session)}
          session={session}
          agent={agent}
          address={address}
          source={source}
        />
      ) : null}
    </div>
  );
}

function NextWaiting({ next }: { next: Next }) {
  return (
    <a
      className={styles.action}
      href={next.href}
      title={`Next waiting: ${next.name} · ${next.kind}`}
      aria-label={`Next waiting: ${next.name} · ${next.kind}`}
    >
      <span>
        Next<span className={styles.long}> waiting</span>
      </span>{" "}
      <Icon name="chevron" size="sm" />
    </a>
  );
}

function ListToggle() {
  const { hidden, toggle } = useListPane();
  const label = hidden ? "Show the list" : "Hide the list";

  return (
    <button
      type="button"
      className={styles.icon}
      aria-label={label}
      title={label}
      aria-expanded={!hidden}
      aria-controls={LIST_ID}
      onClick={toggle}
    >
      <Icon name="sidebar" />
    </button>
  );
}
