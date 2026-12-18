import styles from "./AgentPanel.module.css";
import type { useAgentView } from "./useAgentView.ts";

export function AgentViewSwitch({ mode, select, className, compact, popoverTarget }: ReturnType<typeof useAgentView> & { className?: string; compact?: boolean; popoverTarget?: string }) {
  const classes = [styles.viewSwitch, compact && styles.compactSwitch, className].filter(Boolean).join(" ");

  const buttons = (
    <div className={classes} role="group" aria-label="View">
      {(["text", "terminal"] as const).map((option) => (
        <button key={option} type="button" aria-pressed={mode === option} onClick={() => select(option)}
          popoverTarget={popoverTarget} popoverTargetAction={popoverTarget ? "hide" : undefined}>
          {option === "terminal" ? "Terminal" : "Text"}
        </button>
      ))}
    </div>
  );

  return popoverTarget ? <div className={styles.menuView}><span>View</span>{buttons}</div> : buttons;
}
