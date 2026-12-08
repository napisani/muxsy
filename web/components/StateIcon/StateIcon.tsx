import type { Agent } from "../../api/contracts.ts";
import { stateIcon, stateText } from "../../model/present.ts";
import styles from "./StateIcon.module.css";

// StateIcon is an agent's state as the picker shows it; its words are for
// screen readers and the tooltip.
export function StateIcon({ agent }: { agent: Agent }) {
  const words = stateText(agent);
  return <span className={styles.icon} role="img" aria-label={words} title={words}>{stateIcon(agent)}</span>;
}

// StatusIcons are the distinct icons of a session's agents, as the picker's
// row shows them; a session with none shows nothing in their place.
export function StatusIcons({ icons, label }: { icons: readonly string[]; label: string }) {
  return (
    <span className={styles.icons} role="img" aria-label={icons.length > 0 ? label : "no agents"}>
      {icons.join("")}
    </span>
  );
}
