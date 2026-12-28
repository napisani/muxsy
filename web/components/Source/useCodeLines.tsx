import { Effect } from "effect";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent,
  type PointerEvent,
  type RefObject,
} from "react";
import { useAnnotationTools } from "../Annotations/annotationTools.ts";
import {
  type DiffAnchor,
  type FileAnchor,
  type DiffRange,
} from "../Annotations/annotation.ts";
import type { Line } from "../../model/source/changeModel.ts";
import type { LinePoint } from "../../model/source/diffAnchor.ts";
import type { PatchSyntax } from "../../model/source/diffSyntax.ts";
import { findMatches, type Match } from "../../model/source/diffRead.ts";
import {
  DiffTools,
  RangePrompt,
  type Gutters,
  type Picking,
} from "./CodeLines.tsx";

export function useCodeMarkup(
  path: string,
  view: readonly { lines: readonly Line[] }[],
  showTools: boolean,
  moveHunk?: (direction: 1 | -1) => void,
) {
  const [search, setSearch] = useState("");
  const query = showTools ? search : "";
  const [active, setActive] = useState(0);

  const { matches, truncated } = useMemo(
    () =>
      query.trim()
        ? findMatches(
            view.flatMap((hunk) => hunk.lines),
            query,
          )
        : { matches: [], truncated: false },
    [view, query],
  );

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

    return mountEffect(
      Effect.tryPromise(() => import("../../model/source/diffSyntax.ts")).pipe(
        Effect.flatMap(({ highlightPatch }) => highlightPatch(path, view)),
        Effect.orElseSucceed(() => undefined),
        Effect.map(setSyntax),
      ),
    );
  }, [path, view]);

  const find = showTools ? (
    <DiffTools
      query={query}
      matchIndex={matchIndex}
      count={matches.length}
      truncated={truncated}
      moveHunk={moveHunk}
      onQuery={(value) => {
        setSearch(value);
        setActive(0);
      }}
      setActive={setActive}
    />
  ) : null;

  return {
    find,
    matches,
    matchIndex,
    clearSearch: () => setSearch(""),
    markup: { syntax, matches: matchesByLine, active: matchIndex },
  };
}

export function useLineSelection({
  scroll,
  annotating,
  target,
  range,
  makeAnchor,
  canExtend,
}: {
  scroll: RefObject<HTMLDivElement | null>;
  annotating: boolean;
  target?: Gutters["target"];
  range?: DiffRange;
  makeAnchor: (
    first: LinePoint,
    last: LinePoint,
  ) => DiffAnchor | FileAnchor | undefined;
  canExtend: (point: LinePoint) => boolean;
}) {
  const startButton = useRef<HTMLElement>(null);
  const [picking, setPicking] = useState<Picking>();
  const [revealed, setRevealed] = useState<LinePoint>();
  const tools = useAnnotationTools();
  const [drag, setDrag] = useState<Gutters["drag"]>();

  const pressing = useRef<
    { pointer: number; point: LinePoint; x: number; y: number } | undefined
  >(undefined);

  const suppressClick = useRef(false);

  function open(
    first: LinePoint,
    last: LinePoint,
    focus?: HTMLElement | null,
    body?: string,
  ) {
    const anchor = makeAnchor(first, last);

    if (!anchor) {
      return;
    }

    const canRange = first.number === last.number && canExtend(first);

    setPicking(undefined);
    tools?.open(
      {
        anchor,
        body,
        selectRange: canRange
          ? (text) => {
              startButton.current = focus ?? null;
              setPicking({ first, body: text });
            }
          : undefined,
      },
      focus ?? scroll.current,
    );
  }

  const gutters: Gutters = {
    range,
    enabled: Boolean(tools?.enabled && (annotating || picking)),
    picking,
    target: picking ? undefined : target,
    drag,
    revealed: tools?.enabled ? revealed : undefined,
    pick: (point, button) =>
      open(picking?.first ?? point, point, button, picking?.body),
  };

  function onClick(
    event: MouseEvent,
    point: LinePoint | undefined,
    focus: HTMLElement | null | undefined,
  ) {
    if (
      !tools?.enabled ||
      event.currentTarget.ownerDocument.getSelection()?.isCollapsed === false
    ) {
      return;
    }

    if (!gutters.enabled) {
      setRevealed(point);
    } else if (point && focus) {
      gutters.pick(point, focus);
    }
  }

  function pointerDown(event: PointerEvent, point: LinePoint | undefined) {
    if (
      gutters.enabled &&
      point &&
      event.button === 0 &&
      event.pointerType !== "touch" &&
      !picking
    ) {
      pressing.current = {
        pointer: event.pointerId,
        point,
        x: event.clientX,
        y: event.clientY,
      };
    }
  }

  function dragEnd(event: PointerEvent, point: LinePoint | undefined) {
    const press = pressing.current;

    if (
      press &&
      event.pointerId === press.pointer &&
      point?.hunk === press.point.hunk &&
      point.side === press.point.side
    ) {
      return { first: press.point, last: point };
    }
  }

  function pointerMove(event: PointerEvent, point: LinePoint | undefined) {
    const range = dragEnd(event, point);

    if (
      event.buttons === 1 &&
      range &&
      range.first.number !== range.last.number
    ) {
      setDrag(range);
    } else if (drag) {
      setDrag(undefined);
    }
  }

  function stopDrag() {
    pressing.current = undefined;
    setDrag(undefined);
  }

  const run = useRunEffect();

  function pointerUp(
    event: PointerEvent,
    point: LinePoint | undefined,
    focus?: HTMLElement | null,
  ) {
    const press = pressing.current;
    const range = dragEnd(event, point);
    stopDrag();

    if (
      press &&
      event.pointerId === press.pointer &&
      Math.hypot(event.clientX - press.x, event.clientY - press.y) >= 5
    ) {
      suppressClick.current = true;
      run(
        Effect.sleep(1).pipe(
          Effect.andThen(
            Effect.sync(() => {
              suppressClick.current = false;
            }),
          ),
        ),
      );

      if (range && range.first.number !== range.last.number) {
        open(range.first, range.last, focus);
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
    onPointerDown: pointerDown,
    onPointerMove: pointerMove,
    onPointerUp: pointerUp,
    onPointerCancel: stopDrag,
    onPointerLeave: stopDrag,
    onClickCapture: (event: MouseEvent<HTMLDivElement>) => {
      if (suppressClick.current) {
        suppressClick.current = false;
        event.stopPropagation();
      }
    },
    onClick,
  };

  return {
    gutters,
    events,
    cancel,
    prompt: picking ? (
      <RangePrompt picking={picking} range={range} cancel={cancel} />
    ) : null,
  };
}
