import {
  DiffRows,
  anchorDiff,
  editedWords,
  lineNumber,
  noteLines,
  rowEvents,
  sourceHref,
  sourceStyles,
  useCodeMarkup,
  useLineSelection,
  useMediaQuery,
  type DiffPlace,
  type FileChange,
  type Line,
  type Session,
  type SessionChanges,
  type SourceTarget,
} from "@muxsy/sdk";
import { useMemo, useRef } from "react";
import styles from "./shell.module.css";
import type { Walkthrough } from "./walkthrough.ts";

export type Review = {
  tour: Walkthrough;
  session: Session;
  pane: string;
  target: SourceTarget;
  base: SessionChanges;
  files: readonly FileChange[];
};

/**
 * The lines a note is about, marked, with those around them. Selecting lines starts a note to the agent.
 * Keep `hunks` stable between renders: a new array colors the code again.
 */
export function NotedLines({
  review: { base, target },
  file,
  hunks,
  place,
  split,
}: {
  review: Review;
  file: FileChange;
  hunks: readonly { lines: readonly Line[] }[];
  place: DiffPlace;
  split: boolean;
}) {
  const scroll = useRef<HTMLDivElement>(null);
  const touch = useMediaQuery("(pointer: coarse), (width < 50rem)");
  const { markup } = useCodeMarkup(file.path, hunks, false);
  const words = useMemo(() => editedWords(hunks), [hunks]);
  const notes = useMemo(() => noteLines(hunks, [{ place }]), [hunks, place]);
  const { key, before, after, published } = base.review;
  const range = { before, after, published };

  const checkout = {
    root: base.root,
    reviewKey: key,
    href: sourceHref("changes", target),
    range,
    path: file.path,
    previousPath: file.previous_path,
  };

  const { gutters, events, prompt } = useLineSelection({
    scroll,
    annotating: !touch,
    range,
    makeAnchor: (first, last) =>
      anchorDiff(checkout, hunks[first.hunk]?.lines ?? [], first, last),
    canExtend: (first) =>
      Boolean(
        hunks[first.hunk]?.lines.some((line) => {
          const number = lineNumber(line, first.side);

          return number !== undefined && number !== first.number;
        }),
      ),
  });

  return (
    <div
      ref={scroll}
      className={styles.lines}
      data-selecting={gutters.enabled}
      {...rowEvents(events)}
    >
      {prompt}
      <div className={sourceStyles.patchRows} data-wrap="true">
        {hunks.map(({ lines }, index) => (
          <DiffRows
            key={index}
            lines={lines}
            // An excerpt that only adds has nothing to show on the other side.
            split={split && lines.some(({ kind }) => kind === "deleted")}
            hunk={index}
            gutters={gutters}
            markup={{ ...markup, words }}
            notes={notes}
          />
        ))}
      </div>
    </div>
  );
}
