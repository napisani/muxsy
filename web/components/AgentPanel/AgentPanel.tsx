import type { SourceTarget } from "../../app/route.ts";
import { SourceLinks } from "../SourceLinks.tsx";
import type { ReactNode } from "react";
import { LOCAL_HOST, type Agent } from "../../api/contracts.ts";
import { useAgentScreen } from "../../hooks/useAgentScreen.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { useNow } from "../../hooks/useNow.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { AgentState, ago, asking, hostOf, originText, stateText } from "../../model/present.ts";
import { AnnotationWorkspace } from "../Annotations/AnnotationWorkspace.tsx";
import { Icon } from "../Icon/Icon.tsx";
import { Marks } from "../Marks/Marks.tsx";
import { StateIcon } from "../StateIcon/StateIcon.tsx";
import { ReadOnly } from "../Screen/ReadOnly.tsx";
import { Screen } from "../Screen/Screen.tsx";
import { LiveTerminal } from "../Terminal/LiveTerminal.tsx";
import styles from "./AgentPanel.module.css";
import { AgentViewSwitch } from "./AgentViewSwitch.tsx";
import { LastReply } from "./LastReply.tsx";
import { Reply } from "./Reply.tsx";
import { Queue } from "../Queue/Queue.tsx";
import { WidgetBeside } from "../../extensions/Widgets/WidgetBeside.tsx";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { useAgentView, type AgentViewSurface } from "./useAgentView.ts";
import { useLastReply } from "./useLastReply.ts";

export type Next = { href: string; name: string; kind: string };

// Choice is one of the agents beside this one, which the panel switches to.
export type Choice = { agent: Agent; label: string };

// AgentPanel is one agent, in a terminal view and a text view. details are
// what the page holding it adds under its name, such as its session's facts;
// actions are the controls the page adds beside the agent's own.
export function AgentPanel({ agent, address, name, surface, next, details, actions, sessionMenu, choices = [], onPick, fork, source, panes }: {
  agent: Agent;
  address: string;
  name: string;
  surface: AgentViewSurface;
  next?: Next;
  details?: ReactNode;
  actions?: ReactNode;
  sessionMenu?: (view: ReturnType<typeof useAgentView>, marks: ReactNode) => ReactNode;
  choices?: readonly Choice[];
  onPick?: (id: string) => void;
  fork?: string;
  source?: SourceTarget;
  /** Switches to the other panes of the agent's window. */
  panes?: ReactNode;
}) {
  const { terminals, list } = useDaemon();
  const now = useNow();
  const view = useAgentView(surface);
  const { mode } = view;
  const waiting = asking(agent);
  const host = hostOf(agent.host);
  const policy = hostCapabilities(list, host);
  // Only this host's panes stream; another host's screen is polled.
  const live = terminals === true && host === LOCAL_HOST;
  const screen = useAgentScreen(address, mode === "terminal" ? !live : waiting, agent.since);
  const age = ago(agent.attention?.returned_at ?? agent.since, now);
  const label = `${agent.kind} in ${name}`;
  const forkLink = policy?.agent_launch === false ? undefined : fork;
  const marks = <Marks agent={agent} address={address} inbox={surface === "inbox"} fork={forkLink ? <a className={styles.fork} href={forkLink}>Fork…</a> : null} />;

  return (
    <div className={surface === "inbox" ? `${styles.panel} ${styles.inbox}` : styles.panel}>
      <FeedbackDetails host={host} agent={agent.id} pane={agent.pane} mode={mode} agentState={agent.state}
        agentKind={agent.kind} liveTerminal={mode === "terminal" && live} />
      <header className={sessionMenu ? styles.compactHead : styles.head}>
        <StateIcon agent={agent} />
        <div className={styles.title}>
          <h2>{name}</h2>
          <p>{[agent.kind, stateText(agent), age, host !== LOCAL_HOST ? host : undefined].filter(Boolean).join(" · ")}</p>
          {originText(agent) ? <p className={styles.origin}>{originText(agent)}</p> : null}
          {details}
        </div>
        {sessionMenu ? sessionMenu(view, marks) : (
          <>
            <div className={styles.actions}>
              <div className={styles.marks}>
                {surface === "sessions" ? <AgentViewSwitch {...view} /> : null}
                <SourceLinks source={source} className={styles.fork} />
                {next ? (
                  <a className={styles.fork} href={next.href} aria-label={`Next waiting: ${next.name} · ${next.kind}`}>
                    Next waiting <Icon name="chevron" />
                  </a>
                ) : null}
                <div className={styles.tools}>
                  {marks}
                  {actions}
                </div>
              </div>
            </div>
          </>
        )}
      </header>
      {panes}
      {choices.length > 1
        ? (
          <div className={styles.switcher} role="group" aria-label="Agents here">
            {choices.map((choice) => (
              <button key={choice.agent.id} type="button" aria-pressed={choice.agent.id === agent.id} onClick={() => onPick?.(choice.agent.id)}>
                <StateIcon agent={choice.agent} />
                {choice.label}
              </button>
            ))}
          </div>
        )
        : null}
      <div className={styles.body}>
        <WidgetBeside agent={agent} address={address} source={source} room={mode === "text"}>
          {mode === "terminal"
            ? <TerminalView live={live} host={host} pane={agent.pane} screen={screen} label={label} waiting={waiting} policy={policy} view={view} />
            : <TextView terminal={() => view.select("terminal")} agent={agent} address={address} waiting={waiting} screen={screen} policy={policy} />}
        </WidgetBeside>
      </div>
    </div>
  );
}

function TextView({ agent, address, waiting, screen, policy, terminal }: {
  terminal: () => void;
  agent: Agent;
  address: string;
  waiting: boolean;
  screen: ReturnType<typeof useAgentScreen>;
  policy: ReturnType<typeof hostCapabilities>;
}) {
  const { reply, retry } = useLastReply(address, true);
  const exited = agent.state === AgentState.exited;
  const canAnnotate = !exited && policy?.agent_send !== false;
  const canReply = waiting ? policy?.agent_answer !== false : canAnnotate;
  const hash = screen.state === "ready" ? screen.data.hash : undefined;

  const waitingPane = waiting && screen.state === "ready"
    ? screen.data.lines.map((line) => line.map((segment) => segment.text).join("")).join("\n")
    : undefined;

  let unavailable = waiting ? "Answering is disabled on this host." : "Messaging is disabled on this host.";

  if (exited) {
    unavailable = "This agent exited and cannot receive new messages.";
  }

  const composer = canReply
    ? <Reply address={address} agent={agent} waiting={waiting} hash={hash} />
    : <p className={styles.note}>{unavailable}</p>;

  return (
    <AnnotationWorkspace address={address} composer={<><Queue address={address} />{composer}</>}>
      <LastReply
        address={canAnnotate ? address : undefined}
        text={reply.state === "ready" ? reply.data : ""}
        empty={<ReplyNote state={reply.state} agent={agent} retry={retry} terminal={terminal} />}
        waitingPane={waitingPane}
      />
    </AnnotationWorkspace>
  );
}

// ReplyNote stands in for a reply there is none of yet, with what the agent is
// doing meanwhile: thinking, idle, or asking.
function ReplyNote({ state, agent, retry, terminal }: { state: string; agent: Agent; retry: () => void; terminal: () => void }) {
  if (state === "loading") {
    return <p className={styles.note}>Reading its last reply…</p>;
  }

  if (state === "error") {
    return <div className={styles.review}>
      <span role="status">Could not read its last reply.</span>
      <button type="button" onClick={retry}>Retry</button>
      <button type="button" onClick={terminal}>Terminal</button>
    </div>;
  }

  return (
    <p className={styles.waitingNote}>
      <StateIcon agent={agent} />
      <span>
        <b>{stateText(agent)}</b>
        {" · no reply yet."}
      </span>
    </p>
  );
}

// TerminalView is the pane live where it streams, else its polled screen.
function TerminalView({ live, host, pane, screen, label, waiting, policy, view }: {
  waiting: boolean;
  policy: ReturnType<typeof hostCapabilities>;
  view: ReturnType<typeof useAgentView>;
  live: boolean;
  host: string;
  pane: string;
  screen: ReturnType<typeof useAgentScreen>;
  label: string;
}) {
  if (live) {
    return <LiveTerminal pane={pane} label={`${label}'s terminal`} />;
  }

  if (screen.state === "ready") {
    return <>
      <Screen lines={screen.data.lines} label={`${label}'s screen`} />
      {waiting && policy?.agent_answer !== false
        ? <button className={styles.answerLink} type="button" onClick={() => view.select("text")}>Answer in Text</button>
        : <ReadOnly host={host} onMessage={policy?.agent_send === false ? undefined : () => view.select("text")} />}
    </>;
  }

  return (
    <p className={styles.note} role="status">
      {screen.state === "error" ? `Could not read its screen: ${screen.problem}` : "Reading its screen…"}
    </p>
  );
}
