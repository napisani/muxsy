import type { CSSProperties } from "react";
import { usePinnedScroll } from "../../hooks/usePinnedScroll.ts";
import type { Line, Style } from "../../model/screen.ts";
import { JumpToLatest } from "./JumpToLatest.tsx";
import styles from "./Screen.module.css";

type Look = { className?: string; style?: CSSProperties };

function look(style: Style): Look {
  const classes = [
    style.bold && styles.bold,
    style.dim && styles.dim,
    style.italic && styles.italic,
    style.underline && styles.underline,
  ].filter(Boolean);

  const fg = style.inverse ? (style.bg ?? "var(--color-well)") : style.fg;
  const bg = style.inverse ? (style.fg ?? "var(--color-text)") : style.bg;
  const css: CSSProperties = {};

  if (fg) {
    css.color = fg;
  }

  if (bg) {
    css.backgroundColor = bg;
  }

  return {
    className: classes.length > 0 ? classes.join(" ") : undefined,
    style: fg || bg ? css : undefined,
  };
}

function Lines({ lines }: { lines: readonly Line[] }) {
  return lines.map((line, index) => (
    // A screen's lines have no identity beyond their position.
    // oxlint-disable-next-line react/no-array-index-key
    <span key={index}>
      {line.map((segment, at) => (
        // oxlint-disable-next-line react/no-array-index-key
        <span key={at} {...look(segment.style)}>
          {segment.text}
        </span>
      ))}
      {"\n"}
    </span>
  ));
}

export function Screen({
  lines,
  label,
}: {
  lines: readonly Line[];
  label: string;
}) {
  const { ref, onScroll, away, toEnd } = usePinnedScroll<
    HTMLPreElement,
    readonly Line[]
  >(lines);

  return (
    <figure className={styles.screen} aria-label={label}>
      <pre ref={ref} onScroll={onScroll} className={styles.lines} tabIndex={0}>
        <Lines lines={lines} />
      </pre>
      {away ? <JumpToLatest onJump={toEnd} /> : null}
    </figure>
  );
}
