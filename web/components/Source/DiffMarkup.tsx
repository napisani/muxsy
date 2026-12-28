import type { ThemedToken } from "shiki/core";
import styles from "./Source.module.css";
import type { Match, Span } from "../../model/source/diffRead.ts";

export function DiffMarkup({
  text,
  tokens = [],
  words = [],
  matches = [],
  active,
}: {
  text: string;
  tokens?: readonly ThemedToken[];
  words?: readonly Span[];
  matches?: readonly Match[];
  active?: number;
}) {
  if (!text || (!tokens.length && !words.length && !matches.length)) {
    return <code>{text || " "}</code>;
  }

  let end = 0;
  const colors: (Span & { color?: string })[] = [];

  for (const token of tokens) {
    const start = end;
    end += token.content.length;
    colors.push({ start, end, color: token.color });
  }

  const points = [
    ...new Set([
      0,
      text.length,
      ...[...colors, ...words, ...matches].flatMap(({ start, end }) => [
        start,
        end,
      ]),
    ]),
  ].sort((a, b) => a - b);

  return (
    <code>
      {points.slice(1).map((endAt, index) => {
        const start = points[index] ?? 0;

        const color = colors.find(
          (part) => part.start <= start && part.end > start,
        )?.color;

        const changed = words.some(
          (part) => part.start <= start && part.end > start,
        );

        const match = matches.find(
          (part) => part.start <= start && part.end > start,
        );

        const className = changed ? styles.wordEdit : undefined;
        const piece = text.slice(start, endAt);

        return match ? (
          <mark
            key={start}
            className={styles.match}
            data-match={match.at}
            data-active-match={match.at === active}
            style={{ color }}
          >
            {piece}
          </mark>
        ) : (
          <span key={start} className={className} style={{ color }}>
            {piece}
          </span>
        );
      })}
    </code>
  );
}
