import { annotatedMessage } from "../components/Annotations/annotation.ts";

type Separator =
  "\n" | "\r" | "\u0085" | "\u2028" | "\u2029" | "\v" | "\f" | "\r\n";

let separator: Separator = "\n";
let trailing = false;

export function excerpt(lineBreak: Separator, includeBlank: boolean) {
  separator = lineBreak;
  trailing = includeBlank;
}

export function everyExcerptLineRemainsQuoted(): boolean {
  const message = annotatedMessage("Please read", [
    {
      id: 1,
      body: "Look here",
      anchor: {
        kind: "text",
        href: "#",
        reply: "fixture",
        start: 1,
        end: 2,
        excerpt: `first${separator}second${trailing ? separator : ""}`,
      },
    },
  ]);

  return (
    message ===
    `Please read\n\nAnnotations\n\n1. Last reply\n\n> first\n> second${
      trailing ? "\n> " : ""
    }\n\nAnnotation: Look here`
  );
}
