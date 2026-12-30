import { useMemo, type ReactNode } from "react";
import { usePinnedScroll } from "../../hooks/usePinnedScroll.ts";
import { Passage } from "../Passage/Passage.tsx";
import { JumpToLatest } from "../Screen/JumpToLatest.tsx";
import styles from "./AgentPanel.module.css";
import { CopyReply } from "./CopyReply.tsx";
import { WaitingPane } from "./WaitingPane.tsx";
import { TextAnnotation } from "./TextAnnotation.tsx";

export function LastReply({
  text,
  empty,
  waitingPane,
  working,
  address,
}: {
  text: string;
  empty: ReactNode;
  waitingPane?: string;
  /** Says that the agent is on its next reply. */
  working?: ReactNode;
  address?: string;
}) {
  const { ref, onScroll, away, toEnd, jumpTo } = usePinnedScroll<
    HTMLDivElement,
    string
  >(`${text}\n${waitingPane ?? ""}`);

  const passages = useMemo(() => new Map([["last", text]]), [text]);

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
        {text ? <Passage id="last" text={text} /> : empty}
        {text ? <CopyReply key={text} text={text} /> : null}
        {text ? working : null}
        <WaitingPane text={waitingPane} />
      </div>
      {away ? <JumpToLatest onJump={toEnd} /> : null}
      {address ? (
        <TextAnnotation
          address={address}
          passages={passages}
          region={ref}
          onJump={jumpTo}
        />
      ) : null}
    </section>
  );
}
