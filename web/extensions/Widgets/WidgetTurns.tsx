import type { ReactNode } from "react";
import type { Widget } from "../../api/contracts.ts";
import type { AfterTurn } from "../../components/Conversation/Conversation.tsx";
import { widgetsOfTurn } from "./turnWidgets.ts";
import { WidgetFrame } from "./WidgetFrame.tsx";
import styles from "./Widgets.module.css";

export function widgetTurns(
  inline: readonly Widget[],
  host: string,
  address: string,
  refresh: () => void,
): AfterTurn | undefined {
  if (inline.length === 0) {
    return undefined;
  }

  return (turn, next, openings) => {
    const steps = new Map<number, ReactNode>();
    const after: ReactNode[] = [];

    for (const item of widgetsOfTurn(inline, turn, next, openings)) {
      const frame = (
        <section
          key={item.id}
          className={styles.inline}
          aria-label={item.title}
        >
          <h3>{item.title}</h3>
          <WidgetFrame
            key={item.id + ":" + item.revision}
            item={item}
            host={host}
            address={address}
            refresh={refresh}
            fit
          />
        </section>
      );

      const index =
        turn.steps?.findIndex((step) => step.widget === item.id) ?? -1;

      if (index < 0) {
        after.push(frame);
      } else {
        steps.set(index, frame);
      }
    }

    return { steps, after };
  };
}
