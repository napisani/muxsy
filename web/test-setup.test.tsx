import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "bun:test";

const realSetTimeout = globalThis.setTimeout;
const realFetch = globalThis.fetch;
const reconnect = vi.fn();

it("sets the daemon test origin and permits temporary timers, globals and DOM state", () => {
  expect(location.href).toBe("http://muxsy.test/");

  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  vi.stubGlobal("fetch", vi.fn());
  setTimeout(reconnect, 1000);
  localStorage.setItem("muxsy.pairing", "fixture");
  render(<button>Reconnect</button>);

  expect(globalThis.setTimeout).not.toBe(realSetTimeout);
  expect(globalThis.fetch).not.toBe(realFetch);
  expect(reconnect).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "Reconnect" })).toBeDefined();
  expect(localStorage.getItem("muxsy.pairing")).toBe("fixture");
});

it("restores timers and globals and clears storage and React mounts for the next test", () => {
  expect(globalThis.setTimeout).toBe(realSetTimeout);
  expect(globalThis.fetch).toBe(realFetch);
  expect(vi.isFakeTimers()).toBe(false);
  expect(localStorage.getItem("muxsy.pairing")).toBeNull();
  expect(screen.queryByRole("button", { name: "Reconnect" })).toBeNull();
});
