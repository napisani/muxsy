import { useState, useMemo, type ReactNode } from "react";
import { DaemonContext } from "../hooks/useDaemon.ts";
import type { Plugin } from "../extensions/contracts.ts";
import { MockDaemon } from "./MockDaemon.ts";
import styles from "./PluginPreview.module.css";

export default function PluginPreview({
  plugin,
  children,
}: {
  plugin: Plugin;
  children: ReactNode;
}) {
  const [now] = useState(() => Date.now());

  const store = useMemo(
    () => new MockDaemon(now, undefined, plugin),
    [plugin, now],
  );

  return (
    <DaemonContext value={store}>
      <div className={styles.preview}>
        <div className={styles.notice} role="status">
          Preview · {plugin.id} · Sample data only{" "}
          <a href="/#/settings">Exit preview</a>
        </div>
        {children}
      </div>
    </DaemonContext>
  );
}
