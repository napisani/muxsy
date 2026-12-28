import type { TextAnchor } from "../Annotations/annotation.ts";

export function captureTextAnchor(
  root: HTMLElement,
  selection: Selection,
  reply: string,
  href: string,
): TextAnchor | undefined {
  if (selection.rangeCount !== 1 || selection.isCollapsed) {
    return undefined;
  }

  const range = selection.getRangeAt(0);

  if (
    !root.contains(range.startContainer) ||
    !root.contains(range.endContainer)
  ) {
    return undefined;
  }

  const excerpt = selection.toString();

  if (!excerpt.trim()) {
    return undefined;
  }

  const prefix = document.createRange();
  prefix.selectNodeContents(root);
  prefix.setEnd(range.startContainer, range.startOffset);
  const start = prefix.toString().length;

  return {
    kind: "text",
    reply,
    href,
    excerpt,
    start,
    end: start + range.toString().length,
  };
}

export function resolveTextAnchor(
  root: HTMLElement,
  anchor: TextAnchor,
): Range | undefined {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  const range = document.createRange();
  let offset = 0;
  let started = false;

  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const end = offset + (node.nodeValue?.length ?? 0);

    if (!started && anchor.start < end) {
      range.setStart(node, anchor.start - offset);
      started = true;
    }

    if (started && anchor.end <= end) {
      range.setEnd(node, anchor.end - offset);

      return range;
    }

    offset = end;
  }

  return undefined;
}
