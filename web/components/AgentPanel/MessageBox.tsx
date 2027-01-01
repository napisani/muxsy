import type { Agent } from "../../api/contracts.ts";
import { href } from "../../app/route-fragment.ts";
import { AgentState, asking } from "../../model/present.ts";
import { Queue } from "../Queue/Queue.tsx";
import styles from "./AgentPanel.module.css";
import { Reply } from "./Reply.tsx";
import { useCanWrite } from "./useCanWrite.ts";

/** Where a person writes to an agent: what is queued for it, then the box, or why there is none. */
export function MessageBox({
  address,
  agent,
  question,
}: {
  address: string;
  agent: Agent;
  /** What its screen asks, where the box is under it. Without one an agent that asks something is answered on its own page. */
  question?: { hash?: string; text?: string };
}) {
  const waiting = asking(agent);
  const can = useCanWrite(agent);

  if (waiting && !question) {
    return (
      <>
        <Queue address={address} />
        <p className={styles.elsewhere} data-elsewhere>
          <span>Answer before sending annotations.</span>
          <a href={href("inbox", address)}>Answer agent</a>
        </p>
      </>
    );
  }

  return (
    <>
      <Queue address={address} />
      {(waiting ? can.answer : can.message) ? (
        <Reply
          address={address}
          agent={agent}
          waiting={waiting}
          hash={question?.hash}
          waitingPane={question?.text}
        />
      ) : (
        <p className={styles.note}>{whyNot(agent, waiting)}</p>
      )}
    </>
  );
}

function whyNot(agent: Agent, waiting: boolean) {
  if (agent.state === AgentState.exited) {
    return "This agent exited and cannot receive new messages.";
  }

  return waiting
    ? "Answering is disabled on this host."
    : "Messaging is disabled on this host.";
}
