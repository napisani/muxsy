import { expect, it } from "bun:test";
import { Freshness } from "../api/contracts.ts";
import { list } from "../model/fixtures.ts";
import { summarize } from "./summary.ts";

it("identifies the serving host and only reports peer states while connected", () => {
  const snapshot = {
    list: list({
      host_states: [
        { name: "studio", freshness: Freshness.live, scanned_at: "" },
        {
          name: "lab",
          freshness: Freshness.stale,
          scanned_at: "",
          error: "timeout",
        },
      ],
    }),
    self: "home",
    settings: {},
    automations: 0,
  };

  expect(
    summarize({ ...snapshot, connection: { state: "live" } }).hosts,
  ).toEqual([
    { name: "home", serving: true, status: "online" },
    { name: "studio", status: "online" },
    { name: "lab", status: "offline", problem: "timeout" },
  ]);

  const connection = { state: "offline", problem: "disconnected" } as const;

  expect(summarize({ ...snapshot, connection }).hosts).toEqual([
    { name: "home", serving: true, status: "offline" },
    { name: "studio", status: "unknown" },
    { name: "lab", status: "unknown" },
  ]);
});
