import { useId, useLayoutEffect, useRef } from "react";
import { useFeedbackDetails } from "../../app/Feedback/useFeedbackDetails.ts";
import type { Details } from "../../app/Feedback/capture.ts";
import { usePageKeys } from "../../hooks/usePageKeys.ts";

/** The last reader used owns page shortcuts and diagnostics, including after focus moves to the header. */
export function useSourcePanel(
  openPicker: (() => void) | undefined,
  details: Details,
) {
  const root = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLElement>(null);
  const id = useId();

  // Hidden Activity trees stay in the document, but release their layout effects.
  useLayoutEffect(() => {
    const element = root.current;

    if (!element) {
      return;
    }

    element.dataset.sourcePanel = "";

    return () => {
      delete element.dataset.sourcePanel;
    };
  }, []);

  function activate() {
    const active = document.querySelector<HTMLElement>(
      '[data-source-panel="active"]',
    );

    if (active) {
      active.dataset.sourcePanel = "";
    }

    if (root.current) {
      root.current.dataset.sourcePanel = "active";
    }
  }

  function current() {
    return (
      root.current ===
      (document.querySelector('[data-source-panel="active"]') ??
        document.querySelector("[data-source-panel]"))
    );
  }

  usePageKeys((event) => {
    if (
      openPicker &&
      event.key === "p" &&
      (event.metaKey || event.ctrlKey) &&
      !event.shiftKey &&
      !event.altKey &&
      current()
    ) {
      event.preventDefault();
      openPicker();
    }
  });

  useFeedbackDetails(() =>
    current() ? { ...details, fileListWidth: list.current?.clientWidth } : {},
  );

  return {
    root: {
      ref: root,
      onFocusCapture: activate,
      onPointerDownCapture: activate,
    },
    list: { id, ref: list },
  };
}
