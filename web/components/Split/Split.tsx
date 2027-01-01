import type { FocusEventHandler, ReactNode, Ref, UIEventHandler } from "react";
import { DESKTOP, TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import { ResizeHandle } from "../ResizeHandle/ResizeHandle.tsx";
import { useResizable } from "../ResizeHandle/useResizable.ts";
import { Sheet } from "../Sheet/Sheet.tsx";
import styles from "./Split.module.css";
import { useChoice } from "../../hooks/useChoice.ts";
import { listHidden, listWidth } from "../../model/choices.ts";

export const LIST_ID = "list-pane";

const limitsOf = (container: number, rem: number) => {
  const max = Math.floor(container / 2);

  return {
    min: Math.min(14 * rem, max),
    max,
    initial: Math.min(Math.max(18 * rem, container * 0.24), 26 * rem),
  };
};

type Props = {
  list: ReactNode;
  /** What is open, or nothing. */
  detail: ReactNode | null;
  /** Names what is open. */
  label: string;
  listLabel: string;
  /** Whether what is open offers to bring a hidden list back; without that the list always shows. */
  hideable?: boolean;
  /** What is open has a list of its own, so both show only on a desktop screen. */
  crowded?: boolean;
  /** On a small screen what is open rises over the list as a sheet, or takes the whole page. */
  compact: { as: "sheet"; onClose: () => void } | { as: "page" };
  listRef?: Ref<HTMLElement>;
  detailRef?: Ref<HTMLElement>;
  onListScroll?: UIEventHandler;
  onDetailFocus?: FocusEventHandler;
};

/** A list beside what is open in it, with a handle between them. */
export function Split({
  list,
  detail,
  label,
  listLabel,
  hideable = false,
  crowded = false,
  compact,
  listRef,
  detailRef,
  onListScroll,
  onDetailFocus,
}: Props) {
  const roomy = useMediaQuery(TABLET);
  const desktop = useMediaQuery(DESKTOP);
  const { value: hidden } = useChoice(listHidden);
  const { value: saved, choose: resize } = useChoice(listWidth);

  const beside = (crowded ? desktop : roomy) && !(hidden && hideable && detail);

  const { container, width, handle } = useResizable({
    active: beside,
    limitsOf,
    saved,
    onSettle: resize,
  });

  const sheet = !roomy && compact.as === "sheet";
  const covered = !beside && !sheet && Boolean(detail);

  return (
    <div
      ref={container}
      className={styles.split}
      style={{
        gridTemplateColumns: beside
          ? `${width}px auto minmax(0, 1fr)`
          : undefined,
      }}
    >
      <section
        id={LIST_ID}
        ref={listRef}
        className={styles.list}
        aria-label={listLabel}
        tabIndex={-1}
        hidden={covered}
        onScroll={onListScroll}
      >
        {list}
      </section>
      {beside ? (
        <ResizeHandle
          label={listLabel}
          controls={LIST_ID}
          width={width}
          handle={handle}
        />
      ) : null}
      {detail && !sheet ? (
        <section
          key="detail"
          ref={detailRef}
          className={styles.detail}
          aria-label={label}
          tabIndex={-1}
          onFocus={onDetailFocus}
        >
          {detail}
        </section>
      ) : null}
      {detail && compact.as === "sheet" && sheet ? (
        <Sheet label={label} onClose={compact.onClose}>
          {detail}
        </Sheet>
      ) : null}
    </div>
  );
}
