import {
  Row,
  anchorDiff,
  contextGap,
  hunkStops,
  includesLine,
  lineNumber,
  rowEvents,
  sideName,
  sourceStyles as styles,
  type DiffAnchor,
  type DiffCheckout as Checkout,
  type DiffReaderProps as Props,
  type FileChange,
  type Gutters,
  type Hunk,
  type Line,
  type LinePoint,
  type Markup,
  type Span,
  useCodeMarkup,
  useLineSelection,
  wordEdits,
} from "@muxsy/sdk";
import {
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react";

const visibleLineLimit = 4000;

type Block = { at: number; kind: "same" | "changes" | "note"; lines: Line[] };

function blocks(lines: readonly Line[]): Block[] {
  const groups: Block[] = [];

  for (const [index, line] of lines.entries()) {
    const kind =
      line.kind === "added" || line.kind === "deleted" ? "changes" : line.kind;

    const last = groups.at(-1);

    if (last?.kind === kind) {
      last.lines.push(line);
    } else {
      groups.push({ at: index, kind, lines: [line] });
    }
  }

  return groups;
}

type RowsProps = {
  lines: readonly Line[];
  split: boolean;
  hunk: number;
  gutters: Gutters;
  markup: Markup;
};

function Rows({ lines, split, hunk, gutters, markup }: RowsProps) {
  if (!split) {
    return lines.map((line, index) => (
      <Row
        key={index}
        line={line}
        side="unified"
        hunk={hunk}
        gutters={gutters}
        markup={markup}
      />
    ));
  }

  const paired = lines[0]?.kind === "same" || lines[0]?.kind === "note";

  const before = paired
    ? lines
    : lines.filter((line) => line.kind === "deleted");

  const after = paired ? lines : lines.filter((line) => line.kind === "added");

  return Array.from(
    { length: Math.max(before.length, after.length) },
    (_, index) => (
      <div className={styles.pair} key={index}>
        <Row
          line={before[index]}
          side="before"
          hunk={hunk}
          gutters={gutters}
          markup={markup}
        />
        <Row
          line={after[index]}
          side="after"
          hunk={hunk}
          gutters={gutters}
          markup={markup}
        />
      </div>
    ),
  );
}

type Expansion = {
  complete: boolean;
  loading: boolean;
  shown: ReadonlyMap<number, number>;
  expand: (edge: number, load: boolean, anchorLine: number) => void;
};

function Context({
  location,
  expansion,
  ...props
}: RowsProps & {
  location: "leading" | "middle" | "trailing";
  expansion: Expansion;
}) {
  const { lines, markup, gutters } = props;
  const gap = contextGap(lines, location, expansion.complete, expansion.shown);

  if (!gap) {
    return <Rows {...props} />;
  }

  const { head, tail, hidden, load, down, up } = gap;
  const middle = lines.slice(head, lines.length - tail);
  const { target } = gutters;

  const revealed = middle.some(
    (line) =>
      (target &&
        includesLine(
          target,
          target.side,
          lineNumber(line, target.side) ?? -1,
        )) ||
      markup.matches.has(line),
  );

  if (revealed && !load) {
    return <Rows {...props} />;
  }

  const earlier = () => expansion.expand(up, load, up - tail + 1);
  const later = () => expansion.expand(down, load, down + head - 1);

  return (
    <>
      <Rows
        {...props}
        lines={lines.slice(
          0,
          revealed && location === "trailing" ? lines.length : head,
        )}
      />
      <div className={styles.contextGap}>
        {load || hidden > 50 ? (
          <>
            {location !== "leading" ? (
              <button
                type="button"
                disabled={expansion.loading}
                onClick={later}
              >
                Show later lines
              </button>
            ) : null}
            {location !== "trailing" ? (
              <button
                type="button"
                disabled={expansion.loading}
                onClick={earlier}
              >
                Show earlier lines
              </button>
            ) : null}
          </>
        ) : (
          <button
            type="button"
            onClick={location === "leading" ? earlier : later}
          >
            Show {hidden} unchanged lines
          </button>
        )}
      </div>
      <Rows
        {...props}
        lines={lines.slice(
          revealed && location === "leading" ? 0 : lines.length - tail,
        )}
      />
    </>
  );
}

function patchView(hunks: readonly Hunk[], limit: number) {
  let remaining = limit;

  return hunks.flatMap((hunk, index) => {
    if (remaining <= 0) {
      return [];
    }

    const lines = hunk.lines.slice(0, remaining);
    remaining -= lines.length;

    return [{ heading: hunk.heading, lines, groups: blocks(lines), index }];
  });
}

function wordMarks(
  view: ReturnType<typeof patchView>,
): ReadonlyMap<Line, readonly Span[]> {
  const result = new Map<Line, readonly Span[]>();

  for (const hunk of view) {
    for (const block of hunk.groups.filter(({ kind }) => kind === "changes")) {
      const removed = block.lines.filter(({ kind }) => kind === "deleted");
      const added = block.lines.filter(({ kind }) => kind === "added");

      for (const [index, left] of removed.entries()) {
        const right = added[index];

        if (right) {
          const [oldWords, newWords] = wordEdits(left.text, right.text);
          result.set(left, oldWords);
          result.set(right, newWords);
        }
      }
    }
  }

  return result;
}

function matchingAnchor(
  jump: DiffAnchor | undefined,
  checkout: Checkout,
  view: ReturnType<typeof patchView>,
) {
  if (!jump) {
    return undefined;
  }

  const { side, start, end, excerpt } = jump;

  return view.some(
    ({ index, lines }) =>
      anchorDiff(
        checkout,
        lines,
        { hunk: index, side, number: start },
        { hunk: index, side, number: end },
      )?.excerpt === excerpt,
  )
    ? jump
    : undefined;
}

export type EdgeJump = { edge: "first" | "last"; serial: number };

function lineElement(region: HTMLElement | null, point: LinePoint) {
  return region?.querySelector<HTMLElement>(
    `[data-side="${point.side}"][data-line="${point.number}"]`,
  );
}

function contextLine(rows: HTMLElement | null, line: number) {
  return rows?.querySelector<HTMLElement>(
    `[data-side="after"][data-line="${line}"]`,
  );
}

function useExpansion(
  complete: boolean,
  loading: boolean,
  loadContext: () => void,
) {
  const rows = useRef<HTMLDivElement>(null);
  const [shown, setShown] = useState(new Map<number, number>());
  const [requested, setRequested] = useState<number>();
  const anchor = useRef<{ line: number; top: number } | undefined>(undefined);

  const visible =
    complete && requested !== undefined && !shown.has(requested)
      ? new Map(shown).set(requested, 50)
      : shown;

  useLayoutEffect(() => {
    const held = anchor.current;

    if (!held || loading) {
      return;
    }

    anchor.current = undefined;
    const node = contextLine(rows.current, held.line);

    const viewport =
      rows.current?.closest("[data-diff-stream]") ??
      rows.current?.parentElement;

    if (node && viewport) {
      viewport.scrollBy(0, node.getBoundingClientRect().top - held.top);

      if (document.activeElement === document.body) {
        node.focus({ preventScroll: true });
      }
    }
  }, [complete, loading, shown]);

  const expansion: Expansion = {
    complete,
    loading,
    shown: visible,
    expand(edge, load, line) {
      const node = contextLine(rows.current, line);

      if (node) {
        anchor.current = { line, top: node.getBoundingClientRect().top };
      }

      if (load) {
        setRequested(edge);
        loadContext();
      } else {
        setShown(new Map(visible).set(edge, (visible.get(edge) ?? 0) + 50));
      }
    },
  };

  return { rows, expansion };
}

function PatchRows({
  view,
  hunks,
  file,
  complete,
  loadContext,
  loading,
  gutters,
  markup,
  wrap,
  split,
  limit,
  showMore,
}: {
  view: ReturnType<typeof patchView>;
  hunks: readonly Hunk[];
  file: FileChange;
  complete: boolean;
  loadContext: () => void;
  loading: boolean;
  gutters: Gutters;
  markup: Markup;
  wrap: boolean;
  split: boolean;
  limit: number;
  showMore: () => void;
}) {
  const { rows, expansion } = useExpansion(complete, loading, loadContext);
  let width: string | undefined;

  if (!wrap) {
    const longest = view.reduce(
      (max, hunk) =>
        hunk.lines.reduce(
          (length, line) => Math.max(length, line.text.length),
          max,
        ),
      0,
    );

    width = `max(100%, ${split ? 2 * (longest + 16) : longest + 26}ch)`;
  }

  let content: ReactNode = (
    <p className={styles.note}>
      {file.problem ??
        (file.patch.includes("Binary files")
          ? "Binary file. No text diff."
          : "No text changes to display.")}
    </p>
  );

  if (view.length) {
    const truncated =
      hunks.reduce((count, hunk) => count + hunk.lines.length, 0) > limit;

    content = (
      <div
        ref={rows}
        className={styles.patchRows}
        data-wrap={wrap}
        style={{ width }}
      >
        {split ? (
          <div className={styles.sides}>
            <span>Before · {sideName(gutters.range, "before")}</span>
            <span>After · {sideName(gutters.range, "after")}</span>
          </div>
        ) : null}
        {view.map(({ heading, groups, index }) => (
          <section key={index}>
            <h3 className={styles.hunk}>{heading}</h3>
            {groups.map((block, at) => {
              const props = {
                lines: block.lines,
                split,
                hunk: index,
                gutters,
                markup,
              };

              if (block.kind !== "same") {
                return <Rows key={block.at} {...props} />;
              }

              let location: "leading" | "middle" | "trailing" = "middle";

              if (at === 0) {
                location = "leading";
              } else if (at === groups.length - 1) {
                location = "trailing";
              }

              return (
                <Context
                  key={block.at}
                  {...props}
                  location={location}
                  expansion={expansion}
                />
              );
            })}
          </section>
        ))}
        {truncated ? (
          <button type="button" className={styles.context} onClick={showMore}>
            Show more lines
          </button>
        ) : null}
      </div>
    );
  }

  return content;
}

export function Patch({
  jump,
  showTools,
  annotating,
  reading,
  split,
  wrap,
  embedded,
  positions,
  checkout,
  edge,
  onHunkBoundary,
  onMoveFile,
}: Props) {
  const { shown: file, canonical, complete, loading, expand } = reading;
  const scroll = useRef<HTMLDivElement>(null);

  const [limit, setLimit] = useState(visibleLineLimit);
  const prefix = useRef<"[" | "]" | undefined>(undefined);
  const lastHunk = useRef<HTMLElement | null>(null);
  const hunks = file.hunks;
  const shown = complete ? Number.POSITIVE_INFINITY : limit;
  const view = useMemo(() => patchView(hunks, shown), [hunks, shown]);

  const { find, matches, matchIndex, markup } = useCodeMarkup(
    file.path,
    view,
    showTools,
    moveHunk,
  );

  const stops = useMemo(() => hunkStops(canonical.hunks), [canonical.hunks]);
  const path = file.path;
  const words = useMemo(() => wordMarks(view), [view]);

  const { gutters, events, cancel, prompt } = useLineSelection({
    scroll,
    annotating,
    range: checkout.range,
    target: matchingAnchor(jump, checkout, view),
    makeAnchor: (first, last) =>
      anchorDiff(checkout, view[first.hunk]?.lines ?? [], first, last),
    canExtend: (first) =>
      Boolean(
        view[first.hunk]?.lines.some((line) => {
          const number = lineNumber(line, first.side);

          return number !== undefined && number !== first.number;
        }),
      ),
  });

  const { picking, target } = gutters;

  useLayoutEffect(() => {
    if (scroll.current && !embedded) {
      scroll.current.scrollTop = positions.get(path) ?? 0;
    }
  }, [embedded, path, positions]);
  useLayoutEffect(() => {
    if (target) {
      const button = scroll.current?.querySelector<HTMLElement>(
        `[data-side="${target.side}"][data-line="${target.start}"]`,
      );

      button?.scrollIntoView({ block: "nearest", inline: "nearest" });
      button?.focus({ preventScroll: true });
    }
  }, [split, target]);
  useLayoutEffect(() => {
    if (matches.length) {
      scroll.current
        ?.querySelector(`[data-match="${matchIndex}"]`)
        ?.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
  }, [matches, matchIndex]);
  useLayoutEffect(() => {
    const stop = edge?.edge === "last" ? stops.at(-1) : stops[0];

    if (edge && stop) {
      const line = lineElement(scroll.current, stop);
      lastHunk.current = line ?? null;
      line?.scrollIntoView({ block: "start", inline: "nearest" });
    }
  }, [edge, stops]);

  function moveHunk(direction: 1 | -1) {
    const region = scroll.current;

    if (!region) {
      return;
    }

    const viewport = region.closest("[data-diff-stream]") ?? region;

    const top = Math.max(
      viewport.getBoundingClientRect().top,
      region.getBoundingClientRect().top,
    );

    const points = stops.flatMap((point) => {
      const node = lineElement(region, point);

      return node ? [node] : [];
    });

    const tracked = lastHunk.current;
    const index = tracked ? points.indexOf(tracked) : -1;

    const at = (point: HTMLElement) =>
      point.getBoundingClientRect().top -
      top -
      (parseFloat(getComputedStyle(point).scrollMarginTop) || 0);

    let node = points[index + direction];

    if (index < 0) {
      node =
        direction === 1
          ? points.find((point) => at(point) > 4)
          : points.findLast((point) => at(point) < -4);
    }

    if (node) {
      lastHunk.current = node;
      node.scrollIntoView({ block: "start", inline: "nearest" });

      return;
    }

    onHunkBoundary(direction);
  }

  function keys(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      prefix.current = undefined;
      cancel();

      return;
    }

    if (
      event.altKey ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey ||
      event.repeat
    ) {
      return;
    }

    if (event.key === "[" || event.key === "]") {
      prefix.current = event.key;

      return;
    }

    const first = prefix.current;
    prefix.current = undefined;

    if (!first) {
      return;
    }

    const direction = first === "]" ? 1 : -1;

    if (event.key === "g" || event.key === "c") {
      event.preventDefault();
      moveHunk(direction);
    } else if (event.key === "f") {
      event.preventDefault();
      onMoveFile(direction);
    }
  }

  return (
    <>
      {find}
      <div
        ref={scroll}
        tabIndex={0}
        role="region"
        aria-label="File diff"
        className={styles.patchScroll}
        data-embedded={embedded}
        data-selecting={gutters.enabled}
        onScroll={(event) => {
          if (!embedded) {
            positions.set(path, event.currentTarget.scrollTop);
          }
        }}
        onWheel={() => {
          lastHunk.current = null;
        }}
        onTouchStart={() => {
          lastHunk.current = null;
        }}
        {...rowEvents(events)}
        onKeyDown={keys}
      >
        {prompt}
        {jump && !picking && !target ? (
          <p className={styles.note} role="status">
            These lines changed. The original excerpt is in your draft.
          </p>
        ) : null}
        <PatchRows
          view={view}
          hunks={hunks}
          file={file}
          complete={complete}
          gutters={gutters}
          markup={{ ...markup, words }}
          loadContext={expand}
          loading={loading}
          wrap={wrap}
          split={split}
          limit={shown}
          showMore={() => setLimit(shown + visibleLineLimit)}
        />
      </div>
    </>
  );
}
