import { useState, type FormEvent } from "react";
import { deliveryBusy } from "../../model/delivery.ts";
import { useAnnotationDraft } from "../Annotations/draftContext.ts";
import { PromptInput } from "../PromptInput/PromptInput.tsx";
import styles from "./AgentPanel.module.css";
import { useAnswer } from "./useAnswer.ts";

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
  let helper = "Type / for skills. Enter sends; Shift and Enter starts a new line.";
  if (waiting) {
    helper = draft.annotations.length ? "Answers are sent without annotations. Annotations stay in your next-message draft." : "Enter answers what it asks; Shift and Enter starts a new line.";
  }
  return (
    <form className={styles.reply} onSubmit={go}>
      <label className="visually-hidden" htmlFor={id}>{waiting ? `Answer ${kind}` : `Message ${kind}`}</label>
      <PromptInput
        id={id}
        className={styles.input}
        rows={1}
        placeholder={waiting ? "Type your answer" : `Message ${kind}`}
        describedBy={`${id}-helper`}
        value={text}
        onChange={waiting ? setAnswer : draft.editText}
        readOnly={sending}
        target={waiting || sending ? undefined : { agent: address }}
        enterKeyHint="send"
      />
      <div className={styles.replyBar}>
        {reply.state === "idle"
          ? <p id={`${id}-helper`} className={styles.helper}>{helper}</p>
          : (
            <p id={`${id}-helper`} className={reply.state === "failed" ? styles.problem : styles.note} role="status">
              {reply.state === "done" || reply.state === "pending" ? reply.note : null}
              {reply.state === "failed" ? reply.problem : null}
              {reply.state === "sending" ? "Sending…" : null}
            </p>
          )}
        <button type="submit" className={styles.send} disabled={sending || !ready}>
          {waiting ? "Answer" : "Send"}
        </button>
      </div>
    </form>
  );
}
