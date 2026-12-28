import { useLayoutEffect, useRef } from "react";
import { Icon } from "../Icon/Icon.tsx";
import {
  sideName,
  type DiffAnchor,
  type DiffRange,
  type DiffSide,
} from "../Annotations/annotation.ts";
import type { Line } from "../../model/source/changeModel.ts";
import styles from "./Source.module.css";
import {
  includesLine,
  lineNumber,
  type LinePoint,
} from "../../model/source/diffAnchor.ts";
import type { PatchSyntax } from "../../model/source/diffSyntax.ts";
import { DiffMarkup } from "./DiffMarkup.tsx";
import type { Match, Span } from "../../model/source/diffRead.ts";

const marks = { added: "+", deleted: "−", same: "", note: "" } satisfies Record<
  Line["kind"],
  string
>;

export type Picking = { first: LinePoint; body: string };

export type Gutters = {
  range?: DiffRange;
  enabled: boolean;
  revealed?: LinePoint;
  picking?: Picking;
  target?: Pick<DiffAnchor, "side" | "start" | "end">;
  drag?: { first: LinePoint; last: LinePoint };
  pick: (point: LinePoint, button: HTMLElement) => void;
};

export type Markup = {
  syntax?: PatchSyntax;
  words?: ReadonlyMap<Line, readonly Span[]>;
  matches: ReadonlyMap<Line, readonly Match[]>;
  active: number;
};

function ReadingGutter({
  number,
  side,
  hunk,
  gutters,
}: {
  number?: number;
  side: DiffSide;
  hunk: number;
  gutters: Gutters;
}) {
  const reveal =
    number !== undefined &&
    gutters.revealed?.hunk === hunk &&
    gutters.revealed.side === side &&
    gutters.revealed.number === number;

  return (
    <span
      data-line={number}
      data-side={side}
      data-hunk={hunk}
      tabIndex={number === undefined ? undefined : -1}
      data-anchor={
        number !== undefined && includesLine(gutters.target, side, number)
      }
    >
      {number}
      {reveal ? (
        <button
          type="button"
          className={styles.comment}
          aria-label={`Comment on ${sideName(gutters.range, side)} line ${number}`}
          onClick={(event) =>
            gutters.pick({ hunk, side, number }, event.currentTarget)
          }
        >
          <Icon name="message" />
        </button>
      ) : null}
    </span>
  );
}

function Gutter({
  line,
  side,
  hunk,
  gutters,
}: {
  line?: Line;
  side: DiffSide;
  hunk: number;
  gutters: Gutters;
}) {
  const number = line && lineNumber(line, side);

  if (number === undefined || !gutters.enabled) {
    return (
      <ReadingGutter
        number={number}
        side={side}
        hunk={hunk}
        gutters={gutters}
      />
    );
  }

  const first = gutters.picking?.first;
  const eligible = !first || (first.side === side && first.hunk === hunk);
  const drag = gutters.drag;

  const dragging =
    drag?.first.side === side &&
    drag.first.hunk === hunk &&
    number >= Math.min(drag.first.number, drag.last.number) &&
    number <= Math.max(drag.first.number, drag.last.number);

  const mark =
    dragging ||
    (first
      ? eligible && first.number === number
      : includesLine(gutters.target, side, number));

  const label = `${first ? "End range at" : "Annotate"} ${sideName(gutters.range, side)} line ${number}`;

  return (
    <button
      type="button"
      className={styles.gutter}
      aria-label={label}
      disabled={!eligible}
      title={label}
      data-line={number}
      data-side={side}
      data-hunk={hunk}
      data-anchor={mark}
      onClick={(event) =>
        gutters.pick({ hunk, side, number }, event.currentTarget)
      }
    >
      {number}
    </button>
  );
}

export function Row({
  line,
  side,
  hunk,
  gutters,
  markup,
}: {
  line?: Line;
  side: "before" | "after" | "unified";
  hunk: number;
  gutters: Gutters;
  markup: Markup;
}) {
  const mark = line ? marks[line.kind] : "";

  const source =
    side === "before" || (side === "unified" && line?.kind === "deleted")
      ? "before"
      : "after";

  const tokens = line ? markup.syntax?.[source].get(line) : undefined;

  return (
    <div
      className={styles.line}
      data-kind={line?.kind ?? "empty"}
      data-unified={side === "unified"}
    >
      {side !== "after" ? (
        <Gutter line={line} side="before" hunk={hunk} gutters={gutters} />
      ) : null}
      {side !== "before" ? (
        <Gutter line={line} side="after" hunk={hunk} gutters={gutters} />
      ) : null}
      <span>{mark}</span>
      <DiffMarkup
        text={line?.text ?? ""}
        tokens={tokens}
        words={line ? markup.words?.get(line) : undefined}
        matches={line ? markup.matches.get(line) : undefined}
        active={markup.active}
      />
    </div>
  );
}

export function RangePrompt({
  picking,
  cancel,
  range,
}: {
  range?: DiffRange;
  picking: Picking;
  cancel: () => void;
}) {
  const button = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    button.current?.focus({ preventScroll: true });
  }, []);

  return (
    <div className={styles.rangePrompt}>
      <span role="status">
        Choose another {sideName(range, picking.first.side)} line
        {range ? " in this part of the diff" : ""}.
      </span>
      <button ref={button} type="button" onClick={cancel}>
        Cancel range
      </button>
    </div>
  );
}

export function DiffTools({
  query,
  onQuery,
  matchIndex,
  count,
  truncated,
  setActive,
  moveHunk,
}: {
  query: string;
  onQuery: (value: string) => void;
  matchIndex: number;
  count: number;
  truncated: boolean;
  setActive: (index: number) => void;
  moveHunk?: (direction: 1 | -1) => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  useLayoutEffect(() => {
    input.current?.focus({ preventScroll: true });
  }, []);

  return (
    <div className={styles.diffTools}>
      <input
        type="search"
        ref={input}
        aria-label="Find in file"
        placeholder="Find in file"
        value={query}
        onChange={(event) => onQuery(event.target.value)}
      />
      {query.trim() ? (
        <span role="status">
          {count
            ? `${matchIndex + 1} of ${truncated ? "first " : ""}${count} matches`
            : "No matches"}
        </span>
      ) : null}
      {count > 1 ? (
        <>
          <button
            type="button"
            aria-label="Previous match"
            onClick={() => setActive((matchIndex + count - 1) % count)}
          >
            Prev
          </button>
          <button
            type="button"
            aria-label="Next match"
            onClick={() => setActive((matchIndex + 1) % count)}
          >
            Next
          </button>
        </>
      ) : null}
      {moveHunk ? (
        <>
          <button
            type="button"
            aria-label="Previous hunk"
            onClick={() => moveHunk(-1)}
          >
            Prev hunk
          </button>
          <button type="button" onClick={() => moveHunk(1)}>
            Next hunk
          </button>
        </>
      ) : null}
    </div>
  );
}
