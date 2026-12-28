import type { KeyboardEvent } from "react";

export function fuzzy(path: string, query: string): boolean {
  let at = 0;
  const name = path.toLowerCase();

  for (const char of query.toLowerCase()) {
    at = name.indexOf(char, at);

    if (at === -1) {
      return false;
    }

    at++;
  }

  return true;
}

export function fileKeys(event: KeyboardEvent<HTMLDivElement>) {
  const down = event.key === "ArrowDown" || event.key === "j";
  const up = event.key === "ArrowUp" || event.key === "k";

  if (!down && !up) {
    return;
  }

  const rows = [...event.currentTarget.querySelectorAll("button")];

  const next =
    rows[
      rows.findIndex((row) => row === document.activeElement) + (down ? 1 : -1)
    ];

  if (next) {
    event.preventDefault();
    next.focus();
  }
}
