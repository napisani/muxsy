import styles from "./AgentPanel.module.css";
import type { useAgentView } from "./useAgentView.ts";

export function AgentViewSwitch({ mode, select, className, compact }: ReturnType<typeof useAgentView> & { className?: string; compact?: boolean }) {
  const classes = [styles.viewSwitch, compact && styles.compactSwitch, className].filter(Boolean).join(" ");
  return (
    <div className={classes} role="group" aria-label="View">
      {(["text", "terminal"] as const).map((option) => (
        <button key={option} type="button" aria-pressed={mode === option} onClick={() => select(option)}>
          {option === "terminal" ? "Terminal" : "Text"}
        </button>
      ))}
    </div>
  );
}
