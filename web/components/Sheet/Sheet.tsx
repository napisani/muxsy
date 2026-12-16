import { useEffect, useRef, type ReactNode } from "react";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./Sheet.module.css";

// Sheet holds what is open over the list on a narrow screen. Escape and the
// close button close it, and focus moves into it as it opens.
export function Sheet({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const panel = useRef<HTMLDivElement>(null);
  useEffect(() => {
    panel.current?.focus();
  }, []);
  useEffect(() => {
    function escape(event: KeyboardEvent) {
      if (event.key === "Escape" && !event.defaultPrevented && !panel.current?.querySelector(":popover-open")) {
        onClose();
      }
    }
    window.addEventListener("keydown", escape);
    return () => window.removeEventListener("keydown", escape);
  }, [onClose]);
  return (
    <div className={styles.scrim}>
      <div ref={panel} className={styles.sheet} role="dialog" aria-modal="true" aria-label={label} tabIndex={-1}>
        <button type="button" className={styles.close} onClick={onClose}>
          <Icon name="close" />
          <span className="visually-hidden">Close</span>
        </button>
        {children}
      </div>
    </div>
  );
}
