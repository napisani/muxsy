type Reference = { href: string; excerpt: string };

export type TextAnchor = Reference & { kind: "text"; reply: string; start: number; end: number };
export type DiffSide = "HEAD" | "worktree";
export type DiffAnchor = Reference & { kind: "diff"; root: string; path: string; side: DiffSide; start: number; end: number };
export type Anchor = TextAnchor | DiffAnchor;
export type Annotation = { id: number; anchor: Anchor; body: string };

function diffLocation(anchor: DiffAnchor): string {
  const lines = anchor.start === anchor.end ? anchor.start : `${anchor.start}–${anchor.end}`;
  return `${lines} · ${anchor.side}`;
}

export function anchorLabel(anchor: Anchor): string {
  return anchor.kind === "text" ? "Last reply" : `${anchor.path}:${diffLocation(anchor)}`;
}

function messageLabel(anchor: Anchor): string {
  if (anchor.kind === "text") {
    return anchorLabel(anchor);
  }
  const path = JSON.stringify(anchor.path).replace(/[\u0085\u2028\u2029]/g, (char) => `\\u${char.charCodeAt(0).toString(16).padStart(4, "0")}`);
  return `${path}:${diffLocation(anchor)}`;
}

function quote(text: string): string {
  return text.split(/\r\n?|\n|[\u0085\u2028\u2029]/).map((line) => `> ${line}`).join("\n");
}

export function annotatedMessage(text: string, annotations: readonly Annotation[]): string {
  if (!annotations.length) {
    return text.trim();
  }
  const notes = annotations.map(({ anchor, body }, index) =>
    `${index + 1}. ${messageLabel(anchor)}\n\n${quote(anchor.excerpt)}\n\nAnnotation: ${body}`,
  );
  return [text.trim(), "Annotations", ...notes].filter(Boolean).join("\n\n");
}
