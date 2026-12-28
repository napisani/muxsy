import { Schema } from "effect";
import { describe, expect, it } from "bun:test";
import fixture from "../../api/apiclient/testdata/mirror.json";
import { agent, list, session } from "../model/fixtures.ts";
import { eventSchema, sessionListSchema } from "./contracts.ts";
import { Mirror, synchronizeMirror } from "./mirror.ts";

describe("Mirror", () => {
  it("folds the fixture's events as apiclient.Mirror does", () => {
    const mirror = new Mirror(
      Schema.decodeUnknownSync(sessionListSchema)(fixture.list),
      fixture.seq,
    );

    for (const event of fixture.events) {
      mirror.apply(Schema.decodeUnknownSync(eventSchema)(event));
    }

    const folded = mirror.list;
    expect({
      rows: folded.all.map(
        (row) =>
          `${row.host}/${row.short_id}:${row.name}:${row.category ?? ""}:${row.freshness}`,
      ),
      agents: folded.agents.map((held) => held.id),
      host_states: folded.host_states.map(
        (state) => `${state.name}:${state.freshness}`,
      ),
      categories: folded.categories,
    }).toEqual(fixture.want);
  });

  it("adds, changes and removes rows by host and short id, once each", () => {
    const mirror = new Mirror(list({ all: [session("web")] }), 1);
    expect(
      mirror.apply({ seq: 2, type: "session.added", session: session("api") }),
    ).toBe(true);
    expect(
      mirror.apply({
        seq: 3,
        type: "session.changed",
        session: session("web", { name: "web", category: "PR" }),
      }),
    ).toBe(true);
    expect(
      mirror.apply({
        seq: 3,
        type: "session.removed",
        session: session("api"),
      }),
    ).toBe(false);
    expect(mirror.list.all.map((row) => [row.name, row.category])).toEqual([
      ["api", undefined],
      ["web", "PR"],
    ]);
    expect(
      mirror.apply({
        seq: 4,
        type: "session.removed",
        session: session("api"),
      }),
    ).toBe(true);
    expect(mirror.list.all.map((row) => row.name)).toEqual(["web"]);
  });

  it("takes this host's fields from list.changed and keeps the other hosts' agents", () => {
    const remote = agent("a9", { host: "supermicro" });

    const mirror = new Mirror(
      list({ all: [session("web")], agents: [agent("a1"), remote] }),
      1,
    );

    mirror.apply({
      seq: 2,
      type: "list.changed",
      list: list({ categories: ["Active", "PR"], agents: [agent("a2")] }),
    });
    expect(mirror.list.categories).toEqual(["Active", "PR"]);
    expect(mirror.list.all).toHaveLength(1);
    expect(mirror.list.agents.map((held) => held.id)).toEqual(["a2", "a9"]);
  });

  it("replaces a host's state and agents, and drops its rows when it is removed", () => {
    const row = session("db", { host: "supermicro" });

    const mirror = new Mirror(
      list({ all: [row], agents: [agent("a9", { host: "supermicro" })] }),
      1,
    );

    const down = {
      name: "supermicro",
      freshness: 2,
      scanned_at: "2026-12-01T09:00:00Z",
    };

    mirror.apply({
      seq: 2,
      type: "host.changed",
      list: list({
        host_states: [down],
        agents: [agent("a8", { host: "supermicro" })],
      }),
    });
    expect(mirror.list.host_states).toEqual([down]);
    expect(mirror.list.agents.map((held) => held.id)).toEqual(["a8"]);
    expect(mirror.list.all[0]?.freshness).toBe(2);
    mirror.apply({
      seq: 3,
      type: "host.removed",
      list: list({ host_states: [down] }),
    });
    expect(mirror.list.all).toEqual([]);
    expect(mirror.list.agents).toEqual([]);
  });

  it("does not replay across daemon generations and drops stale events after a replacement snapshot", () => {
    const row = session("local-row");
    const remote = session("peer-row", { host: "peer" });
    const initial = new Mirror(list({ all: [row, remote] }), 3);
    const added = { seq: 2, type: "session.added", session: remote };

    expect(
      synchronizeMirror(initial, "old", {
        generation: "new",
        seq: 2,
        events: [added],
      }),
    ).toBeUndefined();

    const replacement = synchronizeMirror(initial, "old", {
      generation: "new",
      seq: 2,
      list: list({ all: [row] }),
      events: [added],
    });

    expect(replacement?.seq).toBe(2);
    expect(replacement?.list.all).toEqual([row]);
    expect(initial.list.all).toEqual([row, remote]);

    const removal = {
      seq: 4,
      type: "host.removed",
      list: list({
        host_states: [{ name: "peer", freshness: 0, scanned_at: "" }],
      }),
    };

    expect(
      synchronizeMirror(replacement, "new", {
        generation: "new",
        seq: 4,
        events: [{ ...added, seq: 3 }, removal, { ...added, seq: 3 }],
      })?.list.all,
    ).toEqual([row]);
  });

  it("rejects a gapped replay without applying even its valid prefix", () => {
    const initial = new Mirror(list({ all: [session("current")] }), 1);
    const event = { seq: 2, type: "session.added", session: session("next") };
    expect(
      synchronizeMirror(initial, "same", {
        generation: "same",
        seq: 4,
        events: [event, { ...event, seq: 4 }],
      }),
    ).toBeUndefined();
    expect(initial.seq).toBe(1);
    expect(initial.list.all.map((row) => row.name)).toEqual(["current"]);
  });

  it("never changes a list it handed out", () => {
    const mirror = new Mirror(list({ all: [session("web")] }), 1);
    const before = mirror.list;
    mirror.apply({ seq: 2, type: "session.added", session: session("api") });
    expect(before.all.map((row) => row.name)).toEqual(["web"]);
    expect(mirror.list).not.toBe(before);
  });
});
