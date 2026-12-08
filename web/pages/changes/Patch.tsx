import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import type { DiffAnchor, DiffSide } from "../../components/Annotations/annotation.ts";
import type { FileChange, Line } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";
import { anchorDiff, includesLine, lineNumber, type Checkout, type LinePoint } from "./diffAnchor.ts";

const visibleLineLimit = 4000;
const marks = { added: "+", deleted: "−", same: "", note: "" } satisfies Record<Line["kind"], string>;

type Picking = { first: LinePoint; body: string };
type Gutters = { enabled: boolean; picking?: Picking; target?: DiffAnchor; pick: (point: LinePoint, button: HTMLElement) => void };

function Gutter({ line, side, hunk, gutters }: { line?: Line; side: DiffSide; hunk: number; gutters: Gutters }) {
  const number = line && lineNumber(line, side);
  if (number === undefined || !gutters.enabled) {
    return <span>{number}</span>;
  }
  const first = gutters.picking?.first;
  const eligible = !first || (first.side === side && first.hunk === hunk);
  const mark = first ? eligible && first.number === number : includesLine(gutters.target, side, number);
  const label = !first ? `Annotate ${side} line ${number}` : `End range at ${side} line ${number}`;
  return <button type="button" className={styles.gutter} aria-label={label} disabled={!eligible}
    title={label} data-line={number} data-side={side} data-anchor={mark}
    onClick={(event) => gutters.pick({ hunk, side, number }, event.currentTarget)}>{number}</button>;
}

function Row({ line, side, hunk, gutters }: { line?: Line; side: "before" | "after" | "unified"; hunk: number; gutters: Gutters }) {
  const mark = line ? marks[line.kind] : "";
  return <div className={styles.line} data-kind={line?.kind ?? "empty"} data-unified={side === "unified"}>
    {side !== "after" ? <Gutter line={line} side="HEAD" hunk={hunk} gutters={gutters} /> : null}
    {side !== "before" ? <Gutter line={line} side="worktree" hunk={hunk} gutters={gutters} /> : null}
    <span>{mark}</span><code>{line?.text || " "}</code>
  </div>;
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

type RowsProps = { lines: readonly Line[]; split: boolean; hunk: number; gutters: Gutters };

function Rows({ lines, split, hunk, gutters }: RowsProps) {
  if (!split) {
    return lines.map((line, index) => <Row key={index} line={line} side="unified" hunk={hunk} gutters={gutters} />);
  }
  const paired = lines[0]?.kind === "same" || lines[0]?.kind === "note";
  const before = paired ? lines : lines.filter((line) => line.kind === "deleted");
  const after = paired ? lines : lines.filter((line) => line.kind === "added");
  return Array.from({ length: Math.max(before.length, after.length) }, (_, index) => <div className={styles.pair} key={index}>
    <Row line={before[index]} side="before" hunk={hunk} gutters={gutters} />
    <Row line={after[index]} side="after" hunk={hunk} gutters={gutters} />
  </div>);
}

function Context({ lines, split, hunk, gutters }: RowsProps) {
  const [open, setOpen] = useState(false);
  if (lines.length <= 6) {
    return <Rows lines={lines} split={split} hunk={hunk} gutters={gutters} />;
  }
  const middle = lines.slice(2, -2);
  const { target } = gutters;
  const revealed = Boolean(target && middle.some((line) => includesLine(target, target.side, lineNumber(line, target.side) ?? -1)));
  return <>
    <Rows lines={lines.slice(0, 2)} split={split} hunk={hunk} gutters={gutters} />
    {revealed ? null : <button className={styles.context} type="button" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide unchanged lines" : `Show ${middle.length} unchanged lines`}</button>}
    {open || revealed ? <Rows lines={middle} split={split} hunk={hunk} gutters={gutters} /> : null}
    <Rows lines={lines.slice(-2)} split={split} hunk={hunk} gutters={gutters} />
  </>;
}

function patchView(file: FileChange) {
  let remaining = visibleLineLimit;
  const hunks = [];
  for (const [index, hunk] of file.hunks.entries()) {
    if (!remaining) {
      break;
    }
    const lines = hunk.lines.slice(0, remaining);
    remaining -= lines.length;
    hunks.push({ heading: hunk.heading, lines, groups: blocks(lines), index });
  }
  return hunks;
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

type Props = { file: FileChange; split: boolean; wrap: boolean; positions: Map<string, number>; checkout: Checkout };

export function Patch({ file, split, wrap, positions, checkout }: Props) {
  const scroll = useRef<HTMLDivElement>(null);
  const startButton = useRef<HTMLElement>(null);
  const [picking, setPicking] = useState<Picking>();
  const tools = useAnnotationTools();
  const view = useMemo(() => patchView(file), [file]);
  const jump = tools?.jump?.kind === "diff" && tools.jump.path === checkout.path ? tools.jump : undefined;
  const target = picking ? undefined : matchingAnchor(jump, checkout, view);

  useLayoutEffect(() => {
    const region = scroll.current;
    if (region) {
      region.scrollTop = positions.get(file.path) ?? 0;
    }
  }, [file.path, positions]);
  useLayoutEffect(() => {
    const region = scroll.current;
    if (target && region) {
      const button = region.querySelector<HTMLButtonElement>(`[data-side="${target.side}"][data-line="${target.start}"]`);
      button?.scrollIntoView({ block: "nearest", inline: "nearest" });
      button?.focus({ preventScroll: true });
    }
  }, [split, target]);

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
    enabled: tools?.enabled ?? false, picking, target,
    pick: (point, button) => open(picking?.first ?? point, point, button, picking?.body),
  };
  function cancelRange() {
    if (picking) {
      open(picking.first, picking.first, startButton.current, picking.body);
      setPicking(undefined);
    }
  }

  let width: string | undefined;
  if (!wrap) {
    const longest = view.reduce((max, hunk) => hunk.lines.reduce((length, line) => Math.max(length, line.text.length), max), 0);
    width = `max(100%, ${split ? 2 * (longest + 16) : longest + 26}ch)`;
  }
  let content: ReactNode = <p className={styles.note}>{file.problem ?? (file.patch.includes("Binary files") ? "Binary file. No text diff." : "No text changes to display.")}</p>;
  if (view.length) {
    const truncated = file.hunks.reduce((count, hunk) => count + hunk.lines.length, 0) > visibleLineLimit;
    content = <div className={styles.patchRows} data-wrap={wrap} style={{ width }}>
      {split ? <div className={styles.sides}><span>Before · HEAD</span><span>After · worktree</span></div> : null}
      {view.map(({ heading, groups, index }) => <section key={index}>
        <h3 className={styles.hunk}>{heading}</h3>
        {groups.map((block) => block.kind === "same"
          ? <Context key={block.at} lines={block.lines} split={split} hunk={index} gutters={gutters} />
          : <Rows key={block.at} lines={block.lines} split={split} hunk={index} gutters={gutters} />)}
      </section>)}
      {truncated ? <p className={styles.note}>Only the first {visibleLineLimit.toLocaleString()} diff lines are shown.</p> : null}
    </div>;
  }
  return <div ref={scroll} tabIndex={0} role="region" aria-label="File diff" className={styles.patchScroll}
    onScroll={(event) => positions.set(file.path, event.currentTarget.scrollTop)}
    onKeyDown={(event) => { if (event.key === "Escape") { cancelRange(); } }}>
    {picking ? <RangePrompt picking={picking} cancel={cancelRange} /> : null}
    {jump && !picking && jump.root === checkout.root && !target ? <p className={styles.note} role="status">These lines changed. The original excerpt is in your draft.</p> : null}
    {content}
  </div>;
}
