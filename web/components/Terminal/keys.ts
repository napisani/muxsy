// What the on-screen keys send, as a terminal's keyboard would, and how large
// a pane's text can be drawn to fit the page.
import type { Grid } from "../../api/terminal.ts";

export type Arrow = "up" | "down" | "right" | "left";

const arrowFinal = {
  up: "A",
  down: "B",
  right: "C",
  left: "D",
} as const satisfies Record<Arrow, string>;

// arrowKey is an arrow's sequence: a program that set application cursor keys
// (DECCKM), as most full-screen ones do, reads ESC O.
export function arrowKey(arrow: Arrow, applicationCursor: boolean): string {
  return `\u001b${applicationCursor ? "O" : "["}${arrowFinal[arrow]}`;
}

// withCtrl is a typed character held with Ctrl: a letter, or one of @[\]^_,
// becomes its control code; anything else is sent as typed.
export function withCtrl(data: string): string {
  if (data.length !== 1 || data.charCodeAt(0) > 0x7f) {
    return data;
  }

  const code = data.toUpperCase().charCodeAt(0);

  if (code >= 0x40 && code <= 0x5f) {
    return String.fromCharCode(code - 0x40);
  }

  if (data === "?") {
    return "\u007f";
  }

  return data;
}

export const MIN_FONT = 7;
export const MAX_FONT = 13;

// fontSizeFor is the largest font, in half pixels, that fits cols columns in
// width, given a column's width per pixel of font; below MIN_FONT the pane
// scrolls sideways instead.
export function fontSizeFor(
  width: number,
  cols: number,
  advance: number,
): number {
  if (width <= 0 || cols <= 0 || advance <= 0) {
    return MAX_FONT;
  }

  // A cell is rounded to whole device pixels, so leave a little room.
  const fits = Math.floor(((width * 0.98) / (cols * advance)) * 2) / 2;

  return Math.min(MAX_FONT, Math.max(MIN_FONT, fits));
}

// LINE_HEIGHT is the terminal's line height, as a multiple of its font.
export const LINE_HEIGHT = 1.1;

// fitFor is how many columns and rows fit a box at font, for the pane to be
// sized to while the person types; a cell's rounding to whole pixels is left
// room for.
export function fitFor(
  width: number,
  height: number,
  advance: number,
  font: number,
): Grid {
  const cell = Math.ceil(advance * font * 100) / 100;
  const line = Math.ceil(font * LINE_HEIGHT);

  return {
    cols: Math.max(20, Math.floor(width / cell) - 1),
    rows: Math.max(5, Math.floor(height / line) - 1),
  };
}
