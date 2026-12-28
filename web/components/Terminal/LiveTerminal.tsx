import { lazy, Suspense } from "react";
import styles from "./Terminal.module.css";

// xterm.js is large, so its chunk loads only when a terminal opens.
const Terminal = lazy(async () => ({
  default: (await import("./Terminal.tsx")).Terminal,
}));

export function LiveTerminal({ pane, label }: { pane: string; label: string }) {
  return (
    <Suspense
      fallback={
        <div className={styles.terminal}>
          <p className={styles.bar} role="status">
            Opening its terminal…
          </p>
        </div>
      }
    >
      <Terminal pane={pane} label={label} />
    </Suspense>
  );
}
