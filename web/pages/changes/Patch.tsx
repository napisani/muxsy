import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent, type ReactNode } from "react";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import type { DiffAnchor, DiffSide } from "../../components/Annotations/annotation.ts";
import type { FileChange, Hunk, Line } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";
import { anchorDiff, includesLine, lineNumber, type Checkout, type LinePoint } from "./diffAnchor.ts";
import type { PatchSyntax } from "./diffSyntax.ts";
import { DiffMarkup } from "./DiffMarkup.tsx";
import { findMatches, fullSide, hunkStops, wordEdits, type FileView, type Match, type Span } from "./diffRead.ts";

const visibleLineLimit = 4000;
const marks = { added: "+", deleted: "−", same: "", note: "" } satisfies Record<Line["kind"], string>;

type Picking = { first: LinePoint; body: string };
type Gutters = { enabled: boolean; picking?: Picking; target?: DiffAnchor; drag?: { first: LinePoint; last: LinePoint }; pick: (point: LinePoint, button: HTMLElement) => void };
type Markup = { syntax?: PatchSyntax; words: ReadonlyMap<Line, readonly Span[]>; matches: ReadonlyMap<Line, readonly Match[]>; active: number };

function Gutter({ line, side, hunk, gutters }: { line?: Line; side: DiffSide; hunk: number; gutters: Gutters }) {
  const number = line && lineNumber(line, side);
  if (number === undefined || !gutters.enabled) {
    return <span data-line={number} data-side={side}>{number}</span>;
  }
  const first = gutters.picking?.first;
  const eligible = !first || (first.side === side && first.hunk === hunk);
  const drag = gutters.drag;
  const dragging = drag?.first.side === side && drag.first.hunk === hunk
    && number >= Math.min(drag.first.number, drag.last.number) && number <= Math.max(drag.first.number, drag.last.number);
  const mark = dragging || (first ? eligible && first.number === number : includesLine(gutters.target, side, number));
  const label = !first ? `Annotate ${side} line ${number}` : `End range at ${side} line ${number}`;
  return <button type="button" className={styles.gutter} aria-label={label} disabled={!eligible}
    title={label} data-line={number} data-side={side} data-hunk={hunk} data-anchor={mark}
    onClick={(event) => gutters.pick({ hunk, side, number }, event.currentTarget)}>{number}</button>;
}

function Row({ line, side, hunk, gutters, markup, plain }: {
  line?: Line; side: "before" | "after" | "unified"; hunk: number; gutters: Gutters; markup: Markup; plain?: boolean;
}) {
  const mark = line && !plain ? marks[line.kind] : "";
  const source = side === "before" || (side === "unified" && line?.kind === "deleted") ? "HEAD" : "worktree";
  const tokens = line ? markup.syntax?.[source].get(line) : undefined;
  return <div className={styles.line} data-kind={line?.kind ?? "empty"} data-plain={plain} data-unified={side === "unified"}>
    {side !== "after" ? <Gutter line={line} side="HEAD" hunk={hunk} gutters={gutters} /> : null}
    {side !== "before" ? <Gutter line={line} side="worktree" hunk={hunk} gutters={gutters} /> : null}
    <span>{mark}</span>
    <DiffMarkup text={line?.text ?? ""} tokens={tokens} words={line && !plain ? markup.words.get(line) : undefined}
      matches={line ? markup.matches.get(line) : undefined} active={markup.active} />
  </div>;
}

function annotateRow(event: MouseEvent<HTMLDivElement>) {
  const { target, currentTarget } = event;
  if (!(target instanceof Element) || target.closest("button") || currentTarget.ownerDocument.getSelection()?.isCollapsed === false) {
    return;
  }
  const row = target.closest(`.${styles.line}`);
  // Unified context exists on both sides; the enabled gutter also limits range selection.
  const gutter = row?.querySelector<HTMLButtonElement>('button[data-side="worktree"]:enabled')
    ?? row?.querySelector<HTMLButtonElement>('button[data-side="HEAD"]:enabled');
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

type RowsProps = { lines: readonly Line[]; split: boolean; hunk: number; gutters: Gutters; markup: Markup; fileView: FileView };

function Rows({ lines, split, hunk, gutters, markup, fileView }: RowsProps) {
  const plain = fileView === "HEAD" || fileView === "worktree";
  if (plain || !split) {
    let side: "before" | "after" | "unified" = "unified";
    if (plain) {
      side = fileView === "HEAD" ? "before" : "after";
    }
    return lines.map((line, index) => <Row key={index} line={line} side={side} hunk={hunk} gutters={gutters} markup={markup} plain={plain} />);
  }
  const paired = lines[0]?.kind === "same" || lines[0]?.kind === "note";
  const before = paired ? lines : lines.filter((line) => line.kind === "deleted");
  const after = paired ? lines : lines.filter((line) => line.kind === "added");
  return Array.from({ length: Math.max(before.length, after.length) }, (_, index) => <div className={styles.pair} key={index}>
    <Row line={before[index]} side="before" hunk={hunk} gutters={gutters} markup={markup} />
    <Row line={after[index]} side="after" hunk={hunk} gutters={gutters} markup={markup} />
  </div>);
}

function Context({ location, ...props }: RowsProps & { location: "leading" | "middle" | "trailing" }) {
  const { lines, fileView, markup, gutters } = props;
  const chunk = fileView === "context" ? 12 : 2;
  const [head, setHead] = useState(location === "leading" ? 0 : chunk);
  const [tail, setTail] = useState(location === "trailing" ? 0 : chunk);
  if (lines.length <= head + tail + 2) {
    return <Rows {...props} />;
  }
  const middle = lines.slice(head, lines.length - tail);
  const { target } = gutters;
  const revealed = middle.some((line) => (target && includesLine(target, target.side, lineNumber(line, target.side) ?? -1)) || markup.matches.has(line));
  if (revealed) {
    return <Rows {...props} />;
  }
  return <>
    <Rows {...props} lines={lines.slice(0, head)} />
    <div className={styles.contextGap}>
      <span>{middle.length} unchanged lines</span>
      {fileView === "context" && middle.length > 50 ? <>
        {location !== "leading" ? <button type="button" onClick={() => setHead(head + 50)}>Show next 50</button> : null}
        {location !== "trailing" ? <button type="button" onClick={() => setTail(tail + 50)}>Show previous 50</button> : null}
      </> : null}
      <button type="button" onClick={() => setHead(lines.length)}>Show all</button>
    </div>
    <Rows {...props} lines={lines.slice(lines.length - tail)} />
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

function RangePrompt({ picking, cancel }: { picking: Picking; cancel: () => void }) {
  const button = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    button.current?.focus({ preventScroll: true });
  }, []);
  return <div className={styles.rangePrompt}>
    <span role="status">Choose another {picking.first.side} line in this part of the diff.</span>
    <button ref={button} type="button" onClick={cancel}>Cancel range</button>
  </div>;
}

function matchingAnchor(jump: DiffAnchor | undefined, checkout: Checkout, view: ReturnType<typeof patchView>) {
  if (!jump || jump.root !== checkout.root) {
    return undefined;
  }
  const { side, start, end, excerpt } = jump;
  return view.some(({ index, lines }) => anchorDiff(checkout, lines,
    { hunk: index, side, number: start }, { hunk: index, side, number: end },
  )?.excerpt === excerpt) ? jump : undefined;
}

export type EdgeJump = { edge: "first" | "last"; serial: number };
type Props = {
  file: FileChange; canonical: FileChange; fileView: FileView; split: boolean; wrap: boolean; embedded: boolean;
  positions: Map<string, number>; checkout: Checkout; edge?: EdgeJump; onHunkBoundary: (direction: 1 | -1) => void;
  onMoveFile: (direction: 1 | -1) => void;
};

function lineElement(region: HTMLElement | null, point: LinePoint) {
  return region?.querySelector<HTMLElement>(`[data-side="${point.side}"][data-line="${point.number}"]`);
}

function pointerLine(element: EventTarget | null) {
  const button = element instanceof Element ? element.closest<HTMLButtonElement>("button[data-hunk]:enabled") : undefined;
  const side = button?.dataset.side;
  if (!button || (side !== "HEAD" && side !== "worktree")) {
    return undefined;
  }
  return { button, point: { hunk: Number(button.dataset.hunk), side, number: Number(button.dataset.line) } satisfies LinePoint };
}

function PatchRows({ view, hunks, file, fileView, gutters, markup, plain, wrap, split, limit, showMore }: {
  view: ReturnType<typeof patchView>; hunks: readonly Hunk[]; file: FileChange; fileView: FileView;
  gutters: Gutters; markup: Markup; plain: boolean; wrap: boolean; split: boolean; limit: number; showMore: () => void;
}) {
  let width: string | undefined;
  if (!wrap) {
    const longest = view.reduce((max, hunk) => hunk.lines.reduce((length, line) => Math.max(length, line.text.length), max), 0);
    width = `max(100%, ${split && !plain ? 2 * (longest + 16) : longest + 26}ch)`;
  }
  let content: ReactNode = <p className={styles.note}>{file.problem ?? (file.patch.includes("Binary files") ? "Binary file. No text diff." : "No text changes to display.")}</p>;
  if (view.length) {
    const truncated = hunks.reduce((count, hunk) => count + hunk.lines.length, 0) > limit;
    content = <div className={styles.patchRows} data-wrap={wrap} style={{ width }}>
      {split && !plain ? <div className={styles.sides}><span>Before · HEAD</span><span>After · worktree</span></div> : null}
      {view.map(({ heading, groups, index }) => <section key={index}>
        <h3 className={styles.hunk}>{heading}</h3>
        {groups.map((block, at) => {
          const props = { lines: block.lines, split, hunk: index, gutters, markup, fileView };
          let location: "leading" | "middle" | "trailing" = "middle";
          if (fileView === "context" && at === 0) {
            location = "leading";
          } else if (fileView === "context" && at === groups.length - 1) {
            location = "trailing";
          }
          return block.kind === "same" && !plain
            ? <Context key={`${fileView}:${block.at}`} {...props} location={location} />
            : <Rows key={block.at} {...props} />;
        })}
      </section>)}
      {truncated && fileView !== "context"
        ? <button type="button" className={styles.context} onClick={showMore}>Show more lines</button>
        : null}
    </div>;
  }
  return content;
}

export function Patch({ file, canonical, fileView, split, wrap, embedded, positions, checkout, edge, onHunkBoundary, onMoveFile }: Props) {
  const scroll = useRef<HTMLDivElement>(null);
  const startButton = useRef<HTMLElement>(null);
  const [picking, setPicking] = useState<Picking>();
  const tools = useAnnotationTools();
  const [limit, setLimit] = useState(visibleLineLimit);
  const [query, setQuery] = useState("");
  const [showTools, setShowTools] = useState(false);
  const [active, setActive] = useState(0);
  const [drag, setDrag] = useState<Gutters["drag"]>();
  const pressing = useRef<{ pointer: number; point: LinePoint; x: number; y: number } | undefined>(undefined);
  const suppressClick = useRef(false);
  const prefix = useRef<"[" | "]" | undefined>(undefined);
  const lastHunk = useRef<HTMLElement | null>(null);
  const plain = fileView === "HEAD" || fileView === "worktree";
  const hunks = useMemo(() => plain ? fullSide(file.hunks, fileView) : file.hunks, [file, fileView, plain]);
  const matches = useMemo(() => {
    if (!query.trim()) {
      return [];
    }
    const lines = hunks.flatMap((hunk) => hunk.lines);
    return findMatches(fileView === "diff" ? lines.slice(0, limit) : lines, query);
  }, [fileView, hunks, limit, query]);
  const matchIndex = Math.min(active, matches.length - 1);
  const requiredRows = (matches[matchIndex]?.row ?? 0) + 1;
  const shown = fileView === "context" ? Number.POSITIVE_INFINITY : Math.max(limit, requiredRows);
  const view = useMemo(() => patchView(hunks, shown), [hunks, shown]);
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
    let current = true;
    void import("./diffSyntax.ts").then(({ highlightPatch }) => highlightPatch(path, view)).then((result) => {
      if (current) {
        setSyntax(result);
      }
    }).catch(() => {
      // Plain text is still usable if a grammar fails to load.
    });
    return () => { current = false; };
  }, [path, view]);
  const jump = tools?.jump?.kind === "diff" && tools.jump.path === checkout.path ? tools.jump : undefined;
  const target = picking ? undefined : matchingAnchor(jump, checkout, view);

  useLayoutEffect(() => {
    if (scroll.current && !embedded) {
      scroll.current.scrollTop = positions.get(path) ?? 0;
    }
  }, [embedded, path, positions]);
  useLayoutEffect(() => {
    if (target) {
      const button = scroll.current?.querySelector<HTMLButtonElement>(`button[data-side="${target.side}"][data-line="${target.start}"]`);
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
    enabled: tools?.enabled ?? false, picking, target, drag,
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

  function pointerUp(event: PointerEvent<HTMLDivElement>) {
    const press = pressing.current;
    const range = dragEnd(event);
    stopDrag();
    if (press && event.pointerId === press.pointer && Math.hypot(event.clientX - press.x, event.clientY - press.y) >= 5) {
      suppressClick.current = true;
      window.setTimeout(() => { suppressClick.current = false; });
      if (range && range.first.number !== range.last.number) {
        open(range.first, range.last, range.button);
      }
    }
  }

  return <>
    <button className={styles.toolsToggle} type="button" aria-expanded={showTools} onClick={() => setShowTools(!showTools)}>Find in file and navigate hunks</button>
    <div className={styles.diffTools} data-open={showTools}>
      <label>Find in file <input type="search" value={query} onChange={(event) => { setQuery(event.target.value); setActive(0); }} /></label>
      <button type="button" disabled={matches.length < 2} onClick={() => setActive((matchIndex + matches.length - 1) % matches.length)}>Previous match</button>
      <button type="button" disabled={matches.length < 2} onClick={() => setActive((matchIndex + 1) % matches.length)}>Next match</button>
      {query.trim() ? <span role="status">{matches.length ? `${matchIndex + 1} of ${matches.length} matches` : "No matches"}</span> : null}
      {!plain ? <>
        <button type="button" onClick={() => moveHunk(-1)}>Previous hunk</button>
        <button type="button" onClick={() => moveHunk(1)}>Next hunk</button>
      </> : null}
    </div>
    <div ref={scroll} tabIndex={0} role="region" aria-label="File diff" className={styles.patchScroll} data-embedded={embedded}
      onScroll={(event) => { if (!embedded) { positions.set(path, event.currentTarget.scrollTop); } }}
      onWheel={() => { lastHunk.current = null; }} onTouchStart={() => { lastHunk.current = null; }}
      onPointerDown={pointerDown} onPointerMove={pointerMove} onPointerUp={pointerUp} onPointerCancel={stopDrag} onPointerLeave={stopDrag}
      onClickCapture={(event) => { if (suppressClick.current) { suppressClick.current = false; event.stopPropagation(); } }}
      onClick={annotateRow} onKeyDown={keys}>
      {picking ? <RangePrompt picking={picking} cancel={() => open(picking.first, picking.first, startButton.current, picking.body)} /> : null}
      {jump && !picking && jump.root === checkout.root && !target ? <p className={styles.note} role="status">These lines changed. The original excerpt is in your draft.</p> : null}
      <PatchRows view={view} hunks={hunks} file={file} fileView={fileView} gutters={gutters} markup={markup}
        plain={plain} wrap={wrap} split={split} limit={shown} showMore={() => setLimit(shown + visibleLineLimit)} />
    </div>
  </>;
}
