import { expect, it } from "bun:test";
import type { Turn, Widget } from "../../api/contracts.ts";
import { widgetsOfTurn } from "./turnWidgets.ts";

const widget = (id: string, opened?: string): Widget => ({
  id,
  revision: 1,
  title: id,
  html: "",
  run: "a1",
  pane: "%1",
  data: {},
  version: 0,
  state: {},
  opened,
});

const turn = (id: string, began?: string): Turn => ({ id, prompt: id, began });

it("prefers the recorded opening call to dates without showing a second copy", () => {
  const first = turn("a", "2026-12-30T10:00:00Z");
  const second = turn("b", "2026-12-30T10:01:00Z");
  const widgets = [widget("one", "2026-12-30T10:03:00Z")];
  const openings = new Map([["one", "a"]]);
  expect(widgetsOfTurn(widgets, first, second, openings)).toEqual(widgets);
  expect(widgetsOfTurn(widgets, second, undefined, openings)).toEqual([]);
});

it("places a widget under the turn that was running when it opened", () => {
  const first = turn("t1", "2026-12-30T10:00:00Z");
  const second = turn("t2", "2026-12-30T10:05:00Z");

  const widgets = [
    widget("early", "2026-12-30T09:59:00Z"),
    widget("one", "2026-12-30T10:01:00Z"),
    widget("edge", "2026-12-30T10:05:00Z"),
    widget("late", "2026-12-30T11:00:00Z"),
    widget("undated"),
  ];

  const ids = (current: Turn, next?: Turn) =>
    widgetsOfTurn(widgets, current, next, new Map()).map(({ id }) => id);

  expect(ids(first, second)).toEqual(["one"]);
  expect(ids(second)).toEqual(["edge", "late"]);
  expect(ids(turn("undated"), second)).toEqual([]);
});
