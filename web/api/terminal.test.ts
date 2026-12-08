import { afterEach, describe, expect, it, vi } from "vitest";
import { TerminalStream, type TerminalState } from "./terminal.ts";

afterEach(() => {
  vi.useRealTimers();
});

describe("TerminalStream", () => {
  it("backs off while no ticket can be bought, and gives up in the end", async () => {
    vi.useFakeTimers();
    const asked: number[] = [];
    const states: TerminalState[] = [];
    const stream = new TerminalStream("%1", () => {
      asked.push(Date.now());
      return Promise.reject(new Error("could not reach the daemon"));
    }, { onSize: () => {}, onData: () => {}, onState: (state) => states.push(state) });
    await vi.runAllTimersAsync();
    const waits = asked.slice(1).map((at, index) => at - (asked[index] ?? 0));
    expect(waits).toEqual([1000, 2000, 5000, 10_000, 10_000]);
    expect(states.at(-1)).toEqual({ state: "ended", problem: "Could not open its terminal: could not reach the daemon" });
    stream.close();
  });
});
