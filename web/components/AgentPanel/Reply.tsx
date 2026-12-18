import type { Agent } from "../../api/contracts.ts";
import { deliveryBusy, type Delivery } from "../../model/delivery.ts";
import { useAnnotationDraft } from "../Annotations/draftContext.ts";
import { PromptInput } from "../PromptInput/PromptInput.tsx";
import styles from "./AgentPanel.module.css";

function messageStatus(reply: Delivery) {
  switch (reply.state) {
    case "idle": return undefined;
    case "pending":
    case "done": return reply.note;
    case "failed": return reply.problem;
    case "sending": return "Sending…";
  }
}

type ReplyProps = { address: string; agent: Agent; waiting: boolean; hash?: string };

function useAnswerBox({ address, agent, waiting, hash }: ReplyProps, draft: ReturnType<typeof useAnnotationDraft>) {
  const { answers } = draft;
  const key = JSON.stringify([address, agent.session, agent.pane, agent.pid]);
  const question = JSON.stringify([agent.since, agent.state, hash]);
  const answer = answers.drafts.get(key);
  const text = answer?.text ?? "";
  const sending = answer?.state === "sending";
  const review = Boolean(text) && !sending && (!waiting || answer?.state === "failed" || (hash && answer?.question !== question));
  const note = answer?.note ?? (review ? "Question changed. Review your previous answer." : undefined);
  const edit = (value: string) => answers.edit(key, question, value);

  return {
    text, review, note, edit,
    failed: answer?.state === "failed",
    readOnly: sending || !hash || Boolean(review),
    submit: () => answers.submit(key, address, question, hash ?? ""),
    editMessage: (value: string) => {
      if (answer?.state === "done") {
        edit("");
      }

      draft.editText(value);
    },
  };
}

function AnswerReview({ box, waiting, hash }: { box: ReturnType<typeof useAnswerBox>; waiting: boolean; hash?: string }) {
  return <div className={styles.review}>
    {waiting
      ? <button type="button" disabled={!hash} onClick={() => box.edit(box.text)}>Reuse answer</button>
      : <details><summary>Previous answer</summary><p>{box.text}</p></details>}
    <button type="button" onClick={() => box.edit("")}>Discard answer</button>
  </div>;
}

export function Reply(props: ReplyProps) {
  const { address, agent, waiting, hash } = props;
  const draft = useAnnotationDraft(address);
  const box = useAnswerBox(props, draft);
  const text = waiting ? box.text : draft.text;
  const readOnly = waiting ? box.readOnly : deliveryBusy(draft.delivery);
  const ready = !readOnly && (text.trim() || (!waiting && draft.annotations.length > 0));
  const id = `reply-${address}`;
  const annotations = draft.annotations.length ? "Answers are sent without annotations. Annotations stay in your next-message draft." : undefined;
  const status = [box.note, waiting ? annotations : messageStatus(draft.delivery)].filter(Boolean).join(" ");
  const failed = box.failed || (!waiting && draft.delivery.state === "failed");

  return (
    <form className={styles.reply} onSubmit={(event) => {
      event.preventDefault();

      if (ready) {
        if (waiting) {
          box.submit();
        } else {
          draft.send();
        }
      }
    }}>
      {box.review ? <AnswerReview box={box} waiting={waiting} hash={hash} /> : null}
      <label className="visually-hidden" htmlFor={id}>{waiting ? `Answer ${agent.kind}` : `Message ${agent.kind}`}</label>
      <PromptInput
        key={String(waiting)}
        id={id}
        className={styles.input}
        rows={1}
        placeholder={waiting ? "Type your answer" : `Message ${agent.kind}`}
        describedBy={status ? `${id}-helper` : undefined}
        value={text}
        onChange={waiting ? box.edit : box.editMessage}
        readOnly={readOnly}
        target={waiting || readOnly ? undefined : { agent: address }}
        enterKeyHint="send"
      />
      <div className={styles.replyBar}>
        <p id={`${id}-helper`} className={failed ? styles.problem : styles.helper} role="status" aria-atomic="true">
          {status ? `${address}: ${status}` : null}
        </p>
        <button type="submit" className={styles.send} disabled={!ready}>
          {waiting ? "Answer" : "Send"}
        </button>
      </div>
    </form>
  );
}
