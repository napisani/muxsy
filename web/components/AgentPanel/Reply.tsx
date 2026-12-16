import { useState, type FormEvent } from "react";
import { deliveryBusy, type Delivery } from "../../model/delivery.ts";
import { useAnnotationDraft } from "../Annotations/draftContext.ts";
import { PromptInput } from "../PromptInput/PromptInput.tsx";
import styles from "./AgentPanel.module.css";
import { useAnswer } from "./useAnswer.ts";

function replyStatus(reply: Delivery, explainAnnotations: boolean): string | undefined {
  switch (reply.state) {
    case "idle":
      return explainAnnotations ? "Answers are sent without annotations. Annotations stay in your next-message draft." : undefined;
    case "pending":
    case "done":
      return reply.note;
    case "failed":
      return reply.problem;
    case "sending":
      return "Sending…";
  }
}

// Reply is the box a person types an answer or a message into. It starts one
// line tall and grows with what is typed. Enter sends and Shift and Enter
// starts a new line, as pi's editor does.
export function Reply({ address, kind, waiting, hash }: { address: string; kind: string; waiting: boolean; hash?: string }) {
  const [answer, setAnswer] = useState("");
  const { delivery: answerState, submit } = useAnswer(address, hash);
  const draft = useAnnotationDraft(address);
  const text = waiting ? answer : draft.text;
  const reply = waiting ? answerState : draft.delivery;
  const sending = deliveryBusy(reply);
  const ready = Boolean(text.trim()) || (!waiting && draft.annotations.length > 0);

  async function go(event: FormEvent) {
    event.preventDefault();
    if (!ready || sending) {
      return;
    }
    if (!waiting) {
      await draft.send();
    } else if (await submit(answer)) {
      setAnswer("");
    }
  }

  const id = `reply-${address}`;
  const status = replyStatus(reply, waiting && draft.annotations.length > 0);
  const helperId = status ? `${id}-helper` : undefined;
  return (
    <form className={styles.reply} onSubmit={go}>
      <label className="visually-hidden" htmlFor={id}>{waiting ? `Answer ${kind}` : `Message ${kind}`}</label>
      <PromptInput
        id={id}
        className={styles.input}
        rows={1}
        placeholder={waiting ? "Type your answer" : `Message ${kind}`}
        describedBy={helperId}
        value={text}
        onChange={waiting ? setAnswer : draft.editText}
        readOnly={sending}
        target={waiting || sending ? undefined : { agent: address }}
        enterKeyHint="send"
      />
      <div className={styles.replyBar}>
        {helperId ? (
          <p id={helperId} className={reply.state === "failed" ? styles.problem : styles.helper} role="status">
            {status}
          </p>
        ) : null}
        <button type="submit" className={styles.send} disabled={sending || !ready}>
          {waiting ? "Answer" : "Send"}
        </button>
      </div>
    </form>
  );
}
