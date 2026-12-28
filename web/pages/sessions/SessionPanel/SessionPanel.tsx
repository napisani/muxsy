import { useEffect, useRef, useState } from "react";
import {
  LOCAL_HOST,
  type Agent,
  type Pane,
  type PullRequest,
  type Session,
  type Window,
} from "../../../api/contracts.ts";
import { href } from "../../../app/route.ts";
import type { SourceTarget } from "../../../app/route.ts";
import {
  AgentPanel,
  type Choice,
} from "../../../components/AgentPanel/AgentPanel.tsx";
import { ForkLink } from "../../../components/AgentPanel/ForkLink.tsx";
import { useAgentView } from "../../../components/AgentPanel/useAgentView.ts";
import { Marks } from "../../../components/Marks/Marks.tsx";
import type { OpenSection } from "../../../components/SessionHeader/section.ts";
import { SessionHeader } from "../../../components/SessionHeader/SessionHeader.tsx";
import {
  AgentGlyph,
  StateIcon,
  StatusIcons,
} from "../../../components/StateIcon/StateIcon.tsx";
import { ReadOnly } from "../../../components/Screen/ReadOnly.tsx";
import { Screen } from "../../../components/Screen/Screen.tsx";
import { LiveTerminal } from "../../../components/Terminal/LiveTerminal.tsx";
import { useSeenOnOpen } from "../../../hooks/useSeenOnOpen.ts";
import { useDaemon } from "../../../hooks/useDaemon.ts";
import { FeedbackDetails } from "../../../app/Feedback/Feedback.tsx";
import { TABLET, useMediaQuery } from "../../../hooks/useWide.ts";
import { lampOf } from "../../../model/lamp.ts";
import {
  AgentState,
  agentsIn,
  displayName,
  hostOf,
  qualified,
  sessionKey,
  statusIcons,
  windowName,
} from "../../../model/present.ts";
import styles from "./SessionPanel.module.css";
import { LaunchRecovery } from "./LaunchRecovery.tsx";
import { PaneSwitcher } from "./PaneSwitcher.tsx";
import { StoppedHere } from "./StoppedHere.tsx";
import { SessionActions } from "./SessionActions.tsx";
import { useSessionPreview } from "./useSessionPreview.ts";

const urgency = ["fail", "ask", "done", "work", "off"];

// choicesOf names each of a session's agents by its kind and the window it
// runs in, unless the window is named for the agent; two in one window add
// the agent's own id.
function choicesOf(session: Session, agents: readonly Agent[]): Choice[] {
  const labels = agents.map((agent) => {
    const window = session.windows.find((candidate) =>
      candidate.panes.some((pane) => pane.id === agent.pane),
    );

    const name = window ? windowName(session.host, window, agents) : "window";

    return name === agent.kind ? agent.kind : `${agent.kind} · ${name}`;
  });

  return agents.map((agent, index) => {
    const label = labels[index] ?? agent.kind;

    return {
      agent,
      label:
        labels.filter((other) => other === label).length > 1
          ? `${label} ${agent.id}`
          : label,
    };
  });
}

// facts are what the picker shows of a session after its project and pull request, spelled out.
function facts(session: Session): string[] {
  const pr: PullRequest = session.metadata.pull_request;
  const found: string[] = [];

  if (pr.found && pr.number) {
    if (pr.checks) {
      found.push(`checks ${pr.checks}`);
    }

    if (pr.review === "changes-requested") {
      found.push("changes requested");
    } else if (pr.review === "required") {
      found.push("review required");
    } else if (pr.review === "approved") {
      found.push("approved");
    }
  }

  if (session.windows.length > 1) {
    found.push(`${session.windows.length} windows`);
  }

  return found;
}

/** A session's project, pull request and windows, after whatever the header says first. */
export function SessionFacts({ session }: { session: Session }) {
  const pr = session.metadata.pull_request;
  const { project, branch } = session.metadata;

  const link =
    pr.found && pr.number && pr.url ? (
      <a href={pr.url} target="_blank" rel="noreferrer">
        #{pr.number} {pr.draft ? "draft" : (pr.state ?? "open").toLowerCase()}
        <span className="visually-hidden"> Open the pull request</span>
      </a>
    ) : null;

  return (
    <>
      {project ? ` · ${branch ? `${project} · ${branch}` : project}` : null}
      {link ? <> · {link}</> : null}
      {facts(session).map((fact) => ` · ${fact}`)}
    </>
  );
}

// shownPane is the active pane of window, or of the window session shows.
function shownPane(
  session: Session,
  window: Window | undefined,
): string | undefined {
  const shown =
    window ??
    session.windows.find((candidate) => candidate.active) ??
    session.windows[0];

  const selected = shown?.panes.find((pane) => pane.active) ?? shown?.panes[0];

  return selected?.dead ? undefined : selected?.id;
}

// chosen, a pane picked in the page's address, shows its agent or else no agent.
function useSessionAgent(
  session: Session,
  window: Window | undefined,
  agents: readonly Agent[],
  opened: boolean,
  chosen?: string,
) {
  const own = agentsIn(
    session.host,
    window ? [window] : session.windows,
    agents,
  )
    .filter((agent) => agent.state !== AgentState.exited)
    .toSorted(
      (a, b) => urgency.indexOf(lampOf(a)) - urgency.indexOf(lampOf(b)),
    );

  // Marking the displayed result seen can move its agent down the urgency order.
  const [initial] = useState(own[0]?.id);
  const [picked, setPicked] = useState<string>();

  const agent =
    chosen === undefined
      ? (own.find((candidate) => candidate.id === (picked ?? initial)) ??
        own[0])
      : own.find((candidate) => candidate.pane === chosen);

  useSeenOnOpen(opened ? `session:${picked ?? ""}` : picked, agent);

  return { own, agent, setPicked };
}

function windowHolding(session: Session, pane?: string): Window | undefined {
  return session.windows.find((candidate) =>
    candidate.panes.some((held) => held.id === pane),
  );
}

// shownPanes is the pane shown when no agent is, and the window whose panes
// the switcher lists: the agent's, else the window shown.
function shownPanes(
  session: Session,
  window: Window | undefined,
  chosen: Pane | undefined,
  agent: Agent | undefined,
) {
  if (chosen) {
    return {
      pane: chosen.dead ? undefined : chosen.id,
      split: windowHolding(session, chosen.id),
    };
  }

  const split =
    windowHolding(session, agent?.pane) ??
    window ??
    session.windows.find((candidate) => candidate.active) ??
    session.windows[0];

  return { pane: shownPane(session, window), split };
}

// usePaneView is what the panel shows: the pane the address names, else the
// most pressing agent, else the window's active pane.
function usePaneView(
  session: Session,
  window: Window | undefined,
  paneId: string | undefined,
  agents: readonly Agent[],
  opened: boolean,
) {
  const chosen = (window ?? windowHolding(session, paneId))?.panes.find(
    (pane) => pane.id === paneId,
  );

  const { own, agent, setPicked } = useSessionAgent(
    session,
    window,
    agents,
    opened,
    chosen?.id,
  );

  const { pane, split } = shownPanes(session, window, chosen, agent);

  const panes = split ? (
    <PaneSwitcher
      session={session}
      window={split}
      agents={agents}
      current={chosen?.id ?? agent?.pane ?? pane}
    />
  ) : null;

  // A chosen pane lives in the address, so picking another agent moves it there.
  function pick(id: string) {
    const picked = own.find((candidate) => candidate.id === id);
    const holder = windowHolding(session, picked?.pane);

    if (chosen && picked && holder) {
      location.hash = href(
        "sessions",
        sessionKey(session),
        holder.id,
        picked.pane,
      );
    } else {
      setPicked(id);
    }
  }

  return { own, agent, chosen, pane, panes, pick };
}

/** Puts the cursor in the message box of a session a person opens, when its text view shows one. */
function useTypingReady(opened: boolean) {
  const panel = useRef<HTMLDivElement>(null);
  // On a phone the keyboard would cover the session it opened.
  const wide = useMediaQuery(TABLET);
  const [ready] = useState(opened && wide);

  useEffect(() => {
    if (ready) {
      panel.current
        ?.querySelector<HTMLTextAreaElement>("textarea[id^='reply-']")
        ?.focus({ preventScroll: true });
    }
  }, [ready]);

  return panel;
}

// SessionPanel shows a session, or one of its windows: its agent, the most
// pressing when it runs several, else the screen of the window.
export function SessionPanel({
  session,
  opened,
  window: windowId,
  pane: paneId,
  agents,
  checkoutNotices,
  section,
}: {
  session: Session;
  opened: boolean;
  window?: string;
  pane?: string;
  agents: readonly Agent[];
  checkoutNotices?: readonly string[];
  section?: OpenSection;
}) {
  const window = session.windows.find((candidate) => candidate.id === windowId);
  const view = usePaneView(session, window, paneId, agents, opened && !section);
  const roomy = useMediaQuery(TABLET);
  const panel = useTypingReady(opened && !section);

  const name = window
    ? `${displayName(session.name)} · ${windowName(session.host, window, agents)}`
    : displayName(session.name);

  const pane = view.agent?.pane ?? view.pane;

  return (
    <div className={styles.panel} ref={panel}>
      <FeedbackDetails
        host={session.host}
        session={session.id}
        pane={pane}
        window={windowId}
      />
      {roomy || !section ? (
        <PanelHeader
          session={session}
          name={name}
          agent={view.agent}
          pane={pane}
          agents={agents}
          window={window}
          section={section?.id}
          notices={checkoutNotices}
          opened={opened}
        />
      ) : null}
      {section ? (
        section.view
      ) : (
        <Chat
          session={session}
          window={window}
          name={name}
          shown={view}
          source={pane ? { session: sessionKey(session), pane } : undefined}
        />
      )}
    </div>
  );
}

function PanelHeader({
  session,
  name,
  agent,
  pane,
  agents,
  window,
  section,
  notices,
  opened,
}: {
  session: Session;
  name: string;
  agent?: Agent;
  pane?: string;
  agents: readonly Agent[];
  window?: Window;
  section?: string;
  notices?: readonly string[];
  opened: boolean;
}) {
  const view = useAgentView("sessions", sessionKey(session));
  const address = agent ? qualified(hostOf(agent.host), agent.id) : undefined;

  return (
    <SessionHeader
      name={name}
      agent={agent}
      address={address}
      view={view}
      section={section}
      opened={opened}
      chat={href(
        "sessions",
        sessionKey(session),
        windowHolding(session, pane)?.id,
        pane,
      )}
      source={pane ? { session: sessionKey(session), pane } : undefined}
      icons={
        agent ? (
          <>
            <StateIcon agent={agent} />
            <AgentGlyph kind={agent.kind} />
          </>
        ) : (
          <StatusIcons
            icons={statusIcons(
              session.host,
              window ? [window] : session.windows,
              agents,
            )}
            label="its agents' states"
          />
        )
      }
      notices={
        notices
          ? [...new Set(notices)].map((notice) => (
              <p className={styles.checkoutNote} key={notice} role="status">
                {notice}
              </p>
            ))
          : null
      }
      actions={
        <SessionActions session={session} agent={agent}>
          {agent && address ? (
            <>
              <Marks agent={agent} address={address} />
              <ForkLink agent={agent} />
            </>
          ) : null}
        </SessionActions>
      }
    >
      {!agent && "No agent"}
      <SessionFacts session={session} />
    </SessionHeader>
  );
}

function Chat({
  session,
  window,
  name,
  shown: { own, agent, chosen, pane, panes, pick },
  source,
}: {
  session: Session;
  window?: Window;
  name: string;
  shown: ReturnType<typeof usePaneView>;
  source?: SourceTarget;
}) {
  const { terminals } = useDaemon();

  // Only this host's panes stream; another host's screen is polled.
  const live =
    terminals === true && session.host === LOCAL_HOST && pane !== undefined;

  const preview = useSessionPreview(
    session,
    window?.id,
    chosen?.id,
    agent === undefined && !live,
  );

  return (
    <>
      <LaunchRecovery
        key={sessionKey(session)}
        session={session}
        window={window}
      />
      <StoppedHere session={session} />
      {agent ? (
        <AgentPanel
          key={agent.id}
          surface="sessions"
          agent={agent}
          address={qualified(hostOf(agent.host), agent.id)}
          name={name}
          choices={choicesOf(session, own)}
          onPick={pick}
          panes={panes}
          source={source}
        />
      ) : (
        <>
          {panes}
          <div className={styles.body}>
            <FeedbackDetails mode={live ? "terminal" : "preview"} />
            {live && pane ? (
              <LiveTerminal
                key={pane}
                pane={pane}
                label={`${name}'s terminal`}
              />
            ) : (
              <PreviewOrNote
                preview={preview}
                name={name}
                host={session.host}
              />
            )}
          </div>
        </>
      )}
    </>
  );
}

function PreviewOrNote({
  preview,
  name,
  host,
}: {
  preview: ReturnType<typeof useSessionPreview>;
  name: string;
  host: string;
}) {
  if (preview.state === "ready") {
    return (
      <>
        <Screen lines={preview.data} label={`${name}'s screen`} />
        <ReadOnly host={host} />
      </>
    );
  }

  return (
    <p className={styles.note} role="status">
      {preview.state === "error"
        ? `Could not read its screen: ${preview.problem}`
        : "Reading its screen…"}
    </p>
  );
}
