import type { SessionChanges } from "../../api/contracts.ts";

type Reference = { href: string; excerpt: string };

export type TextAnchor = Reference & {
  kind: "text";
  reply: string;
  start: number;
  end: number;
};

export type DiffSide = "before" | "after";

export type DiffRange = Pick<
  SessionChanges["review"],
  "before" | "after" | "published"
>;

export type DiffAnchor = Reference & {
  kind: "diff";
  reviewKey: string;
  root: string;
  path: string;
  previousPath?: string;
  range: DiffRange;
  side: DiffSide;
  start: number;
  end: number;
};

export type FileAnchor = Reference & {
  kind: "file";
  checkout: string;
  fingerprint: string;
  path: string;
  start: number;
  end: number;
};

export type Anchor = TextAnchor | DiffAnchor | FileAnchor;

export type Annotation = { id: number; anchor: Anchor; body: string };

export function sideName(range: DiffRange | undefined, side: DiffSide): string {
  if (!range) {
    return "worktree";
  }

  if (side === "before") {
    return range.published ? "merge base" : "HEAD";
  }

  return range.after ? "published head" : "worktree";
}

function sourcePath(anchor: DiffAnchor | FileAnchor): string {
  return anchor.kind === "diff" && anchor.side === "before"
    ? (anchor.previousPath ?? anchor.path)
    : anchor.path;
}

function codeLocation(anchor: DiffAnchor | FileAnchor): string {
  const lines =
    anchor.start === anchor.end
      ? anchor.start
      : `${anchor.start}–${anchor.end}`;

  if (anchor.kind === "file") {
    return `${lines} · live worktree`;
  }

  const { published } = anchor.range;

  const scope = published
    ? ` · ${published.noun} ${published.label}${anchor.range.after ? "" : " + local"}`
    : "";

  return `${lines} · ${sideName(anchor.range, anchor.side)}${scope}`;
}

export function anchorLabel(anchor: Anchor): string {
  return anchor.kind === "text"
    ? "Last reply"
    : `${sourcePath(anchor)}:${codeLocation(anchor)}`;
}

function messageLabel(anchor: Anchor): string {
  if (anchor.kind === "text") {
    return anchorLabel(anchor);
  }

  const path = JSON.stringify(sourcePath(anchor)).replace(
    /[\u0085\u2028\u2029]/g,
    (char) => `\\u${char.charCodeAt(0).toString(16).padStart(4, "0")}`,
  );

  if (anchor.kind === "file") {
    return `${path}:${codeLocation(anchor)}`;
  }

  const { before, after, published } = anchor.range;

  const scope = published
    ? ` · ${published.repository}${published.label} · base ${published.base} · head ${published.head_repository}@${published.head}`
    : "";

  return `${path}:${codeLocation(anchor)}\nComparison: ${before} → ${after ?? "live worktree"}${scope}`;
}

function quote(text: string): string {
  return text
    .split(/\r\n?|[\n\v\f\u0085\u2028\u2029]/)
    .map((line) => `> ${line}`)
    .join("\n");
}

export function annotatedMessage(
  text: string,
  annotations: readonly Annotation[],
): string {
  if (!annotations.length) {
    return text.trim();
  }

  const notes = annotations.map(
    ({ anchor, body }, index) =>
      `${index + 1}. ${messageLabel(anchor)}\n\n${quote(anchor.excerpt)}\n\nAnnotation: ${body}`,
  );

  return [text.trim(), "Annotations", ...notes].filter(Boolean).join("\n\n");
}
