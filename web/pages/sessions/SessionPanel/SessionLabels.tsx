import { useState } from "react";
import type { Session } from "../../../api/contracts.ts";
import { Icon } from "../../../components/Icon/Icon.tsx";
import styles from "./SessionActions.module.css";

/** The session's labels, which the lists filter and group by. */
export function SessionLabels({
  session,
  busy,
  onSet,
}: {
  session: Session;
  busy: boolean;
  /** Sets key=value, or removes the key with key=. */
  onSet: (label: string) => void;
}) {
  const [draft, setDraft] = useState("");
  const labels = Object.entries(session.labels ?? {}).toSorted();

  return (
    <div className={styles.labels} role="group" aria-label="Labels">
      {labels.map(([key, value]) => (
        <button
          key={key}
          type="button"
          disabled={busy}
          aria-label={`Remove label ${key}=${value}`}
          onClick={() => onSet(`${key}=`)}
        >
          {key}={value} <Icon name="close" size="sm" />
        </button>
      ))}
      <form
        onSubmit={(event) => {
          event.preventDefault();

          if (draft.includes("=")) {
            onSet(draft.trim());
            setDraft("");
          }
        }}
      >
        <input
          aria-label="New label"
          placeholder="key=value"
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
        />
        <button type="submit" disabled={busy || !draft.includes("=")}>
          Add label
        </button>
      </form>
    </div>
  );
}
