import {
  Row,
  anchorDiff,
  lineNumber,
  rowEvents,
  sourceHref,
  sourceStyles,
  useCodeMarkup,
  useLineSelection,
  useMediaQuery,
  editedWords,
  pairLines,
  type FileChange,
  type Gutters,
  type Line,
  type Markup,
  type PairedLine,
  type Session,
  type SessionChanges,
  type SourceTarget,
} from "@muxsy/sdk";
import { Fragment, useMemo, useRef, type ReactNode } from "react";
import styles from "./shell.module.css";
import type { Place, Walkthrough } from "./walkthrough.ts";

export type Review = {
  tour: Walkthrough;
  session: Session;
  pane: string;
  target: SourceTarget;
  base: SessionChanges;
  files: readonly FileChange[];
};

export type Section = { heading?: string; lines: readonly Line[] };

/** Marks lines of one section, by index, and draws `card` under the last. */
export type Mark = Place & { card?: ReactNode };

type RowsProps = {
  section: Section;
  hunk: number;
  marks: readonly Mark[];
  split: boolean;
  gutters: Gutters;
  markup: Markup;
};

function SectionRows({
  section: { heading, lines },
  hunk,
  marks,
  split,
  gutters,
  markup,
}: RowsProps) {
  // A hunk that only adds has nothing to show on the other side.
  const sides = split && lines.some(({ kind }) => kind === "deleted");

  const rows = sides
    ? pairLines(lines)
    : lines.map((line, index): PairedLine => ({ after: line, at: [index] }));

  return (
    <section>
      {heading ? <h3 className={sourceStyles.hunk}>{heading}</h3> : null}
      {rows.map(({ before, after, at }) => {
        // A range spans the other side's lines too, which the note is not about.
        const noted = (["before", "after"] as const).filter((side) =>
          marks.some(
            (mark) =>
              mark.side === side &&
              at.some(
                (index) =>
                  index >= mark.first &&
                  index <= mark.last &&
                  lines[index]?.[side] !== undefined,
              ),
          ),
        );

        return (
          <Fragment key={at[0]}>
            <div
              className={noted.length ? styles.noted : undefined}
              data-side={sides && noted.length === 1 ? noted[0] : undefined}
            >
              {sides ? (
                <div className={sourceStyles.pair}>
                  <Row
                    line={before}
                    side="before"
                    hunk={hunk}
                    gutters={gutters}
                    markup={markup}
                  />
                  <Row
                    line={after}
                    side="after"
                    hunk={hunk}
                    gutters={gutters}
                    markup={markup}
                  />
                </div>
              ) : (
                <Row
                  line={after}
                  side="unified"
                  hunk={hunk}
                  gutters={gutters}
                  markup={markup}
                />
              )}
            </div>
            {marks.map(({ last, card }, index) =>
              card && at.includes(last) ? (
                <Fragment key={index}>{card}</Fragment>
              ) : null,
            )}
          </Fragment>
        );
      })}
    </section>
  );
}

/**
 * Lines of one changed file with notes under the lines they are about. Selecting lines starts a note to the agent.
 * Keep `sections` stable between renders: a new array colors the code again.
 */
export function NotedLines({
  review: { base, target },
  file,
  sections,
  marks,
  split,
}: {
  review: Review;
  file: FileChange;
  sections: readonly Section[];
  marks: readonly Mark[];
  split: boolean;
}) {
  const scroll = useRef<HTMLDivElement>(null);
  const touch = useMediaQuery("(pointer: coarse), (width < 50rem)");
  const { markup } = useCodeMarkup(file.path, sections, false);
  const words = useMemo(() => editedWords(sections), [sections]);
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
      anchorDiff(checkout, sections[first.hunk]?.lines ?? [], first, last),
    canExtend: (first) =>
      Boolean(
        sections[first.hunk]?.lines.some((line) => {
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
        {sections.map((section, index) => (
          <SectionRows
            key={index}
            section={section}
            hunk={index}
            marks={marks.filter((mark) => mark.hunk === index)}
            split={split}
            gutters={gutters}
            markup={{ ...markup, words }}
          />
        ))}
      </div>
    </div>
  );
}
