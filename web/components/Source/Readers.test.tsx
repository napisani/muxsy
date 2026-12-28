import { fireEvent, render, within } from "@testing-library/react";
import { expect, it } from "bun:test";
import { useRef, useState } from "react";
import { ToolsContext, type Editor } from "../Annotations/annotationTools.ts";
import { useLineSelection } from "./useCodeLines.tsx";
import { Reports } from "../../app/Feedback/useFeedbackDetails.ts";
import type { Details } from "../../app/Feedback/capture.ts";
import { FileSplit } from "./FileSplit.tsx";
import { FilePicker } from "./FilePicker.tsx";
import { useSourcePanel } from "./useSourcePanel.ts";

function Reader({ label }: { label: string }) {
  const [count, setCount] = useState(0);
  const panel = useSourcePanel(() => setCount(count + 1), { label });

  return (
    <div {...panel.root}>
      <FileSplit
        list={panel.list}
        active
        wide
        label={label}
        files={<button type="button">{label}</button>}
      >
        <output>{count}</output>
      </FileSplit>
    </div>
  );
}

it("keeps reader controls and find shortcuts local to the focused instance", () => {
  const parts = new Set<() => Details>();

  const view = render(
    <Reports value={{ parts, open: () => {} }}>
      <Reader label="one" />
      <Reader label="two" />
    </Reports>,
  );

  const lists = view.getAllByRole("complementary");
  const separators = view.getAllByRole("separator");

  expect(new Set(lists.map((list) => list.id)).size).toBe(2);

  for (const [index, list] of lists.entries()) {
    expect(separators[index]?.getAttribute("aria-controls")).toBe(list.id);
  }

  view.getByRole("button", { name: "two" }).focus();
  fireEvent.keyDown(window, { key: "p", ctrlKey: true });
  expect(view.getAllByRole("status").map((el) => el.textContent)).toEqual([
    "0",
    "1",
  ]);
  Object.defineProperty(lists[1], "clientWidth", { value: 272 });
  expect([...parts].map((collect) => collect())).toEqual([
    {},
    { label: "two", fileListWidth: 272 },
  ]);
  view.getByRole("button", { name: "one" }).focus();
  fireEvent.keyDown(window, { key: "p", metaKey: true });
  expect(view.getAllByRole("status").map((el) => el.textContent)).toEqual([
    "1",
    "1",
  ]);
});

it("picks a local match without a daemon or a page route", () => {
  let picked = "";

  const view = render(
    <FilePicker
      label="Changed file"
      query="ab"
      change={() => {}}
      paths={["a/b.ts"]}
      pick={(path) => {
        picked = path;
      }}
      close={() => {}}
    />,
  );

  fireEvent.keyDown(within(view.getByRole("dialog")).getByRole("searchbox"), {
    key: "Enter",
  });
  expect(picked).toBe("a/b.ts");
});

function PlainLines({ annotating }: { annotating: boolean }) {
  const scroll = useRef<HTMLDivElement>(null);

  const { gutters, events } = useLineSelection({
    scroll,
    annotating,
    canExtend: () => true,
    makeAnchor: (first, last) => ({
      kind: "file",
      checkout: "test",
      fingerprint: "f",
      path: "plain",
      href: "#/files",
      excerpt: "text",
      start: first.number,
      end: last.number,
    }),
  });

  return (
    <div
      ref={scroll}
      onClickCapture={events.onClickCapture}
      onPointerLeave={events.onPointerLeave}
    >
      {[1, 2].map((number) => {
        const point = { number, hunk: 0, side: "after" as const };

        return (
          <button
            type="button"
            key={number}
            aria-expanded={gutters.revealed?.number === number}
            onClick={(event) =>
              events.onClick(event, point, event.currentTarget)
            }
            onPointerDown={(event) => events.onPointerDown(event, point)}
            onPointerMove={(event) => events.onPointerMove(event, point)}
            onPointerUp={(event) =>
              events.onPointerUp(event, point, event.currentTarget)
            }
          >
            Line {number}
          </button>
        );
      })}
    </div>
  );
}

it("reveals, picks and drags explicit line points without default row markup", () => {
  const edits: Editor[] = [];

  const tools = {
    enabled: true,
    clearJump: () => {},
    open: (editor: Editor) => {
      edits.push(editor);
    },
  };

  const lines = (annotating: boolean) => (
    <ToolsContext value={tools}>
      <PlainLines annotating={annotating} />
    </ToolsContext>
  );

  const view = render(lines(false));
  const first = view.getByRole("button", { name: "Line 1" });
  const last = view.getByRole("button", { name: "Line 2" });

  fireEvent.click(first);
  expect(first.getAttribute("aria-expanded")).toBe("true");
  expect(edits).toHaveLength(0);
  view.rerender(lines(true));
  fireEvent.click(last);
  fireEvent.pointerDown(first, {
    button: 0,
    pointerId: 1,
    pointerType: "mouse",
    clientY: 10,
  });
  fireEvent.pointerMove(last, { buttons: 1, pointerId: 1, clientY: 30 });
  fireEvent.pointerUp(last, { pointerId: 1, clientY: 30 });
  expect(edits.map(({ anchor }) => anchor)).toMatchObject([
    { start: 2, end: 2 },
    { start: 1, end: 2 },
  ]);
});
