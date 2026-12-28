import { useLayoutEffect, useRef, useState, type RefObject } from "react";
import { href } from "../../app/route.ts";
import { useAnnotationTools } from "../Annotations/annotationTools.ts";
import type { TextAnchor } from "../Annotations/annotation.ts";
import styles from "./AgentPanel.module.css";
import { captureTextAnchor, resolveTextAnchor } from "./textAnchor.ts";

const highlightName = "muxsy-annotation";

type Props = {
  address: string;
  text: string;
  content: RefObject<HTMLDivElement | null>;
  region: RefObject<HTMLDivElement | null>;
  onJump: (top: number) => void;
};

function positionOf(range: Range, scroller: HTMLElement) {
  const bounds = scroller.getBoundingClientRect();
  const top = Math.max(0, bounds.top);
  const left = Math.max(0, bounds.left);
  const right = Math.min(window.innerWidth, bounds.right);
  const bottom = Math.min(window.innerHeight, bounds.bottom);

  const visible = [...range.getClientRects()].filter(
    (rect) =>
      rect.right > left &&
      rect.left < right &&
      rect.bottom > top &&
      rect.top < bottom,
  );

  const first = visible[0];
  const last = visible.at(-1);

  if (!first || !last) {
    return undefined;
  }

  const spaceAbove = first.top - top;

  const y =
    spaceAbove >= 50
      ? first.top - 50
      : Math.max(top + 2, Math.min(last.bottom + 5, bottom - 46));

  return {
    left: Math.min(Math.max(first.left, left + 4), right - 98) - bounds.left,
    top: y - bounds.top,
  };
}

export function TextAnnotation({
  address,
  text,
  content,
  region,
  onJump,
}: Props) {
  const tools = useAnnotationTools();
  const enabled = tools?.enabled ?? false;
  const jump = tools?.jump?.kind === "text" ? tools.jump : undefined;

  const [selected, setSelected] = useState<{
    anchor: TextAnchor;
    position: { left: number; top: number };
  }>();

  const ignored = useRef<Range>(undefined);

  useLayoutEffect(() => {
    const root = content.current;
    const scroller = region.current;

    if (!enabled || !root || !scroller) {
      return;
    }

    function readSelection() {
      const selection = window.getSelection();

      if (!root || !scroller || !selection?.rangeCount) {
        setSelected(undefined);

        return;
      }

      const range = selection.getRangeAt(0);

      const anchor =
        range === ignored.current
          ? undefined
          : captureTextAnchor(root, selection, text, href("inbox", address));

      const position = anchor ? positionOf(range, scroller) : undefined;
      setSelected(anchor && position ? { anchor, position } : undefined);
    }

    document.addEventListener("selectionchange", readSelection);
    window.addEventListener("scroll", readSelection, {
      capture: true,
      passive: true,
    });
    window.addEventListener("resize", readSelection);
    const resize = new ResizeObserver(readSelection);
    resize.observe(scroller);

    return () => {
      document.removeEventListener("selectionchange", readSelection);
      window.removeEventListener("scroll", readSelection, true);
      window.removeEventListener("resize", readSelection);
      resize.disconnect();
    };
  }, [address, content, enabled, region, text]);

  useLayoutEffect(() => {
    const root = content.current;
    const scroller = region.current;

    if (!jump || jump.reply !== text || !root || !scroller) {
      return;
    }

    const range = resolveTextAnchor(root, jump);

    if (!range) {
      return;
    }

    const top =
      range.getBoundingClientRect().top - scroller.getBoundingClientRect().top;

    onJump(scroller.scrollTop + top - 22);
    scroller.focus({ preventScroll: true });

    if (window.CSS?.highlights && window.Highlight) {
      CSS.highlights.set(highlightName, new Highlight(range));

      return () => {
        CSS.highlights.delete(highlightName);
      };
    }

    const selection = window.getSelection();
    ignored.current = range;
    selection?.removeAllRanges();
    selection?.addRange(range);

    return () => {
      if (selection?.rangeCount && selection.getRangeAt(0) === range) {
        selection.removeAllRanges();
      }

      ignored.current = undefined;
    };
  }, [content, jump, onJump, region, text]);

  return (
    <>
      {jump && jump.reply !== text ? (
        <p className={styles.annotationStatus} role="status">
          This reply changed. The original excerpt is in your draft.
        </p>
      ) : null}
      {enabled && selected && selected.anchor.reply === text ? (
        <button
          type="button"
          className={styles.annotate}
          style={selected.position}
          onPointerDown={(event) => event.preventDefault()}
          onClick={() => {
            const { anchor } = selected;
            setSelected(undefined);
            window.getSelection()?.removeAllRanges();
            tools?.clearJump();
            tools?.open({ anchor }, region.current);
          }}
        >
          Annotate
        </button>
      ) : null}
    </>
  );
}
