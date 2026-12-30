import type { SourceTarget } from "../../app/route.ts";
import type { ReactNode } from "react";
import type { Agent } from "../../api/contracts.ts";
import { useAgentScreen } from "../../hooks/useAgentScreen.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import {
  hostCapabilities,
  streamsTerminals,
} from "../../model/capabilities.ts";
import { screenText } from "../../model/screen.ts";
import { AgentState, asking, hostOf, stateText } from "../../model/present.ts";
import { AnnotationWorkspace } from "../Annotations/AnnotationWorkspace.tsx";
import { StateIcon } from "../StateIcon/StateIcon.tsx";
import { ReadOnly } from "../Screen/ReadOnly.tsx";
import { Screen } from "../Screen/Screen.tsx";
import { LiveTerminal } from "../Terminal/LiveTerminal.tsx";
import styles from "./AgentPanel.module.css";
import { Conversation, type AfterTurn } from "../Conversation/Conversation.tsx";
import { WorkingNote } from "../Conversation/WorkingNote.tsx";
import { LastReply } from "./LastReply.tsx";
import { Reply } from "./Reply.tsx";
import { Queue } from "../Queue/Queue.tsx";
import { WidgetBeside } from "../../extensions/Widgets/WidgetBeside.tsx";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { useAgentView, type AgentViewSurface } from "./useAgentView.ts";
import { useLastReply } from "./useLastReply.ts";

// Choice is one of the agents beside this one, which the panel switches to.
export type Choice = { agent: Agent; label: string };

type ChatProps = {
  agent: Agent;
  address: string;
  name: string;
  surface: AgentViewSurface;
  session?: string;
};

/** The chat with one agent: its conversation and message box, or its terminal, as the session has it. */
function Chat({
  agent,
  address,
  name,
  surface,
  session,
  sharesDraft = false,
  after,
}: ChatProps & {
  /** What to draw under each turn of the conversation. */
  after?: AfterTurn;
  /** Set where an AnnotationWorkspace around the chat already shows the agent's draft. */
  sharesDraft?: boolean;
}) {
  const daemon = useDaemon();
  const view = useAgentView(surface, session);
  const { mode } = view;
  const waiting = asking(agent);
  const host = hostOf(agent.host);
  const policy = hostCapabilities(daemon.list, host);
  const live = streamsTerminals(daemon, host);

  const screen = useAgentScreen(
    address,
    mode === "terminal" ? !live : waiting,
    agent.since,
  );

  return (
    <>
      <FeedbackDetails
        host={host}
        agent={agent.id}
        pane={agent.pane}
        mode={mode}
        agentState={agent.state}
        agentKind={agent.kind}
        liveTerminal={mode === "terminal" && live}
      />
      {mode === "terminal" ? (
        <TerminalView
          live={live}
          host={host}
          pane={agent.pane}
          screen={screen}
          label={`${agent.kind} in ${name}`}
          waiting={waiting}
          policy={policy}
          view={view}
        />
      ) : (
        <TextView
          after={after}
          terminal={() => view.select("terminal")}
          agent={agent}
          address={address}
          session={session}
          sharesDraft={sharesDraft}
          waiting={waiting}
          screen={screen}
          policy={policy}
        />
      )}
    </>
  );
}

/** The chat beside another view of its session. */
export function ChatAlongside({ id, ...chat }: ChatProps & { id: string }) {
  return (
    <aside id={id} className={styles.body} aria-label="Chat">
      <Chat {...chat} sharesDraft />
    </aside>
  );
}

/** The chat with one agent, with what switches to those around it and the session's newest widget beside it. */
export function AgentPanel({
  agent,
  address,
  name,
  surface,
  choices = [],
  onPick,
  source,
  panes,
}: {
  agent: Agent;
  address: string;
  name: string;
  surface: AgentViewSurface;
  choices?: readonly Choice[];
  onPick?: (id: string) => void;
  source?: SourceTarget;
  /** Switches to the other panes of the agent's window. */
  panes?: ReactNode;
}) {
  return (
    <>
      {panes}
      {choices.length > 1 ? (
        <div className={styles.switcher} role="group" aria-label="Agents here">
          {choices.map((choice) => (
            <button
              key={choice.agent.id}
              type="button"
              aria-pressed={choice.agent.id === agent.id}
              onClick={() => onPick?.(choice.agent.id)}
            >
              <StateIcon agent={choice.agent} />
              {choice.label}
            </button>
          ))}
        </div>
      ) : null}
      <div className={styles.body}>
        <WidgetBeside agent={agent} address={address} source={source}>
          {(after) => (
            <Chat
              agent={agent}
              address={address}
              name={name}
              surface={surface}
              session={source?.session}
              after={after}
            />
          )}
        </WidgetBeside>
      </div>
    </>
  );
}

function TextView({
  after,
  agent,
  address,
  session,
  waiting,
  screen,
  policy,
  terminal,
  sharesDraft,
}: {
  terminal: () => void;
  after?: AfterTurn;
  agent: Agent;
  address: string;
  session?: string;
  sharesDraft: boolean;
  waiting: boolean;
  screen: ReturnType<typeof useAgentScreen>;
  policy: ReturnType<typeof hostCapabilities>;
}) {
  const exited = agent.state === AgentState.exited;
  const canAnnotate = !exited && policy?.agent_send !== false;
  const canReply = waiting ? policy?.agent_answer !== false : canAnnotate;
  const hash = screen.state === "ready" ? screen.data.hash : undefined;

  const waitingPane =
    waiting && screen.state === "ready"
      ? screenText(screen.data.lines)
      : undefined;

  let unavailable = waiting
    ? "Answering is disabled on this host."
    : "Messaging is disabled on this host.";

  if (exited) {
    unavailable = "This agent exited and cannot receive new messages.";
  }

  const composer = (
    <div className={styles.column}>
      <Queue address={address} />
      {canReply ? (
        <Reply
          address={address}
          agent={agent}
          waiting={waiting}
          hash={hash}
          waitingPane={waitingPane}
        />
      ) : (
        <p className={styles.note}>{unavailable}</p>
      )}
    </div>
  );

  const conversation = (
    <Conversation
      key={address}
      address={address}
      agent={agent}
      annotates={canAnnotate}
      waitingPane={waitingPane}
      after={after}
      empty={<NothingYet agent={agent} />}
      instead={(problem) => (
        <OnlyLastReply
          problem={problem}
          agent={agent}
          address={address}
          annotates={canAnnotate}
          terminal={terminal}
          waitingPane={waitingPane}
        />
      )}
    />
  );

  return sharesDraft ? (
    <>
      {conversation}
      {composer}
    </>
  ) : (
    <AnnotationWorkspace
      address={address}
      session={session}
      composer={composer}
    >
      {conversation}
    </AnnotationWorkspace>
  );
}

/** Stands in for a conversation muxsy cannot read, saying why. */
function OnlyLastReply({
  problem,
  agent,
  address,
  annotates,
  terminal,
  waitingPane,
}: {
  problem: string;
  agent: Agent;
  address: string;
  annotates: boolean;
  terminal: () => void;
  waitingPane?: string;
}) {
  const { reply, retry } = useLastReply(address, true);

  return (
    <>
      <p className={styles.only} role="note">
        Only the last reply: {problem}
      </p>
      <LastReply
        address={annotates ? address : undefined}
        text={reply.state === "ready" ? reply.data : ""}
        empty={
          <ReplyNote
            state={reply.state}
            agent={agent}
            retry={retry}
            terminal={terminal}
          />
        }
        waitingPane={waitingPane}
        working={
          agent.state === AgentState.working ? (
            <WorkingNote agent={agent} />
          ) : undefined
        }
      />
    </>
  );
}

/** What the agent is doing before it has said anything: thinking, idle, or asking. */
function NothingYet({ agent }: { agent: Agent }) {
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

function ReplyNote({
  state,
  agent,
  retry,
  terminal,
}: {
  state: string;
  agent: Agent;
  retry: () => void;
  terminal: () => void;
}) {
  if (state === "loading") {
    return <p className={styles.note}>Reading its last reply…</p>;
  }

  if (state === "error") {
    return (
      <div className={styles.review}>
        <span role="status">Could not read its last reply.</span>
        <button type="button" onClick={retry}>
          Retry
        </button>
        <button type="button" onClick={terminal}>
          Terminal
        </button>
      </div>
    );
  }

  return <NothingYet agent={agent} />;
}

// TerminalView is the pane live where it streams, else its polled screen.
function TerminalView({
  live,
  host,
  pane,
  screen,
  label,
  waiting,
  policy,
  view,
}: {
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
    return (
      <LiveTerminal host={host} pane={pane} label={`${label}'s terminal`} />
    );
  }

  if (screen.state === "ready") {
    return (
      <>
        <Screen lines={screen.data.lines} label={`${label}'s screen`} />
        {waiting && policy?.agent_answer !== false ? (
          <button
            className={styles.answerLink}
            type="button"
            onClick={() => view.select("text")}
          >
            Answer in Text
          </button>
        ) : (
          <ReadOnly
            host={host}
            onMessage={
              policy?.agent_send === false
                ? undefined
                : () => view.select("text")
            }
          />
        )}
      </>
    );
  }

  return (
    <p className={styles.note} role="status">
      {screen.state === "error"
        ? `Could not read its screen: ${screen.problem}`
        : "Reading its screen…"}
    </p>
  );
}
