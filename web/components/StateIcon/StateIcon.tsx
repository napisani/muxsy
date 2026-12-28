import type { Agent } from "../../api/contracts.ts";
import { stateIcon, stateText } from "../../model/present.ts";
import { Icon, type IconName } from "../Icon/Icon.tsx";
import styles from "./StateIcon.module.css";

// The picker glyphs are parity-tested against Go, but browser emoji vary by platform.
const symbols = new Map<string, IconName>([
  ["🤖", "ciPending"],
  ["✋", "approval"],
  ["💬", "message"],
  ["⏸", "pause"],
  ["❔", "unknown"],
  ["✅", "ciPassing"],
  ["⏹", "stop"],
  ["❌", "ciFailing"],
]);

function symbol(glyph: string) {
  const name = symbols.get(glyph);

  return name ? (
    <span key={glyph} data-symbol={name}>
      <Icon name={name} />
    </span>
  ) : null;
}

const programs = new Map<string, IconName>([
  ["pi", "pi"],
  ["claude", "claude"],
  ["codex", "codex"],
  ["devin", "devin"],
  ["devin-cloud", "cloud"],
]);

export function AgentGlyph({ kind }: { kind: string }) {
  return (
    <span className={styles.icon} title={kind}>
      <Icon name={programs.get(kind) ?? "unknown"} label={kind} size="sm" />
    </span>
  );
}

export function StateIcon({ agent }: { agent: Agent }) {
  const words = stateText(agent);

  return (
    <span className={styles.icon} role="img" aria-label={words} title={words}>
      {symbol(stateIcon(agent))}
    </span>
  );
}

// StatusIcons are the distinct icons of a session's agents, as the picker's
// row shows them; a session with none shows nothing in their place.
export function StatusIcons({
  icons,
  label,
}: {
  icons: readonly string[];
  label: string;
}) {
  return (
    <span
      className={styles.icons}
      role="img"
      aria-label={icons.length > 0 ? label : "no agents"}
    >
      {icons.map(symbol)}
    </span>
  );
}
