import { Effect } from "effect";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent, type ReactNode } from "react";
import { Icon } from "../../components/Icon/Icon.tsx";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import { sideName, type DiffAnchor, type DiffRange, type DiffSide } from "../../components/Annotations/annotation.ts";
import type { FileChange, Hunk, Line } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";
import { anchorDiff, includesLine, lineNumber, type Checkout, type LinePoint } from "./diffAnchor.ts";
import type { PatchSyntax } from "./diffSyntax.ts";
import { DiffMarkup } from "./DiffMarkup.tsx";
import { contextGap, findMatches, hunkStops, wordEdits, type Match, type Span } from "./diffRead.ts";

const visibleLineLimit = 4000;
const marks = { added: "+", deleted: "−", same: "", note: "" } satisfies Record<Line["kind"], string>;

type Picking = { first: LinePoint; body: string };

type Gutters = { range: DiffRange; enabled: boolean; revealed?: LinePoint; picking?: Picking; target?: DiffAnchor; drag?: { first: LinePoint; last: LinePoint }; pick: (point: LinePoint, button: HTMLElement) => void };

type Markup = { syntax?: PatchSyntax; words: ReadonlyMap<Line, readonly Span[]>; matches: ReadonlyMap<Line, readonly Match[]>; active: number };

function ReadingGutter({ number, side, hunk, gutters }: { number?: number; side: DiffSide; hunk: number; gutters: Gutters }) {
  const reveal = number !== undefined && gutters.revealed?.hunk === hunk && gutters.revealed.side === side && gutters.revealed.number === number;

  return <span data-line={number} data-side={side} data-hunk={hunk} tabIndex={number === undefined ? undefined : -1}
    data-anchor={number !== undefined && includesLine(gutters.target, side, number)}>
    {number}
    {reveal ? <button type="button" className={styles.comment} aria-label={`Comment on ${sideName(gutters.range, side)} line ${number}`}
      onClick={(event) => gutters.pick({ hunk, side, number }, event.currentTarget)}><Icon name="message" /></button> : null}
  </span>;
}

function Gutter({ line, side, hunk, gutters }: { line?: Line; side: DiffSide; hunk: number; gutters: Gutters }) {
  const number = line && lineNumber(line, side);

  if (number === undefined || !gutters.enabled) {
    return <ReadingGutter number={number} side={side} hunk={hunk} gutters={gutters} />;
  }

  const first = gutters.picking?.first;
  const eligible = !first || (first.side === side && first.hunk === hunk);
  const drag = gutters.drag;

  const dragging = drag?.first.side === side && drag.first.hunk === hunk
    && number >= Math.min(drag.first.number, drag.last.number) && number <= Math.max(drag.first.number, drag.last.number);

  const mark = dragging || (first ? eligible && first.number === number : includesLine(gutters.target, side, number));
  const label = `${first ? "End range at" : "Annotate"} ${sideName(gutters.range, side)} line ${number}`;

  return <button type="button" className={styles.gutter} aria-label={label} disabled={!eligible}
    title={label} data-line={number} data-side={side} data-hunk={hunk} data-anchor={mark}
    onClick={(event) => gutters.pick({ hunk, side, number }, event.currentTarget)}>{number}</button>;
}

function Row({ line, side, hunk, gutters, markup }: {
  line?: Line; side: "before" | "after" | "unified"; hunk: number; gutters: Gutters; markup: Markup;
}) {
  const mark = line ? marks[line.kind] : "";
  const source = side === "before" || (side === "unified" && line?.kind === "deleted") ? "before" : "after";
  const tokens = line ? markup.syntax?.[source].get(line) : undefined;

  return <div className={styles.line} data-kind={line?.kind ?? "empty"} data-unified={side === "unified"}>
    {side !== "after" ? <Gutter line={line} side="before" hunk={hunk} gutters={gutters} /> : null}
    {side !== "before" ? <Gutter line={line} side="after" hunk={hunk} gutters={gutters} /> : null}
    <span>{mark}</span>
    <DiffMarkup text={line?.text ?? ""} tokens={tokens} words={line ? markup.words.get(line) : undefined}
      matches={line ? markup.matches.get(line) : undefined} active={markup.active} />
  </div>;
}

function annotateRow(event: MouseEvent<HTMLDivElement>, reveal?: (point?: LinePoint) => void) {
  const { target, currentTarget } = event;

  if (!(target instanceof Element) || target.closest("button") || currentTarget.ownerDocument.getSelection()?.isCollapsed === false) {
    return;
  }

  const row = target.closest(`.${styles.line}`);

  if (reveal) {
    const gutter = row?.querySelector<HTMLElement>('[data-side="after"][data-line]') ?? row?.querySelector<HTMLElement>('[data-side="before"][data-line]');
    const side = gutter?.dataset.side;

    reveal(gutter && (side === "after" || side === "before") ? { hunk: Number(gutter.dataset.hunk), side, number: Number(gutter.dataset.line) } : undefined);

    return;
  }

  // Unified context exists on both sides; the enabled gutter also limits range selection.
  const gutter = row?.querySelector<HTMLButtonElement>('button[data-side="after"]:enabled')
    ?? row?.querySelector<HTMLButtonElement>('button[data-side="before"]:enabled');

  gutter?.click();
}

type Block = { at: number; kind: "same" | "changes" | "note"; lines: Line[] };

function blocks(lines: readonly Line[]): Block[] {
  const groups: Block[] = [];

  for (const [index, line] of lines.entries()) {
    const kind = line.kind === "added" || line.kind === "deleted" ? "changes" : line.kind;
    const last = groups.at(-1);

    if (last?.kind === kind) {
      last.lines.push(line);
    } else {
      groups.push({ at: index, kind, lines: [line] });
    }
  }

  return groups;
}

type RowsProps = { lines: readonly Line[]; split: boolean; hunk: number; gutters: Gutters; markup: Markup };

function Rows({ lines, split, hunk, gutters, markup }: RowsProps) {
  if (!split) {
    return lines.map((line, index) => <Row key={index} line={line} side="unified" hunk={hunk} gutters={gutters} markup={markup} />);
  }

  const paired = lines[0]?.kind === "same" || lines[0]?.kind === "note";
  const before = paired ? lines : lines.filter((line) => line.kind === "deleted");
  const after = paired ? lines : lines.filter((line) => line.kind === "added");

  return Array.from({ length: Math.max(before.length, after.length) }, (_, index) => <div className={styles.pair} key={index}>
    <Row line={before[index]} side="before" hunk={hunk} gutters={gutters} markup={markup} />
    <Row line={after[index]} side="after" hunk={hunk} gutters={gutters} markup={markup} />
  </div>);
}

type Expansion = {
  complete: boolean; loading: boolean; shown: ReadonlyMap<number, number>;
  expand: (edge: number, load: boolean, anchorLine: number) => void;
};

function Context({ location, expansion, ...props }: RowsProps & { location: "leading" | "middle" | "trailing"; expansion: Expansion }) {
  const { lines, markup, gutters } = props;
  const gap = contextGap(lines, location, expansion.complete, expansion.shown);

  if (!gap) {
    return <Rows {...props} />;
  }

  const { head, tail, hidden, load, down, up } = gap;
  const middle = lines.slice(head, lines.length - tail);
  const { target } = gutters;
  const revealed = middle.some((line) => (target && includesLine(target, target.side, lineNumber(line, target.side) ?? -1)) || markup.matches.has(line));

  if (revealed && !load) {
    return <Rows {...props} />;
  }

  const earlier = () => expansion.expand(up, load, up - tail + 1);
  const later = () => expansion.expand(down, load, down + head - 1);

  return <>
    <Rows {...props} lines={lines.slice(0, revealed && location === "trailing" ? lines.length : head)} />
    <div className={styles.contextGap}>
      {load || hidden > 50 ? <>
        {location !== "leading" ? <button type="button" disabled={expansion.loading} onClick={later}>Show later lines</button> : null}
        {location !== "trailing" ? <button type="button" disabled={expansion.loading} onClick={earlier}>Show earlier lines</button> : null}
      </> : <button type="button" onClick={location === "leading" ? earlier : later}>Show {hidden} unchanged lines</button>}
    </div>
    <Rows {...props} lines={lines.slice(revealed && location === "leading" ? 0 : lines.length - tail)} />
  </>;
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

function wordMarks(view: ReturnType<typeof patchView>): ReadonlyMap<Line, readonly Span[]> {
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

function RangePrompt({ picking, cancel, range }: { range: DiffRange; picking: Picking; cancel: () => void }) {
  const button = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    button.current?.focus({ preventScroll: true });
  }, []);

  return <div className={styles.rangePrompt}>
    <span role="status">Choose another {sideName(range, picking.first.side)} line in this part of the diff.</span>
    <button ref={button} type="button" onClick={cancel}>Cancel range</button>
  </div>;
}

function matchingAnchor(jump: DiffAnchor | undefined, checkout: Checkout, view: ReturnType<typeof patchView>) {
  if (!jump) {
    return undefined;
  }

  const { side, start, end, excerpt } = jump;

  return view.some(({ index, lines }) => anchorDiff(checkout, lines,
    { hunk: index, side, number: start }, { hunk: index, side, number: end },
  )?.excerpt === excerpt) ? jump : undefined;
}

export type EdgeJump = { edge: "first" | "last"; serial: number };

type Props = {
  file: FileChange; canonical: FileChange; loadContext: () => void; loading: boolean; split: boolean; wrap: boolean; embedded: boolean;
  showTools: boolean; annotating: boolean;
  positions: Map<string, number>; checkout: Checkout; edge?: EdgeJump; onHunkBoundary: (direction: 1 | -1) => void;
  onMoveFile: (direction: 1 | -1) => void;
};

function lineElement(region: HTMLElement | null, point: LinePoint) {
  return region?.querySelector<HTMLElement>(`[data-side="${point.side}"][data-line="${point.number}"]`);
}

function pointerLine(element: EventTarget | null) {
  const button = element instanceof Element ? element.closest<HTMLButtonElement>("button[data-hunk]:enabled") : undefined;
  const side = button?.dataset.side;

  if (!button || (side !== "before" && side !== "after")) {
    return undefined;
  }

  return { button, point: { hunk: Number(button.dataset.hunk), side, number: Number(button.dataset.line) } satisfies LinePoint };
}

function contextLine(rows: HTMLElement | null, line: number) {
  return rows?.querySelector<HTMLElement>(`[data-side="after"][data-line="${line}"]`);
}

function useExpansion(complete: boolean, loading: boolean, loadContext: () => void) {
  const rows = useRef<HTMLDivElement>(null);
  const [shown, setShown] = useState(new Map<number, number>());
  const [requested, setRequested] = useState<number>();
  const anchor = useRef<{ line: number; top: number } | undefined>(undefined);

  const visible = complete && requested !== undefined && !shown.has(requested)
    ? new Map(shown).set(requested, 50) : shown;

  useLayoutEffect(() => {
    const held = anchor.current;

    if (!held || loading) {
      return;
    }

    anchor.current = undefined;
    const node = contextLine(rows.current, held.line);
    const viewport = rows.current?.closest("[data-diff-stream]") ?? rows.current?.parentElement;

    if (node && viewport) {
      viewport.scrollBy(0, node.getBoundingClientRect().top - held.top);

      if (document.activeElement === document.body) {
        node.focus({ preventScroll: true });
      }
    }
  }, [complete, loading, shown]);

  const expansion: Expansion = {
    complete, loading, shown: visible,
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

function PatchRows({ view, hunks, file, complete, loadContext, loading, gutters, markup, wrap, split, limit, showMore }: {
  view: ReturnType<typeof patchView>; hunks: readonly Hunk[]; file: FileChange; complete: boolean;
  gutters: Gutters; markup: Markup; wrap: boolean; split: boolean; limit: number; showMore: () => void;
} & Pick<Props, "loadContext" | "loading">) {
  const { rows, expansion } = useExpansion(complete, loading, loadContext);
  let width: string | undefined;

  if (!wrap) {
    const longest = view.reduce((max, hunk) => hunk.lines.reduce((length, line) => Math.max(length, line.text.length), max), 0);
    width = `max(100%, ${split ? 2 * (longest + 16) : longest + 26}ch)`;
  }

  let content: ReactNode = <p className={styles.note}>{file.problem ?? (file.patch.includes("Binary files") ? "Binary file. No text diff." : "No text changes to display.")}</p>;

  if (view.length) {
    const truncated = hunks.reduce((count, hunk) => count + hunk.lines.length, 0) > limit;
    content = <div ref={rows} className={styles.patchRows} data-wrap={wrap} style={{ width }}>
      {split ? <div className={styles.sides}><span>Before · {sideName(gutters.range, "before")}</span><span>After · {sideName(gutters.range, "after")}</span></div> : null}
      {view.map(({ heading, groups, index }) => <section key={index}>
        <h3 className={styles.hunk}>{heading}</h3>
        {groups.map((block, at) => {
          const props = { lines: block.lines, split, hunk: index, gutters, markup };

          if (block.kind !== "same") {
            return <Rows key={block.at} {...props} />;
          }

          let location: "leading" | "middle" | "trailing" = "middle";

          if (at === 0) {
            location = "leading";
          } else if (at === groups.length - 1) {
            location = "trailing";
          }

          return <Context key={block.at} {...props} location={location} expansion={expansion} />;
        })}
      </section>)}
      {truncated
        ? <button type="button" className={styles.context} onClick={showMore}>Show more lines</button>
        : null}
    </div>;
  }

  return content;
}

function DiffTools({ query, onQuery, matchIndex, count, setActive, moveHunk }: {
  query: string; onQuery: (value: string) => void; matchIndex: number; count: number; setActive: (index: number) => void;
  moveHunk: (direction: 1 | -1) => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  useLayoutEffect(() => { input.current?.focus({ preventScroll: true }); }, []);

  return <div className={styles.diffTools}>
    <input type="search" ref={input} aria-label="Find in file" placeholder="Find in file" value={query} onChange={(event) => onQuery(event.target.value)} />
    {query.trim() ? <span role="status">{count ? `${matchIndex + 1} of ${count} matches` : "No matches"}</span> : null}
    {count > 1 ? <>
      <button type="button" aria-label="Previous match" onClick={() => setActive((matchIndex + count - 1) % count)}>Prev</button>
      <button type="button" aria-label="Next match" onClick={() => setActive((matchIndex + 1) % count)}>Next</button>
    </> : null}
    <button type="button" aria-label="Previous hunk" onClick={() => moveHunk(-1)}>Prev hunk</button>
    <button type="button" onClick={() => moveHunk(1)}>Next hunk</button>
  </div>;
}

export function Patch({ showTools, annotating, file, canonical, loadContext, loading, split, wrap, embedded, positions, checkout, edge, onHunkBoundary, onMoveFile }: Props) {
  const scroll = useRef<HTMLDivElement>(null);
  const startButton = useRef<HTMLElement>(null);
  const [picking, setPicking] = useState<Picking>();
  const [revealed, setRevealed] = useState<LinePoint>();
  const tools = useAnnotationTools();
  const [limit, setLimit] = useState(visibleLineLimit);
  const [search, setSearch] = useState("");
  const query = showTools ? search : "";
  const [active, setActive] = useState(0);
  const [drag, setDrag] = useState<Gutters["drag"]>();
  const pressing = useRef<{ pointer: number; point: LinePoint; x: number; y: number } | undefined>(undefined);
  const suppressClick = useRef(false);
  const prefix = useRef<"[" | "]" | undefined>(undefined);
  const lastHunk = useRef<HTMLElement | null>(null);
  const hunks = file.hunks;
  const complete = file !== canonical;
  const shown = complete ? Number.POSITIVE_INFINITY : limit;
  const view = useMemo(() => patchView(hunks, shown), [hunks, shown]);
  const matches = useMemo(() => query.trim() ? findMatches(view.flatMap((hunk) => hunk.lines), query) : [], [view, query]);
  const matchIndex = Math.min(active, matches.length - 1);
  const stops = useMemo(() => hunkStops(canonical.hunks), [canonical.hunks]);
  const [syntax, setSyntax] = useState<PatchSyntax>();
  const path = file.path;
  const words = useMemo(() => wordMarks(view), [view]);

  const matchesByLine = useMemo(() => {
    const indexed = new Map<Line, Match[]>();

    for (const match of matches) {
      const lineMatches = indexed.get(match.line);

      if (lineMatches) {
        lineMatches.push(match);
      } else {
        indexed.set(match.line, [match]);
      }
    }

    return indexed;
  }, [matches]);

  const markup: Markup = { syntax, words, matches: matchesByLine, active: matchIndex };
  useEffect(() => {
    if (!view.length) {
      return;
    }

    return mountEffect(Effect.tryPromise(() => import("./diffSyntax.ts")).pipe(
      Effect.flatMap(({ highlightPatch }) => highlightPatch(path, view)),
      Effect.orElseSucceed(() => undefined),
      Effect.map(setSyntax),
    ));
  }, [path, view]);
  const jump = tools?.jump?.kind === "diff" && tools.jump.reviewKey === checkout.reviewKey && tools.jump.path === checkout.path ? tools.jump : undefined;
  const target = picking ? undefined : matchingAnchor(jump, checkout, view);

  useLayoutEffect(() => {
    if (scroll.current && !embedded) {
      scroll.current.scrollTop = positions.get(path) ?? 0;
    }
  }, [embedded, path, positions]);
  useLayoutEffect(() => {
    if (target) {
      const button = scroll.current?.querySelector<HTMLElement>(`[data-side="${target.side}"][data-line="${target.start}"]`);
      button?.scrollIntoView({ block: "nearest", inline: "nearest" });
      button?.focus({ preventScroll: true });
    }
  }, [split, target]);
  useLayoutEffect(() => {
    if (matches.length) {
      scroll.current?.querySelector(`[data-match="${matchIndex}"]`)?.scrollIntoView({ block: "nearest", inline: "nearest" });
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

  function open(first: LinePoint, last: LinePoint, focus?: HTMLElement | null, body?: string) {
    const lines = view[first.hunk]?.lines ?? [];
    const anchor = anchorDiff(checkout, lines, first, last);

    if (!anchor) {
      return;
    }

    const canRange = first.number === last.number && lines.some((line) => {
      const number = lineNumber(line, first.side);

      return number !== undefined && number !== first.number;
    });

    setPicking(undefined);
    tools?.open({
      anchor, body,
      selectRange: canRange ? (text) => {
        startButton.current = focus ?? null;
        setPicking({ first, body: text });
      } : undefined,
    }, focus ?? scroll.current);
  }

  const gutters: Gutters = {
    range: checkout.range, enabled: Boolean(tools?.enabled && (annotating || picking)), picking, target, drag,
    revealed: tools?.enabled ? revealed : undefined,
    pick: (point, button) => open(picking?.first ?? point, point, button, picking?.body),
  };

  function moveHunk(direction: 1 | -1) {
    const region = scroll.current;

    if (!region) {
      return;
    }

    const viewport = region.closest("[data-diff-stream]") ?? region;
    const top = Math.max(viewport.getBoundingClientRect().top, region.getBoundingClientRect().top);

    const points = stops.flatMap((point) => {
      const node = lineElement(region, point);

      return node ? [node] : [];
    });

    const tracked = lastHunk.current;
    const index = tracked ? points.indexOf(tracked) : -1;
    const at = (point: HTMLElement) => point.getBoundingClientRect().top - top - (parseFloat(getComputedStyle(point).scrollMarginTop) || 0);
    let node = points[index + direction];

    if (index < 0) {
      node = direction === 1 ? points.find((point) => at(point) > 4) : points.findLast((point) => at(point) < -4);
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
      setRevealed(undefined);

      if (picking) {
        open(picking.first, picking.first, startButton.current, picking.body);
      }

      return;
    }

    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.repeat) {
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

  function pointerDown(event: PointerEvent<HTMLDivElement>) {
    const start = pointerLine(event.target);

    if (start && event.button === 0 && event.pointerType !== "touch" && !picking) {
      pressing.current = { pointer: event.pointerId, point: start.point, x: event.clientX, y: event.clientY };
    }
  }

  function dragEnd(event: PointerEvent<HTMLDivElement>) {
    const press = pressing.current;

    if (!press || event.pointerId !== press.pointer) {
      return undefined;
    }

    const target = pointerLine(event.target);

    return target?.point.hunk === press.point.hunk && target.point.side === press.point.side ? { first: press.point, last: target.point, button: target.button } : undefined;
  }

  function pointerMove(event: PointerEvent<HTMLDivElement>) {
    const range = dragEnd(event);

    if (event.buttons === 1 && range && range.first.number !== range.last.number) {
      setDrag({ first: range.first, last: range.last });
    } else if (drag) {
      setDrag(undefined);
    }
  }

  function stopDrag() {
    pressing.current = undefined;
    setDrag(undefined);
  }

  const run = useRunEffect();

  function pointerUp(event: PointerEvent<HTMLDivElement>) {
    const press = pressing.current;
    const range = dragEnd(event);
    stopDrag();

    if (press && event.pointerId === press.pointer && Math.hypot(event.clientX - press.x, event.clientY - press.y) >= 5) {
      suppressClick.current = true;
      run(Effect.sleep(1).pipe(Effect.andThen(Effect.sync(() => { suppressClick.current = false; }))));

      if (range && range.first.number !== range.last.number) {
        open(range.first, range.last, range.button);
      }
    }
  }

  return <>
    {showTools ? <DiffTools query={query} matchIndex={matchIndex} count={matches.length} moveHunk={moveHunk}
      onQuery={(value) => { setSearch(value); setActive(0); }} setActive={setActive} /> : null}
    <div ref={scroll} tabIndex={0} role="region" aria-label="File diff" className={styles.patchScroll} data-embedded={embedded} data-selecting={gutters.enabled}
      onScroll={(event) => { if (!embedded) { positions.set(path, event.currentTarget.scrollTop); } }}
      onWheel={() => { lastHunk.current = null; }} onTouchStart={() => { lastHunk.current = null; }}
      onPointerDown={pointerDown} onPointerMove={pointerMove} onPointerUp={pointerUp} onPointerCancel={stopDrag} onPointerLeave={stopDrag}
      onClickCapture={(event) => { if (suppressClick.current) { suppressClick.current = false; event.stopPropagation(); } }}
      onClick={(event) => annotateRow(event, tools?.enabled && !gutters.enabled ? setRevealed : undefined)} onKeyDown={keys}>
      {picking ? <RangePrompt picking={picking} range={checkout.range} cancel={() => open(picking.first, picking.first, startButton.current, picking.body)} /> : null}
      {jump && !picking && !target ? <p className={styles.note} role="status">These lines changed. The original excerpt is in your draft.</p> : null}
      <PatchRows view={view} hunks={hunks} file={file} complete={complete} gutters={gutters} markup={markup}
        loadContext={loadContext} loading={loading} wrap={wrap} split={split} limit={shown} showMore={() => setLimit(shown + visibleLineLimit)} />
    </div>
  </>;
}
