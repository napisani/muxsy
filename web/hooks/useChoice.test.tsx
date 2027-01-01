import { act, renderHook } from "@testing-library/react";
import { expect, it } from "bun:test";
import type { ReactNode } from "react";
import {
  chatAlongside,
  chatMode,
  hiddenWidgets,
  lastView,
  listFacets,
  listHidden,
  listWidth,
  sessionSort,
} from "../model/choices.ts";
import { MockDaemon } from "../preview/MockDaemon.ts";
import { leaveOn, useChoice, useLeftOn } from "./useChoice.ts";
import { DaemonContext } from "./useDaemon.ts";

function client() {
  const store = new MockDaemon(0);

  const wrapper = ({ children }: { children: ReactNode }) => (
    <DaemonContext value={store}>{children}</DaemonContext>
  );

  return { store, wrapper };
}

it("starts a session not opened before as the last one was left, and leaves the others alone", () => {
  const { wrapper } = client();
  const mode = chatMode.sessions;

  const both = renderHook(
    () => ({
      left: useChoice(mode, "local/left"),
      open: useChoice(mode, "local/open"),
      fresh: useChoice(mode, "local/fresh"),
      inbox: useChoice(chatMode.inbox, "local/open"),
    }),
    { wrapper },
  );

  expect(both.result.current.fresh.value).toBe("terminal");
  expect(both.result.current.inbox.value).toBe("text");

  act(() => leaveOn("local/left", mode, "terminal"));
  act(() => both.result.current.open.choose("text"));

  expect(both.result.current.open.value).toBe("text");
  expect(both.result.current.fresh.value).toBe("text");
  expect(both.result.current.left.value).toBe("terminal");
});

it("keeps off as a choice, not as nothing chosen", () => {
  const { wrapper } = client();

  const chat = renderHook(
    () => ({
      a: useChoice(chatAlongside, "local/off"),
      b: useChoice(chatAlongside, "local/on"),
    }),
    { wrapper },
  );

  act(() => chat.result.current.a.choose(false));
  act(() => chat.result.current.b.choose(true));

  expect(chat.result.current.a.value).toBe(false);
  expect(chat.result.current.b.value).toBe(true);
});

it("tells the daemon nothing of what only a session keeps, and a session nothing of what all share", () => {
  const { store, wrapper } = client();

  const page = renderHook(
    () => ({
      view: useChoice(lastView, "local/view"),
      hidden: useChoice(listHidden, "local/view"),
      leftOn: useLeftOn(lastView),
    }),
    { wrapper },
  );

  act(() => page.result.current.view.choose("#/changes/x"));
  act(() => page.result.current.hidden.choose(true));

  expect(page.result.current.leftOn("local/view")).toBe("#/changes/x");
  expect(page.result.current.leftOn("local/other")).toBeUndefined();
  expect(store.snapshotRef.value.settings).toEqual({ list_hidden: "on" });

  act(() => page.result.current.view.choose(""));
  expect(page.result.current.leftOn("local/view")).toBeUndefined();
});

it("reads what other versions and hands wrote, and starts over from the rest", () => {
  expect(sessionSort.read(" Review ")).toBe("review");
  expect(sessionSort.read("bogus")).toBeUndefined();
  expect(listHidden.read("")).toBeUndefined();
  expect(listWidth.read("wide")).toBeUndefined();
  expect(listWidth.read("320")).toBe(320);
  expect(hiddenWidgets.read('{"W1":"x"}')).toBeUndefined();
  expect(listFacets.inbox.filter.read("[")).toBeUndefined();
});

it("writes what the picker reads too", () => {
  const { filter } = listFacets.sessions;

  expect(filter.write({ area: ["web"] })).toBe('{"area":["web"]}');
  expect(filter.write({})).toBe("");
  expect(sessionSort.write("branch")).toBe("branch");
});
