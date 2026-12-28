import { act, renderHook } from "@testing-library/react";
import { Deferred, Effect } from "effect";
import { expect, it } from "bun:test";
import { usePoll } from "./usePoll.ts";

it("cancels a superseded read, then reads anew after unmount and remount", async () => {
  const older = Deferred.makeUnsafe<string>();
  const newer = Deferred.makeUnsafe<string>();
  const canceled: string[] = [];

  const read = (key: string) =>
    Deferred.await(key === "old" ? older : newer).pipe(
      Effect.onInterrupt(() =>
        Effect.sync(() => {
          canceled.push(key);
        }),
      ),
    );

  const first = renderHook(({ key }) => usePoll(key, () => read(key), 10_000), {
    initialProps: { key: "old" },
  });

  expect(first.result.current).toEqual({ state: "loading" });
  first.rerender({ key: "new" });
  await act(() => Effect.runPromise(Deferred.succeed(newer, "new value")));
  await act(() => Effect.runPromise(Deferred.succeed(older, "late value")));
  expect(canceled).toEqual(["old"]);
  expect(first.result.current).toEqual({ state: "ready", data: "new value" });
  first.unmount();

  const second = renderHook(() => usePoll("old", () => read("old"), 10_000));

  expect(second.result.current).toEqual({ state: "ready", data: "late value" });
  second.unmount();
});
