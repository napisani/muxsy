import { emptyDraft } from "../components/Annotations/draftContext.ts";
import { expect, it } from "bun:test";
import { agent, list, session } from "../model/fixtures.ts";
import { resolveSource, resumeHref } from "./sourceTarget.ts";
import { routeOf, sourceHref, viewHref } from "./route-fragment.ts";

const target = {
  session: "studio/s-web",
  pane: "%web",
  fromAgent: "studio/a1",
};

const checkout = session("web", { host: "studio" });
const route = routeOf(sourceHref("files", target, "src/a.ts", 12));

it("opens a peer file directly and returns to the originating run", () => {
  const agents = [
    agent("a1", { host: "studio", pane: "%web", state: "awaiting_input" }),
  ];

  expect(
    resolveSource(route, list({ all: [checkout], agents }), new Map()),
  ).toMatchObject({
    kind: "ready",
    back: "#/inbox/studio%2Fa1",
    recipient: { kind: "asking", address: "studio/a1" },
    target: { ...target, comparison: "worktree" },
  });
});

it("never redirects an originating run to another host or the new occupant of its pane", () => {
  const agents = [
    agent("a1", { pane: "%web" }),
    agent("a2", { host: "studio", pane: "%web" }),
  ];

  expect(
    resolveSource(route, list({ all: [checkout], agents }), new Map()),
  ).toMatchObject({
    kind: "ready",
    back: "#/sessions/studio%2Fs-web/%40web",
    recipient: { kind: "none" },
  });
});

it("recovers only the original annotated draft when the session is gone or sending is disabled", () => {
  const anchor = {
    kind: "file" as const,
    checkout: "c",
    fingerprint: "f",
    path: "src/a.ts",
    start: 12,
    end: 12,
    href: sourceHref("files", target, "src/a.ts", 12),
    excerpt: "old",
  };

  const draft = {
    ...emptyDraft,
    annotations: [{ anchor, id: 1, body: "fix" }],
  };

  const drafts = new Map([
    ["studio/a1", draft],
    ["studio/a2", draft],
  ]);

  const recovery = [["studio/a1", draft]];

  const capabilities = {
    agent_send: false,
    agent_answer: false,
    agent_track: true,
    agent_launch: false,
    automations: false,
    restore_snapshots: false,
    web: true,
    federation_dial: false,
    federation_accept: false,
    multiplexer_tools: "off" as const,
    install_mcp: false,
    worktrees: false,
    review_metadata: false,
  };

  const agents = [agent("a1", { host: "studio", pane: "%web" })];

  const host_states = [
    { name: "studio", freshness: 0, scanned_at: "", capabilities },
  ];

  expect(resolveSource(route, list(), drafts)).toMatchObject({
    kind: "unavailable",
    recovery,
  });
  expect(
    resolveSource(
      route,
      list({ all: [checkout], agents, host_states }),
      drafts,
    ),
  ).toMatchObject({
    kind: "ready",
    recipient: { kind: "readOnly", address: "studio/a1" },
    recovery,
  });
  expect(
    resolveSource(route, list({ all: [checkout], agents }), drafts),
  ).toMatchObject({
    kind: "ready",
    recipient: { kind: "send" },
    recovery: [],
  });
});

it("returns to the view a session was left on, for the agent whose row it is", () => {
  const views = new Set(["muxsy.changes", "muxsy.files", "muxsy.widgets"]);
  const own = { pane: "%web", fromAgent: "studio/a2" };
  const from = { ...target, fromAgent: "studio/a2" };
  const left = (href: string) => resumeHref(href, checkout, views, own);

  expect(left(sourceHref("files", target, "src/a.ts", 12))).toBe(
    sourceHref("files", from, "src/a.ts", 12),
  );
  expect(
    left(
      sourceHref("changes", { ...target, comparison: "published" }, "src/a.ts"),
    ),
  ).toBe(sourceHref("changes", { ...from, comparison: "published" }));
  expect(resumeHref(viewHref("muxsy.widgets", target), checkout, views)).toBe(
    viewHref("muxsy.widgets", { ...target, fromAgent: undefined }),
  );
});

it("opens the chat once the view a session was left on, or its pane, is gone", () => {
  const views = new Set(["muxsy.changes"]);

  expect(
    resumeHref(viewHref("example.gone", target), checkout, views),
  ).toBeUndefined();
  expect(
    resumeHref(
      sourceHref("changes", { ...target, pane: "%closed" }),
      checkout,
      views,
    ),
  ).toBeUndefined();
});
