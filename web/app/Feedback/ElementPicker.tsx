import { useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { overlayRoot } from "./capture.ts";
import styles from "./Feedback.module.css";

const targets =
  "button, a, input, textarea, select, summary, header, main, section, aside, nav, footer, [role=region], [role=separator]";

function describe(node: Element) {
  const role = node.getAttribute("role") ?? node.localName;
  const plain = node.childElementCount === 0 && node.matches("button,summary");

  const label =
    node.getAttribute("aria-label") ?? (plain ? node.textContent : "");

  const box = node.getBoundingClientRect();
  const position = `${Math.round(box.width)}×${Math.round(box.height)} at ${Math.round(box.x)},${Math.round(box.y)}`;

  return `${role}${label ? `: ${label.replace(/\s+/g, " ").trim().slice(0, 140)}` : ""} (${position})`;
}

function hit(x: number, y: number) {
  const node = document
    .elementsFromPoint(x, y)
    .find((element) => !element.closest("[data-feedback-picker]"));

  return node?.closest(targets) ?? node;
}

export function ElementPicker({
  finish,
}: {
  finish: (label?: string) => void;
}) {
  const shield = useRef<HTMLButtonElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const [node, setNode] = useState<Element>();
  const box = node?.getBoundingClientRect();
  const root = overlayRoot();

  useLayoutEffect(() => {
    shield.current?.focus();
  }, [root]);

  function step(delta: number) {
    const choices = [...root.querySelectorAll(targets)].filter(
      (el) =>
        el.getClientRects().length && !el.closest("[data-feedback-picker]"),
    );

    const index = node ? choices.indexOf(node) : -1;
    const start = index < 0 && delta < 0 ? 0 : index;
    const next = choices[(start + delta + choices.length) % choices.length];

    next?.scrollIntoView({ block: "nearest" });
    setNode(next);
  }

  return createPortal(
    <div
      className={styles.picker}
      data-feedback-picker=""
      role="dialog"
      aria-modal="true"
      aria-label="Pick an element"
      onKeyDown={(event) => {
        event.stopPropagation();

        if (event.key === "Escape") {
          event.preventDefault();
          finish();
        } else if (event.key === "Tab") {
          event.preventDefault();
          (event.target === shield.current ? cancel : shield).current?.focus();
        } else if (event.key === "ArrowUp" || event.key === "ArrowDown") {
          event.preventDefault();
          shield.current?.focus();
          step(event.key === "ArrowUp" ? -1 : 1);
        }
      }}
    >
      <button
        type="button"
        className={styles.shield}
        ref={shield}
        aria-label="Select highlighted element"
        onPointerMove={(event) => setNode(hit(event.clientX, event.clientY))}
        onClick={(event) => {
          const chosen =
            event.detail === 0 ? node : hit(event.clientX, event.clientY);

          if (chosen) {
            finish(describe(chosen));
          }
        }}
      />
      {box ? (
        <div
          className={styles.highlight}
          style={{
            top: box.top,
            left: box.left,
            width: box.width,
            height: box.height,
          }}
        />
      ) : null}
      <div className={styles.guide}>
        <span aria-live="polite">
          {node ? describe(node) : "Tap an element or use ↑ ↓ and Enter"}
        </span>
        <button type="button" ref={cancel} onClick={() => finish()}>
          Cancel
        </button>
      </div>
    </div>,
    root,
  );
}
