// A terminal screen made safe to draw, as present.Colors makes it for the
// picker: of its escape sequences only SGR (colors and styles) is read, every
// other sequence and control character is dropped, and tabs become spaces.

export type Style = {
  fg?: string;
  bg?: string;
  bold?: boolean;
  dim?: boolean;
  italic?: boolean;
  underline?: boolean;
  inverse?: boolean;
};

export type Segment = { text: string; style: Style };

export type Line = Segment[];

// The 16 basic colors are the theme's (styles/theme.css), so a screen's red
// is the page's red.
function basic(index: number): string {
  return `var(--ansi-${index})`;
}

const cube = [0, 95, 135, 175, 215, 255];

function indexed(index: number): string {
  if (index < 16) {
    return basic(index);
  }

  if (index < 232) {
    const n = index - 16;

    return `rgb(${cube[Math.floor(n / 36)]}, ${cube[Math.floor(n / 6) % 6]}, ${cube[n % 6]})`;
  }

  const level = 8 + (index - 232) * 10;

  return `rgb(${level}, ${level}, ${level})`;
}

// extended reads 5;n or 2;r;g;b after a 38 or 48, returning the color and how
// many parameters it used.
function extended(params: number[], at: number): [string | undefined, number] {
  if (params[at] === 5 && params[at + 1] !== undefined) {
    return [indexed(params[at + 1] ?? 0), 2];
  }

  if (params[at] === 2 && params[at + 3] !== undefined) {
    return [`rgb(${params[at + 1]}, ${params[at + 2]}, ${params[at + 3]})`, 4];
  }

  return [undefined, 1];
}

// The SGR codes that set or clear one attribute.
const attributes = new Map<number, Partial<Style>>([
  [1, { bold: true }],
  [2, { dim: true }],
  [3, { italic: true }],
  [4, { underline: true }],
  [7, { inverse: true }],
  [22, { bold: false, dim: false }],
  [23, { italic: false }],
  [24, { underline: false }],
  [27, { inverse: false }],
  [39, { fg: undefined }],
  [49, { bg: undefined }],
]);

// basicColor is what a 30-37, 40-47, 90-97 or 100-107 code sets.
function basicColor(code: number): Partial<Style> | undefined {
  if (code >= 30 && code <= 37) {
    return { fg: basic(code - 30) };
  }

  if (code >= 40 && code <= 47) {
    return { bg: basic(code - 40) };
  }

  if (code >= 90 && code <= 97) {
    return { fg: basic(code - 90 + 8) };
  }

  if (code >= 100 && code <= 107) {
    return { bg: basic(code - 100 + 8) };
  }

  return undefined;
}

function applySGR(style: Style, params: string[]): Style {
  if (params.length === 0) {
    return {};
  }

  let next: Style = { ...style };

  for (let index = 0; index < params.length; index++) {
    const field = params[index] ?? "";
    const [head, ...subparams] = field.split(":");
    const code = Number(head);

    if (subparams.length > 0) {
      if (code === 38 || code === 48) {
        // Colon RGB can carry a color-space field before the three channels.
        const [mode, space, ...channels] = subparams;
        let values = subparams;

        if (mode === "2" && subparams.length === 5) {
          if (space !== "" && space !== "0") {
            continue;
          }

          values = [mode, ...channels];
        }

        const [color] = extended(values.map(Number), 0);

        if (color !== undefined) {
          next = code === 38 ? { ...next, fg: color } : { ...next, bg: color };
        }
      }
    } else if (code === 0) {
      next = {};
    } else if (code === 38 || code === 48) {
      const nextParams: number[] = [];

      for (const value of params.slice(index + 1, index + 5)) {
        if (value.includes(":")) {
          break;
        }

        nextParams.push(Number(value));
      }

      const [color, used] = extended(nextParams, 0);
      next = code === 38 ? { ...next, fg: color } : { ...next, bg: color };
      index += used;
    } else {
      next = { ...next, ...(attributes.get(code) ?? basicColor(code)) };
    }
  }

  return next;
}

// escapeEnd is where the escape sequence at start ends, and its SGR
// parameters when it is one.
function escapeEnd(
  text: string,
  start: number,
): [number, string[] | undefined] {
  const kind = text[start + 1];

  if (kind === "[") {
    let index = start + 2;

    while (
      index < text.length &&
      text.charCodeAt(index) >= 0x20 &&
      text.charCodeAt(index) <= 0x3f
    ) {
      index++;
    }

    if (index >= text.length) {
      return [text.length, undefined];
    }

    const final = text[index];
    const params = text.slice(start + 2, index);

    if (final === "m" && /^[0-9;:]*$/.test(params)) {
      return [index + 1, params === "" ? [] : params.split(";")];
    }

    return [index + 1, undefined];
  }

  if (
    kind === "]" ||
    kind === "P" ||
    kind === "_" ||
    kind === "^" ||
    kind === "X"
  ) {
    for (let index = start + 2; index < text.length; index++) {
      if (text[index] === "\u0007") {
        return [index + 1, undefined];
      }

      if (text[index] === "\u001b" && text[index + 1] === "\\") {
        return [index + 2, undefined];
      }
    }

    return [text.length, undefined];
  }

  return [Math.min(start + 2, text.length), undefined];
}

function printable(code: number): boolean {
  return code >= 0x20 && !(code >= 0x7f && code <= 0x9f);
}

export function parseScreen(screen: string): Line[] {
  const lines: Line[] = [[]];
  let style: Style = {};
  let text = "";

  const flush = () => {
    if (text) {
      lines[lines.length - 1]?.push({ text, style });
      text = "";
    }
  };

  for (let index = 0; index < screen.length;) {
    const char = screen[index] ?? "";

    if (char === "\u001b") {
      const [end, params] = escapeEnd(screen, index);

      if (params) {
        flush();
        style = applySGR(style, params);
      }

      index = end;
      continue;
    }

    if (char === "\n") {
      flush();
      lines.push([]);
    } else if (char === "\t") {
      text += " ";
    } else if (printable(char.charCodeAt(0))) {
      text += char;
    }

    index++;
  }

  flush();

  return lines;
}

export function screenText(lines: readonly Line[]): string {
  return lines
    .map((line) => line.map((segment) => segment.text).join(""))
    .join("\n");
}

function blank(line: Line): boolean {
  return line.every((segment) => segment.text.trim() === "");
}

// tidy trims the blank lines at either end and shrinks each run of blank
// lines inside to one, so an agent's padded screen fits, as the picker's
// preview does.
export function tidy(lines: readonly Line[]): Line[] {
  const kept: Line[] = [];

  for (const line of lines) {
    if (
      blank(line) &&
      (kept.length === 0 || blank(kept[kept.length - 1] ?? []))
    ) {
      continue;
    }

    kept.push(line);
  }

  while (kept.length > 0 && blank(kept[kept.length - 1] ?? [])) {
    kept.pop();
  }

  return kept;
}
