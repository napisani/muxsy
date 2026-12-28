import { describe, expect, it } from "bun:test";
import { parseScreen, tidy } from "./screen.ts";

describe("parseScreen", () => {
  it("keeps colors and styles and drops every other sequence", () => {
    const lines = parseScreen(
      "\u001b[1;38;5;208mwarn\u001b[0m ok\u001b]0;title\u0007\u001b[2J\u0008!\nnext\u001b[38;2;1;2;3mrgb",
    );

    expect(lines).toEqual([
      [
        { text: "warn", style: { bold: true, fg: "rgb(255, 135, 0)" } },
        { text: " ok!", style: {} },
      ],
      [
        { text: "next", style: {} },
        { text: "rgb", style: { fg: "rgb(1, 2, 3)" } },
      ],
    ]);
  });

  it("keeps colon-delimited RGB colors and following style parameters separate", () => {
    expect(
      parseScreen("\u001b[1;38:2::240:64:32;48:2:7:8:9mX\u001b[0mY"),
    ).toEqual([
      [
        {
          text: "X",
          style: { bold: true, fg: "rgb(240, 64, 32)", bg: "rgb(7, 8, 9)" },
        },
        { text: "Y", style: {} },
      ],
    ]);
  });

  it("maps the sixteen basic colors to the theme", () => {
    expect(parseScreen("\u001b[31ma\u001b[92mb\u001b[44mc")[0]).toEqual([
      { text: "a", style: { fg: "var(--ansi-1)" } },
      { text: "b", style: { fg: "var(--ansi-10)" } },
      { text: "c", style: { fg: "var(--ansi-10)", bg: "var(--ansi-4)" } },
    ]);
  });

  it("never lets an unterminated sequence swallow the text before it", () => {
    expect(parseScreen("before\u001b]8;;http://x")).toEqual([
      [{ text: "before", style: {} }],
    ]);
  });
});

describe("tidy", () => {
  it("trims blank lines at the ends and shrinks runs inside to one", () => {
    const text = (lines: ReturnType<typeof tidy>) =>
      lines.map((line) => line.map((segment) => segment.text).join(""));

    expect(text(tidy(parseScreen("\n\nbusy\n\n\n\nprompt\n   \n\n")))).toEqual([
      "busy",
      "",
      "prompt",
    ]);
  });
});
