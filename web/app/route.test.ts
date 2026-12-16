import { describe, expect, it } from "vitest";
import { href, routeOf } from "./route.ts";

describe("route", () => {
  it("opens a pasted link with an incomplete percent escape without throwing", () => {
    expect(routeOf("#/sessions/peer%2")).toEqual({ view: "sessions" });
  });
  it("reads a view and what is open in it, a host-qualified address included", () => {
    expect(routeOf("")).toEqual({ view: "inbox", selected: undefined, window: undefined });
    expect(routeOf("#/sessions")).toEqual({ view: "sessions", selected: undefined, window: undefined });
    expect(routeOf(href("inbox", "supermicro/a3"))).toEqual({ view: "inbox", selected: "supermicro/a3", window: undefined });
    expect(routeOf(href("sessions", "local/s4"))).toEqual({ view: "sessions", selected: "local/s4", window: undefined });
    expect(routeOf(href("sessions", "local/s4", "@12"))).toEqual({ view: "sessions", selected: "local/s4", window: "@12" });
    expect(routeOf(href("automations", "mbp/review"))).toEqual({ view: "automations", selected: "mbp/review", window: undefined });
    expect(routeOf(href("fork", "supermicro/a3"))).toEqual({ view: "fork", selected: "supermicro/a3", window: undefined });
    expect(routeOf(href("settings"))).toEqual({ view: "settings", selected: undefined, window: undefined });
    expect(routeOf("#/new")).toEqual({ view: "new", selected: undefined, window: undefined });
    expect(routeOf(href("new", "studio", "inbox", "studio/a3"))).toEqual({
      view: "new", selected: "studio", cancelHref: "#/inbox/studio%2Fa3",
    });
    expect(routeOf("#/nowhere")).toEqual({ view: "inbox", selected: undefined, window: undefined });
    expect(routeOf(href("changes", "studio/s4", "%12", "studio/a3"))).toEqual({ view: "changes", selected: "studio/s4", window: "%12", fromAgent: "studio/a3" });
  });
});
