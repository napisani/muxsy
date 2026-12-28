import {
  resolveSource,
  useAnnotationDrafts,
  useDaemon,
  useQueue,
  type SourceTarget,
} from "@muxsy/sdk";
import { useId, useState } from "react";
import { request } from "./request.ts";
import styles from "./shell.module.css";

type AskProps = { target: SourceTarget };

/** Queues a request for a walkthrough with the agent in this pane, on what the person names or else its current changes. */
export function AskForm({ target: { session, pane, fromAgent } }: AskProps) {
  const { list } = useDaemon();
  const { drafts } = useAnnotationDrafts();

  const source = resolveSource(
    { view: "extension", selected: session, pane, fromAgent },
    list,
    drafts,
  );

  const address =
    source.kind === "ready" &&
    source.recipient.kind !== "none" &&
    source.recipient.kind !== "readOnly"
      ? source.recipient.address
      : undefined;

  if (!address) {
    return (
      <p className={styles.stale}>
        No agent in this pane can take the request.
      </p>
    );
  }

  return <Request key={address} address={address} />;
}

type Receipt =
  | { state: "idle" | "sending" }
  | { state: "accepted"; id: string }
  | { state: "failed"; problem: string };

/** This form's own request, else one asked from another tab or before a reload. */
function pendingRequest(queue: ReturnType<typeof useQueue>, receipt: Receipt) {
  return (
    queue.find(({ id }) => receipt.state === "accepted" && id === receipt.id) ??
    queue.findLast(
      ({ via, state }) =>
        via === "Guide" && (receipt.state === "idle" || state !== "dropped"),
    )
  );
}

function Request({ address }: { address: string }) {
  const id = useId();
  const [topic, setTopic] = useState("");
  const [receipt, setReceipt] = useState<Receipt>({ state: "idle" });
  const { post } = useAnnotationDrafts();
  const queue = useQueue(address);

  const send = pendingRequest(queue, receipt);
  const sending = receipt.state === "sending";

  const waiting =
    send?.state === "queued" ||
    send?.state === "held" ||
    send?.state === "submitting";

  const disabled = sending || waiting || send?.state === "indeterminate";

  let status = "";

  if (sending) {
    status = "Sending request…";
  } else if (waiting) {
    status = "Walkthrough request queued.";
  } else if (send?.state === "dropped") {
    status = `Request not sent. ${send.reason ?? ""}`;
  } else if (send?.state === "indeterminate") {
    status = "Delivery uncertain. Check the agent before asking again.";
  } else if (receipt.state === "failed") {
    status = `Could not confirm the request: ${receipt.problem}. Check the agent before asking again.`;
  } else if (receipt.state === "accepted") {
    status = "Walkthrough request sent to Muxsy.";
  }

  return (
    <form
      className={styles.ask}
      onSubmit={(event) => {
        event.preventDefault();

        if (disabled) {
          return;
        }

        setReceipt({ state: "sending" });
        post(
          address,
          request(topic.trim()),
          { via: "Guide" },
          (problem, accepted) => {
            if (accepted) {
              setReceipt({ state: "accepted", id: accepted.id });
            } else {
              setReceipt({
                state: "failed",
                problem: problem ?? "No response",
              });
            }
          },
        );
      }}
    >
      <label htmlFor={id}>What to cover (optional)</label>
      <textarea
        id={id}
        rows={2}
        readOnly={sending}
        value={topic}
        placeholder="Everything in the current changes"
        onChange={(event) => setTopic(event.target.value)}
        onKeyDown={(event) => {
          if (
            event.key === "Enter" &&
            !event.shiftKey &&
            !event.nativeEvent.isComposing
          ) {
            event.preventDefault();
            event.currentTarget.form?.requestSubmit();
          }
        }}
      />
      <button
        type="submit"
        className={`${styles.button} ${styles.go}`}
        disabled={disabled}
      >
        {receipt.state === "accepted" && !disabled
          ? "Ask again"
          : "Ask for walkthrough"}
      </button>
      <p role="status">{status}</p>
    </form>
  );
}

/** The same request from the toolbar, once there is a walkthrough to read. */
export function AskAgain({ target }: AskProps) {
  const id = useId();

  return (
    <>
      <button type="button" popoverTarget={id}>
        New walkthrough
      </button>
      <div id={id} popover="auto" className={styles.askAgain}>
        <AskForm target={target} />
      </div>
    </>
  );
}
