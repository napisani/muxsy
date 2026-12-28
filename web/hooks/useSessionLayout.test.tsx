import { act, renderHook } from "@testing-library/react";
import { expect, it } from "bun:test";
import { rememberLayout, useSessionChoice } from "./useSessionLayout.ts";

it("keeps each session's choice apart, and what another tab saved", () => {
  const first = renderHook(() => useSessionChoice("local/a", "view"));
  const second = renderHook(() => useSessionChoice("local/b", "view"));

  act(() => first.result.current[1]("text"));
  expect(first.result.current[0]).toBe("text");
  expect(second.result.current[0]).toBeUndefined();

  localStorage.setItem(
    "muxsy.session-layouts",
    JSON.stringify({ "local/b": { view: "terminal" } }),
  );
  act(() => first.result.current[1]("terminal"));
  expect(second.result.current[0]).toBe("terminal");
});

it("forgets the sessions left longest ago", () => {
  const oldest = renderHook(() => useSessionChoice("local/oldest", "view"));

  act(() => oldest.result.current[1]("text"));
  act(() => {
    for (let index = 0; index < 200; index++) {
      rememberLayout(`local/${index}`, { view: "text" });
    }
  });
  expect(oldest.result.current[0]).toBeUndefined();
});
