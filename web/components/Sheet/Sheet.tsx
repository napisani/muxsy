import {
  useLayoutEffect,
  useRef,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { FeedbackButton } from "../../app/Feedback/Feedback.tsx";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./Sheet.module.css";

// Native dialog makes the document inert, but Tab can still leave for browser chrome.
function wrapFocus(event: KeyboardEvent<HTMLDialogElement>) {
  const panel = event.currentTarget;

  if (
    event.key !== "Tab" ||
    event.defaultPrevented ||
    panel.querySelector("dialog[open], :popover-open")
  ) {
    return;
  }

  const stops = [
    ...panel.querySelectorAll<HTMLElement>(
      "a[href], button, input, select, textarea, summary, [tabindex]",
    ),
  ].filter(
    (node) =>
      node.tabIndex >= 0 &&
      !node.matches(":disabled") &&
      !node.closest("[inert]") &&
      node.getClientRects().length,
  );

  const first = stops.at(0);
  const last = stops.at(-1);

  if (event.target === (event.shiftKey ? first : last)) {
    event.preventDefault();
    (event.shiftKey ? last : first)?.focus();
  }
}

export function Sheet({
  label,
  onClose,
  children,
}: {
  label: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const panel = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const dialog = panel.current;

    if (!dialog) {
      return;
    }

    dialog.showModal();

    return () => dialog.close();
  }, []);

  return (
    <dialog
      ref={panel}
      className={styles.sheet}
      aria-label={label}
      onKeyDown={wrapFocus}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
    >
      <button type="button" className={styles.close} onClick={onClose}>
        <Icon name="close" />
        <span className="visually-hidden">Close</span>
      </button>
      <FeedbackButton sheet />
      {children}
    </dialog>
  );
}
