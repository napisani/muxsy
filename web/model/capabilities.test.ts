import { describe, expect, it } from "bun:test";
import { Freshness, LOCAL_HOST } from "../api/contracts.ts";
import { streamsTerminals } from "./capabilities.ts";
import { list } from "./fixtures.ts";

const linked = list({
  host_states: [
    {
      name: "studio",
      freshness: Freshness.live,
      scanned_at: "",
      terminals: true,
    },
    { name: "older", freshness: Freshness.live, scanned_at: "" },
  ],
});

describe("streamsTerminals", () => {
  it.each([
    [LOCAL_HOST, true],
    ["studio", true],
    // Asking a daemon that does not offer it opens that daemon's own pane.
    ["older", false],
    ["unlisted", false],
  ])("reads what %s offers", (host, streams) => {
    expect(streamsTerminals({ terminals: true, list: linked }, host)).toBe(
      streams,
    );
  });

  it("does not take a peer's streaming for this host's", () => {
    expect(streamsTerminals({ list: linked }, LOCAL_HOST)).toBe(false);
  });
});
