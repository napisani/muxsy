import { describe, expect, it } from "bun:test";
import {
  arrowKey,
  fitFor,
  fontSizeFor,
  MAX_FONT,
  MIN_FONT,
  withCtrl,
} from "./keys.ts";

describe("arrowKey", () => {
  it("follows the program's cursor key mode", () => {
    expect(arrowKey("up", false)).toBe("\u001b[A");
    expect(arrowKey("left", true)).toBe("\u001bOD");
  });
});

describe("withCtrl", () => {
  it("makes letters and @[\\]^_ control codes and leaves the rest", () => {
    expect(withCtrl("c")).toBe("\u0003");
    expect(withCtrl("C")).toBe("\u0003");
    expect(withCtrl("[")).toBe("\u001b");
    expect(withCtrl("@")).toBe("\u0000");
    expect(withCtrl("1")).toBe("1");
    expect(withCtrl("ab")).toBe("ab");
  });
});

it("passes through non-ASCII text even when its uppercase spelling starts with an ASCII letter", () => {
  for (const text of ["ß", "ı", "ſ", "é", "🫶", "e\u0301"]) {
    expect(withCtrl(text)).toBe(text);
  }
});

describe("fontSizeFor", () => {
  it("fits the pane's columns in half pixels, between the bounds", () => {
    expect(fontSizeFor(600, 80, 0.6)).toBe(12);
    expect(fontSizeFor(2000, 80, 0.6)).toBe(MAX_FONT);
    expect(fontSizeFor(390, 200, 0.6)).toBe(MIN_FONT);
    expect(fontSizeFor(0, 80, 0.6)).toBe(MAX_FONT);
  });
});

describe("fitFor", () => {
  it("fits whole cells with a column and row to spare, and never fewer than a usable terminal", () => {
    expect(fitFor(780, 572, 0.6, 13)).toEqual({ cols: 99, rows: 37 });
    expect(fitFor(100, 40, 0.6, 12)).toEqual({ cols: 20, rows: 5 });
  });
});
