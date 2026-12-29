import { Clock, Effect } from "effect";
import { HttpProblem } from "./pairing.ts";
import { describe, expect, it, vi } from "bun:test";
import { TerminalStream, type TerminalState } from "./terminal.ts";

describe("TerminalStream", () => {
  it("backs off while no ticket can be bought, and gives up in the end", async () => {
    vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"] });
    const asked: number[] = [];
    const states: TerminalState[] = [];

    const stream = new TerminalStream(
      { host: "local", pane: "%1" },
      () =>
        Effect.gen(function* () {
          asked.push(yield* Clock.currentTimeMillis);

          return yield* new HttpProblem({
            message: "could not reach the daemon",
          });
        }),
      {
        onSize: () => {},
        onData: () => {},
        onState: (state) => states.push(state),
      },
    );

    await vi.runAllTimersAsync();
    const waits = asked.slice(1).map((at, index) => at - (asked[index] ?? 0));
    expect(waits).toEqual([1000, 2000, 5000, 10_000, 10_000]);
    expect(states.at(-1)).toEqual({
      state: "ended",
      problem: "Could not open its terminal: could not reach the daemon",
    });
    stream.close();
  });
});
