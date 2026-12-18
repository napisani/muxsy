import { useState } from "react";
import { LOCAL_HOST, type Agent, type PullRequest, type Session, type Window } from "../../../api/contracts.ts";
import { href } from "../../../app/route.ts";
import { AgentPanel, type Choice } from "../../../components/AgentPanel/AgentPanel.tsx";
import { StatusIcons } from "../../../components/StateIcon/StateIcon.tsx";
import { Screen } from "../../../components/Screen/Screen.tsx";
import { LiveTerminal } from "../../../components/Terminal/LiveTerminal.tsx";
import { useSeenOnOpen } from "../../../hooks/useSeenOnOpen.ts";
import { useDaemon } from "../../../hooks/useDaemon.ts";
import { useMediaQuery } from "../../../hooks/useWide.ts";
import { lampOf } from "../../../model/lamp.ts";
import { AgentState, agentsIn, displayName, hostOf, qualified, sessionKey, statusIcons, windowName } from "../../../model/present.ts";
import styles from "./SessionPanel.module.css";
import { LaunchRecovery } from "./LaunchRecovery.tsx";
import { SessionActions } from "./SessionActions.tsx";
import { useSessionPreview } from "./useSessionPreview.ts";

const urgency = ["fail", "ask", "done", "work", "off"];

// choicesOf names each of a session's agents by its kind and the window it
// runs in, unless the window is named for the agent; two in one window add
// the agent's own id.
function choicesOf(session: Session, agents: readonly Agent[]): Choice[] {
  const labels = agents.map((agent) => {
    const window = session.windows.find((candidate) => candidate.panes.some((pane) => pane.id === agent.pane));
    const name = window ? windowName(session.host, window, agents) : "window";

    return name === agent.kind ? agent.kind : `${agent.kind} · ${name}`;
  });

  return agents.map((agent, index) => {
    const label = labels[index] ?? agent.kind;

    return { agent, label: labels.filter((other) => other === label).length > 1 ? `${label} ${agent.id}` : label };
  });
}

// facts are what the picker shows of a session, spelled out.
function facts(session: Session): string[] {
  const pr: PullRequest = session.metadata.pull_request;
  const found: string[] = [];

  if (session.metadata.project) {
    found.push(session.metadata.branch ? `${session.metadata.project} · ${session.metadata.branch}` : session.metadata.project);
  }

  if (pr.found && pr.number) {
    found.push(`#${pr.number} ${pr.draft ? "draft" : (pr.state ?? "open").toLowerCase()}`);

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

function SessionFacts({ session, checkoutNotices }: { session: Session; checkoutNotices?: readonly string[] }) {
  const pr = session.metadata.pull_request;

  return (
    <>
      <p className={styles.facts}>
        {facts(session).join(" · ")}
        {pr.found && pr.url ? <> · <a href={pr.url} target="_blank" rel="noreferrer">Open the pull request</a></> : null}
      </p>
      {checkoutNotices ? [...new Set(checkoutNotices)].map((notice) => <p className={styles.checkoutNote} key={notice} role="status">{notice}</p>) : null}
    </>
  );
}

// shownPane is the active pane of window, or of the window session shows.
function shownPane(session: Session, window: Window | undefined): string | undefined {
  const shown = window ?? session.windows.find((candidate) => candidate.active) ?? session.windows[0];

  const selected = shown?.panes.find((pane) => pane.active) ?? shown?.panes[0];

  return selected?.dead ? undefined : selected?.id;
}

function useSessionAgent(session: Session, window: Window | undefined, agents: readonly Agent[], opened: boolean) {
  const own = agentsIn(session.host, window ? [window] : session.windows, agents)
    .filter((agent) => agent.state !== AgentState.exited)
    .toSorted((a, b) => urgency.indexOf(lampOf(a)) - urgency.indexOf(lampOf(b)));

  // Marking the displayed result seen can move its agent down the urgency order.
  const [initial] = useState(own[0]?.id);
  const [picked, setPicked] = useState<string>();
  const agent = own.find((candidate) => candidate.id === (picked ?? initial)) ?? own[0];
  useSeenOnOpen(opened ? `session:${picked ?? ""}` : picked, agent);

  return { own, agent, setPicked };
}

// SessionPanel shows a session, or one of its windows: its agent, the most
// pressing when it runs several, else the screen of the window.
export function SessionPanel({ session, opened, window: windowId, agents, checkoutNotices }: { session: Session; opened: boolean; window?: string; agents: readonly Agent[]; checkoutNotices?: readonly string[] }) {
  const window = session.windows.find((candidate) => candidate.id === windowId);

  const { own, agent, setPicked } = useSessionAgent(session, window, agents, opened);
  const { terminals } = useDaemon();
  const compact = useMediaQuery("(width < 50rem), (height < 32rem)");
  const pane = shownPane(session, window);
  const changesPane = agent?.pane ?? pane;
  const changes = changesPane ? href("changes", sessionKey(session), changesPane) : undefined;
  // Only this host's panes stream; another host's screen is polled.
  const live = terminals === true && session.host === LOCAL_HOST && pane !== undefined;
  const preview = useSessionPreview(session, window?.id, agent === undefined && !live);
  const name = window ? `${displayName(session.name)} · ${windowName(session.host, window, agents)}` : displayName(session.name);
  const known = <SessionFacts session={session} checkoutNotices={checkoutNotices} />;

  return (
    <div className={styles.panel}>
      {agent ? null : (
        <header className={compact ? styles.compactHead : styles.head}>
          <StatusIcons icons={statusIcons(session.host, window ? [window] : session.windows, agents)} label="its agents' states" />
          <div className={styles.title}>
            <h2>{name}</h2>
            {known}
          </div>
          {compact ? <SessionActions session={session} compact={{ changes }} /> : (
            <div className={styles.actions}>
              {changes ? <a href={changes}>Changes</a> : null}
              <SessionActions session={session} />
            </div>
          )}
        </header>
      )}
      <LaunchRecovery key={sessionKey(session)} session={session} window={window} />
      {agent
        ? (
          <AgentPanel
            key={agent.id}
            surface="sessions"
            agent={agent}
            address={qualified(hostOf(agent.host), agent.id)}
            name={name}
            details={known}
            actions={<SessionActions session={session} />}
            sessionMenu={compact ? (view, marks) => <SessionActions session={session} compact={{ changes, view, marks }} /> : undefined}
            choices={choicesOf(session, own)}
            onPick={setPicked}
            fork={href("fork", qualified(hostOf(agent.host), agent.id))}
            changes={changes}
          />
        )
        : (
          <div className={styles.body}>
            {live && pane
              ? <LiveTerminal key={pane} pane={pane} label={`${name}'s terminal`} />
              : <PreviewOrNote preview={preview} name={name} />}
          </div>
        )}
    </div>
  );
}

function PreviewOrNote({ preview, name }: { preview: ReturnType<typeof useSessionPreview>; name: string }) {
  if (preview.state === "ready") {
    return <Screen lines={preview.data} label={`${name}'s screen`} />;
  }

  return <p className={styles.note} role="status">{preview.state === "error" ? `Could not read its screen: ${preview.problem}` : "Reading its screen…"}</p>;
}
