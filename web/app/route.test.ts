import { describe, expect, it } from "bun:test";
import { href, routeOf, sourceHref } from "./route.ts";

describe("route", () => {
  it("keeps a literal file and line separate from the return comparison", () => {
    const target = {
      session: "studio/s4",
      pane: "%12",
      comparison: "published",
    } as const;

    const review = routeOf("#/changes/studio%2Fs4/%2512//published");
    const path = "src/a#b %2Fc.ts";
    const file = routeOf(sourceHref("files", target, path, 25));

    expect(file).toEqual({ ...review, view: "files", path, line: 25 });
    expect(routeOf(sourceHref("changes", target))).toEqual(review);
  });
  it("opens a pasted link with an incomplete percent escape without throwing", () => {
    expect(routeOf("#/sessions/peer%2")).toEqual({ view: "sessions" });
  });
  it("reads a view and what is open in it, a host-qualified address included", () => {
    expect(routeOf("")).toEqual({
      view: "inbox",
      selected: undefined,
      window: undefined,
    });
    expect(routeOf("#/sessions")).toEqual({
      view: "sessions",
      selected: undefined,
      window: undefined,
    });
    expect(routeOf(href("inbox", "supermicro/a3"))).toEqual({
      view: "inbox",
      selected: "supermicro/a3",
      window: undefined,
    });
    expect(routeOf(href("sessions", "local/s4"))).toEqual({
      view: "sessions",
      selected: "local/s4",
      window: undefined,
    });
    expect(routeOf(href("sessions", "local/s4", "@12"))).toEqual({
      view: "sessions",
      selected: "local/s4",
      window: "@12",
    });
    expect(routeOf(href("sessions", "local/s4", "@12", "%31"))).toEqual({
      view: "sessions",
      selected: "local/s4",
      window: "@12",
      pane: "%31",
    });
    expect(routeOf(href("automations", "mbp/review"))).toEqual({
      view: "automations",
      selected: "mbp/review",
      window: undefined,
    });
    expect(routeOf(href("fork", "supermicro/a3"))).toEqual({
      view: "fork",
      selected: "supermicro/a3",
      window: undefined,
    });
    expect(routeOf(href("settings"))).toEqual({
      view: "settings",
      selected: undefined,
      window: undefined,
    });
    expect(routeOf("#/new")).toEqual({
      view: "new",
      selected: undefined,
      window: undefined,
    });
    expect(routeOf(href("new", "studio", "inbox", "studio/a3"))).toEqual({
      view: "new",
      selected: "studio",
      cancelHref: "#/inbox/studio%2Fa3",
    });
    expect(routeOf("#/nowhere")).toEqual({
      view: "inbox",
      selected: undefined,
      window: undefined,
    });
    expect(
      routeOf(href("changes", "studio/s4", undefined, "studio/a3")),
    ).toEqual({
      view: "changes",
      selected: "studio/s4",
      window: undefined,
      fromAgent: "studio/a3",
    });
    expect(
      routeOf(
        sourceHref(
          "files",
          {
            session: "s1",
            pane: "%2",
            fromAgent: "a1",
            comparison: "everything",
          },
          "src/a.ts",
          7,
        ),
      ),
    ).toEqual({
      view: "files",
      selected: "s1",
      pane: "%2",
      fromAgent: "a1",
      comparison: "everything",
      path: "src/a.ts",
      line: 7,
    });
    expect(routeOf(href("changes", "studio/s4", "%12", "studio/a3"))).toEqual({
      view: "changes",
      selected: "studio/s4",
      pane: "%12",
      fromAgent: "studio/a3",
    });
  });
});
