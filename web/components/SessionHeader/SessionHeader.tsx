import { useEffect, useId, type ReactNode } from "react";
import type { Agent, Session } from "../../api/contracts.ts";
import { FeedbackButton } from "../../app/Feedback/Feedback.tsx";
import { useRoute, type SourceTarget } from "../../app/route.ts";
import { rememberLayout } from "../../hooks/useSessionLayout.ts";
import { DESKTOP, TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import type { useAgentView } from "../AgentPanel/useAgentView.ts";
import { Icon } from "../Icon/Icon.tsx";
import { Marks } from "../Marks/Marks.tsx";
import { SourceLinks } from "../SourceLinks.tsx";
import { LIST_ID } from "../Split/Split.tsx";
import { useListPane } from "../Split/useListPane.ts";
import { AgentStatus } from "../AgentDetails/AgentDetails.tsx";
import { sessionKey } from "../../model/present.ts";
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
  /** Inbox: its list, and its own controls for the agent. */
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

  function show(mode: "text" | "terminal") {
    view.select(mode);

    if (section) {
      location.hash = chat;
    }
  }

  return (
    <header className={styles.header}>
      {source && opened ? (
        <Remember session={source.session} view={view} section={section} />
      ) : null}
      <div className={styles.identity}>
        {desktop || (roomy && !section) ? <ListToggle /> : null}
        {section && agent && source && desktop ? (
          <AlongsideToggle session={source.session} />
        ) : null}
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
        <Title
          name={name}
          agent={agent}
          address={address}
          session={session}
          source={source}
        >
          {children}
        </Title>
      </div>
      <nav className={styles.tabs} aria-label="Session views">
        {agent ? (
          <div className={styles.mode} role="group" aria-label="Agent view">
            <button
              type="button"
              aria-pressed={!section && view.mode === "text"}
              onClick={() => show("text")}
            >
              Text
            </button>
            <button
              type="button"
              aria-pressed={!section && view.mode === "terminal"}
              onClick={() => show("terminal")}
            >
              Terminal
            </button>
          </div>
        ) : (
          <button
            type="button"
            aria-pressed={!section}
            onClick={() => show("terminal")}
          >
            Terminal
          </button>
        )}
        <SourceLinks source={source} current={section} />
      </nav>
      <div className={styles.actions}>
        {inbox ? (
          <InboxControls next={inbox.next} agent={agent} address={address} />
        ) : null}
        {actions}
        {!roomy && inbox ? <FeedbackButton /> : null}
      </div>
      {notices}
    </header>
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

/** What Inbox adds to a session: the next agent waiting, and the marks that sort its list. */
function InboxControls({
  next,
  agent,
  address,
}: {
  next?: Next;
  agent?: Agent;
  address?: string;
}) {
  return (
    <>
      {next ? (
        <a
          className={styles.action}
          href={next.href}
          title={`Next waiting: ${next.name} · ${next.kind}`}
          aria-label={`Next waiting: ${next.name} · ${next.kind}`}
        >
          <span>Next waiting</span> <Icon name="chevron" size="sm" />
        </a>
      ) : null}
      {agent && address ? <AgentMenu agent={agent} address={address} /> : null}
    </>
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

function AlongsideToggle({ session }: { session: string }) {
  const { on, toggle } = useAlongside(session);

  return (
    <button
      type="button"
      className={styles.icon}
      aria-label="Session alongside"
      title={on ? "Hide the last reply" : "Show the last reply beside this"}
      aria-pressed={on}
      onClick={toggle}
    >
      <Icon name="alongside" />
    </button>
  );
}

function AgentMenu({ agent, address }: { agent: Agent; address: string }) {
  const id = useId();

  return (
    <>
      <button
        type="button"
        className={styles.action}
        popoverTarget={id}
        aria-label="Agent actions"
      >
        Agent
      </button>
      <div id={id} popover="auto" className={styles.menu}>
        <Marks agent={agent} address={address} />
      </div>
    </>
  );
}
