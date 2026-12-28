/** The portable workspace path dialect shared with Muxsy and Neovim scope. */

export type GlobParse =
  | { globs: string[]; error?: undefined }
  | {
      globs?: undefined;
      error: string;
    };

const tokens = new Map([
  ["**/", "(?:.*/)?"],
  ["**", ".*"],
  ["*", "[^/]*"],
  ["?", "[^/]"],
]);

/** Compiles one workspace-relative glob, or returns undefined for invalid syntax. */
export function globRegExp(glob: string): RegExp | undefined {
  const normalized = glob.replace(/^\.\//, "");

  const pattern = normalized.startsWith("/")
    ? normalized
    : normalized.replace(/\/+$/, "");

  if (!pattern || /^(?:\/)|(?:^|\/)\.\.(?:\/|$)|[\s,{}\\]|\/\//.test(pattern)) {
    return undefined;
  }

  if (pattern.split("/").some((part) => part.includes("**") && part !== "**")) {
    return undefined;
  }

  const anchored = pattern.includes("/") ? pattern : `**/${pattern}`;
  let source = "";

  for (const piece of anchored.match(/\[!?[A-Za-z0-9_.-]+\]|\*\*\/|\*\*|./g) ??
    []) {
    if (piece === "[" || piece === "]") {
      return undefined;
    }

    if (piece.startsWith("[!")) {
      source += `[^/${piece.slice(2)}`;
    } else if (piece.startsWith("[")) {
      source += `(?!/)${piece}`;
    } else {
      source += tokens.get(piece) ?? piece.replace(/[.+^$()|]/g, "\\$&");
    }
  }

  try {
    return new RegExp(`^${source}(?:/.*)?$`);
  } catch {
    return undefined;
  }
}

/** Splits text on commas and whitespace, or names the first invalid glob. */
export function parseGlobs(text: string): GlobParse {
  const globs: string[] = [];

  for (const pattern of text.split(/[\s,]+/).filter(Boolean)) {
    if (!globRegExp(pattern)) {
      return {
        error: `${pattern}: invalid workspace glob (use relative paths and well-formed character classes, without .. or braces)`,
      };
    }

    globs.push(pattern.replace(/^\.\//, "").replace(/\/+$/, ""));
  }

  return { globs };
}

/** An empty list matches everything; an invalid glob list matches nothing. */
export function globsMatcher(
  globs: readonly string[],
): (path: string) => boolean {
  const compiled = globs.map(globRegExp);

  return (path) =>
    !compiled.length ||
    (compiled.every((pattern) => pattern !== undefined) &&
      compiled.some((pattern) => pattern?.test(path)));
}
