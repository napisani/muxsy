import { cleanup } from "@testing-library/react";
import { afterEach, vi } from "bun:test";

// The client builds its WebSocket address from the page's own.
if (typeof window !== "undefined") {
  window.happyDOM.setURL("http://muxsy.test/");
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  vi.restoreAllMocks();

  if (typeof window !== "undefined") {
    cleanup();
    localStorage.clear();
  }
});
