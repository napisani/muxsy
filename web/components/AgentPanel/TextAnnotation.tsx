import { useLayoutEffect, useRef, useState, type RefObject } from "react";
import { href } from "../../app/route.ts";
import { useAnnotationTools } from "../Annotations/annotationTools.ts";
import type { TextAnchor } from "../Annotations/annotation.ts";
import styles from "./AgentPanel.module.css";
import { captureTextAnchor, resolveTextAnchor } from "./textAnchor.ts";

const highlightName = "muxsy-annotation";

type Props = {
  address: string;
  /** The text of each Passage in the region, by its id. */
  passages: ReadonlyMap<string, string>;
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

function passageOf(node: Node, region: HTMLElement): HTMLElement | undefined {
  const within = node instanceof Element ? node : node.parentElement;
  const passage = within?.closest<HTMLElement>("[data-passage]");

  return passage && region.contains(passage) ? passage : undefined;
}

/** The latest passage that says text, since an agent can say the same twice. */
function passageWith(
  text: string,
  passages: ReadonlyMap<string, string>,
  region: HTMLElement,
): HTMLElement | undefined {
  return [...region.querySelectorAll<HTMLElement>("[data-passage]")].findLast(
    ({ dataset }) => passages.get(dataset.passage ?? "") === text,
  );
}

export function TextAnnotation({ address, passages, region, onJump }: Props) {
  const tools = useAnnotationTools();
  const enabled = tools?.enabled ?? false;
  const jump = tools?.jump?.kind === "text" ? tools.jump : undefined;

  const [selected, setSelected] = useState<{
    anchor: TextAnchor;
    position: { left: number; top: number };
  }>();

  const ignored = useRef<Range>(undefined);

  useLayoutEffect(() => {
    const scroller = region.current;

    if (!enabled || !scroller) {
      return;
    }

    function readSelection() {
      const selection = window.getSelection();

      if (!scroller || !selection?.rangeCount) {
        setSelected(undefined);

        return;
      }

      const range = selection.getRangeAt(0);
      const root = passageOf(range.startContainer, scroller);
      const text = passages.get(root?.dataset.passage ?? "");

      const anchor =
        range === ignored.current || !root || text === undefined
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
  }, [address, enabled, passages, region]);

  useLayoutEffect(() => {
    const scroller = region.current;

    const root =
      jump && scroller && passageWith(jump.reply, passages, scroller);

    if (!jump || !root) {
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
  }, [jump, onJump, passages, region]);

  const shown = new Set(passages.values());

  return (
    <>
      {jump && !shown.has(jump.reply) ? (
        <p className={styles.annotationStatus} role="status">
          That reply changed or is not loaded. The original excerpt is in your
          draft.
        </p>
      ) : null}
      {enabled && selected && shown.has(selected.anchor.reply) ? (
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
