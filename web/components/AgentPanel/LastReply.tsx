import { useRef, type ReactNode } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { usePinnedScroll } from "../../hooks/usePinnedScroll.ts";
import { JumpToLatest } from "../Screen/JumpToLatest.tsx";
import styles from "./AgentPanel.module.css";
import { TextAnnotation } from "./TextAnnotation.tsx";

export function LastReply({
  text,
  empty,
  waitingPane,
  address,
}: {
  text: string;
  empty: ReactNode;
  waitingPane?: string;
  address?: string;
}) {
  const { ref, onScroll, away, toEnd, jumpTo } = usePinnedScroll<
    HTMLDivElement,
    string
  >(`${text}\n${waitingPane ?? ""}`);

  const content = useRef<HTMLDivElement>(null);

  return (
    <section className={styles.lastReply} aria-label="Last reply">
      <div
        ref={ref}
        onScroll={onScroll}
        className={styles.markdown}
        role="region"
        aria-label="Reply text"
        tabIndex={0}
      >
        {text ? (
          <div ref={content} className={styles.passage}>
            <Markdown remarkPlugins={[remarkGfm]}>{text}</Markdown>
          </div>
        ) : (
          empty
        )}
        {waitingPane ? (
          <section className={styles.waitingPane} aria-label="Waiting pane">
            <h3>Waiting for your answer</h3>
            <p>{waitingPane}</p>
          </section>
        ) : null}
      </div>
      {away ? <JumpToLatest onJump={toEnd} /> : null}
      {address ? (
        <TextAnnotation
          address={address}
          text={text}
          content={content}
          region={ref}
          onJump={jumpTo}
        />
      ) : null}
    </section>
  );
}
