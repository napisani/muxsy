import { Effect } from "effect";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useEffect, useMemo, useRef, useState, type MouseEvent, type PointerEvent, type RefObject } from "react";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import { type DiffAnchor, type FileAnchor, type DiffRange } from "../../components/Annotations/annotation.ts";
import type { Line } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";
import type { LinePoint } from "./diffAnchor.ts";
import type { PatchSyntax } from "./diffSyntax.ts";
import { findMatches, type Match } from "./diffRead.ts";
import { DiffTools, RangePrompt, type Gutters, type Picking } from "./CodeLines.tsx";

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

function pointerLine(element: EventTarget | null) {
  const button = element instanceof Element ? element.closest<HTMLButtonElement>("button[data-hunk]:enabled") : undefined;
  const side = button?.dataset.side;

  if (!button || (side !== "before" && side !== "after")) {
    return undefined;
  }

  return { button, point: { hunk: Number(button.dataset.hunk), side, number: Number(button.dataset.line) } satisfies LinePoint };
}

export function useCodeMarkup(path: string, view: readonly { lines: readonly Line[] }[], showTools: boolean, moveHunk?: (direction: 1 | -1) => void) {
  const [search, setSearch] = useState("");
  const query = showTools ? search : "";
  const [active, setActive] = useState(0);

  const { matches, truncated } = useMemo(() => query.trim()
    ? findMatches(view.flatMap((hunk) => hunk.lines), query)
    : { matches: [], truncated: false }, [view, query]);

  const matchIndex = Math.min(active, matches.length - 1);
  const [syntax, setSyntax] = useState<PatchSyntax>();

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

  const find = showTools ? <DiffTools query={query} matchIndex={matchIndex} count={matches.length} truncated={truncated} moveHunk={moveHunk}
    onQuery={(value) => { setSearch(value); setActive(0); }} setActive={setActive} /> : null;

  return { find, matches, matchIndex, clearSearch: () => setSearch(""), markup: { syntax, matches: matchesByLine, active: matchIndex } };
}

export function useLineSelection({ scroll, annotating, target, range, makeAnchor, canExtend }: {
  scroll: RefObject<HTMLDivElement | null>; annotating: boolean; target?: Gutters["target"]; range?: DiffRange;
  makeAnchor: (first: LinePoint, last: LinePoint) => DiffAnchor | FileAnchor | undefined;
  canExtend: (point: LinePoint) => boolean;
}) {
  const startButton = useRef<HTMLElement>(null);
  const [picking, setPicking] = useState<Picking>();
  const [revealed, setRevealed] = useState<LinePoint>();
  const tools = useAnnotationTools();
  const [drag, setDrag] = useState<Gutters["drag"]>();
  const pressing = useRef<{ pointer: number; point: LinePoint; x: number; y: number } | undefined>(undefined);
  const suppressClick = useRef(false);

  function open(first: LinePoint, last: LinePoint, focus?: HTMLElement | null, body?: string) {
    const anchor = makeAnchor(first, last);

    if (!anchor) {
      return;
    }

    const canRange = first.number === last.number && canExtend(first);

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
    range, enabled: Boolean(tools?.enabled && (annotating || picking)), picking, target: picking ? undefined : target, drag,
    revealed: tools?.enabled ? revealed : undefined,
    pick: (point, button) => open(picking?.first ?? point, point, button, picking?.body),
  };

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

  function cancel() {
    setRevealed(undefined);

    if (picking) {
      open(picking.first, picking.first, startButton.current, picking.body);
    }
  }

  const events = {
    onPointerDown: pointerDown, onPointerMove: pointerMove, onPointerUp: pointerUp, onPointerCancel: stopDrag, onPointerLeave: stopDrag,
    onClickCapture: (event: MouseEvent<HTMLDivElement>) => { if (suppressClick.current) { suppressClick.current = false; event.stopPropagation(); } },
    onClick: (event: MouseEvent<HTMLDivElement>) => annotateRow(event, tools?.enabled && !gutters.enabled ? setRevealed : undefined),
  };

  return { gutters, events, cancel, prompt: picking ? <RangePrompt picking={picking} range={range} cancel={cancel} /> : null };
}
