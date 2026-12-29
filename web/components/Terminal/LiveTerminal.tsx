import { lazy, Suspense, type ComponentProps } from "react";
import styles from "./Terminal.module.css";

// xterm.js is large, so its chunk loads only when a terminal opens.
const Terminal = lazy(async () => ({
  default: (await import("./Terminal.tsx")).Terminal,
}));

export function LiveTerminal(props: ComponentProps<typeof Terminal>) {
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
      <Terminal key={`${props.host}/${props.pane}`} {...props} />
    </Suspense>
  );
}
