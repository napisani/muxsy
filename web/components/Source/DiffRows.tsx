import { Fragment } from "react";
import type { Line } from "../../model/source/changeModel.ts";
import type { LineNotes } from "../../model/source/diffNotes.ts";
import { pairLines, type PairedLine } from "../../model/source/diffRead.ts";
import { Row, type Gutters, type Markup } from "./CodeLines.tsx";
import styles from "./Source.module.css";

const sides = ["before", "after"] as const;

/** Lines of one hunk, in one column or two, with the notes on them. */
export function DiffRows({
  lines,
  split,
  hunk,
  gutters,
  markup,
  notes,
}: {
  lines: readonly Line[];
  split: boolean;
  hunk: number;
  gutters: Gutters;
  markup: Markup;
  notes?: LineNotes;
}) {
  const rows = split
    ? pairLines(lines)
    : lines.map((line, at): PairedLine => ({ after: line, at: [at] }));

  return rows.map((row, index) => {
    const shared = { hunk, gutters, markup };

    const content = split ? (
      <div className={styles.pair}>
        <Row line={row.before} side="before" {...shared} />
        <Row line={row.after} side="after" {...shared} />
      </div>
    ) : (
      <Row line={row.after} side="unified" {...shared} />
    );

    const found = [...new Set([row.before, row.after])].flatMap(
      (line) => (line && notes?.get(line)) ?? [],
    );

    const marked = sides.filter((side) =>
      split
        ? row[side] && notes?.get(row[side])?.sides.has(side)
        : found.some((noted) => noted.sides.has(side)),
    );

    return (
      <Fragment key={index}>
        {marked.length ? (
          <div
            className={styles.noted}
            data-side={split && marked.length === 1 ? marked[0] : undefined}
          >
            {content}
          </div>
        ) : (
          content
        )}
        {found.flatMap(({ cards }) => cards)}
      </Fragment>
    );
  });
}
