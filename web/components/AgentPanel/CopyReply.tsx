import { Effect } from "effect";
import { useState, type ReactNode } from "react";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { copyText } from "../../model/clipboard.ts";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./AgentPanel.module.css";

/** Copies a reply as the agent wrote it, in Markdown, beside when it came. Mount it anew for another reply. */
export function CopyReply({
  text,
  children,
}: {
  text: string;
  children?: ReactNode;
}) {
  const run = useRunEffect();
  const [said, setSaid] = useState("");

  return (
    <div className={styles.copy}>
      <button
        type="button"
        onClick={() =>
          run(
            copyText(text).pipe(
              Effect.match({
                onSuccess: () => setSaid("Copied"),
                onFailure: () =>
                  setSaid("The browser refused. Select the text to copy it."),
              }),
            ),
          )
        }
      >
        <Icon name={said === "Copied" ? "check" : "copy"} size="sm" />
        Copy<span className="visually-hidden"> reply</span>
      </button>
      {children}
      <span role="status">{said}</span>
    </div>
  );
}
