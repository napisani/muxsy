import { useAtomRef } from "@effect/atom-react";
import type { Send } from "../../api/contracts.ts";
import { useNow } from "../../hooks/useNow.ts";
import { elapsed, qualified } from "../../model/present.ts";
import { describeQueued } from "../../model/queue.ts";
import { useAnnotationDrafts } from "../Annotations/draftContext.ts";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./Queue.module.css";
import { useQueue } from "./useQueue.ts";

/** The messages an agent has yet to take, above its message box. */
export function Queue({ address }: { address: string }) {
  return (
    <Messages
      address={address}
      sends={useQueue(address)}
      label="Queued messages"
    />
  );
}

/** What never reached agents that have since left the pane, so its text is not lost. */
export function Undelivered({
  host,
  pane,
  except,
}: {
  host?: string;
  pane: string;
  except?: string;
}) {
  const { queue } = useAnnotationDrafts();

  return [...useAtomRef(queue.state)].map(([address, sends]) => {
    const here =
      address !== except &&
      address === qualified(host, address.slice(address.lastIndexOf("/") + 1));

    return (
      <Messages
        key={address}
        address={address}
        label={`Undelivered to ${address}`}
        sends={
          here
            ? sends.filter(
                (send) => send.state === "dropped" && send.pane === pane,
              )
            : []
        }
      />
    );
  });
}

function Messages({
  address,
  sends,
  label,
}: {
  address: string;
  sends: readonly Send[];
  label: string;
}) {
  const now = useNow("seconds");
  const { unsend, reopen } = useAnnotationDrafts();

  return sends.length ? (
    <ul className={styles.queue} aria-label={label}>
      {sends.map((send) => {
        const { source, status, problem, removable, editable, dismissible } =
          describeQueued(send);

        return (
          <li key={send.id} className={styles.message} data-problem={problem}>
            <div className={styles.text}>
              <p className={styles.body}>
                {source ? <b>{source}</b> : null} {send.message}
              </p>
              <p className={styles.status}>
                {status}
                {now &&
                send.created &&
                (send.state === "held" || send.state === "queued")
                  ? ` · queued ${elapsed(send.created, now)}`
                  : null}
              </p>
            </div>
            {editable ? (
              <button type="button" onClick={() => reopen(address, send)}>
                Edit
              </button>
            ) : null}
            {dismissible ? (
              <button type="button" onClick={() => unsend(address, send.id)}>
                Dismiss
              </button>
            ) : null}
            {removable ? (
              <button
                type="button"
                aria-label="Remove message"
                title="Remove message"
                onClick={() => unsend(address, send.id)}
              >
                <Icon name="close" size="sm" />
              </button>
            ) : null}
          </li>
        );
      })}
    </ul>
  ) : null;
}
